// options_mapper.ts turns a validated agent.run request into the SDK query options (spec §4.5, R12).
// It never sets allowedTools (that would auto-approve tools and skip the gate, D04), always uses
// permissionMode "default", and loads no settings files, so nothing but Forge's gate can approve a tool.

import type { Logger } from "./logger.ts";
import type { AgentRunParams } from "./protocol_types.ts";
import type { CanUseTool, PreToolUseHook, QueryOptions } from "./sdk_types.ts";

// gateHookTimeoutSeconds is how long the SDK waits for the PreToolUse hook; a timeout blocks the tool.
const gateHookTimeoutSeconds = 10;

// thinkingAnswerRoomTokens is the answer budget kept above the thinking token limit (S09 step 7).
export const thinkingAnswerRoomTokens = 1024;

// GateCallbacks are the two SDK callbacks the tool gate provides (ToolGate in tool_gate.ts).
export type GateCallbacks = { preToolUseHook: PreToolUseHook; canUseTool: CanUseTool };

// toQueryOptions builds the SDK options for one run.
export function toQueryOptions(request: AgentRunParams, gateCallbacks: GateCallbacks, abortController: AbortController, logger: Logger): QueryOptions {
  const options: QueryOptions = {
    model: request.model,
    tools: [...(request.allowed_tools ?? [])],
    abortController,
    permissionMode: "default",
    settingSources: [],
    persistSession: true,
    // Only the stream events have the final tokens of each call and the cost OpenRouter names.
    includePartialMessages: true,
    // No matcher: the gate hook runs for every tool. A hook failure blocks the tool.
    hooks: { PreToolUse: [{ hooks: [gateCallbacks.preToolUseHook.bind(gateCallbacks)], timeout: gateHookTimeoutSeconds, onFailure: "block" }] },
    canUseTool: gateCallbacks.canUseTool.bind(gateCallbacks),
    // Only the size of SDK stderr is logged: its text may hold prompts or tool data (R26).
    stderr: (data: string) => logger.debug("sdk stderr", { bytes: Buffer.byteLength(data, "utf8") }),
  };
  addOptionalOptions(options, request);
  return options;
}

// addOptionalOptions sets the options that only exist when the request asks for them.
function addOptionalOptions(options: QueryOptions, request: AgentRunParams): void {
  if (request.system_prompt !== undefined && request.system_prompt !== "") {
    options.systemPrompt = request.system_prompt;
  }
  if (request.max_turns !== undefined) {
    options.maxTurns = request.max_turns;
  }
  if (request.output_schema_json !== undefined && request.output_schema_json !== null) {
    options.outputFormat = { type: "json_schema", schema: withoutSchemaDialect(request.output_schema_json) };
  }
  if (request.resume_session_id !== undefined && request.resume_session_id !== "") {
    options.resume = request.resume_session_id;
  }
  if (request.working_directory !== undefined && request.working_directory !== "") {
    options.cwd = request.working_directory;
  }
  addThinkingOptions(options, request);
}

// addThinkingOptions sends the fixed thinking level: off disables thinking; low, medium and high use adaptive thinking
// with that effort. Without thinking_level the options stay exactly as they are today.
function addThinkingOptions(options: QueryOptions, request: AgentRunParams): void {
  if (request.thinking_level === undefined) {
    return;
  }
  if (request.thinking_level === "off") {
    options.thinking = { type: "disabled" };
    return;
  }
  if (request.thinking_token_limit !== undefined && request.thinking_token_limit > 0) {
    options.thinking = { type: "enabled", budgetTokens: request.thinking_token_limit };
    options.maxTokens = request.thinking_token_limit + thinkingAnswerRoomTokens;
    return;
  }
  options.thinking = { type: "adaptive" };
  options.effort = request.thinking_level;
}

// withoutSchemaDialect returns a copy of the schema without its top-level "$schema" key. Claude Code checks
// --json-schema with a validator that knows no draft 2020-12 meta-schema, so a declared dialect fails the run
// before the model is called. The keywords Forge's output schemas use mean the same without it.
function withoutSchemaDialect(schema: Record<string, unknown>): Record<string, unknown> {
  const copy = { ...schema };
  delete copy.$schema;
  return copy;
}
