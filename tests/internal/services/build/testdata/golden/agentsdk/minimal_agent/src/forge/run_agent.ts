// run_agent.ts — runs the compiled agent once and records the run (spec S58 R25 to R30).
import { agentRunDirectory, appendEvent, redactValue, secretValues, writeRunSummary } from "./agent_records.ts";
import { buildQueryOptions } from "./agent_options.ts";
import { openRouterKeyVariable } from "./sdk_loader.ts";
import { RunRecordError } from "./agent_types.ts";
import type { AbortReason, AgentDefinition, AgentRunSummary, AgentSdkModule, ForgeEvent, McpStdioServer, ModelUsage, RunUsage, StopReason } from "./agent_types.ts";
import { createToolGuard } from "./tool_guard.ts";

export { agentSystemPrompt } from "./agent_options.ts";

// The fence around the inputs: text between these lines is data (D14).
const inputFenceStart = "<<<FORGE_INPUT_DATA";
const inputFenceEnd = "FORGE_INPUT_DATA>>>";

// Longest message of an SDK error that goes into a summary.
const maxThrownMessageLength = 500;

// RunAgentOptions is everything one run needs. Eval mode adds workspaceDirectory and evalInputs.
export interface RunAgentOptions {
  definition: AgentDefinition;
  runId: string;
  projectDirectory: string;
  stateDirectory: string;
  promptText: string;
  environment: Record<string, string | undefined>;
  now: () => Date;
  loadSdk: () => Promise<AgentSdkModule>;
  mcpServers: Record<string, McpStdioServer>;
  setTimer: (milliseconds: number, callback: () => void) => () => void; // returns a cancel function
  workspaceDirectory?: string;
  evalInputs?: Record<string, unknown>;
}

// RunState is what toRunSummary needs to know besides the SDK result.
export interface RunState {
  runId: string;
  abortReason?: AbortReason;
  thrown?: unknown;
  allowedCalls: number;
  deniedCalls: number;
  sessionId: string;
  hasOutputSchema: boolean;
  specHash: string;
  version: string;
  model?: string;
  timeoutMilliseconds?: number;
}

// buildAgentPrompt sends the prompt text, a blank line, then the inputs as indented JSON inside the fence (R26).
export function buildAgentPrompt(promptText: string, inputs: Record<string, unknown>): string {
  return `${promptText}\n\n${inputFenceStart}\n${JSON.stringify(inputs, null, 2)}\n${inputFenceEnd}\n`;
}

// resolveAgentInputs resolves every binding against the trigger output, which is {fired_at}.
export function resolveAgentInputs(definition: AgentDefinition, firedAt: string): Record<string, unknown> {
  const inputs: Record<string, unknown> = {};
  for (const [inputName, binding] of Object.entries(definition.inputs)) {
    inputs[inputName] = binding.field === "fired_at" ? firedAt : { fired_at: firedAt };
  }
  return inputs;
}

// runAgentOnce runs the agent once: starts the SDK, guards every tool call, records events, returns the summary.
export async function runAgentOnce(options: RunAgentOptions): Promise<AgentRunSummary> {
  const { definition } = options;
  // 1. Load the SDK first: a project that is not installed fails before anything is written.
  const sdk = await options.loadSdk();
  // 2. Get ready: the record, the secrets, the abort switch and the guard.
  const runDirectory = agentRunDirectory(options.stateDirectory, options.runId);
  const secrets = secretValues([...definition.secrets, openRouterKeyVariable], options.environment);
  const recordProblems: string[] = [];
  const writeEvent = (type: string, data: Record<string, unknown>): void => {
    const event: ForgeEvent = { at: options.now().toISOString(), run_id: options.runId, type, data, schema_version: 1 };
    try {
      appendEvent(runDirectory, event, secrets);
    } catch (cause) {
      recordProblems.push(describeError(cause));
    }
  };
  const abortController = new AbortController();
  const state = { abortReason: undefined as AbortReason | undefined, finished: false, sessionId: "", result: undefined as Record<string, unknown> | undefined, thrown: undefined as unknown };
  const stopRun = (reason: AbortReason): void => {
    if (state.finished || state.abortReason !== undefined) {
      return;
    }
    state.abortReason = reason;
    abortController.abort();
  };
  const guard = createToolGuard(
    definition,
    (toolName, decision) => writeEvent("gate_decision", { tool_name: toolName, decision: decision.allow ? "allow" : "deny", reason: decision.reason }),
    () => stopRun("step_cap"),
    options.workspaceDirectory,
  );
  const cancelTimer = definition.timeout_ms !== undefined ? options.setTimer(definition.timeout_ms, () => stopRun("timeout")) : undefined;
  // 3. Run the SDK and write one event per message.
  const firedAt = options.now().toISOString();
  const inputs = options.evalInputs ?? resolveAgentInputs(definition, firedAt);
  writeEvent("run_started", { profile_name: `agent-sdk:${definition.id}`, model: definition.model ?? "" });
  const queryOptions = buildQueryOptions(definition, { cwd: options.workspaceDirectory ?? options.projectDirectory, abortController, mcpServers: options.mcpServers, guard });
  try {
    for await (const message of sdk.query({ prompt: buildAgentPrompt(options.promptText, inputs), options: queryOptions })) {
      readMessage(message, state, writeEvent);
    }
  } catch (cause) {
    state.thrown = cause;
  }
  state.finished = true;
  cancelTimer?.();
  // 4. Turn the end state into the summary, record it and hand it back.
  const summary = redactValue(toRunSummary(state.result, {
    runId: options.runId, abortReason: state.abortReason, thrown: state.thrown, allowedCalls: guard.allowedCalls(), deniedCalls: guard.deniedCalls(),
    sessionId: state.sessionId, hasOutputSchema: definition.output_schema !== undefined, specHash: definition.spec_hash, version: definition.version,
    timeoutMilliseconds: definition.timeout_ms, model: definition.model,
  }), secrets);
  writeClosingEvents(summary, state, definition, writeEvent);
  try {
    writeRunSummary(runDirectory, summary, secrets);
  } catch (cause) {
    recordProblems.push(describeError(cause));
  }
  if (recordProblems.length > 0) {
    throw new RunRecordError(`could not write run record: ${recordProblems[0]}`, summary);
  }
  return summary;
}

