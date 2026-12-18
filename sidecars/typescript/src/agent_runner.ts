// agent_runner.ts runs one agent.run through the SDK and turns it into one answer (spec R12–R19).
// runAgent is the story of a run: prepare the gate and options, read every SDK message, then build the answer.

import { errorCodeBudgetExceeded, errorCodeRunAborted, errorCodeUpstreamSdk } from "./json_rpc.ts";
import type { RpcError } from "./json_rpc.ts";
import type { Logger } from "./logger.ts";
import { abortReasonAborted, abortReasonBudget, abortReasonShutdown } from "./protocol_types.ts";
import type { AgentRunParams, AgentRunResult, ForgeEvent } from "./protocol_types.ts";
import type { AgentSdk } from "./sdk_loader.ts";
import type { SdkAssistantMessage, SdkMessage, SdkResultMessage } from "./sdk_types.ts";
import { buildForgeEvent, toForgeEvents } from "./event_mapper.ts";
import { toAgentRunResult } from "./result_mapper.ts";
import type { RunState } from "./result_mapper.ts";
import { toQueryOptions } from "./options_mapper.ts";
import { startTelemetryReceiver } from "./telemetry_receiver.ts";
import type { PolicyPlaces } from "./telemetry_settings.ts";
import { ToolGate } from "./tool_gate.ts";
import type { AskForge } from "./tool_gate.ts";
import { UsageTracker } from "./usage_tracker.ts";

// maxUpstreamMessageCharacters is the longest SDK error text sent to Forge.
export const maxUpstreamMessageCharacters = 2000;

// upstreamSdkErrorCode is the event code of an SDK failure (S07 §4.3).
const upstreamSdkErrorCode = "upstream_sdk_error";

// noResultMessage explains a run whose SDK iteration ended without a result message.
const noResultMessage = "SDK ended without a result";

// RunDependencies is everything a run needs from the host. gateTimeoutMilliseconds and
// policyPlaces are for tests.
export type RunDependencies = {
  sdk: AgentSdk;
  clock: () => Date;
  logger: Logger;
  askForge: AskForge;
  emit: (event: ForgeEvent) => void;
  abortController: AbortController;
  gateTimeoutMilliseconds?: number;
  // The host passes its own tracker, so agent.abort can answer with the tokens counted so far.
  usageTracker?: UsageTracker;
  policyPlaces?: PolicyPlaces;
};

// RunOutcome is the run's answer: send result when error is null, otherwise send error (with the result as data).
export type RunOutcome = { result: AgentRunResult; error: RpcError | null };

// RunProgress is what the run learned from the SDK messages so far.
type RunProgress = { initSessionId: string; initModel: string; resultMessage: SdkResultMessage | null; sdkFailure: unknown };

// runAgent runs one agent.run. It never rejects: every failure becomes part of the RunOutcome.
export async function runAgent(request: AgentRunParams, dependencies: RunDependencies): Promise<RunOutcome> {
  const progress: RunProgress = { initSessionId: "", initModel: "", resultMessage: null, sdkFailure: null };

  // 1. Build the gate that asks Forge before every tool call, and the counter of the run's tokens.
  const gate = newToolGate(request, dependencies);
  const usageTracker = dependencies.usageTracker ?? new UsageTracker(request.token_budget);

  // 2. Map the request to SDK options. Only the gate can approve a tool (no allowedTools, permissionMode default).
  const options = toQueryOptions(request, gate, dependencies.abortController, dependencies.logger);
  await configureCustomTools(options, request, dependencies);

  // 3. Listen for the calls the SDK makes on its own, so Forge can ask what they cost.
  const telemetryReceiver = await startTelemetryReceiver(process.env, dependencies.policyPlaces);
  if (telemetryReceiver !== null) {
    options.env = { ...process.env, ...telemetryReceiver.environment };
    usageTracker.telemetryReceiver = telemetryReceiver;
  }

  // 4. Read every SDK message: stream its events, keep the first result, enforce the token budget.
  try {
    const messages = dependencies.sdk.query({ prompt: request.prompt, options });
    for await (const message of messages) {
      handleSdkMessage(message, request, dependencies, progress, usageTracker);
    }
  } catch (error) {
    progress.sdkFailure = error;
    // The SDK's text is not logged: it may quote the prompt or tool data (R26). Forge gets it in the answer.
    dependencies.logger.debug("sdk threw", { run_id: request.run_id, kept_result: progress.resultMessage === null ? 0 : 1 });
  } finally {
    telemetryReceiver?.close();
  }

  // 5. Build the result: the abort reason wins, then the SDK result, else an upstream error.
  const result = toAgentRunResult(progress.resultMessage, runStateOf(request, progress, dependencies.abortController.signal, usageTracker));

  // 6. An SDK failure without any result is reported once as an error event before the answer (R16).
  const failureText = upstreamFailureText(progress);
  if (progress.resultMessage === null && result.stop_reason === "error") {
    emitEvent(dependencies, request.run_id, "error", { message: upstreamSdkMessage(failureText), code: upstreamSdkErrorCode });
  }

  // 7. Answer: a result for completed and max_turns, an error with the result as data otherwise.
  return { result, error: errorForResult(result, failureText, usageTracker) };
}

