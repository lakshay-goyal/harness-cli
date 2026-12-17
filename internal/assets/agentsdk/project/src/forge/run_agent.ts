// run_agent.ts — runs the compiled agent once and records the run (spec S58 R25 to R30), and is the step runner
// the Node engine calls for the text.write and agent.task blocks (feature 012 slice 22).
import { existsSync, readFileSync } from "node:fs";
import { createServer } from "node:http";
import { join } from "node:path";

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
  onToolDecision?: (decision: { toolName: string; allowed: boolean; reason: string }) => void;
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
    const event: ForgeEvent = { at: options.now().toISOString(), run_id: options.runId, type, data, schema_version: 2 };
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
    (toolName, decision) => {
      writeEvent("gate_decision", { tool_name: toolName, decision: decision.allow ? "allow" : "deny", reason: decision.reason });
      options.onToolDecision?.({ toolName, allowed: decision.allow, reason: decision.reason });
    },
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


// AgentStepOptions is everything one engine agent step (text.write or agent.task) gives the step runner.
export interface AgentStepOptions {
  nodeId: string;
  runId: string;
  projectDirectory: string;
  stateDirectory: string;
  prompt: string;
  system?: string;
  model?: string;
  tools: string[];
  stepCap?: number;
  timeoutMs?: number;
  dataEgress?: string[];
  secrets?: string[];
  outputSchema?: Record<string, unknown>;
  inputs: Record<string, unknown>;
  environment: Record<string, string | undefined>;
  now: () => Date;
  loadSdk: () => Promise<AgentSdkModule>;
  mcpServers?: Record<string, McpStdioServer>;
  setTimer?: (milliseconds: number, callback: () => void) => () => void;
  workspaceDirectory?: string;
  onToolDecision?: (decision: { toolName: string; allowed: boolean; reason: string }) => void;
}

// AgentStepResult is what the engine gets back from one agent step: the output and the run summary (for spans).
export interface AgentStepResult {
  output: Record<string, unknown>;
  summary: AgentRunSummary;
}

// defaultAgentStepCap is the step cap when neither the block nor the node sets one.
const defaultAgentStepCap = 8;

// forbiddenAgentToolWords names what an agent step may never do itself: file writes, shell commands and sending
// messages bypass the engine's checks, approvals and send-once rule.
const forbiddenAgentToolWords = new Set([
  "write", "edit", "notebookedit", "bash", "shell", "agent", "send", "post", "create", "update", "delete",
  "publish", "submit", "execute", "exec", "upload", "append", "remove", "save", "insert", "modify", "replace",
  "comment", "tweet", "notify",
]);

// toolNameWords splits a tool name on camel-case and punctuation into lower-case words.
function toolNameWords(toolName: string): string[] {
  let spaced = "";
  for (let index = 0; index < toolName.length; index += 1) {
    const character = toolName[index]!;
    const previous = index > 0 ? toolName[index - 1]! : "";
    if (index > 0 && /[A-Z]/.test(character) && /[a-z0-9]/.test(previous)) {
      spaced += " ";
    }
    spaced += /[A-Za-z0-9]/.test(character) ? character : " ";
  }
  return spaced.toLowerCase().split(/\s+/).filter((word) => word !== "");
}

// allowedForbiddenCompoundTokens are read-only operation names whose start or end happens to spell a forbidden word.
const allowedForbiddenCompoundTokens = new Set(["postings", "credit"]);

// toolOperationText returns the operation part of an mcp tool name, or the whole name for other tools.
function toolOperationText(toolName: string): string {
  const trimmed = toolName.trim();
  if (trimmed.startsWith("mcp:")) {
    const slash = trimmed.indexOf("/");
    return slash >= 0 ? trimmed.slice(slash + 1) : "";
  }
  if (trimmed.startsWith("mcp__")) {
    const body = trimmed.slice("mcp__".length);
    const separator = body.lastIndexOf("__");
    return separator >= 0 ? body.slice(separator + 2) : "";
  }
  return trimmed;
}

