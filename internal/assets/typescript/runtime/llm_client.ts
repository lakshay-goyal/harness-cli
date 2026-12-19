// The LLM client of generated projects: a live client and a fixture client for simulations and tests.
// The live client speaks the Anthropic Messages API through the Anthropic SDK, pointed at OpenRouter with the user's
// own key from `forge login` (ADR 0008). The SDK is loaded only by a dynamic import(), and only in live mode.
import { ConnectorError, LlmConfigurationError, LlmOutputError, LlmRequestError, MalformedResponseError, TimeoutError } from "./errors.ts";
import { openRouterBaseUrl, readSavedOpenRouterApiKey, toOpenRouterModel } from "./openrouter.ts";
import type { ModelCall } from "./tracing.ts";
import type { ReadTextFile } from "./openrouter.ts";
import { parseRetryAfterSeconds } from "./retry.ts";

export type RuntimeMode = "live" | "simulate";
export const defaultLlmModel = "claude-opus-5-5";
export const anthropicSdkPackage = "@anthropic-ai/sdk";
export const anthropicConnectorName = "anthropic";
export const anthropicOperationName = "messages.create";

const defaultTimeoutMilliseconds = 600000;
const timeoutErrorName = "APIConnectionTimeoutError";
const stopReasonsThatFailClosed = ["refusal", "max_tokens"];

/** One question to the model. */
export interface LlmRequest {
  prompt: string;
  maxTokens: number;
  system?: string;
  model?: string;
  outputSchema?: Record<string, unknown>; // JSON Schema, root { type: "object", additionalProperties: false, ... }
}

/** The model's answer. */
export interface LlmResponse {
  text: string; // text blocks joined with "\n"
  json: unknown; // parsed object when outputSchema was given, else undefined
  model: string;
  stopReason: string;
  inputTokens: number;
  outputTokens: number;
}

/** Anything that can answer an LlmRequest. */
export interface LlmClient {
  complete(request: LlmRequest): Promise<LlmResponse>;
}

// The small part of the SDK the client uses, so tests can pass a fake module.
export interface AnthropicMessage {
  content: Array<{ type: string; text?: string }>;
  model: string;
  stop_reason: string | null;
  usage: { input_tokens: number; output_tokens: number };
}
export interface AnthropicSdkClient {
  messages: { create(parameters: Record<string, unknown>): Promise<AnthropicMessage> };
}
/** The options the live client gives the SDK. apiKey is null so the SDK never falls back to ANTHROPIC_API_KEY. */
export interface AnthropicSdkOptions {
  apiKey: null;
  authToken: string;
  baseURL: string;
  maxRetries: number;
  timeout: number;
}
export interface AnthropicSdkModule {
  default: new (options: AnthropicSdkOptions) => AnthropicSdkClient;
}

/** What createAnthropicLlmClient needs. */
export interface AnthropicClientOptions {
  mode: RuntimeMode;
  forgeDirectory: string; // the absolute forge folder (FORGE_DIR) that holds credentials.json
  model?: string;
  timeoutMilliseconds?: number; // default 600000 (the SDK default)
  loadSdk?: () => Promise<AnthropicSdkModule>; // default: a dynamic import of the SDK package
  readTextFile?: ReadTextFile; // default: node:fs readFileSync; tests pass a fake
}

/** Builds the live client. Throws LlmConfigurationError when it cannot be built. */
export async function createAnthropicLlmClient(options: AnthropicClientOptions): Promise<LlmClient> {
  // 1. Check that live mode is on and the user's OpenRouter key is saved (before touching the SDK).
  if (options.mode !== "live") {
    throw new LlmConfigurationError("not_live", "the Anthropic client can only be built in live mode");
  }
  const apiKey = readSavedOpenRouterApiKey(options.forgeDirectory, options.readTextFile);

  // 2. Load the SDK now, never earlier.
  const sdkModule = await loadSdkOrFail(options.loadSdk ?? loadRealSdk);

  // 3. Build the SDK client for OpenRouter, with its own retries off: withRetry is the only place that retries.
  const sdkClient = new sdkModule.default({
    apiKey: null,
    authToken: apiKey,
    baseURL: openRouterBaseUrl,
    maxRetries: 0,
    timeout: options.timeoutMilliseconds ?? defaultTimeoutMilliseconds,
  });
  const clientModel = options.model;
  return {
    complete: (request: LlmRequest): Promise<LlmResponse> => completeWithSdk(sdkClient, clientModel, request),
  };
}