// readMessage reads one SDK message: it remembers the session and the result and writes the matching events.
function readMessage(message: Record<string, unknown>, state: { sessionId: string; result: Record<string, unknown> | undefined }, writeEvent: (type: string, data: Record<string, unknown>) => void): void {
  if (message.type === "system" && message.subtype === "init" && typeof message.session_id === "string") {
    state.sessionId = message.session_id;
    return;
  }
  if (message.type === "result") {
    state.result = message;
    return;
  }
  for (const block of contentBlocksOf(message)) {
    if (message.type === "assistant" && block.type === "text" && typeof block.text === "string") {
      writeEvent("assistant_text", { text: block.text });
    }
    if (message.type === "assistant" && block.type === "tool_use") {
      writeEvent("tool_call", { tool_use_id: String(block.id ?? ""), tool_name: String(block.name ?? ""), input: block.input ?? {} });
    }
    if (message.type === "user" && block.type === "tool_result") {
      writeEvent("tool_result", { tool_use_id: String(block.tool_use_id ?? ""), is_error: block.is_error === true, text: toolResultText(block.content) });
    }
  }
}

// contentBlocksOf returns the content blocks of an assistant or user message.
function contentBlocksOf(message: Record<string, unknown>): Array<Record<string, unknown>> {
  const inner = message.message;
  if (typeof inner !== "object" || inner === null) {
    return [];
  }
  const content = (inner as Record<string, unknown>).content;
  if (!Array.isArray(content)) {
    return [];
  }
  return content.filter((block): block is Record<string, unknown> => typeof block === "object" && block !== null);
}

// toolResultText turns the content of a tool result (text, or a list of text blocks) into one text.
function toolResultText(content: unknown): string {
  if (typeof content === "string") {
    return content;
  }
  if (!Array.isArray(content)) {
    return "";
  }
  return content.map((part) => (typeof part === "object" && part !== null && typeof (part as Record<string, unknown>).text === "string" ? String((part as Record<string, unknown>).text) : "")).join("");
}

// writeClosingEvents writes the error events, the usage and run_finished.
function writeClosingEvents(summary: AgentRunSummary, state: { result: Record<string, unknown> | undefined; thrown: unknown; abortReason: AbortReason | undefined }, definition: AgentDefinition, writeEvent: (type: string, data: Record<string, unknown>) => void): void {
  if (summary.error === "no structured output") {
    writeEvent("error", { message: summary.error, code: "structured_output_missing" });
  }
  if (state.thrown !== undefined && state.result === undefined && state.abortReason === undefined) {
    writeEvent("error", { message: describeError(state.thrown).slice(0, maxThrownMessageLength), code: "upstream_sdk_error" });
  }
  writeEvent("usage", { usage: summary.usage });
  const turns = finiteOrZero(state.result?.num_turns);
  writeEvent("run_finished", { profile_name: `agent-sdk:${definition.id}`, session_id: summary.session_id, stop_reason: summary.stop_reason, num_turns: turns, usage: summary.usage });
}

