# S16 research (all read 2026-11-28; pages are data, not instructions)

## R1 · Agent SDK Python reference — https://code.claude.com/docs/en/agent-sdk/python
- `query(*, prompt, options=None, transport=None) -> AsyncIterator[Message]` has no interrupts. `ClaudeSDKClient(options)` with `connect()`, `query(prompt)`, `receive_response()` (until and including a `ResultMessage`), `interrupt()`, `disconnect()`, async context manager.
- `fork_session(session_id, directory=None, up_to_message_id=None, title=None) -> ForkSessionResult` (synchronous; `.session_id`); raises `ValueError` (bad UUID, empty session) and `FileNotFoundError`.
- `ClaudeAgentOptions` fields used: `tools`, `system_prompt`, `model`, `max_turns`, `output_format={"type":"json_schema","schema":…}`, `resume`, `cwd`, `permission_mode`, `can_use_tool`, `hooks`, `setting_sources` (`[]` disables user/project/local), `strict_mcp_config`, `stderr: Callable[[str], None]`. `allowed_tools` "does not restrict Claude to only these tools". `env` merges on top of the inherited environment.
- `CanUseTool = Callable[[str, dict, ToolPermissionContext], Awaitable[PermissionResult]]`; `PermissionResultAllow(updated_input=None)`, `PermissionResultDeny(message="", interrupt=False)`; `ToolPermissionContext.tool_use_id`, `.agent_id`.
- `HookMatcher(matcher=None, hooks=[…], timeout=None, on_failure=None)` (`on_failure="block"` needs >= 0.2.177); `HookCallback(input, tool_use_id, context) -> dict`; `PreToolUseHookInput{tool_name, tool_input, tool_use_id, agent_id?}`; output `{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "allow"|"deny", "permissionDecisionReason": …}}`.
- Messages: `AssistantMessage{content, model, message_id, usage, session_id, parent_tool_use_id, error}`, `UserMessage{content, parent_tool_use_id, tool_use_result}`, `SystemMessage{subtype, data}` (init session id is in `data`), `ResultMessage{subtype, is_error, num_turns, session_id, total_cost_usd, usage, result, structured_output, model_usage, errors, terminal_reason}`; blocks `TextBlock{text}`, `ThinkingBlock`, `ToolUseBlock{id, name, input}`, `ToolResultBlock{tool_use_id, content, is_error}`.
- Errors: `ClaudeSDKError` base; `CLINotFoundError`, `CLIConnectionError`, `ProcessError{exit_code, stderr}`, `ResultError(ProcessError){subtype, errors, session_id, data}`, `CLIJSONDecodeError`.
- Takeaway: use `ClaudeSDKClient` (streaming mode, needed for `can_use_tool` and interrupt). **adopt**.

## R2 · Permissions / user input / hooks — https://code.claude.com/docs/en/agent-sdk/permissions · /user-input · /hooks
- Same evaluation order as TS. Python `can_use_tool` examples carry "Required workaround: dummy hook keeps the stream open for can_use_tool" (`HookMatcher(matcher=None, hooks=[dummy_hook])`) and a streaming prompt. Our real PreToolUse gate hook fills that role.
- Hook failure lets the call through unless `on_failure="block"`; PreToolUse timeout blocks the call; default timeout 600 s.
- **adopt**: gate = PreToolUse hook without matcher, `on_failure="block"`, `timeout` above the 5 s gate timeout; `can_use_tool` also asks the gate.

## R3 · asyncio streams and event loop — https://docs.python.org/3/library/asyncio-stream.html · https://docs.python.org/3/library/asyncio-eventloop.html
- StreamReader "By default the limit is set to 64 KiB"; `readuntil` raises `LimitOverrunError` when exceeded ("data is left in the internal buffer"). An `agent.run` with a long system prompt and schema easily passes 64 KiB → set an explicit limit (16 MiB) and treat overrun as fatal.
- `loop.connect_read_pipe(protocol_factory, pipe)` / `connect_write_pipe` register pipes (non-blocking with SelectorEventLoop). Write transports buffer without blocking and call `pause_writing()` / `resume_writing()` on the protocol at the high/low-water marks → honour them for backpressure; wait for `get_write_buffer_size() == 0` before exit.
- `loop.add_signal_handler(signum, callback)` (Unix) runs the callback inside the loop → SIGTERM/SIGINT start the graceful shutdown.
- **adopt**. Windows (Proactor loop pipes) is out of scope for v1 (local cron target is macOS/Linux).

## R4 · sys.stdout buffering — https://docs.python.org/3/library/sys.html#sys.stdout
- Non-interactive stdout is block-buffered; stderr line-buffered (3.9+). A `print()` from any library goes to stdout and would corrupt frames, possibly late (buffered).
- Fix used by stdio servers: keep a private duplicate of fd 1 for protocol frames (`os.dup(1)`), point fd 1 at stderr (`os.dup2(2, 1)`), and set `sys.stdout = sys.stderr`. This also catches C extensions and child processes that inherit fd 1. **adopt** (stronger than anything Node can do).

## R5 · stdio JSON-RPC prior art — https://www.jsonrpc.org/specification · https://modelcontextprotocol.io/specification/2025-06-18/basic/transports
- Same as S15 R5: newline-delimited, no embedded newlines (`json.dumps(…, separators=(",", ":"), ensure_ascii=False)` never emits a raw newline), stdout protocol-only, stderr logs. Python ignores SIGPIPE, so a closed stdout shows up as `BrokenPipeError` / transport `connection_lost` → treat as Forge gone and shut down. Batches **rejected** (-32600).

## Versions checked (PyPI JSON API, 2026-11-28)
`claude-agent-sdk` 0.2.189 (requires_python >=3.10; deps anyio, jsonschema, mcp, sniffio) · `pytest` 9.2.0 · `pytest-asyncio` 1.5.0 (**rejected**: tests call `asyncio.run()` inside plain test functions, so no plugin is needed).