// The default way to load the SDK. A dynamic import keeps the SDK out of every other code path.
function loadRealSdk(): Promise<AnthropicSdkModule> {
  return import(anthropicSdkPackage) as Promise<AnthropicSdkModule>;
}

// Runs the loader and turns any failure into an sdk_missing error with the install hint.
async function loadSdkOrFail(loadSdk: () => Promise<AnthropicSdkModule>): Promise<AnthropicSdkModule> {
  const installHint = `live mode needs the npm package ${anthropicSdkPackage} in the generated project; run npm install`;
  let sdkModule: AnthropicSdkModule;
  try {
    sdkModule = await loadSdk();
  } catch (error) {
    throw new LlmConfigurationError("sdk_missing", installHint, error);
  }
  if (typeof sdkModule?.default !== "function") {
    throw new LlmConfigurationError("sdk_missing", installHint);
  }
  return sdkModule;
}

// Sends one messages.create call and turns the answer into an LlmResponse.
async function completeWithSdk(sdkClient: AnthropicSdkClient, clientModel: string | undefined, request: LlmRequest): Promise<LlmResponse> {
  // 1. Check the request before spending anything.
  guardRequestIsValid(request);

  // 2. Call the SDK; its errors become runtime errors.
  const parameters = buildCreateParameters(clientModel, request);
  let message: AnthropicMessage;
  try {
    message = await sdkClient.messages.create(parameters);
  } catch (error) {
    throw mapSdkError(error);
  }

  // 3. Fail closed on refusals and cut-off answers, then read the text and the JSON.
  const stopReason = message.stop_reason ?? "";
  if (stopReasonsThatFailClosed.includes(stopReason)) {
    throw new LlmOutputError(stopReason, stopReason);
  }
  const textBlocks = readTextBlocks(message);
  const json = request.outputSchema === undefined ? undefined : parseJsonObject(textBlocks[0]);
  return {
    text: textBlocks.join("\n"),
    json,
    model: message.model,
    stopReason,
    inputTokens: message.usage.input_tokens,
    outputTokens: message.usage.output_tokens,
  };
}

// Throws an LlmRequestError that names the first bad field.
function guardRequestIsValid(request: LlmRequest): void {
  if (typeof request.prompt !== "string" || request.prompt.trim() === "") {
    throw new LlmRequestError("prompt", "must not be blank");
  }
  if (!Number.isInteger(request.maxTokens) || request.maxTokens <= 0) {
    throw new LlmRequestError("maxTokens", "must be a positive integer");
  }
  const schema = request.outputSchema;
  if (schema !== undefined && (schema["type"] !== "object" || schema["additionalProperties"] !== false)) {
    throw new LlmRequestError("outputSchema", 'the root must be type "object" with additionalProperties false');
  }
}

// Builds the parameters of messages.create. system and output_config are left out when not given. The model goes
// out as an OpenRouter id.
function buildCreateParameters(clientModel: string | undefined, request: LlmRequest): Record<string, unknown> {
  const parameters: Record<string, unknown> = {
    model: toOpenRouterModel(request.model ?? clientModel ?? defaultLlmModel),
    max_tokens: request.maxTokens,
    messages: [{ role: "user", content: request.prompt }],
  };
  if (request.system !== undefined) {
    parameters["system"] = request.system;
  }
  if (request.outputSchema !== undefined) {
    parameters["output_config"] = { format: { type: "json_schema", schema: request.outputSchema } };
  }
  return parameters;
}

// Maps an SDK error by its shape (not by class, because the SDK is never imported statically).
function mapSdkError(error: unknown): unknown {
  if (typeof error !== "object" || error === null) {
    return error;
  }
  const shape = error as { status?: unknown; name?: unknown; headers?: unknown };
  if (typeof shape.status === "number") {
    return new ConnectorError({
      connector: anthropicConnectorName,
      operation: anthropicOperationName,
      status: shape.status,
      retryAfterSeconds: readRetryAfterHeader(shape.headers),
      cause: error,
    });
  }
  if (shape.name === timeoutErrorName) {
    return new TimeoutError({ connector: anthropicConnectorName, operation: anthropicOperationName, cause: error });
  }
  return error;
}