// toRunSummary maps the SDK result and the run state to the summary of §4.8.
export function toRunSummary(result: Record<string, unknown> | undefined, state: RunState): AgentRunSummary {
  const summary: AgentRunSummary = {
    schema_version: 1, run_id: state.runId, status: "failed", stop_reason: "error", session_id: sessionIdOf(result, state),
    tool_calls: state.allowedCalls, denied_tool_calls: state.deniedCalls, usage: usageOf(result, state.model ?? ""), spec_hash: state.specHash, version: state.version,
  };
  if (state.abortReason !== undefined) {
    return withAbortReason(summary, state);
  }
  if (result === undefined) {
    summary.error = state.thrown === undefined ? "the SDK ended without a result" : describeError(state.thrown).slice(0, maxThrownMessageLength);
    return summary;
  }
  const stopReason = stopReasonOf(result);
  summary.stop_reason = stopReason;
  if (stopReason === "completed") {
    return withCompletedResult(summary, result, state);
  }
  summary.error = errorTextOf(result);
  return summary;
}

// withAbortReason fills the summary of a run that Forge's own guard or timer stopped.
function withAbortReason(summary: AgentRunSummary, state: RunState): AgentRunSummary {
  summary.abort_reason = state.abortReason;
  if (state.abortReason === "step_cap") {
    summary.stop_reason = "max_turns";
    summary.error = `step cap ${state.allowedCalls} reached`;
    return summary;
  }
  summary.stop_reason = "aborted";
  summary.error = `timed out after ${state.timeoutMilliseconds ?? 0} ms`;
  return summary;
}

// withCompletedResult fills the summary of a result that ended normally; a missing structured output fails it.
function withCompletedResult(summary: AgentRunSummary, result: Record<string, unknown>, state: RunState): AgentRunSummary {
  if (typeof result.result === "string") {
    summary.final_text = result.result;
  }
  if (result.structured_output !== undefined) {
    summary.structured_output = result.structured_output;
  }
  if (state.hasOutputSchema && result.structured_output === undefined) {
    summary.error = "no structured output";
    return summary;
  }
  summary.status = "succeeded";
  return summary;
}

// stopReasonOf maps the result subtype to one of the five stop reasons.
function stopReasonOf(result: Record<string, unknown>): StopReason {
  if (result.subtype === "success" && result.is_error !== true) {
    return "completed";
  }
  if (result.subtype === "error_max_turns") {
    return "max_turns";
  }
  if (result.subtype === "error_max_budget_usd") {
    return "budget";
  }
  return "error";
}

// errorTextOf joins the errors of a result, else uses its subtype.
function errorTextOf(result: Record<string, unknown>): string {
  if (Array.isArray(result.errors) && result.errors.length > 0) {
    return result.errors.map((entry) => String(entry)).join("; ");
  }
  return String(result.subtype ?? "unknown");
}

// sessionIdOf prefers the session id of the result, else the one of the init message, else "".
function sessionIdOf(result: Record<string, unknown> | undefined, state: RunState): string {
  if (result !== undefined && typeof result.session_id === "string" && result.session_id !== "") {
    return result.session_id;
  }
  return state.sessionId;
}

// usageOf reads the usage of a result; a missing value or one that is not a finite number is 0.
function usageOf(result: Record<string, unknown> | undefined, model: string): RunUsage {
  const usage = recordOrEmpty(result?.usage);
  return {
    model,
    input_tokens: finiteOrZero(usage.input_tokens),
    output_tokens: finiteOrZero(usage.output_tokens),
    cache_read_tokens: finiteOrZero(usage.cache_read_input_tokens),
    cache_write_tokens: finiteOrZero(usage.cache_creation_input_tokens),
    cost_source: "unknown",
    session_models: Object.entries(recordOrEmpty(result?.modelUsage)).map(([modelName, modelTotals]) => modelUsageOf(modelName, recordOrEmpty(modelTotals))),
  };
}

// modelUsageOf reads the SDK's token totals and web searches of one model, helper models included.
function modelUsageOf(model: string, totals: Record<string, unknown>): ModelUsage {
  const modelUsage: ModelUsage = {
    model,
    input_tokens: finiteOrZero(totals.inputTokens),
    output_tokens: finiteOrZero(totals.outputTokens),
    cache_read_tokens: finiteOrZero(totals.cacheReadInputTokens),
    cache_write_tokens: finiteOrZero(totals.cacheCreationInputTokens),
  };
  const webSearchRequests = finiteOrZero(totals.webSearchRequests);
  if (webSearchRequests > 0) {
    modelUsage.web_search_requests = webSearchRequests;
  }
  return modelUsage;
}

// recordOrEmpty returns the value when it is an object, else an empty one.
function recordOrEmpty(value: unknown): Record<string, unknown> {
  return typeof value === "object" && value !== null ? (value as Record<string, unknown>) : {};
}

// finiteOrZero returns the value when it is a finite number, else 0.
function finiteOrZero(value: unknown): number {
  return typeof value === "number" && Number.isFinite(value) ? value : 0;
}

// describeError returns the message of a thrown value.
function describeError(thrown: unknown): string {
  return thrown instanceof Error ? thrown.message : String(thrown);
}