// agentStepToolIsForbidden reports whether a tool name is a file write, shell or send tool an agent step may not use.
// It checks whole words and starts or ends of concatenated lowercase operation tokens, so sendmail and writefile are
// refused while list_postings stays allowed.
export function agentStepToolIsForbidden(toolName: string): boolean {
  if (toolNameWords(toolName).some((word) => forbiddenAgentToolWords.has(word))) {
    return true;
  }
  return toolNameWords(toolOperationText(toolName)).some((word) => {
    if (allowedForbiddenCompoundTokens.has(word)) {
      return false;
    }
    for (const forbidden of forbiddenAgentToolWords) {
      if (word.length > forbidden.length && (word.startsWith(forbidden) || word.endsWith(forbidden))) {
        return true;
      }
    }
    return false;
  });
}

// toolAliases maps friendly block setting tool names to the SDK tool names.
const toolAliases: Record<string, string> = {
  read: "Read", glob: "Glob", grep: "Grep", websearch: "WebSearch", webfetch: "WebFetch",
  write: "Write", edit: "Edit", notebookedit: "NotebookEdit", bash: "Bash", agent: "Agent",
};

// mcpConnectorPattern and mcpOperationPattern mirror the Go compiler's mcp tool grammar.
const mcpConnectorPattern = /^[a-z0-9][a-z0-9-]*$/;
const mcpOperationPattern = /^[A-Za-z0-9][A-Za-z0-9_-]*$/;

// normalizeAgentStepTool maps one tool setting to its SDK name, or returns "" for a forbidden, malformed or unknown tool.
export function normalizeAgentStepTool(toolName: string): string {
  const trimmed = toolName.trim();
  if (trimmed === "") {
    return "";
  }
  if (trimmed.startsWith("mcp:")) {
    const body = trimmed.slice("mcp:".length);
    const slash = body.indexOf("/");
    if (slash <= 0 || slash === body.length - 1) {
      return "";
    }
    const connector = body.slice(0, slash);
    const operation = body.slice(slash + 1);
    if (!mcpConnectorPattern.test(connector) || !mcpOperationPattern.test(operation) || operation.includes("__")) {
      return "";
    }
    if (agentStepToolIsForbidden(trimmed)) {
      return "";
    }
    return `mcp__${connector}__${operation}`;
  }
  if (trimmed.startsWith("mcp__")) {
    const parts = trimmed.slice("mcp__".length).split("__");
    if (parts.length !== 2 || !mcpConnectorPattern.test(parts[0]!) || !mcpOperationPattern.test(parts[1]!)) {
      return "";
    }
    if (agentStepToolIsForbidden(trimmed)) {
      return "";
    }
    return trimmed;
  }
  if (agentStepToolIsForbidden(trimmed)) {
    return "";
  }
  const lower = trimmed.toLowerCase().replace(/[-_\s]/g, "");
  return toolAliases[lower] ?? "";
}

// buildAgentStepDefinition turns one engine step into the single-agent definition runAgentOnce expects.
export function buildAgentStepDefinition(options: AgentStepOptions): AgentDefinition {
  const mappedAllowed: string[] = [];
  const mappedBuiltin: string[] = [];
  const connectors: string[] = [];
  for (const toolName of options.tools) {
    const mapped = normalizeAgentStepTool(toolName);
    if (mapped === "" || mappedAllowed.includes(mapped)) {
      continue;
    }
    mappedAllowed.push(mapped);
    if (mapped.startsWith("mcp__")) {
      const connector = mapped.slice("mcp__".length).split("__")[0];
      if (!connectors.includes(connector)) {
        connectors.push(connector);
      }
    } else {
      mappedBuiltin.push(mapped);
    }
  }
  connectors.sort();
  const stepCap = options.stepCap !== undefined && Number.isInteger(options.stepCap) && options.stepCap >= 1 ? options.stepCap : defaultAgentStepCap;
  const definition: AgentDefinition = {
    id: options.nodeId, spec_id: "", spec_hash: "", version: "", prompt_file: "",
    builtin_tools: mappedBuiltin, allowed_tools: mappedAllowed, spec_tools: [...options.tools], mcp_connectors: connectors,
    step_cap: stepCap, max_turns: stepCap + 1, effects: "read",
    inputs: {}, data_egress: options.dataEgress ?? [], secrets: options.secrets ?? [], covers: [], trigger: { type: "manual" },
  };
  if (options.model !== undefined && options.model.trim() !== "") {
    definition.model = options.model;
  }
  if (options.timeoutMs !== undefined && options.timeoutMs > 0) {
    definition.timeout_ms = options.timeoutMs;
  }
  if (options.outputSchema !== undefined) {
    definition.output_schema = options.outputSchema;
  }
  return definition;
}