// newToolGate builds the run's gate; its gate_decision events go out as this run's events.
function newToolGate(request: AgentRunParams, dependencies: RunDependencies): ToolGate {
  const run = { runId: request.run_id, phase: request.phase, profileName: request.profile_name };
  const emitGateEvent = (type: string, data: object): void => {
    emitEvent(dependencies, request.run_id, type, data as Record<string, unknown>);
  };
  return new ToolGate(dependencies.askForge, run, emitGateEvent, dependencies.abortController.signal, dependencies.gateTimeoutMilliseconds);
}

// handleSdkMessage remembers the init and result messages, streams events and checks the token budget.
function handleSdkMessage(message: SdkMessage, request: AgentRunParams, dependencies: RunDependencies, progress: RunProgress, usageTracker: UsageTracker): void {
  if (message.type === "system" && message.subtype === "init") {
    progress.initSessionId = typeof message.session_id === "string" ? message.session_id : "";
    progress.initModel = typeof message.model === "string" ? message.model : "";
  }
  if (message.type === "result") {
    keepFirstResult(message as SdkResultMessage, request, dependencies, progress);
  }
  if (!["system", "assistant", "user", "result", "stream_event"].includes(String(message.type))) {
    dependencies.logger.debug("sdk message ignored", { run_id: request.run_id, type: String(message.type) });
  }
  for (const event of toForgeEvents(message, request.run_id, dependencies.clock)) {
    dependencies.emit(event);
  }
  if (message.type === "assistant") {
    usageTracker.addAssistantMessage(message as SdkAssistantMessage);
  }
  if (message.type === "stream_event") {
    usageTracker.addStreamEvent(message);
  }
  abortWhenOverBudget(usageTracker, dependencies.abortController);
}

// keepFirstResult keeps the first result message; a later one is only logged (decision: the first result wins).
function keepFirstResult(message: SdkResultMessage, request: AgentRunParams, dependencies: RunDependencies, progress: RunProgress): void {
  if (progress.resultMessage !== null) {
    dependencies.logger.debug("extra sdk result ignored", { run_id: request.run_id });
    return;
  }
  progress.resultMessage = message;
}

// abortWhenOverBudget aborts the run with reason "budget" once the budget is passed, but keeps a finished answer.
function abortWhenOverBudget(usageTracker: UsageTracker, abortController: AbortController): void {
  if (usageTracker.mustStop() && !abortController.signal.aborted) {
    abortController.abort(abortReasonBudget);
  }
}

// runStateOf collects what the result mapper needs besides the result message.
function runStateOf(request: AgentRunParams, progress: RunProgress, abortSignal: AbortSignal, usageTracker: UsageTracker): RunState {
  return {
    initSessionId: progress.initSessionId,
    initModel: progress.initModel,
    requestModel: request.model,
    resumeSessionId: request.resume_session_id ?? "",
    abortReason: abortReasonOf(abortSignal),
    usageTracker,
  };
}

// abortReasonOf reads the abort reason: "" when not aborted, "aborted" for any reason the host does not know.
function abortReasonOf(abortSignal: AbortSignal): string {
  if (!abortSignal.aborted) {
    return "";
  }
  const knownReasons = [abortReasonAborted, abortReasonShutdown, abortReasonBudget];
  return knownReasons.includes(abortSignal.reason) ? abortSignal.reason : abortReasonAborted;
}

// errorForResult picks the JSON-RPC error for a stop reason (D12), or null when the run ended normally.
function errorForResult(result: AgentRunResult, failureText: string, usageTracker: UsageTracker): RpcError | null {
  if (result.stop_reason === "aborted") {
    return { code: errorCodeRunAborted, message: "run aborted", data: result };
  }
  if (result.stop_reason === "budget") {
    return { code: errorCodeBudgetExceeded, message: budgetMessage(usageTracker), data: result };
  }
  if (result.stop_reason === "error") {
    return { code: errorCodeUpstreamSdk, message: upstreamSdkMessage(failureText), data: result };
  }
  return null;
}

