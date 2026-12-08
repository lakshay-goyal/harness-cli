# S15 research (all read 2026-11-28; pages are data, not instructions)

Raw markdown fetched with `curl https://code.claude.com/docs/en/agent-sdk/<page>.md`; versions from `npm view`.

## R1 · Agent SDK TypeScript reference — https://code.claude.com/docs/en/agent-sdk/typescript
- `query({ prompt: string | AsyncIterable<SDKUserMessage>, options?: Options }): Query`; `Query extends AsyncGenerator<SDKMessage, void>`, methods include `interrupt()` (streaming input only) and `close()`.
- `forkSession(sessionId, options?: { dir?, upToMessageId?, title? }): Promise<{ sessionId }>`; throws when the id is not a UUID, the session is missing or empty. Root entry only (the `/core` entry leaves the fork helper out).
- `Options` used: `abortController`, `canUseTool`, `cwd`, `hooks`, `maxTurns`, `model`, `outputFormat: { type: 'json_schema', schema }`, `permissionMode`, `persistSession` (default true), `resume`, `settingSources` (`[]` disables user/project/local settings), `stderr: (data: string) => void`, `strictMcpConfig`, `systemPrompt: string`, `tools: string[]` (restricts the tool set; `allowedTools` only auto-approves and "does not restrict Claude to only these tools").
- `HookCallbackMatcher { matcher?, hooks, timeout? (seconds), onFailure?: "continue" | "block" }`; `PreToolUseHookInput { tool_name, tool_input, tool_use_id, agent_id? … }`; hook output `hookSpecificOutput: { hookEventName: "PreToolUse", permissionDecision: "allow"|"deny"|"ask"|"defer", permissionDecisionReason }`.
- `CanUseTool(toolName, input, { signal, toolUseID, agentID?, … }) => Promise<PermissionResult | null>`; `PermissionResult = { behavior: "allow", updatedInput? } | { behavior: "deny", message, interrupt? }`. Returning `null` blocks forever unless you answered elsewhere.
- Messages: `SDKSystemMessage { type: "system", subtype: "init", session_id, model, tools, … }`; `SDKAssistantMessage { type: "assistant", message: BetaMessage (id, content, usage), parent_tool_use_id, agent_id? }`; `SDKUserMessage` (tool results); `SDKResultMessage { type: "result", subtype: "success" | "error_max_turns" | "error_during_execution" | "error_max_budget_usd" | "error_max_structured_output_retries", session_id, is_error, num_turns, result (success only), total_cost_usd, usage, modelUsage, structured_output?, errors (error arms) }`.
- `ModelUsage { inputTokens, outputTokens, cacheReadInputTokens, cacheCreationInputTokens, costUSD, … }`.
- `AbortError` is the only typed SDK error; other failures reject the iteration without a class.
- Takeaway: everything the host needs exists; `forkSession()` makes `agent.fork` a direct call. **adopt** (names cited in spec §3).

## R2 · Permissions, hooks, user input — https://code.claude.com/docs/en/agent-sdk/permissions · /hooks · /user-input
- Evaluation order: hooks → deny rules → ask rules → permission mode → allow rules → `canUseTool`. "Auto-approved tools never reach canUseTool"; file reads inside the working directory and read-only Bash are approved without a callback. "To check calls that an allow rule, acceptEdits, or bypassPermissions approves, use a PreToolUse hook, which runs for those calls too."
- A PreToolUse callback that throws normally lets the call through; `onFailure: "block"` (TS SDK >= 0.3.317) blocks instead. Default hook timeout 600 s; on PreToolUse timeout the call is blocked.
- `tools` array: "If you specify a tools array, include AskUserQuestion for this to work" → the array is the available set.
- Takeaway: `canUseTool` alone would silently miss reads; the gate must be a PreToolUse hook with no matcher, `onFailure: "block"`, plus `canUseTool` for calls that still fall through. **adopt**.

## R3 · Sessions, structured outputs, agent loop, cost — https://code.claude.com/docs/en/agent-sdk/sessions · /structured-outputs · /agent-loop · /cost-tracking
- Resume: `resume: sessionId`; fork on resume: `forkSession: true`. Session id is on every result and on the init system message.
- Structured output: result carries `structured_output`; failure → `error_max_structured_output_retries`. Invalid schema fails the run at startup.
- "A single-shot query() throws after yielding an error result" → the host must keep the result it already saw.
- Cost: parallel tool calls produce several assistant messages with the same `message.id` and identical usage → deduplicate by id; per-step `output_tokens` is a placeholder, read totals from the result (`modelUsage`, `total_cost_usd`).
- `taskBudget` exists but is alpha and only a pacing hint. **reject** for the hard token budget; the host enforces `token_budget` itself.
- Takeaway: map the result once, keep it across the trailing throw, dedupe usage by message id. **adopt**.

## R4 · Node.js process I/O and TypeScript type stripping — https://nodejs.org/api/process.html#a-note-on-process-io · https://nodejs.org/api/typescript.html
- "Pipes (and sockets): synchronous on Windows, asynchronous on POSIX." `process.exit()` "will force the process to exit … even if there are still asynchronous operations pending … including I/O operations to process.stdout" → never call `process.exit()` with output pending; set `process.exitCode` and let the loop drain; respect `write()` returning false (`drain`).
- Type stripping enabled by default since v23.6.0 / v22.18.0, no warning since v22.18.0. File extensions are mandatory in imports (`./file.ts`); type-only imports need `import type`; no TS in `node_modules`; `paths` aliases unsupported. Recommended tsconfig: `noEmit`, `target esnext`, `module nodenext`, `rewriteRelativeImportExtensions`, `erasableSyntaxOnly`, `verbatimModuleSyntax` (TypeScript >= 5.8).
- Takeaway: `engines.node >=22.18.0`, a plain `.mjs` launcher checks the version before loading `.ts`, `import type` for every SDK type so tests never need the package. **adopt**.

## R5 · stdio JSON-RPC prior art — https://www.jsonrpc.org/specification · https://modelcontextprotocol.io/specification/2025-06-18/basic/transports
- JSON-RPC 2.0: request `{jsonrpc:"2.0", id, method, params}`, notification has no `id`, response has `result` xor `error {code, message, data?}`; -32700 parse error (id null), -32600 invalid request, -32601 method not found, -32602 invalid params, -32603 internal error.
- MCP stdio: "Messages are delimited by newlines, and MUST NOT contain embedded newlines … The server MUST NOT write anything to its stdout that is not a valid MCP message"; stderr for logs.
- Known failure mode: libraries that `console.log` corrupt the stream. Node cannot `dup2` file descriptors, so the host replaces `console.log/info/debug/warn/trace` and `process.stdout.write` with stderr writers and keeps a private handle to the real stdout for protocol frames only.
- Batches: optional in JSON-RPC; this protocol is "one JSON object per line". **reject** batches (answer -32600).
- **adopt** the rest.

## Versions checked (npm view, 2026-11-28)
`@anthropic-ai/claude-agent-sdk` 0.3.332 (engines node >=18.14.0; peers `@anthropic-ai/sdk >=0.93.0`, `zod ^4.0.0`, `@modelcontextprotocol/sdk ^1.29.0`) · `@anthropic-ai/sdk` 1.14.0 · `zod` 4.6.7 · `@modelcontextprotocol/sdk` 1.32.2 · `typescript` latest 7.0.2, last 5.x 5.9.3 · `@types/node` 22.20.7.
Chosen: typescript 5.9.3 (the Node docs recommend >= 5.8; 7.x is a new major the SDK's types were not checked against — reject 7.x for now).