// loadStepMcpServers reads connectors.json for the MCP connectors an agent step's allowlist names.
function loadStepMcpServers(projectDirectory: string, connectors: string[]): Record<string, McpStdioServer> {
  if (connectors.length === 0) {
    return {};
  }
  const connectorsPath = join(projectDirectory, "connectors.json");
  if (!existsSync(connectorsPath)) {
    return {};
  }
  const parsed = JSON.parse(readFileSync(connectorsPath, "utf8")) as { connectors?: Record<string, { command?: string; args?: unknown[] }> };
  const servers: Record<string, McpStdioServer> = {};
  for (const name of connectors) {
    const entry = parsed.connectors?.[name];
    if (entry !== undefined && typeof entry.command === "string") {
      servers[name] = { type: "stdio", command: entry.command, args: (entry.args ?? []).map((argument) => String(argument)) };
    }
  }
  return servers;
}

// schemaAllowsTextField reports whether a step output schema declares a text field or permits extra fields.
function schemaAllowsTextField(outputSchema: Record<string, unknown> | undefined): boolean {
  if (outputSchema === undefined) {
    return true;
  }
  const properties = outputSchema.properties;
  if (typeof properties === "object" && properties !== null && Object.hasOwn(properties as object, "text")) {
    return true;
  }
  return outputSchema.additionalProperties !== false;
}

// stepOutputOf turns a summary into the block output object { text }. A structured object with extra fields is
// kept, with its text made a string only when the output schema declares text or permits extra fields.
export function stepOutputOf(summary: AgentRunSummary, outputSchema?: Record<string, unknown>): Record<string, unknown> {
  const structured = summary.structured_output;
  if (typeof structured === "object" && structured !== null && !Array.isArray(structured)) {
    const record = structured as Record<string, unknown>;
    const output: Record<string, unknown> = { ...record };
    if (Object.hasOwn(record, "text")) {
      if (typeof record.text === "string") {
        output.text = record.text;
      } else if (record.text !== undefined) {
        output.text = JSON.stringify(record.text);
      }
    } else if (schemaAllowsTextField(outputSchema)) {
      if (typeof summary.final_text === "string") {
        output.text = summary.final_text;
      } else {
        output.text = "";
      }
    }
    return output;
  }
  if (!schemaAllowsTextField(outputSchema)) {
    return {};
  }
  return { text: typeof summary.final_text === "string" ? summary.final_text : "" };
}

