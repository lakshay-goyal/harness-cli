// agent_types.ts — the shared types of a compiled Agent SDK project (spec S58 §4.6).

// InputBinding names the trigger node's output, or one field of it.
export interface InputBinding { node: string; field?: string }

// AgentTrigger is the trigger the compiled agent documents.
export interface AgentTrigger { type: "schedule" | "webhook" | "poll" | "manual"; cron?: string; every?: string; time_zone?: string }

// AgentDefinition is the canonical JSON that `src/agent.ts` holds. Forge writes it; nothing here edits it.
export interface AgentDefinition {
  id: string; spec_id: string; spec_hash: string; version: string; model?: string;
  prompt_file: string; builtin_tools: string[]; allowed_tools: string[]; spec_tools: string[]; mcp_connectors: string[];
  step_cap: number; max_turns: number; timeout_ms?: number; effects: "none" | "read" | "write" | "external_write";
  output_schema_name?: string; output_schema?: Record<string, unknown>; inputs: Record<string, InputBinding>;
  data_egress: string[]; secrets: string[]; covers: string[]; trigger: AgentTrigger;
}

// StopReason is one of the five stop reasons of the event contract (S07).
export type StopReason = "completed" | "max_turns" | "budget" | "aborted" | "error";

// AbortReason says why Forge's own code stopped the run.
export type AbortReason = "step_cap" | "timeout";

// ModelUsage is how many tokens one model used in a run. Its web searches have a fee of their own; without any the count
// is left out.
export interface ModelUsage {
  model: string; input_tokens: number; output_tokens: number; cache_read_tokens: number; cache_write_tokens: number;
  web_search_requests?: number;
}

// RunUsage is the tokens of a run, in total and per model. Its cost is always unknown here: the SDK's own dollars have
// Claude prices only, so Forge prices the tokens.
export interface RunUsage extends ModelUsage { cost_source: "unknown"; session_models: ModelUsage[] }

// AgentRunSummary is the one JSON line a run prints.
export interface AgentRunSummary {
  schema_version: 1; run_id: string; status: "succeeded" | "failed"; stop_reason: StopReason;
  abort_reason?: AbortReason; session_id: string; tool_calls: number; denied_tool_calls: number; final_text?: string;
  structured_output?: unknown; usage: RunUsage; error?: string; spec_hash: string; version: string;
}

// ForgeEvent is one line of agent_events.jsonl, in the shape of Forge's event log.
export interface ForgeEvent { at: string; run_id: string; type: string; data: Record<string, unknown>; schema_version: 2 }

// McpStdioServer says how to start one MCP server.
export interface McpStdioServer { type: "stdio"; command: string; args: string[] }

// AgentSdkModule is the part of the Agent SDK this project uses.
export interface AgentSdkModule { query(input: { prompt: string; options: Record<string, unknown> }): AsyncIterable<Record<string, unknown>> }

// AgentSetupError means the run could not start because of how the project is set up. main.ts exits with 2.
export class AgentSetupError extends Error {
  constructor(message: string) {
    super(message);
    this.name = "AgentSetupError";
  }
}

// RunRecordError means the run finished but its record could not be written. It carries the summary, so it is still printed.
export class RunRecordError extends Error {
  summary: AgentRunSummary;

  constructor(message: string, summary: AgentRunSummary) {
    super(message);
    this.name = "RunRecordError";
    this.summary = summary;
  }
}
