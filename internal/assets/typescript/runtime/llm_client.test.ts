import { describe, test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { VirtualClock } from "./clock.ts";
import {
  ConnectorError,
  LlmConfigurationError,
  LlmOutputError,
  LlmRequestError,
  MalformedResponseError,
  RetryExhaustedError,
  TimeoutError,
} from "./errors.ts";
import { createAnthropicLlmClient, createCountingLlmClient, createFixtureLlmClient, defaultLlmModel } from "./llm_client.ts";
import type { AnthropicMessage, AnthropicSdkModule, AnthropicSdkOptions, LlmRequest, LlmResponse } from "./llm_client.ts";
import { notLoggedInMessage } from "./openrouter.ts";
import { defaultRetryPolicy, withRetry } from "./retry.ts";

const llmTestApiKey = "sk-or-" + "v1-test-SECRET-1234567890";
const llmTestForgeDirectory = "/work/demo/.forge";
const llmTestCredentialsPath = "/work/demo/.forge/credentials.json";
const llmTestCredentials = JSON.stringify({ schema_version: 1, openrouter_api_key: llmTestApiKey });

// Reads only the test credentials file; any other path is missing.
function llmTestReadCredentials(path: string): string {
  if (path !== llmTestCredentialsPath) {
    throw Object.assign(new Error(`ENOENT: ${path}`), { code: "ENOENT" });
  }
  return llmTestCredentials;
}
const llmTestSchema = {
  type: "object",
  properties: { text: { type: "string" } },
  required: ["text"],
  additionalProperties: false,
};

interface LlmTestFakeSdk {
  loadSdk: () => Promise<AnthropicSdkModule>;
  loadCount: () => number;
  constructorOptions: Array<Record<string, unknown>>;
  createParameters: Array<Record<string, unknown>>;
}

// Builds a fake SDK module. `reply` decides what messages.create returns or throws.
function llmTestFakeSdk(reply: (parameters: Record<string, unknown>) => AnthropicMessage | Promise<AnthropicMessage>): LlmTestFakeSdk {
  let loads = 0;
  const constructorOptions: Array<Record<string, unknown>> = [];
  const createParameters: Array<Record<string, unknown>> = [];
  class FakeAnthropic {
    messages: { create(parameters: Record<string, unknown>): Promise<AnthropicMessage> };
    constructor(options: AnthropicSdkOptions) {
      constructorOptions.push({ ...options });
      this.messages = {
        create: async (parameters: Record<string, unknown>): Promise<AnthropicMessage> => {
          createParameters.push(parameters);
          return reply(parameters);
        },
      };
    }
  }
  const loadSdk = async (): Promise<AnthropicSdkModule> => {
    loads = loads + 1;
    return { default: FakeAnthropic };
  };
  return { loadSdk, loadCount: () => loads, constructorOptions, createParameters };
}

function llmTestMessage(blocks: Array<{ type: string; text?: string }>, stopReason: string | null = "end_turn"): AnthropicMessage {
  return { content: blocks, model: "claude-opus-5-5", stop_reason: stopReason, usage: { input_tokens: 10, output_tokens: 20 } };
}

function llmTestTextReply(text: string): () => AnthropicMessage {
  return () => llmTestMessage([{ type: "text", text }]);
}

async function llmTestClient(fake: LlmTestFakeSdk, extra: { model?: string; timeoutMilliseconds?: number } = {}) {
  return createAnthropicLlmClient({ mode: "live", forgeDirectory: llmTestForgeDirectory, readTextFile: llmTestReadCredentials, loadSdk: fake.loadSdk, ...extra });
}

// Collects the message of an error and of every cause below it.
function llmTestAllMessages(error: unknown): string {
  const parts: string[] = [];
  let current: unknown = error;
  while (current instanceof Error) {
    parts.push(current.message);
    current = current.cause;
  }
  return parts.join(" | ");
}

async function llmTestCapture(call: () => Promise<unknown>): Promise<unknown> {
  try {
    await call();
  } catch (error) {
    return error;
  }
  return undefined;
}

// T30 (R25; ADR 0008): the client loads the SDK only when created in live mode, and points it at OpenRouter with the
// saved key as a bearer token; apiKey is null so the SDK never reads ANTHROPIC_API_KEY.
test("the Anthropic client loads the SDK only when created in live mode", async () => {
  const fake = llmTestFakeSdk(llmTestTextReply("hi"));
  assert.equal(fake.loadCount(), 0);
  await llmTestClient(fake);
  assert.equal(fake.loadCount(), 1);
  const openRouterOptions = { apiKey: null, authToken: llmTestApiKey, baseURL: "https://openrouter.ai/api", maxRetries: 0 };
  assert.deepEqual(fake.constructorOptions, [{ ...openRouterOptions, timeout: 600000 }]);

  const customFake = llmTestFakeSdk(llmTestTextReply("hi"));
  await llmTestClient(customFake, { timeoutMilliseconds: 20000 });
  assert.deepEqual(customFake.constructorOptions, [{ ...openRouterOptions, timeout: 20000 }]);
});

// T31 (R26): the Anthropic client refuses to start outside live mode.
test("the Anthropic client refuses to start outside live mode", async () => {
  const fake = llmTestFakeSdk(llmTestTextReply("hi"));
  const error = await llmTestCapture(() =>
    createAnthropicLlmClient({ mode: "simulate", forgeDirectory: llmTestForgeDirectory, readTextFile: llmTestReadCredentials, loadSdk: fake.loadSdk }),
  );
  assert.ok(error instanceof LlmConfigurationError);
  assert.equal(error.reason, "not_live");
  assert.equal(fake.loadCount(), 0);
  assert.ok(!llmTestAllMessages(error).includes(llmTestApiKey));
});

// T32 (R26; ADR 0008): without a usable saved OpenRouter key the client is not built, and the message says to run
// forge login without showing the file's content. An ANTHROPIC_API_KEY in the environment is never used.
test("the Anthropic client needs the key forge login saved", async () => {
  const badFiles: Array<string | undefined> = [
    undefined,
    "not json SECRET-CONTENT",
    "null",
    JSON.stringify({ schema_version: 1, openrouter_api_key: "   " }),
    JSON.stringify({ schema_version: 2, openrouter_api_key: llmTestApiKey }),
    JSON.stringify({ openrouter_api_key: llmTestApiKey }),
  ];
  for (const fileText of badFiles) {
    const fake = llmTestFakeSdk(llmTestTextReply("hi"));
    const readTextFile = (path: string): string => {
      assert.equal(path, llmTestCredentialsPath);
      if (fileText === undefined) {
        throw new Error("ENOENT");
      }
      return fileText;
    };
    const error = await llmTestCapture(() =>
      createAnthropicLlmClient({ mode: "live", forgeDirectory: llmTestForgeDirectory, readTextFile, loadSdk: fake.loadSdk }),
    );
    assert.ok(error instanceof LlmConfigurationError);
    assert.equal(error.reason, "missing_api_key");
    assert.equal(error.message, notLoggedInMessage);
    assert.ok(!llmTestAllMessages(error).includes("SECRET"), "the message never holds the file content");
    assert.equal(fake.loadCount(), 0, "no SDK load without a key");
  }
});

// T33 (R26): a missing SDK package gives an install hint.
test("a missing SDK package gives an install hint", async () => {
  const notFound = Object.assign(new Error("Cannot find package '@anthropic-ai/sdk'"), { code: "ERR_MODULE_NOT_FOUND" });
  const error = await llmTestCapture(() =>
    createAnthropicLlmClient({ mode: "live", forgeDirectory: llmTestForgeDirectory, readTextFile: llmTestReadCredentials, loadSdk: () => Promise.reject(notFound) }),
  );
  assert.ok(error instanceof LlmConfigurationError);
  assert.equal(error.reason, "sdk_missing");
  assert.equal(error.message, "live mode needs the npm package @anthropic-ai/sdk in the generated project; run npm install");
  assert.equal(error.cause, notFound);

  const otherFailure = new Error("syntax error in module");
  const otherError = await llmTestCapture(() =>
    createAnthropicLlmClient({ mode: "live", forgeDirectory: llmTestForgeDirectory, readTextFile: llmTestReadCredentials, loadSdk: () => Promise.reject(otherFailure) }),
  );
  assert.ok(otherError instanceof LlmConfigurationError);
  assert.equal(otherError.reason, "sdk_missing");
  assert.equal(otherError.cause, otherFailure);
});

// T34 (R27; ADR 0008): complete sends one structured request with the default model, as an OpenRouter id.
test("complete sends one structured request with the default model", async () => {
  const fake = llmTestFakeSdk(llmTestTextReply('{"text":"hello"}'));
  const client = await llmTestClient(fake);
  const response = await client.complete({ prompt: "Write a post.", maxTokens: 1024, system: "You write one post.", outputSchema: llmTestSchema });
  assert.equal(fake.createParameters.length, 1);
  assert.deepEqual(fake.createParameters[0], {
    model: "anthropic/claude-opus-5.5",
    max_tokens: 1024,
    system: "You write one post.",
    messages: [{ role: "user", content: "Write a post." }],
    output_config: { format: { type: "json_schema", schema: llmTestSchema } },
  });
  assert.equal(defaultLlmModel, "claude-opus-5-5");
  assert.deepEqual(response.json, { text: "hello" });
  assert.equal(response.text, '{"text":"hello"}');
  assert.equal(response.model, "claude-opus-5-5");
  assert.equal(response.stopReason, "end_turn");
  assert.equal(response.inputTokens, 10);
  assert.equal(response.outputTokens, 20);
  assert.ok(!JSON.stringify(response).includes(llmTestApiKey));

  // Model order: request, then client, then default.
  const modelFake = llmTestFakeSdk(llmTestTextReply("x"));
  const modelClient = await llmTestClient(modelFake, { model: "client-model" });
  await modelClient.complete({ prompt: "p", maxTokens: 10 });
  await modelClient.complete({ prompt: "p", maxTokens: 10, model: "request-model" });
  assert.equal(modelFake.createParameters[0]!["model"], "client-model");
  assert.equal(modelFake.createParameters[1]!["model"], "request-model");
});

// T35 (R27): complete without a schema returns text only.
test("complete without a schema returns text only", async () => {
  const fake = llmTestFakeSdk(() => llmTestMessage([{ type: "text", text: "first" }, { type: "text", text: "second" }]));
  const client = await llmTestClient(fake);
  const response = await client.complete({ prompt: "p", maxTokens: 50 });
  assert.equal(response.text, "first\nsecond");
  assert.equal(response.json, undefined);
  assert.ok(!("output_config" in fake.createParameters[0]!));
  assert.ok(!("system" in fake.createParameters[0]!));

  const thinkingFake = llmTestFakeSdk(() => llmTestMessage([{ type: "thinking" }, { type: "text", text: "answer" }]));
  const thinkingClient = await llmTestClient(thinkingFake);
  assert.equal((await thinkingClient.complete({ prompt: "p", maxTokens: 50 })).text, "answer");

  const emptyFake = llmTestFakeSdk(() => llmTestMessage([]));
  const emptyClient = await llmTestClient(emptyFake);
  assert.equal((await emptyClient.complete({ prompt: "p", maxTokens: 50 })).text, "");
});

// T36 (R28): complete rejects bad requests before calling the SDK.
describe("complete rejects bad requests before calling the SDK", () => {
  const badRequests: Array<[string, Record<string, unknown>, string]> = [
    ["blank prompt", { prompt: "", maxTokens: 10 }, "prompt"],
    ["whitespace prompt", { prompt: "  \n ", maxTokens: 10 }, "prompt"],
    ["maxTokens 0", { prompt: "p", maxTokens: 0 }, "maxTokens"],
    ["maxTokens 1.5", { prompt: "p", maxTokens: 1.5 }, "maxTokens"],
    ["maxTokens negative", { prompt: "p", maxTokens: -3 }, "maxTokens"],
    ["maxTokens NaN", { prompt: "p", maxTokens: Number.NaN }, "maxTokens"],
    ["maxTokens string", { prompt: "p", maxTokens: "10" }, "maxTokens"],
    ["schema without additionalProperties", { prompt: "p", maxTokens: 10, outputSchema: { type: "object", properties: { a: { type: "string" } } } }, "outputSchema"],
    ["schema additionalProperties true", { prompt: "p", maxTokens: 10, outputSchema: { type: "object", additionalProperties: true } }, "outputSchema"],
    ["schema array root", { prompt: "p", maxTokens: 10, outputSchema: { type: "array" } }, "outputSchema"],
  ];
  for (const [title, request, field] of badRequests) {
    test(title, async () => {
      const fake = llmTestFakeSdk(llmTestTextReply("x"));
      const client = await llmTestClient(fake);
      const error = await llmTestCapture(() => client.complete(request as unknown as LlmRequest));
      assert.ok(error instanceof LlmRequestError);
      assert.equal(error.field, field);
      assert.equal(fake.createParameters.length, 0);
    });
  }
});

// T37 (R29): refusals truncation and bad JSON fail closed.
test("refusals truncation and bad JSON fail closed", async () => {
  for (const stopReason of ["refusal", "max_tokens"]) {
    const fake = llmTestFakeSdk(() => llmTestMessage([{ type: "text", text: "partial" }], stopReason));
    const client = await llmTestClient(fake);
    const error = await llmTestCapture(() => client.complete({ prompt: "p", maxTokens: 10 }));
    assert.ok(error instanceof LlmOutputError, stopReason);
    assert.equal(error.stopReason, stopReason);
    assert.equal(error.reason, stopReason);
  }

  const modelText = "MODEL-TEXT-DO-NOT-LEAK";
  for (const badText of [`${modelText} not json`, "[1]", "null", "5", `{"a":1} ${modelText}`]) {
    const fake = llmTestFakeSdk(llmTestTextReply(badText));
    const client = await llmTestClient(fake);
    const error = await llmTestCapture(() => client.complete({ prompt: "p", maxTokens: 10, outputSchema: llmTestSchema }));
    assert.ok(error instanceof MalformedResponseError, badText);
    assert.ok(!llmTestAllMessages(error).includes(modelText), "the message never holds model text");
  }

  const noTextFake = llmTestFakeSdk(() => llmTestMessage([{ type: "tool_use" }]));
  const noTextClient = await llmTestClient(noTextFake);
  assert.ok((await llmTestCapture(() => noTextClient.complete({ prompt: "p", maxTokens: 10, outputSchema: llmTestSchema }))) instanceof MalformedResponseError);

  // The first TEXT block is used even when another block comes first.
  const thinkingFake = llmTestFakeSdk(() => llmTestMessage([{ type: "thinking" }, { type: "text", text: '{"text":"ok"}' }]));
  const thinkingClient = await llmTestClient(thinkingFake);
  const response = await thinkingClient.complete({ prompt: "p", maxTokens: 10, outputSchema: llmTestSchema });
  assert.deepEqual(response.json, { text: "ok" });
});

// T38 (R30, R34): SDK errors map to connector and timeout errors.
test("SDK errors map to connector and timeout errors", async () => {
  async function failWith(thrown: unknown): Promise<unknown> {
    const fake = llmTestFakeSdk(() => {
      throw thrown;
    });
    const client = await llmTestClient(fake);
    return llmTestCapture(() => client.complete({ prompt: "p", maxTokens: 10 }));
  }

  const rateLimited = Object.assign(new Error("rate limited BODY-TEXT"), { status: 429, headers: new Headers({ "retry-after": "7" }) });
  const rateError = await failWith(rateLimited);
  assert.ok(rateError instanceof ConnectorError);
  assert.equal(rateError.status, 429);
  assert.equal(rateError.retryAfterSeconds, 7);
  assert.equal(rateError.connector, "anthropic");
  assert.equal(rateError.operation, "messages.create");
  assert.equal(rateError.code, "connector_error");
  assert.equal(rateError.cause, rateLimited);
  assert.ok(!rateError.message.includes("BODY-TEXT"));

  const unauthorized = await failWith(Object.assign(new Error("bad key"), { status: 401 }));
  assert.ok(unauthorized instanceof ConnectorError);
  assert.equal(unauthorized.status, 401);
  assert.equal(unauthorized.code, "unauthorized");
  assert.equal(unauthorized.retryAfterSeconds, undefined);
  const forbidden = await failWith({ status: 403, headers: new Headers({ "retry-after": "3" }) });
  assert.ok(forbidden instanceof ConnectorError);
  assert.equal(forbidden.code, "unauthorized");

  // Header shapes that are not a Headers object, or values that do not parse.
  for (const headers of [undefined, null, { "retry-after": "7" }, new Headers({ "retry-after": "soon" }), new Headers()]) {
    const mapped = await failWith({ status: 503, headers });
    assert.ok(mapped instanceof ConnectorError, String(headers));
    assert.equal(mapped.retryAfterSeconds, undefined);
  }
  // Any numeric status is a connector error.
  for (const status of [0, 302]) {
    const mapped = await failWith({ status });
    assert.ok(mapped instanceof ConnectorError, String(status));
    assert.equal(mapped.code, "connector_error");
  }

  const timeoutThrown = Object.assign(new Error("timed out"), { name: "APIConnectionTimeoutError" });
  const timeoutError = await failWith(timeoutThrown);
  assert.ok(timeoutError instanceof TimeoutError);
  assert.equal(timeoutError.connector, "anthropic");
  assert.equal(timeoutError.cause, timeoutThrown);

  const abort = new Error("aborted");
  assert.equal(await failWith(abort), abort);
  assert.equal(await failWith("just a string"), "just a string");
  const stringStatus = { status: "429" };
  assert.equal(await failWith(stringStatus), stringStatus);

  // 401 is never retried by withRetry.
  const authFake = llmTestFakeSdk(() => {
    throw { status: 401 };
  });
  const authClient = await llmTestClient(authFake);
  await assert.rejects(
    () => withRetry(() => authClient.complete({ prompt: "p", maxTokens: 10 }), defaultRetryPolicy, new VirtualClock(new Date("2026-01-01T00:00:00Z"))),
    (error: unknown) => error instanceof ConnectorError && error.code === "unauthorized",
  );
  assert.equal(authFake.createParameters.length, 1);
  // A 429 mapped error is retried and can end as RetryExhaustedError.
  const busyFake = llmTestFakeSdk(() => {
    throw { status: 429 };
  });
  const busyClient = await llmTestClient(busyFake);
  await assert.rejects(
    () => withRetry(() => busyClient.complete({ prompt: "p", maxTokens: 10 }), { ...defaultRetryPolicy, maxRetries: 1 }, new VirtualClock(new Date("2026-01-01T00:00:00Z"))),
    (error: unknown) => error instanceof RetryExhaustedError && error.attempts === 2,
  );
});

// T39 (R31): the fixture client replays responses in order and records requests.
test("the fixture client replays responses in order and records requests", async () => {
  const first: LlmResponse = { text: "one", json: undefined, model: "m", stopReason: "end_turn", inputTokens: 1, outputTokens: 2 };
  const second: LlmResponse = { text: "two", json: { a: 1 }, model: "m", stopReason: "end_turn", inputTokens: 3, outputTokens: 4 };
  const client = createFixtureLlmClient([first, second]);
  const requestOne: LlmRequest = { prompt: "a", maxTokens: 5 };
  const requestTwo: LlmRequest = { prompt: "b", maxTokens: 6, system: "s" };
  assert.deepEqual(await client.complete(requestOne), first);
  assert.deepEqual(await client.complete(requestTwo), second);
  assert.deepEqual(client.requests, [requestOne, requestTwo]);

  const error = await llmTestCapture(() => client.complete({ prompt: "c", maxTokens: 7 }));
  assert.ok(error instanceof LlmOutputError);
  assert.equal(error.reason, "fixture_exhausted");

  const emptyClient = createFixtureLlmClient([]);
  const emptyError = await llmTestCapture(() => emptyClient.complete(requestOne));
  assert.ok(emptyError instanceof LlmOutputError);
  assert.equal(emptyError.reason, "fixture_exhausted");
});

// Returns every module specifier that the patterns find in the source text.
function llmTestFindSpecifiers(source: string, patterns: RegExp[]): string[] {
  const specifiers: string[] = [];
  for (const pattern of patterns) {
    for (const match of source.matchAll(pattern)) {
      specifiers.push(match[1]!);
    }
  }
  return specifiers;
}

// T40 (R25, R33): no runtime module imports the SDK or a non-built-in package statically.
test("no runtime module imports the SDK or a non-built-in package statically", () => {
  const runtimeFolder = fileURLToPath(new URL(".", import.meta.url));
  const fileNames = readdirSync(runtimeFolder).filter((fileName) => fileName.endsWith(".ts"));
  for (const expected of ["errors.ts", "clock.ts", "cron.ts", "retry.ts", "llm_client.ts"]) {
    assert.ok(fileNames.includes(expected), `${expected} must exist`);
  }
  // Real import statements only: "from" imports and exports, side-effect imports and literal dynamic imports.
  // The text between the keyword and "from" may not hold ; = ( ) or a quote, so a string after `export const x =` is never read as an import.
  const importPatterns = [
    /^[ \t]*(?:import|export)\b[^"';=()]*\bfrom\s*["']([^"']+)["']/gm,
    /^[ \t]*import\s*["']([^"']+)["']/gm,
    /\bimport\s*\(\s*["']([^"']+)["']/g,
  ];
  assert.deepEqual(llmTestFindSpecifiers('export const sample = "x";', importPatterns), []);
  assert.deepEqual(llmTestFindSpecifiers('import { a } from "./a.ts";', importPatterns), ["./a.ts"]);
  for (const fileName of fileNames) {
    const source = readFileSync(`${runtimeFolder}${fileName}`, "utf8");
    for (const specifier of llmTestFindSpecifiers(source, importPatterns)) {
      const allowed = specifier.startsWith("./") || specifier.startsWith("node:");
      assert.ok(allowed, `${fileName} imports ${specifier}, which is not a relative or node: module`);
      if (specifier.startsWith("./")) {
        assert.ok(specifier.endsWith(".ts"), `${fileName} must import ${specifier} with a .ts specifier`);
      }
    }
    if (!fileName.endsWith(".test.ts")) {
      assert.ok(!source.includes("@anthropic-ai/sdk") || !/from\s*["']@anthropic-ai\/sdk["']/.test(source), `${fileName} must not import the SDK statically`);
    }
  }
});

// T53 (E-G03; R27): the first user message holds the prompt exactly as given, including Unicode and long text.
test("complete sends the prompt untouched", async () => {
  const fake = llmTestFakeSdk(llmTestTextReply("x"));
  const client = await llmTestClient(fake);
  const prompt = "héllo 😀 " + "long ".repeat(5000);
  await client.complete({ prompt, maxTokens: 10 });
  assert.deepEqual(fake.createParameters[0]!["messages"], [{ role: "user", content: prompt }]);
});

// 012 slice 1, T8: the counting client adds up calls and tokens, and a failed call still counts as a call.
test("the counting client counts calls and tokens, failed calls included", async () => {
  const replies: (() => LlmResponse)[] = [
    () => ({ text: "a", json: null, model: "m", stopReason: "end_turn", inputTokens: 100, outputTokens: 20 }) as LlmResponse,
    () => {
      throw new Error("the model is down");
    },
  ];
  const countingClient = createCountingLlmClient({ complete: async () => replies.shift()!() });

  const response = await countingClient.complete({ prompt: "x", maxTokens: 10 });
  await assert.rejects(countingClient.complete({ prompt: "x", maxTokens: 10 }), /the model is down/);

  assert.equal(response.text, "a");
  assert.equal(countingClient.calls, 2);
  assert.equal(countingClient.tokens, 120);
});

// D40: the counting client also adds up the tokens per model, so Forge can price them. The model is the id that is asked
// for, or the default model when the node names none; a failed call leaves its model with 0 tokens.
test("the counting client adds up the tokens of each model", async () => {
  const answer = (inputTokens: number, outputTokens: number) => ({ text: "a", json: null, model: "dated-id", stopReason: "end_turn", inputTokens, outputTokens }) as LlmResponse;
  const answers = [answer(100, 20), answer(10, 5), answer(7, 3)];
  const countingClient = createCountingLlmClient({
    complete: async () => {
      const next = answers.shift();
      if (next === undefined) {
        throw new Error("the model is down");
      }
      return next;
    },
  });

  await countingClient.complete({ prompt: "x", maxTokens: 10, model: "qwen/qwen4-35b-a3b" });
  await countingClient.complete({ prompt: "x", maxTokens: 10 });
  await countingClient.complete({ prompt: "x", maxTokens: 10, model: "qwen/qwen4-35b-a3b" });
  await assert.rejects(countingClient.complete({ prompt: "x", maxTokens: 10, model: "down/model" }));

  assert.deepEqual(countingClient.modelCalls, [
    { model: "qwen/qwen4-35b-a3b", input_tokens: 107, output_tokens: 23 },
    { model: "claude-opus-5-5", input_tokens: 10, output_tokens: 5 },
    { model: "down/model", input_tokens: 0, output_tokens: 0 },
  ]);
});
