// sdk_types.ts describes the small part of the Claude Agent SDK the host reads, as plain structural types.
// Names follow https://code.claude.com/docs/en/agent-sdk/typescript. The host never imports the SDK's own types,
// so it runs (and its tests run) without the package. Every field is optional or unknown because the host reads
// SDK messages defensively: a missing or odd field never crashes a run.

// SdkMessage is any message the SDK's query() yields.
export type SdkMessage = { type?: unknown; subtype?: unknown; [key: string]: unknown };

// SdkContentBlock is one block of an assistant or user message (text, tool_use, tool_result, thinking …).
export type SdkContentBlock = { type?: unknown; [key: string]: unknown };

// SdkTokenUsage is the usage the API reports for one assistant message or for the whole run.
export type SdkTokenUsage = {
  input_tokens?: unknown;
  output_tokens?: unknown;
  cache_read_input_tokens?: unknown;
  cache_creation_input_tokens?: unknown;
};

// SdkAssistantMessage is {type:"assistant", message:{id, content, usage}}.
export type SdkAssistantMessage = SdkMessage & {
  type: "assistant";
  message?: { id?: unknown; content?: unknown; usage?: SdkTokenUsage };
};

// SdkUserMessage is {type:"user", message:{content}}; tool results come back this way.
export type SdkUserMessage = SdkMessage & { type: "user"; message?: { content?: unknown } };

// SdkResultMessage is the last message of a run: {type:"result", subtype, is_error, result, usage, …}.
export type SdkResultMessage = SdkMessage & {
  type: "result";
  subtype?: unknown;
  is_error?: unknown;
  session_id?: unknown;
  result?: unknown;
  errors?: unknown;
  structured_output?: unknown;
  num_turns?: unknown;
  total_cost_usd?: unknown;
  usage?: SdkTokenUsage;
  // modelUsage maps a model id to its totals over the whole session.
  modelUsage?: unknown;
};

// PreToolUseHookInput is what the SDK passes to a PreToolUse hook.
export type PreToolUseHookInput = {
  hook_event_name?: string;
  tool_name?: unknown;
  tool_input?: unknown;
  tool_use_id?: unknown;
  [key: string]: unknown;
};

// HookOutput is what the host's PreToolUse hook answers.
export type HookOutput = {
  hookSpecificOutput: { hookEventName: "PreToolUse"; permissionDecision: "allow" | "deny"; permissionDecisionReason: string };
};

// PermissionResult is what canUseTool answers.
export type PermissionResult = { behavior: "allow"; updatedInput: Record<string, unknown> } | { behavior: "deny"; message: string };

// PreToolUseHook is the hook function the SDK calls before a tool runs.
export type PreToolUseHook = (input: PreToolUseHookInput, toolUseId: string | undefined, options: { signal: AbortSignal }) => Promise<HookOutput>;

// CanUseTool is the permission callback the SDK calls for calls the hook did not settle.
export type CanUseTool = (
  toolName: string,
  input: Record<string, unknown>,
  options: { signal: AbortSignal; toolUseID: string },
) => Promise<PermissionResult>;

// QueryOptions are the SDK Options fields the host sets (spec §4.5); every other field is left at the SDK default.
export type QueryOptions = {
  systemPrompt?: string;
  model: string;
  tools: string[];
  mcpServers?: Record<string, unknown>;
  maxTurns?: number;
  outputFormat?: { type: "json_schema"; schema: Record<string, unknown> };
  resume?: string;
  cwd?: string;
  thinking?: { type: "adaptive" } | { type: "enabled"; budgetTokens: number } | { type: "disabled" };
  effort?: "low" | "medium" | "high" | "xhigh" | "max";
  // The whole environment of the SDK's child process; left out, it is the host's own.
  env?: Record<string, string | undefined>;
  abortController: AbortController;
  permissionMode: "default";
  settingSources: string[];
  persistSession: boolean;
  includePartialMessages: boolean;
  hooks: { PreToolUse: { hooks: PreToolUseHook[]; timeout: number; onFailure: "block" }[] };
  canUseTool: CanUseTool;
  stderr: (data: string) => void;
};