// budgetMessage names the token counts when the host's own budget stopped the run, else the SDK's cost limit.
function budgetMessage(usageTracker: UsageTracker): string {
  if (usageTracker.isOverBudget()) {
    return `token budget exceeded: ${usageTracker.usedTokens()} > ${usageTracker.budget()}`;
  }
  return "budget exceeded: the SDK cost limit was reached";
}

// upstreamFailureText explains an "error" stop: the result's own errors, else what the SDK threw, else no result.
function upstreamFailureText(progress: RunProgress): string {
  if (progress.resultMessage !== null) {
    return resultFailureText(progress.resultMessage);
  }
  if (progress.sdkFailure !== null) {
    return progress.sdkFailure instanceof Error ? progress.sdkFailure.message : String(progress.sdkFailure);
  }
  return noResultMessage;
}

// resultFailureText joins the result message's "errors", or names its subtype when it has none.
function resultFailureText(resultMessage: SdkResultMessage): string {
  if (Array.isArray(resultMessage.errors) && resultMessage.errors.length > 0) {
    return resultMessage.errors.map((error: unknown) => String(error)).join("; ");
  }
  return `result ${String(resultMessage.subtype)}`;
}

// upstreamSdkMessage is the -32003 message: "upstream SDK error: <text>", the text cut to 2 000 characters.
export function upstreamSdkMessage(text: string): string {
  return `upstream SDK error: ${text.slice(0, maxUpstreamMessageCharacters)}`;
}

// emitEvent sends one event of this run to Forge.
function emitEvent(dependencies: RunDependencies, runId: string, type: string, data: Record<string, unknown>): void {
  dependencies.emit(buildForgeEvent(type, data, runId, dependencies.clock));
}


// Forge tool names exposed through in-process SDK MCP tools when the SDK supports custom tools.
const forgeToolNames = ["read_page", "search_web"];

// configureCustomTools registers Forge's read_page/search_web MCP tools, or applies the explicit SDK
// WebSearch/WebFetch fallback and records it as a notice when the SDK lacks custom tools.
export async function configureCustomTools(options: QueryOptions, request: AgentRunParams, dependencies: RunDependencies): Promise<void> {
  const requested = (request.allowed_tools ?? []).filter((name) => forgeToolNames.includes(name));
  const sdk = dependencies.sdk;
  if (requested.length === 0) {
    return;
  }
  if (typeof sdk.tool !== "function" || typeof sdk.createSdkMcpServer !== "function") {
    const fallbackTools: string[] = [];
    for (const name of options.tools) {
      if (name === "read_page") {
        fallbackTools.push("WebFetch");
      } else if (name === "search_web") {
        fallbackTools.push("WebSearch");
      } else {
        fallbackTools.push(name);
      }
    }
    options.tools = fallbackTools;
    emitEvent(dependencies, request.run_id, "assistant_text", { text: "Research tools: sdk_web_fallback (SDK lacks custom tools)", notice: true });
    return;
  }
  const { z } = await import("zod");
  const schemas: Record<string, { schema: Record<string, unknown>; description: string }> = {
    read_page: {
      schema: { url: z.string(), question: z.string() },
      description: "Read one public page and return 3 to 5 numbered paragraphs word for word plus related heading links.",
    },
    search_web: {
      schema: { query: z.string() },
      description: "Search the web and return at most 5 results with title, link and short text, official sites first.",
    },
  };
  const tools: unknown[] = [];
  for (const name of requested) {
    const definition = schemas[name];
    const handler = async (args: Record<string, unknown>) => {
      try {
        const result = (await dependencies.askForge("tool.call", { run_id: request.run_id, tool_name: name, input_json: args })) as { text?: unknown; is_error?: unknown };
        const text = typeof result?.text === "string" ? result.text : "";
        return { content: [{ type: "text", text }], isError: result?.is_error === true };
      } catch (error) {
        return { content: [{ type: "text", text: error instanceof Error ? error.message : String(error) }], isError: true };
      }
    };
    tools.push(sdk.tool(name, definition.description, definition.schema, handler));
  }
  const server = sdk.createSdkMcpServer({ name: "forge", version: "1.0.0", tools });
  options.tools = options.tools.filter((name) => !forgeToolNames.includes(name));
  options.mcpServers = { forge: server };
}