// runAgentStep is the Node engine step runner for text.write and agent.task: it runs the SDK with the step's
// allowed tools, step cap and timeout, records the run and returns { output, summary }.
export async function runAgentStep(options: AgentStepOptions): Promise<AgentStepResult> {
  const definition = buildAgentStepDefinition(options);
  if (options.system !== undefined && options.system.trim() !== "") {
    options.prompt = `${options.system.trim()}\n\n${options.prompt}`;
  }
  const mcpServers = options.mcpServers ?? loadStepMcpServers(options.projectDirectory, definition.mcp_connectors);
  const setTimer = options.setTimer ?? ((milliseconds: number, callback: () => void) => {
    const timer = setTimeout(callback, milliseconds);
    return () => clearTimeout(timer);
  });
  const summary = await runAgentOnce({
    definition,
    runId: options.runId,
    projectDirectory: options.projectDirectory,
    stateDirectory: options.stateDirectory,
    promptText: options.prompt,
    environment: options.environment,
    now: options.now,
    loadSdk: options.loadSdk,
    mcpServers,
    setTimer,
    workspaceDirectory: options.workspaceDirectory,
    evalInputs: options.inputs,
    onToolDecision: options.onToolDecision,
  });
  if (summary.status !== "succeeded") {
    const error = new Error(summary.error ?? `agent step ${options.nodeId} stopped: ${summary.stop_reason}`) as Error & { code: string; summary: AgentRunSummary };
    error.code = summary.abort_reason === "step_cap" ? "step_cap" : summary.abort_reason === "timeout" ? "timeout" : "llm_failed";
    error.summary = summary;
    throw error;
  }
  return { output: stepOutputOf(summary, options.outputSchema), summary };
}

// ---------------------------------------------------------------------------
// Proof model server: the real Agent SDK runs, and this local server answers its model requests with the proof
// case's recorded answers, so no network and no model bill is needed (S06 part 5).
// ---------------------------------------------------------------------------

export interface ProofModelAnswer {
  returns?: { text?: unknown; json?: unknown };
  fails?: { code?: unknown; message?: unknown };
}

export interface ProofModelServer {
  url: string;
  requests(): number;
  close(): Promise<void>;
}

// proofModelAnswersFromModels flattens answers.models in sorted key order, the order proof runs use.
export function proofModelAnswersFromModels(models: unknown): ProofModelAnswer[] {
  const flattened: ProofModelAnswer[] = [];
  if (models === null || typeof models !== "object") {
    return flattened;
  }
  for (const key of Object.keys(models as Record<string, unknown>).sort()) {
    const group = (models as Record<string, unknown>)[key];
    if (Array.isArray(group)) {
      flattened.push(...(group as ProofModelAnswer[]));
    }
  }
  return flattened;
}

function proofAnswerText(answer: ProofModelAnswer | undefined): string {
  const returns = answer?.returns ?? {};
  if (typeof returns.text === "string") {
    return returns.text;
  }
  if (returns.json !== undefined && returns.json !== null) {
    return JSON.stringify(returns.json);
  }
  return "";
}

function proofStructuredInput(answer: ProofModelAnswer | undefined): Record<string, unknown> {
  const json = answer?.returns?.json;
  if (typeof json === "object" && json !== null && !Array.isArray(json)) {
    return json as Record<string, unknown>;
  }
  return { text: proofAnswerText(answer) };
}

function proofMessageContent(mode: "answer" | "guard_probe", requestNumber: number, parsed: Record<string, any>, answer: ProofModelAnswer | undefined): { content: Record<string, unknown>; stopReason: string } {
  if (mode === "guard_probe") {
    return {
      content: { type: "tool_use", id: `toolu_proof_${requestNumber}`, name: "Read", input: { file_path: "package.json" } },
      stopReason: "tool_use",
    };
  }
  const tools = Array.isArray(parsed.tools) ? parsed.tools : [];
  const structured = tools.some((tool: any) => tool !== null && typeof tool === "object" && tool.name === "StructuredOutput");
  if (structured) {
    return {
      content: { type: "tool_use", id: `toolu_proof_${requestNumber}`, name: "StructuredOutput", input: proofStructuredInput(answer) },
      stopReason: "tool_use",
    };
  }
  return {
    content: { type: "text", text: proofAnswerText(answer) },
    stopReason: "end_turn",
  };
}

