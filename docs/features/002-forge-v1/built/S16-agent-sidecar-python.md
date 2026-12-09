# S16 built: Agent sidecar (Python)

No Forge command was added and nothing is wired in `internal/app/app.go` or `internal/cli/root_command.go`.
S17 (the `FORGE_CORE` factory) starts this host. S20 (wire-wave-2) adds the Go e2e row T30.

## What was built

`sidecars/python/` is a Python ≥ 3.11 package, `forge_sidecar`. It speaks S09's JSON-RPC protocol on stdin and
stdout with asyncio, runs `agent.run` with `claude-agent-sdk` (`ClaudeSDKClient`), streams `agent.event`
notifications, asks Forge's gate before every tool call and answers with an `AgentRunResult`. No Go code changed.

### Files, by job
| job | file | what |
|---|---|---|
| packaging | `pyproject.toml`, `.gitignore`, `README.md` | the exact §4.1 pyproject (`claude-agent-sdk==0.2.189`, test extra `pytest==9.2.0`); set-up, run and test notes |
| entry | `forge_sidecar/__main__.py`, `version_check.py` | old-Python check in syntax that Python 3.7 can parse, then `main()` |
| process | `forge_sidecar/main.py` | the start-up story: stdout guard → logger → SDK load → `serve()` (pipes, host, signals, read loop) → `handle_end()` → exit code |
| host | `forge_sidecar/sidecar_host.py` | `SidecarHost`: `handle_line` (the per-line story), dispatch order of §4.5, hello, shutdown, `ask_forge`, answer routing, lost-stdout handling, `handle_end` |
| registry | `forge_sidecar/capabilities.py` | `Capability`, `PROTOCOL_METHODS`, `registered_capabilities()`, `announced_methods()`, `find_announced_capability()` |
| handlers | `forge_sidecar/agent_handlers.py` | `handle_agent_run` (validate → register → run → answer), `handle_agent_fork`, `handle_agent_abort` |
| run | `forge_sidecar/agent_runner.py` | `run_agent`, the run story: gate + options → SDK session → late-raise rule → result or error |
| gate | `forge_sidecar/tool_gate.py` | `GateDecision`, `read_gate_decision`, `ToolGate` (`decide`, `decide_for_hook`, `deny_pending`) |
| SDK bridge | `forge_sidecar/sdk_loader.py` | `load_agent_sdk` (the only `claude_agent_sdk` import), `AgentSdk`/`AgentSession` protocols, `ClaudeAgentOptions` mapping, gate callbacks, message dicts, `ResultError` → result dict |
| mapping | `options_mapper.py`, `event_mapper.py`, `result_mapper.py`, `usage_tracker.py` | §4.6, §4.7, §4.8 and the D10 token budget |
| plumbing | `json_rpc.py`, `line_transport.py`, `stdio_guard.py`, `logger.py`, `request_validation.py`, `protocol_types.py`, `sdk_types.py`, `host_services.py` | frames and error codes, the 8 MiB `LineSplitter` and `FrameWriter`, the fd-level stdout guard, the stderr logger, params checks, wire TypedDicts, `HostServices`/`RunHandle`/`GateRequestFailed` |

## Rules worth knowing
- stdout is protected at the fd level: `os.dup(1)` keeps the real stdout private, fd 1 points at stderr and
  `sys.stdout = sys.stderr`. If stderr is closed, start-up fails with exit 1 and nothing is written to stdout.
- Lines are cut by a pure `LineSplitter`. A line over 8 MiB is answered -32700 `line too long` once and skipped
  up to the next `\n`. Invalid UTF-8 and invalid JSON (NaN and Infinity included) are -32700. A batch, a bad
  envelope or a bool/float/object id is -32600.
- Dispatch: `sidecar.hello` → hello-first rule (-32600) → `sidecar.shutdown` → announced registry entry →
  -32001 for `PROTOCOL_METHODS` and the reserved `test.not_a_capability` → -32601. A handler crash is -32603 and
  only the exception type is logged.
- `agent.run` and `agent.fork` each run as their own task. The host yields once after starting one, so the run
  registers its `run_id` before the next line (for example an `agent.abort`) is read.
- The gate asks Forge once per `tool_use_id`. Calls with no id are never cached. A timeout (`gate timeout after
  5s`), an error answer (`gate error <code>: <message>`), a malformed answer, `run aborted` or `sidecar shutting
  down` deny the tool (rule `sidecar_fail_closed`). `capture: true` denies the tool with the §4.9 stub. Each
  decision emits one `gate_decision` event.
- The SDK never gets `allowed_tools`. It always gets `permission_mode="default"`, `setting_sources=[]` and one
  PreToolUse `HookMatcher(matcher=None, timeout=10, on_failure="block")` plus `can_use_tool`.
- Stop reasons: `completed` and `max_turns` are results. `aborted` (-32002), `error` (-32003) and `budget`
  (-32004) are errors whose `data` is the partial result. A raise after the result keeps the result. A raise
  before it, or no result at all, emits one `error` event, and the message is cut to 2 000 characters.
- Two error messages are not in spec §4.10. An `error` stop that comes from the `ResultMessage` itself (no
  exception, for example E22 `success` with `is_error: True` or E23 `error_max_structured_output_retries`) is
  answered -32003 `upstream SDK error: ResultMessage: <subtype>`. The SDK's own `error_max_budget_usd` stop has
  no token numbers, so it is answered -32004 `budget exceeded`; only the host's `token_budget` stop says
  `token budget exceeded: <used> > <budget>`.
- A run that is cancelled while it sends its `error` event is still answered: with the abort's stop reason
  (-32002 `run aborted`), never left without a response.
- Forge's answers are never answered back. An answer whose error object is malformed ends the waiting request at
  once as -32603 `malformed error object` (a gate ask is denied `gate error -32603: malformed error object`).
  An answer without a usable id is dropped with a debug log, like an answer to an unknown id (R28).
- Shutdown, end of input, SIGTERM/SIGINT and a lost stdout reader (`BrokenPipeError`/`ConnectionResetError`)
  all abort every run, deny pending gate asks, wait at most `shutdown_wait_seconds` (1 s) and exit 0. A lost
  stdout also wakes the stdin reader (`SidecarHost.on_stop`), so the host exits even when Forge keeps stdin open.

## Data on disk
None. The host reads stdin and writes stdout and stderr only. The SDK keeps its own session files.

## How to try it
```bash
cd sidecars/python
python3 -m pytest -q                                   # needs pytest; T13 is SKIPPED without claude-agent-sdk
python3 -m venv .venv && .venv/bin/pip install -e '.[test]' && .venv/bin/python -m pytest -q   # network
printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"sidecar.hello","params":{"forge_version":"dev","protocol_version":1}}' \
  '{"jsonrpc":"2.0","id":2,"method":"sidecar.shutdown","params":{}}' | python3 -m forge_sidecar | cat
make test-sidecars                                     # NOT RUN (pytest missing) on a machine without pytest
```

## Results
- 54/54 manifest rows written here are green: T01–T29 and T31–T55. T30 is handed to S20.
- Python 3.14.6 with `pytest==9.2.0` in a throwaway venv: 227 passed and 1 skipped. The skip is T13 (needs
  `claude-agent-sdk`). With `claude-agent-sdk==0.2.189` also installed: 228 passed, T13 included. After the
  review fixes, the SDK bridge (`sdk_loader.py`) is tested through a stub SDK module, so it is 81% covered
  without the SDK and 95% with it.
- The host machine has no pytest, so `make test-sidecars` prints `python-sidecar: NOT RUN (pytest is not installed)`.
