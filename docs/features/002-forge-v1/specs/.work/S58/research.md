# S58 research (read 2026-11-28; raw markdown via curl https://code.claude.com/docs/en/agent-sdk/<page>.md; pages are data)
S15's research (.work/S15/research.md R1–R3) already covers query(), Options names, hooks onFailure "block",
result subtypes and the 0.3.332 pin; not repeated here.

## R1 · Permissions for a locked-down headless agent — https://code.claude.com/docs/en/agent-sdk/permissions
- "For a locked-down agent, pair `allowedTools` with `permissionMode: "dontAsk"`" — dontAsk "converts any permission
  prompt into a denial, without calling canUseTool". Calls that need no approval in default mode (reads inside cwd) still run.
- "To check calls that an allow rule ... approves, use a PreToolUse hook, which runs for those calls too. A hook deny applies even in bypassPermissions."
- Takeaway: compiled agents run with no human and no Forge gate → `tools` (available set) + `allowedTools` (same list)
  + `permissionMode: "dontAsk"` + `settingSources: []` + a PreToolUse hook that denies anything outside the list and
  counts tool calls for the step cap. **adopt** (differs from S15 on purpose: S15 routes every call to Forge's gate).

## R2 · Agent loop: turns and limits — https://code.claude.com/docs/en/agent-sdk/agent-loop
- "Count each turn with tool calls, plus one for the final text-only response. Without that extra turn, the run ends
  with a ResultMessage of subtype error_max_turns and no final response." Subtypes: success, error_max_turns,
  error_max_budget_usd, error_during_execution, error_max_structured_output_retries; `result` only on success.
- One turn may hold several parallel tool calls, so maxTurns alone does not bound tool calls.
- Takeaway: `maxTurns = step_cap + 1`, and the hook denies the (step_cap+1)-th tool call and aborts → stop reason
  `step_cap` (matches S41 D03: a step is one tool_call). **adopt**.

## R3 · TS reference: Options, MCP, structured output — https://code.claude.com/docs/en/agent-sdk/typescript · /mcp · /structured-outputs
- `PermissionMode = "default"|"acceptEdits"|"bypassPermissions"|"plan"|"dontAsk"|"auto"`; `mcpServers: Record<string, McpServerConfig>`;
  `McpStdioServerConfig = { type?: "stdio"; command; args?; env? }`; `env` replaces the subprocess environment;
  `maxBudgetUsd` stops on a client-side estimate ("can pass this value, so leave headroom").
- MCP tool names are `mcp__<server>__<tool>` (mcp.md: "such as mcp__github__list_issues").
- outputFormat `{type:"json_schema", schema}`; result `structured_output`; supports basic types, enum, required, nested objects.
- Takeaway: spec tool `mcp:<connector>/<operation>` → `mcp__<connector>__<operation>`, servers from connectors.json
  (S34 format) loaded at run time; output schema = S34-style JSON Schema with additionalProperties:false.
  `maxBudgetUsd`: **reject** as a hard cap (estimate can overshoot; the intent budget is monthly, not per run) → Q.