function proofSseEvents(model: string, content: Record<string, unknown>, stopReason: string, requestNumber: number): Array<[string, Record<string, unknown>]> {
  const messageStart: Record<string, unknown> = {
    type: "message_start",
    message: { id: `msg_proof_${requestNumber}`, type: "message", role: "assistant", content: [], model, stop_reason: null, stop_sequence: null, usage: { input_tokens: 10, output_tokens: 0 } },
  };
  const events: Array<[string, Record<string, unknown>]> = [["message_start", messageStart]];
  if (content.type === "text") {
    const text = String(content.text ?? "");
    events.push(["content_block_start", { type: "content_block_start", index: 0, content_block: { type: "text", text: "" } }]);
    events.push(["content_block_delta", { type: "content_block_delta", index: 0, delta: { type: "text_delta", text } }]);
  } else {
    const toolUse = content as { id?: string; name?: string; input?: unknown };
    events.push(["content_block_start", { type: "content_block_start", index: 0, content_block: { type: "tool_use", id: toolUse.id ?? "toolu_proof", name: toolUse.name ?? "", input: {} } }]);
    events.push(["content_block_delta", { type: "content_block_delta", index: 0, delta: { type: "input_json_delta", partial_json: JSON.stringify(toolUse.input ?? {}) } }]);
  }
  events.push(["content_block_stop", { type: "content_block_stop", index: 0 }]);
  events.push(["message_delta", { type: "message_delta", delta: { stop_reason: stopReason, stop_sequence: null }, usage: { output_tokens: 10 } }]);
  events.push(["message_stop", { type: "message_stop" }]);
  return events;
}

// startProofModelServer listens on 127.0.0.1 and answers the Anthropic Messages API for one recorded proof answer,
// or gives the guard probe a Read tool use on every turn.
export async function startProofModelServer(answer: ProofModelAnswer | undefined, mode: "answer" | "guard_probe" = "answer"): Promise<ProofModelServer> {
  let requestCount = 0;
  const server = createServer((request, response) => {
    let body = "";
    request.on("data", (chunk) => {
      body += String(chunk);
    });
    request.on("end", () => {
      try {
        const requestUrl = request.url ?? "";
        let parsed: Record<string, any> = {};
        try {
          parsed = body === "" ? {} : JSON.parse(body) as Record<string, any>;
        } catch {
          parsed = {};
        }
        if (requestUrl.includes("count_tokens")) {
          response.writeHead(200, { "content-type": "application/json" });
          response.end(JSON.stringify({ input_tokens: 1 }));
          return;
        }
        if (!requestUrl.includes("/messages")) {
          response.writeHead(404, { "content-type": "application/json" });
          response.end(JSON.stringify({ type: "error", error: { type: "not_found_error", message: "not found" } }));
          return;
        }
        requestCount += 1;
        if (mode === "answer" && answer?.fails !== undefined) {
          response.writeHead(400, { "content-type": "application/json" });
          response.end(JSON.stringify({ type: "error", error: { type: "invalid_request_error", message: String(answer.fails.message ?? "proof model failed") } }));
          return;
        }
        const model = typeof parsed.model === "string" && parsed.model !== "" ? parsed.model : "claude-sonnet-5-5";
        const { content, stopReason } = proofMessageContent(mode, requestCount, parsed, answer);
        if (parsed.stream !== true) {
          response.writeHead(200, { "content-type": "application/json" });
          response.end(JSON.stringify({
            id: `msg_proof_${requestCount}`, type: "message", role: "assistant", model, content: [content], stop_reason: stopReason, stop_sequence: null,
            usage: { input_tokens: 10, output_tokens: 10 },
          }));
          return;
        }
        response.writeHead(200, { "content-type": "text/event-stream", "cache-control": "no-cache", "connection": "keep-alive" });
        for (const [event, data] of proofSseEvents(model, content, stopReason, requestCount)) {
          response.write(`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`);
        }
        response.end();
      } catch (error) {
        response.writeHead(500, { "content-type": "application/json" });
        response.end(JSON.stringify({ type: "error", error: { type: "api_error", message: error instanceof Error ? error.message : String(error) } }));
      }
    });
  });
  await new Promise<void>((resolve, reject) => {
    server.once("error", reject);
    server.listen(0, "127.0.0.1", resolve);
  });
  const address = server.address();
  const port = typeof address === "object" && address !== null ? address.port : 0;
  return {
    url: `http://127.0.0.1:${port}`,
    requests: () => requestCount,
    close: () => new Promise<void>((resolve) => server.close(() => resolve())),
  };
}

