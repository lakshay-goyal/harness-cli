// protocol_types.ts holds the wire types of the sidecar protocol (sidecars/protocol/README.md §2).
// Field names are snake_case because they are written to Forge exactly as they are here.

// HelloParams are the params of sidecar.hello.
export type HelloParams = { forge_version: string; protocol_version: number };

// HelloResult is the answer to sidecar.hello. unavailable is present when the helper has no agent capabilities.
export type HelloResult = {
  protocol_version: 1;
  language: "typescript";
  sdk_version: string;
  capabilities: string[];
  custom_tools?: boolean;
  unavailable?: { code: "sdk_not_installed" | "sdk_incomplete" };
};

// AgentRunParams are the validated params of agent.run (spec §4.4).
export type AgentRunParams = {
  run_id: string;
  phase: string;
  profile_name: string;
  prompt: string;
  model: string;
  system_prompt?: string;
  allowed_tools?: string[];
  write_allowlist?: string[];
  max_turns?: number;
  token_budget?: number;
  output_schema_json?: Record<string, unknown> | null;
  resume_session_id?: string;
  working_directory?: string;
  thinking_level?: "off" | "low" | "medium" | "high";
  thinking_token_limit?: number;
};

// ForkParams are the validated params of agent.fork.
export type ForkParams = { session_id: string; working_directory?: string };

// AbortParams are the validated params of agent.abort.
export type AbortParams = { run_id: string };

// SessionModelUsage is what one model used in the whole session so far.
export type SessionModelUsage = {
  model: string;
  input_tokens: number;
  output_tokens: number;
  thinking_tokens: number;
  thinking_tokens_known: boolean;
  cache_read_tokens: number;
  cache_write_tokens: number;
  // Web searches have a fee of their own. Left out when the SDK counts none.
  web_search_requests?: number;
};

// ReportedCost is the cost the provider named in its answers during this run, and the tokens of those answers.
export type ReportedCost = {
  model: string;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  cost_usd: number;
};

// HelperCall is one call the SDK made on its own, such as reading a web page. Forge asks OpenRouter what it cost.
export type HelperCall = { generation_id: string; model: string };

// Usage is what one run cost. session_models is left out when the SDK reports no per-model totals, reported_cost when
// the provider names no cost.
export type Usage = {
  model: string;
  input_tokens: number;
  output_tokens: number;
  cache_read_tokens: number;
  cache_write_tokens: number;
  cost_usd: number;
  session_models?: SessionModelUsage[];
  reported_cost?: ReportedCost;
  // Left out when the host saw no helper call.
  helper_calls?: HelperCall[];
  // True when the host saw a helper call, or an export that can hold one, that it could not read. Left out otherwise.
  has_unreadable_helper_calls?: boolean;
  // How many tokens a finished run used above its token budget. Left out for a run within its budget.
  over_budget_tokens?: number;
};

// StopReason says why a run ended.
export type StopReason = "completed" | "max_turns" | "budget" | "aborted" | "error" | "length";

// AgentRunResult is the answer to agent.run (also the "data" of its -32002/-32003/-32004 errors).
export type AgentRunResult = {
  session_id: string;
  final_text: string;
  structured_output_json?: unknown;
  usage: Usage;
  stop_reason: StopReason;
  // How many turns the agent took; 0 when the SDK's number is unusable. Left out for a run that ended without a result.
  num_turns?: number;
  // "answer_format" when the model used up the SDK's tries for an answer in the asked JSON form; left out otherwise.
  error_reason?: "answer_format";
};

// ForgeEvent is one event of a run, sent to Forge inside an agent.event notification.
export type ForgeEvent = { at: string; run_id: string; type: string; data: Record<string, unknown>; schema_version: 2 };

// ToolCallRequestParams are the params of the gate.decide_tool_call request the host sends to Forge.
export type ToolCallRequestParams = { run_id: string; phase: string; profile_name: string; tool_name: string; input_json: unknown };

// The reasons the host passes to AbortController.abort(reason) (spec §4.3). They are not on the wire.
export const abortReasonAborted = "aborted";
export const abortReasonShutdown = "shutdown";
export const abortReasonBudget = "budget";