// Reads the retry-after header from a Headers-like object. Anything else gives undefined.
function readRetryAfterHeader(headers: unknown): number | undefined {
  if (typeof headers !== "object" || headers === null) {
    return undefined;
  }
  const getHeader = (headers as { get?: unknown }).get;
  if (typeof getHeader !== "function") {
    return undefined;
  }
  const value: unknown = getHeader.call(headers, "retry-after");
  return parseRetryAfterSeconds(typeof value === "string" ? value : undefined, new Date());
}

// Returns the text of every text block, in order.
function readTextBlocks(message: AnthropicMessage): string[] {
  const texts: string[] = [];
  for (const block of message.content) {
    if (block.type === "text" && typeof block.text === "string") {
      texts.push(block.text);
    }
  }
  return texts;
}

// Parses the first text block as a JSON object. The error never holds model text.
function parseJsonObject(text: string | undefined): unknown {
  if (text === undefined) {
    throw malformedResponse("output has no text block");
  }
  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    throw malformedResponse("output is not valid JSON");
  }
  if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
    throw malformedResponse("output is not a JSON object");
  }
  return parsed;
}

// Builds the error for an answer that cannot be used.
function malformedResponse(reason: string): MalformedResponseError {
  return new MalformedResponseError({ connector: anthropicConnectorName, operation: anthropicOperationName, reason });
}

/** A client that counts the model calls of one node and their tokens, so the node's span can report them. */
export interface CountingLlmClient extends LlmClient {
  calls: number;
  tokens: number;
  modelCalls: ModelCall[]; // the same tokens, one entry per model
  // addModelCalls records model calls a framework ran outside complete(), such as Agent SDK agent steps.
  addModelCalls: (calls: ModelCall[]) => void;
}

/** Passes every request on to the client and counts it. A call is counted before it runs: a failed call may cost money. */
export function createCountingLlmClient(client: LlmClient): CountingLlmClient {
  const countingClient: CountingLlmClient = {
    calls: 0,
    tokens: 0,
    modelCalls: [],
    complete: async (request: LlmRequest): Promise<LlmResponse> => {
      countingClient.calls += 1;
      const modelCall = modelCallOf(countingClient.modelCalls, request.model ?? defaultLlmModel);
      const response = await client.complete(request);
      countingClient.tokens += response.inputTokens + response.outputTokens;
      modelCall.input_tokens += response.inputTokens;
      modelCall.output_tokens += response.outputTokens;
      return response;
    },
    addModelCalls: (calls: ModelCall[]): void => {
      if (calls.length === 0) {
        return;
      }
      countingClient.calls += 1;
      for (const call of calls) {
        const modelCall = modelCallOf(countingClient.modelCalls, call.model === "" ? "agent-sdk" : call.model);
        countingClient.tokens += call.input_tokens + call.output_tokens;
        modelCall.input_tokens += call.input_tokens;
        modelCall.output_tokens += call.output_tokens;
      }
    },
  };
  return countingClient;
}

// Returns the entry of the model, and adds an empty one on the model's first call.
function modelCallOf(modelCalls: ModelCall[], model: string): ModelCall {
  const knownCall = modelCalls.find((modelCall) => modelCall.model === model);
  if (knownCall !== undefined) {
    return knownCall;
  }
  const newCall: ModelCall = { model, input_tokens: 0, output_tokens: 0 };
  modelCalls.push(newCall);
  return newCall;
}

/** A client that records every request. */
export interface FixtureLlmClient extends LlmClient {
  readonly requests: LlmRequest[];
}

/** A client that answers with recorded responses, in order, without the SDK. */
export function createFixtureLlmClient(responses: LlmResponse[]): FixtureLlmClient {
  const requests: LlmRequest[] = [];
  let nextIndex = 0;
  return {
    requests,
    complete: async (request: LlmRequest): Promise<LlmResponse> => {
      requests.push(request);
      if (nextIndex >= responses.length) {
        throw new LlmOutputError("none", "fixture_exhausted");
      }
      const response = responses[nextIndex];
      nextIndex = nextIndex + 1;
      return response;
    },
  };
}