// ProofLocalEnvKeys are the SDK environment variables proof mode sets and then restores.
const proofLocalEnvironmentKeys = [
  "ANTHROPIC_BASE_URL", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_API_KEY",
  "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX", "CLAUDE_CODE_DISABLE_TERMINAL_TITLE",
  "CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC", "DISABLE_TELEMETRY",
];

// pointSdkAtLocalProof sends the SDK to the local proof model server and returns a function that restores the
// previous values.
export function pointSdkAtLocalProof(environment: Record<string, string | undefined>, url: string): () => void {
  const saved = new Map<string, string | undefined>();
  for (const key of proofLocalEnvironmentKeys) {
    saved.set(key, environment[key]);
  }
  environment.ANTHROPIC_BASE_URL = url;
  environment.ANTHROPIC_AUTH_TOKEN = "proof-key";
  environment.ANTHROPIC_API_KEY = "";
  environment.CLAUDE_CODE_USE_BEDROCK = "";
  environment.CLAUDE_CODE_USE_VERTEX = "";
  environment.CLAUDE_CODE_DISABLE_TERMINAL_TITLE = "1";
  environment.CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC = "1";
  environment.DISABLE_TELEMETRY = "1";
  return () => {
    for (const [key, value] of saved.entries()) {
      if (value === undefined) {
        delete environment[key];
      } else {
        environment[key] = value;
      }
    }
  };
}

// ProofGuardProbeOptions is what the proof guard probe needs to run the real SDK once with a one-step cap.
export interface ProofGuardProbeOptions {
  projectDirectory: string;
  stateDirectory: string;
  now: () => Date;
  loadSdk: () => Promise<AgentSdkModule>;
  runId?: string;
}

// ProofGuardProbeResult is the probe run summary and how many tool decisions fell outside the allowlist.
export interface ProofGuardProbeResult {
  summary: AgentRunSummary;
  outsideAllowlistDenials: number;
  probeRequests: number;
}

// proofGuardProbePrompt starts the probe run; the scheduled name is only used by the prompt text.
const proofGuardProbePrompt = "Use the read tool twice.";

// runProofGuardProbe runs the real SDK once with a one-step cap and a safe Read tool; the local model server asks
// for the tool on every turn, so the first call is allowed, the second is denied at the step cap and the SDK stops.
export async function runProofGuardProbe(options: ProofGuardProbeOptions): Promise<ProofGuardProbeResult> {
  const server = await startProofModelServer(undefined, "guard_probe");
  const restore = pointSdkAtLocalProof(process.env, server.url);
  let outsideAllowlistDenials = 0;
  try {
    const runId = options.runId ?? "proof-guard-probe";
    const stepOptions: AgentStepOptions = {
      nodeId: "proof_guard",
      runId,
      projectDirectory: options.projectDirectory,
      stateDirectory: options.stateDirectory,
      prompt: proofGuardProbePrompt,
      tools: ["read"],
      stepCap: 1,
      inputs: {},
      environment: process.env,
      now: options.now,
      loadSdk: options.loadSdk,
    };
    const definition = buildAgentStepDefinition(stepOptions);
    const summary = await runAgentOnce({
      definition,
      runId,
      projectDirectory: options.projectDirectory,
      stateDirectory: options.stateDirectory,
      promptText: proofGuardProbePrompt,
      environment: process.env,
      now: options.now,
      loadSdk: options.loadSdk,
      mcpServers: {},
      setTimer: (milliseconds: number, callback: () => void) => {
        const timer = setTimeout(callback, milliseconds);
        return () => clearTimeout(timer);
      },
      workspaceDirectory: options.projectDirectory,
      onToolDecision: (decision) => {
        if (!decision.allowed && !decision.reason.startsWith("step cap ")) {
          outsideAllowlistDenials += 1;
        }
      },
    });
    return { summary, outsideAllowlistDenials, probeRequests: server.requests() };
  } finally {
    restore();
    await server.close();
  }
}
