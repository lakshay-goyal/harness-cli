# S16 · Agent sidecar (Python)

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 2 · **Depends on:** S07, S09
- **Requirements covered:** REQ-C03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge can use the Claude Agent SDK through either in-repo host, chosen by `FORGE_CORE=sidecar-ts|sidecar-py`
(06-contracts.md §4, decisions.md D02). The human asked for "the Python or TS integration" in the same codebase
(03-answers.json Q02), and the architecture puts host-only capabilities such as `text.extract` in Python
(05-architecture.md §4). Today there is no `sidecars/` folder (`.work/S16/findings.md`), so `sidecar-py` has nothing
to start, and S31 (wave 4) has no Python host to add `text.extract` to.

This spec builds `sidecars/python/`: a Python ≥ 3.11 package `forge_sidecar` that speaks S09's JSON-RPC protocol on
stdin/stdout with asyncio, runs `agent.run` with the Python `claude-agent-sdk` (`ClaudeSDKClient`), streams
`agent.event` notifications, asks Forge's gate before every tool call, and answers with an `AgentRunResult`. It
keeps stdout protocol-only at the file-descriptor level, fails closed (05-architecture.md §8.1), and is tested with
pytest and a fake SDK, so no SDK package or network is needed in tests. It also creates the
`forge_sidecar/capabilities.py` registry, so S31 adds `text.extract` with one entry. It must pass every S09
conformance transcript whose capability it announces.

## 2. Requirements
| id | requirement |
|---|---|
| R01 | THE SYSTEM SHALL read stdin in chunks, split it into lines on `\n`, strip one trailing `\r`, ignore blank lines, decode each line as UTF-8 and parse it as one JSON value. A line that is not valid UTF-8 SHALL be answered -32700. |
| R02 | THE SYSTEM SHALL write to stdout only protocol frames: `json.dumps(frame, separators=(",", ":"), ensure_ascii=False)` + `\n`. At start-up it SHALL move the real stdout to a private file descriptor, point fd 1 at stderr and set `sys.stdout = sys.stderr`, so `print()`, C extensions and child processes cannot write to the protocol stream. |
| R03 | WHEN the stdout transport's buffer is above its high-water mark THE SYSTEM SHALL await `drain()` after the write, keep frame order and never drop a frame. |
| R04 | IF a stdin line is longer than 8 MiB (8 388 608 bytes) THEN THE SYSTEM SHALL answer -32700 `line too long` with `id: null`, discard bytes up to the next `\n`, and keep serving. |
| R05 | IF a line is not valid JSON THEN THE SYSTEM SHALL answer -32700 with `id: null` and keep serving. IF it is valid JSON but not an object, is an array (batch), lacks `"jsonrpc":"2.0"`, has a non-string `method`, or has `params` that is present and not an object THEN THE SYSTEM SHALL answer -32600 (with the request's `id` when it is a string or integer, else `null`). |
| R06 | WHEN a request arrives before `sidecar.hello` has been answered and its method is not `sidecar.hello` THEN THE SYSTEM SHALL answer -32600 `sidecar.hello must be first`. |
| R07 | WHEN `sidecar.hello` arrives with `forge_version` (string) and `protocol_version` (integer) THE SYSTEM SHALL answer `{protocol_version: 1, language: "python", sdk_version, capabilities}` where capabilities is every registry entry (§4.5) whose `needs_agent_sdk` is false, plus the agent entries when the SDK loaded, in registry order; `sdk_version` is the installed `claude-agent-sdk` version or `""`. IF either param is missing or of the wrong type THEN it SHALL answer -32602 naming the field. |
| R08 | IF a request names a protocol method (`agent.run`, `agent.fork`, `agent.abort`, `text.extract`) that is not announced THEN THE SYSTEM SHALL answer -32001 `capability not supported: <method>`. IF the method is not in the protocol THEN it SHALL answer -32601. A notification from Forge SHALL be ignored. |
| R09 | IF a handler raises an unexpected exception THEN THE SYSTEM SHALL answer -32603 `internal error` (no traceback on stdout), log the exception type on stderr, and keep serving. |
| R10 | WHEN `agent.run` arrives THE SYSTEM SHALL validate the params of §4.4 and IF any is invalid THEN answer -32602 `invalid params: <field> <reason>` with `data: {field}` and not open an SDK session. Unknown params fields SHALL be ignored. |
| R11 | IF `agent.run` names a `run_id` that is still running THEN THE SYSTEM SHALL answer -32602 `invalid params: run_id is already running`. |
| R12 | WHEN a valid `agent.run` starts THE SYSTEM SHALL open one `ClaudeSDKClient` with exactly the option mapping of §4.6, send the prompt with `query()`, and read `receive_response()`; it SHALL never set `allowed_tools`, never set `permission_mode` to anything but `"default"`, and SHALL load no settings files (`setting_sources=[]`). |
| R13 | WHILE a run is going THE SYSTEM SHALL turn SDK messages into `agent.event` notifications as in §4.7, each sent before the run's response, in SDK order, with `at` from the injected clock. It SHALL never emit `run_started`, `usage` or `run_finished` (the Go adapter adds them, S07 §4.4). |
| R14 | WHEN the SDK yields a `ResultMessage` THE SYSTEM SHALL build the `AgentRunResult` with §4.8 and answer: a `result` for stop reasons `completed` and `max_turns`; error -32002 for `aborted`, -32004 for `budget`, -32003 for `error`, each with `data` = the partial `AgentRunResult`. |
| R15 | IF the SDK raises after it yielded a `ResultMessage` THEN THE SYSTEM SHALL keep that result, log the exception type at debug, and answer as R14. IF it raises `ResultError` before any result THEN THE SYSTEM SHALL map the error's `subtype` and `session_id` as if they were a result message. |
| R16 | IF the SDK raises any other exception before a result, or the response ends without a result THEN THE SYSTEM SHALL answer with an `AgentRunResult` in `data` whose `stop_reason` is `aborted` or `budget` when the run was aborted (R19, R20, R22, R23) and `error` otherwise, using the R14 codes; WHEN the stop reason is `error` it SHALL first emit one `error` event, and the message SHALL be `upstream SDK error: <exception type>: <message>` cut to 2 000 characters. |
| R17 | BEFORE every tool call THE SYSTEM SHALL send `gate.decide_tool_call` with `{run_id, phase, profile_name, tool_name, input_json}` and let the tool run only on a valid decision with `allow: true` and `capture: false`. |
| R18 | IF the gate answer is an error response, does not arrive within 5 s, is malformed (`allow` not a bool, `capture` present and not a bool, or both true), or the run is aborted or stdin closes while waiting THEN THE SYSTEM SHALL deny the tool. WHEN `capture` is true it SHALL deny the tool with the §4.9 stub message. Every decision SHALL emit one `gate_decision` event. |
| R19 | WHEN the run has a `token_budget` and the deduplicated tokens of the run (§4.8) exceed it THE SYSTEM SHALL stop reading the response, close the SDK client, and finish with stop reason `budget` (-32004). |
| R20 | WHEN `agent.abort {run_id}` arrives for a running run THE SYSTEM SHALL cancel the run's task, deny its pending gate asks, answer `{aborted: true}`, and then answer the run with -32002; for an unknown, finished or already-aborting run it SHALL answer `{aborted: false}`. IF `run_id` is missing or blank THEN -32602. |
| R21 | WHEN `agent.fork {session_id}` arrives THE SYSTEM SHALL call `fork_session(session_id, directory=<working_directory param or None>)` and answer `{session_id: <result.session_id>}`; IF `session_id` is blank THEN -32602; IF the SDK raises THEN -32003. |
| R22 | WHEN `sidecar.shutdown` arrives THE SYSTEM SHALL abort every running run, wait at most 1 s for their responses, answer `{}`, stop reading stdin, flush stdout and return exit code 0 from `main()`. |
| R23 | WHEN stdin reaches EOF, the process gets SIGTERM or SIGINT, or a stdout write fails with `BrokenPipeError` or `ConnectionResetError`, THE SYSTEM SHALL abort every running run, deny pending gate asks, flush what it can and return exit code 0. |
| R24 | IF the interpreter is older than Python 3.11 THEN `python -m forge_sidecar` SHALL write `forge-sidecar: Python >= 3.11 is required, found <version>` to stderr, write nothing to stdout, and exit 1. |
| R25 | THE SYSTEM SHALL import `claude_agent_sdk` only in `sdk_loader.py`, once at start-up; IF the import fails THEN it SHALL log the reason at warn and announce no agent capabilities (R07). |
| R26 | THE SYSTEM SHALL log to stderr only, at the level in `FORGE_LOG_LEVEL` (`debug`, `info`, `warn`, `error`; default and any other value `warn`), and SHALL never log params, prompts, tool inputs, tool outputs or environment values. |
| R27 | THE SYSTEM SHALL replay every transcript in `sidecars/protocol/conformance/` (S09 §4.5) whose `requires_capabilities` are all announced, with the SDK stubbed from its `fake_core`, and each SHALL pass. |
| R28 | WHEN Forge answers a request the host never sent, or with an unknown id THE SYSTEM SHALL drop the answer and log it at debug. |
| R29 | THE SYSTEM SHALL keep one capability registry in `forge_sidecar/capabilities.py`; the host SHALL dispatch announced protocol methods only through that registry, so adding a capability is one new entry. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Runs use `ClaudeSDKClient` (streaming mode), not `query()`: the plain `query()` has no interrupt, and `can_use_tool` needs streaming mode. | https://code.claude.com/docs/en/agent-sdk/python (research R1); https://code.claude.com/docs/en/agent-sdk/user-input (research R2) |
| D02 | The tool set is restricted with `tools=` (the available set), never `allowed_tools`, which "does not restrict Claude to only these tools" and auto-approves; auto-approved tools never reach `can_use_tool`. | research R1, R2; S08 D19 |
| D03 | The gate is a `PreToolUse` `HookMatcher(matcher=None, hooks=[…], timeout=10, on_failure="block")` plus `can_use_tool` as a back-stop. The hook also keeps the stream open, the role of the docs' "dummy hook" workaround. | research R2 (https://code.claude.com/docs/en/agent-sdk/hooks, /permissions) |
| D04 | The host rejects (-32602) any `allowed_tools` entry not in `Read, Write, Edit, NotebookEdit, Glob, Grep, WebSearch, WebFetch`; `Bash` and `Agent` can never reach the SDK. | S08 D12; 05-architecture.md §8.1 |
| D05 | `permission_mode="default"`, `setting_sources=[]`: no settings file can add allow rules. | research R1 |
| D06 | Gate params omit `target_path` and `effect_class` (optional; Go's catalog reads the path from `input_json`). | S08 §4.2 example; S09 §4.2 |
| D07 | `capture: true` denies the tool with the §4.9 stub message. | S09 §4.1 ("answers the model with a stub") |
| D08 | Wire names follow S09 §4.2 (`output_schema_json`, `structured_output_json`, `input_json`, `phase`); the result has exactly `session_id`, `final_text`, `structured_output_json` (omitted when none), `usage`, `stop_reason`. | S09 §4.2, §4.5 |
| D09 | Stop reasons per S07's table; `success` with `is_error: True` → `error` (Q02); the host's token budget → `budget`. Non-success answers are errors with the partial result in `data` (-32002/-32003/-32004); `completed` and `max_turns` are results. | S07 §4.1, D07; 06-contracts.md §6 codes; S09 §4.6 transcript 05 |
| D10 | Usage on the result comes from `ResultMessage.usage` and `total_cost_usd`; the budget counts `AssistantMessage.usage` input + output tokens once per `message_id`. | S07 §4.1 table, D04; https://code.claude.com/docs/en/agent-sdk/cost-tracking (S15 research R3) |
| D11 | The host never emits `run_started`, `usage` or `run_finished`; the Go adapter adds them so cost is counted once. | S07 §4.4, D04 |
| D12 | stdout is guarded at the fd level: `private = os.dup(1)`, `os.dup2(2, 1)`, `sys.stdout = sys.stderr`; frames go only through a write pipe on `private`. | https://docs.python.org/3/library/sys.html#sys.stdout (research R4) |
| D13 | I/O is asyncio: stdin through `loop.connect_read_pipe` and `StreamReader.read(65536)` chunks into a pure `LineSplitter` (so the 8 MiB rule and the skip are testable without pipes); stdout through `loop.connect_write_pipe` and a `StreamWriter` with `drain()`. Frames stay ordered because `write()` appends synchronously. | https://docs.python.org/3/library/asyncio-stream.html, /asyncio-eventloop.html (research R3); S09 §4.1 (8 MiB) |
| D14 | An over-long line is answered -32700 and skipped, not fatal (the next `\n` resynchronises). This replaces research R3's "16 MiB and fatal" because S09 fixed 8 MiB and transcript 07 requires the host to keep serving. | S09 §4.1, §4.6 |
| D15 | Each `agent.run` and `agent.fork` runs as its own asyncio task, so the reader keeps reading (gate answers and `agent.abort` must get through while a run waits). `sidecar.hello`, `agent.abort` and `sidecar.shutdown` are handled inline. | research R3; S09 §4.6 transcript 05 (abort while a run is open) |
| D16 | Abort cancels the run task (`task.cancel()`); the runner catches `CancelledError` only at its top, closes the client through `async with`, and returns the aborted outcome. Budget stops by leaving the `async for`. | research R1 (`ClaudeSDKClient` async context manager disconnects) |
| D17 | `SIGTERM`/`SIGINT` use `loop.add_signal_handler`. Windows is out of scope for v1 (macOS/Linux cron targets). | research R3 |
| D18 | `fork_session` is synchronous file work; it is called inside the fork task without a thread (no threads in the host). | research R1; `.claude/rules/simple-code.md` (no concurrency primitives without a reason) |
| D19 | Pins: `claude-agent-sdk==0.2.189` (needs ≥ 0.2.177 for `on_failure`), test extra `pytest==9.2.0`. No `pytest-asyncio`: tests call `asyncio.run()`. | PyPI 2026-11-28 (research "Versions checked") |
| D20 | Event text cut to 8 192 characters + `…[truncated]`; a tool input whose JSON is over 32 768 bytes becomes `{"truncated":true,"bytes":<n>}` in the event (the gate still gets the full input). | S07 open question (64 KiB event data); S09 §4.1 (8 MiB) |
| D21 | The SDK is reached only through `AgentSdk`/`AgentSession` protocols (§4.3). `sdk_loader.py` is the one bridge: it builds `ClaudeAgentOptions`, wraps gate callbacks into `PermissionResultAllow`/`PermissionResultDeny` and hook dicts, and turns SDK message objects into plain dicts (§4.7 shapes). Tests inject a fake. | decisions.md D07 (SDK-backed clients load lazily); 05-architecture.md §4 (SDK stubbed in conformance) |
| D22 | `__main__.py` checks the version with syntax valid on old Pythons before importing anything else. | R24; research R1 (`requires_python >= 3.10` for the SDK) |
| D23 | Host-to-Forge request ids are integers from 1. | S09 §4.1 |

## 4. Contracts

### 4.1 Package layout (`sidecars/python/`)
```
sidecars/python/
  pyproject.toml   README.md   .gitignore (.venv/ __pycache__/ *.egg-info/ .pytest_cache/)
  forge_sidecar/__init__.py          package doc only
  forge_sidecar/__main__.py          version check, then `from forge_sidecar.main import main; sys.exit(main())`
  forge_sidecar/version_check.py     is_supported_python(version_info) -> bool (old-Python-safe syntax)
  forge_sidecar/main.py              stdio guard, logger, SDK load, event loop, signals, returns exit code
  forge_sidecar/json_rpc.py          error-code constants, parse_frame(), frame builders
  forge_sidecar/line_transport.py    LineSplitter, FrameWriter
  forge_sidecar/stdio_guard.py       install_stdio_guard() -> int (private stdout fd)
  forge_sidecar/logger.py            create_logger(level_name, stream) -> logging.Logger
  forge_sidecar/protocol_types.py    TypedDicts of §4.4
  forge_sidecar/request_validation.py validate_hello_params / validate_agent_run_params / validate_fork_params / validate_abort_params
  forge_sidecar/capabilities.py      Capability, PROTOCOL_METHODS, registered_capabilities(), announced_methods()
  forge_sidecar/host_services.py     HostServices dataclass passed to every capability handler
  forge_sidecar/agent_handlers.py    handle_agent_run, handle_agent_fork, handle_agent_abort
  forge_sidecar/sdk_types.py         TypedDicts of the plain message dicts the bridge produces
  forge_sidecar/sdk_loader.py        load_agent_sdk(): the only claude_agent_sdk import; the bridge
  forge_sidecar/options_mapper.py    to_query_options(params, gate, logger) -> QueryOptions
  forge_sidecar/event_mapper.py      to_forge_events(message, run_id, clock) -> list[ForgeEvent]
  forge_sidecar/result_mapper.py     to_agent_run_result(result_message, run_state) -> AgentRunResult
  forge_sidecar/usage_tracker.py     UsageTracker
  forge_sidecar/tool_gate.py         ToolGate, read_gate_decision()
  forge_sidecar/agent_runner.py      run_agent(params, dependencies) -> RunOutcome
  forge_sidecar/sidecar_host.py      SidecarHost: dispatch, runs, outgoing requests, shutdown
  tests/fakes/__init__.py  fake_sdk.py  fake_core_sdk.py  fake_clock.py  memory_streams.py
  tests/test_*.py                    pytest suites (§7)
```

`pyproject.toml` (exact):
```toml
[build-system]
requires = ["setuptools>=69"]
build-backend = "setuptools.build_meta"

[project]
name = "forge-sidecar"
version = "0.1.0"
requires-python = ">=3.11"
dependencies = ["claude-agent-sdk==0.2.189"]

[project.optional-dependencies]
test = ["pytest==9.2.0"]

[project.scripts]
forge-sidecar = "forge_sidecar.main:main"

[tool.setuptools]
packages = ["forge_sidecar"]

[tool.pytest.ini_options]
testpaths = ["tests"]
pythonpath = ["."]
```

### 4.2 Launch
Command (for S17's factory): `<python> -m forge_sidecar`, working directory `<FORGE_SIDECAR_HOME>/python`, where
`<python>` is `<FORGE_SIDECAR_HOME>/python/.venv/bin/python` when it exists, else `python3` (Q05). No arguments.
The host reads only `FORGE_LOG_LEVEL`. Exit codes: `0` after shutdown, EOF, signal or broken pipe; `1` on an old
Python (R24) or an exception during start-up (exception type logged on stderr).

### 4.3 Module contracts (Python)
```python
# json_rpc.py
ERROR_CODE_PARSE = -32700; ERROR_CODE_INVALID_REQUEST = -32600; ERROR_CODE_METHOD_NOT_FOUND = -32601
ERROR_CODE_INVALID_PARAMS = -32602; ERROR_CODE_INTERNAL = -32603; ERROR_CODE_CAPABILITY_NOT_SUPPORTED = -32001
ERROR_CODE_RUN_ABORTED = -32002; ERROR_CODE_UPSTREAM_SDK = -32003; ERROR_CODE_BUDGET_EXCEEDED = -32004

@dataclass(frozen=True)
class RpcError:
    code: int
    message: str
    data: object | None = None

@dataclass(frozen=True)
class IncomingFrame:
    kind: str                    # "request" | "notification" | "response" | "invalid"
    request_id: str | int | None
    method: str = ""
    params: dict | None = None
    result: object | None = None
    error: RpcError | None = None  # for "response" with error, and for "invalid" (code + message)

def parse_frame(line: str) -> IncomingFrame: ...
def result_frame(request_id: str | int, result: object) -> dict: ...
def error_frame(request_id: str | int | None, error: RpcError) -> dict: ...
def request_frame(request_id: int, method: str, params: dict) -> dict: ...
def notification_frame(method: str, params: dict) -> dict: ...

# line_transport.py
MAX_LINE_BYTES = 8 * 1024 * 1024
class LineSplitter:
    """Turns byte chunks into complete lines; reports lines over MAX_LINE_BYTES once each."""
    def push(self, chunk: bytes) -> list[LineItem]: ...   # LineItem = ("line", bytes) | ("too_long", b"")
    def finish(self) -> list[LineItem]: ...                # the last line without "\n", if any
class FrameWriter:
    def __init__(self, stream_writer: asyncio.StreamWriter) -> None: ...
    async def send(self, frame: dict) -> None: ...         # write + drain; raises BrokenPipeError upward
    async def close(self) -> None: ...

# stdio_guard.py
def install_stdio_guard() -> int: ...  # returns the private fd that still points at the real stdout

# capabilities.py
CapabilityHandler = Callable[[HostServices, dict], Awaitable[dict]]
@dataclass(frozen=True)
class Capability:
    method: str
    needs_agent_sdk: bool
    handler: CapabilityHandler
    runs_as_task: bool             # True: agent.run, agent.fork; False: agent.abort
PROTOCOL_METHODS = ("agent.run", "agent.fork", "agent.abort", "text.extract")
def registered_capabilities() -> list[Capability]: ...
    # S16: [Capability("agent.run", True, handle_agent_run, True),
    #       Capability("agent.fork", True, handle_agent_fork, True),
    #       Capability("agent.abort", True, handle_agent_abort, False)]
    # S31 appends: Capability("text.extract", False, handle_text_extract, True)
def announced_methods(agent_sdk_loaded: bool) -> list[str]: ...

# host_services.py
@dataclass
class HostServices:
    agent_sdk: AgentSdk | None
    clock: Callable[[], datetime]
    logger: logging.Logger
    ask_forge: Callable[[str, dict], Awaitable[object]]     # raises GateRequestFailed on an error answer
    send_notification: Callable[[str, dict], Awaitable[None]]
    running_runs: dict[str, RunHandle]                       # run_id → task + abort reason
    gate_timeout_seconds: float = 5.0
    shutdown_wait_seconds: float = 1.0

# sdk_loader.py
class AgentSession(Protocol):
    async def __aenter__(self) -> "AgentSession": ...
    async def __aexit__(self, *exception_info) -> None: ...
    async def send_prompt(self, prompt: str) -> None: ...          # ClaudeSDKClient.query(prompt)
    def receive_response(self) -> AsyncIterator[dict]: ...         # plain dicts, §4.7 shapes
class AgentSdk(Protocol):
    version: str
    def open_session(self, options: QueryOptions) -> AgentSession: ...
    def fork_session(self, session_id: str, directory: str | None) -> str: ...  # new session id
@dataclass(frozen=True)
class AgentSdkLoad:
    agent_sdk: AgentSdk | None
    reason: str                    # "" when loaded
def load_agent_sdk() -> AgentSdkLoad: ...

# options_mapper.py
@dataclass(frozen=True)
class QueryOptions:
    tools: list[str]; system_prompt: str | None; model: str; max_turns: int | None
    output_schema: dict | None; resume: str | None; cwd: str | None
    pre_tool_use_hook: Callable[[dict, str | None], Awaitable[GateDecision]]
    can_use_tool: Callable[[str, dict, str], Awaitable[GateDecision]]
    on_sdk_stderr: Callable[[str], None]
def to_query_options(params: AgentRunParams, gate: ToolGate, logger: logging.Logger) -> QueryOptions: ...

# tool_gate.py
@dataclass(frozen=True)
class GateDecision:
    allow: bool; capture: bool; rule: str; reason: str
def read_gate_decision(answer: object) -> GateDecision | None: ...  # None = malformed
class ToolGate:
    def __init__(self, services: HostServices, run_id: str, phase: str, profile_name: str,
                 emit_event: Callable[[str, dict], Awaitable[None]]) -> None: ...
    async def decide(self, tool_name: str, tool_input: object, tool_use_id: str) -> GateDecision: ...  # never raises
    def deny_pending(self, reason: str) -> None: ...

# usage_tracker.py
class UsageTracker:
    def __init__(self, token_budget: int | None) -> None: ...      # None = no host budget
    def add_assistant_message(self, message: dict) -> None: ...   # counts each message_id once
    def used_tokens(self) -> int: ...
    def is_over_budget(self) -> bool: ...                          # False when token_budget is None, else used_tokens() > token_budget

# agent_runner.py
@dataclass(frozen=True)
class RunOutcome:
    result: AgentRunResult
    error: RpcError | None         # None ⇒ answer with result
async def run_agent(params: AgentRunParams, services: HostServices, handle: RunHandle) -> RunOutcome: ...  # never raises

# sidecar_host.py
class SidecarHost:
    def __init__(self, services_factory: Callable[["SidecarHost"], HostServices],
                 sdk_load: AgentSdkLoad, writer: FrameWriter, logger: logging.Logger) -> None: ...
    async def handle_line(self, line: bytes) -> None: ...
    async def handle_line_too_long(self) -> None: ...
    async def handle_end(self) -> int: ...      # EOF, signal, broken pipe → 0
    def wants_to_stop(self) -> bool: ...        # True after shutdown answered
```
Abort reasons stored on `RunHandle.abort_reason`: `"aborted"` (agent.abort), `"shutdown"` (R22/R23), `"budget"`
(R19). `"budget"` → stop reason `budget`; the others → `aborted`. Gate deny reasons: `run aborted` or
`sidecar shutting down`.

The bridge (`sdk_loader.py`, names from https://code.claude.com/docs/en/agent-sdk/python):
`open_session` builds `ClaudeAgentOptions(tools=…, system_prompt=…, model=…, max_turns=…, output_format={"type": "json_schema", "schema": …} (only when set), resume=… (only when set), cwd=…, permission_mode="default", setting_sources=[], can_use_tool=<wrapper>, hooks={"PreToolUse": [HookMatcher(matcher=None, hooks=[<wrapper>], timeout=10, on_failure="block")]}, stderr=…)` and a `ClaudeSDKClient(options)`.
The `can_use_tool` wrapper returns `PermissionResultAllow(updated_input=tool_input)` or `PermissionResultDeny(message=reason)`; it reads `context.tool_use_id`.
The hook wrapper returns `{"hookSpecificOutput": {"hookEventName": "PreToolUse", "permissionDecision": "allow" | "deny", "permissionDecisionReason": reason}}`.
`receive_response` converts `SystemMessage`, `AssistantMessage`, `UserMessage`, `ResultMessage` to dicts (§4.7) and skips other types; a `ResultError` raised before any result becomes a result dict `{type: "result", subtype, is_error: True, session_id}` (R15).
`fork_session(session_id, directory=directory).session_id`. `version` from `importlib.metadata.version("claude-agent-sdk")`.

### 4.4 Wire types (`protocol_types.py`, S09 §4.2) and validation
Same wire shapes as S09 §4.2: `HelloParams{forge_version, protocol_version}`; `HelloResult{protocol_version: 1,
language: "python", sdk_version, capabilities}`; `AgentRunParams{run_id, phase, profile_name, prompt, model` (required, S09 §4.2 bold)`, system_prompt?,
allowed_tools?, write_allowlist?, max_turns?, token_budget?, output_schema_json?, resume_session_id?,
working_directory?}`; `AgentRunResult{session_id, final_text, structured_output_json?, usage{model, input_tokens,
output_tokens, cache_read_tokens, cache_write_tokens, cost_usd}, stop_reason}`; `ForgeEvent{at, run_id, type, data,
schema_version: 1}`; `ToolCallRequestParams{run_id, phase, profile_name, tool_name, input_json}`.
`at` is `clock().astimezone(timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")`, e.g. `2026-11-28T09:00:00.000Z`.

`agent.run` validation (R10), first failure wins, in this order (booleans are never accepted as integers):

| field | rule | message |
|---|---|---|
| `run_id` | str, not blank, ≤ 128 chars | `invalid params: run_id must be a non-blank string of at most 128 characters` |
| `phase`, `profile_name`, `model`, `prompt` | str, not blank | `invalid params: <field> must be a non-blank string` |
| `system_prompt` | str when present (default `""`) | `invalid params: system_prompt must be a string` |
| `allowed_tools` | list of str in the D04 list, no duplicates (default `[]`) | `invalid params: allowed_tools has unsupported tool "<name>"` / `… has duplicate tool "<name>"` |
| `write_allowlist` | list of str (default `[]`); the S08 gate enforces it | `invalid params: write_allowlist must be an array of strings` |
| `max_turns`, `token_budget` | absent, or int > 0 (not bool). Absent: `max_turns` not set / no host token budget (S09 marks both optional; S17 omits them when 0) | `invalid params: <field> must be an integer greater than 0` |
| `output_schema_json` | absent, `None` or dict | `invalid params: output_schema_json must be a JSON object` |
| `resume_session_id` | absent, `""` or matches `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` | `invalid params: resume_session_id is not a valid session id` |
| `working_directory` | absent, `""`, or an absolute path str (`os.path.isabs`). Absent or `""`: `cwd` not set (S09 marks it optional; S17 always sends an absolute one) | `invalid params: working_directory must be an absolute path` |

Example request line:
```json
{"jsonrpc":"2.0","id":2,"method":"agent.run","params":{"run_id":"run-20261128T090000-a1b2c3","phase":"build","profile_name":"builder","system_prompt":"You build Forge workflows.","prompt":"Write src/nodes/draft_post/body.ts","model":"claude-opus-5-5","allowed_tools":["Read","Write"],"write_allowlist":["src/**"],"max_turns":60,"token_budget":300000,"working_directory":"/home/a/project"}}
```

### 4.5 Capability registry
`announced_methods(True)` = `["agent.run", "agent.fork", "agent.abort"]`; `announced_methods(False)` = `[]` (until S31
adds `text.extract`, which needs no SDK). Dispatch order: hello / shutdown (built in) → announced registry entry →
in `PROTOCOL_METHODS` but not announced → -32001 → else -32601. A capability is listed only when its transcripts
pass in this suite (S09 §4.1); S31's spec adds `text.extract` transcripts' replay to T24's set by adding the entry.

### 4.6 Option mapping (`to_query_options` → bridge → `ClaudeAgentOptions`)
| `ClaudeAgentOptions` field | value |
|---|---|
| `tools` | `allowed_tools` (D02) |
| `allowed_tools` | never set |
| `system_prompt` | `system_prompt`, or not set when `""` |
| `model` | `model` |
| `max_turns` | `max_turns` only when present |
| `output_format` | `{"type": "json_schema", "schema": output_schema_json}` only when present |
| `resume` | `resume_session_id` only when non-empty |
| `cwd` | `working_directory` only when non-empty |
| `permission_mode` | `"default"` |
| `setting_sources` | `[]` |
| `hooks` | `{"PreToolUse": [HookMatcher(matcher=None, hooks=[gate hook], timeout=10, on_failure="block")]}` |
| `can_use_tool` | gate back-stop |
| `stderr` | `lambda data: logger.debug("sdk stderr bytes=%d", len(data))` (content not logged, R26) |
The prompt is sent with `ClaudeSDKClient.query(prompt)`.

### 4.7 SDK message dicts → Forge events
| bridge dict (from the SDK class) | events (S07 §4.3 payloads) |
|---|---|
| `{"type": "system", "subtype": "init", "session_id", "model"}` (from `SystemMessage.data`) | none; run remembers session id and model |
| `{"type": "assistant", "message_id", "usage", "content": [blocks]}` (`AssistantMessage`) | per block in order: `{"type":"text","text"}` → `assistant_text {text}`; `{"type":"tool_use","id","name","input"}` → `tool_call {tool_use_id, tool_name, input}`; thinking → none; `usage` → `UsageTracker` |
| `{"type": "user", "content": [blocks]}` (`UserMessage`) with `{"type":"tool_result","tool_use_id","content","is_error"}` | `tool_result {tool_use_id, is_error (None → false), text}`; `text` = the str content, or text parts joined with `\n`, non-text parts as `[<type>]` |
| `{"type": "result", "subtype", "is_error", "num_turns", "session_id", "total_cost_usd", "usage", "result", "structured_output"}` (`ResultMessage`) | none (§4.8) |
| anything else | none (debug log by type) |
| exception (R16) | `error {message, code: "upstream_sdk_error"}` |
| gate decision | `gate_decision {tool_name, decision, reason}` |

### 4.8 Result mapping (`to_agent_run_result`, S07 §4.1 table)
| `ResultMessage` | `AgentRunResult` |
|---|---|
| `session_id`, else init session id, else `resume_session_id`, else `""` | `session_id` |
| `result` when subtype `success` and `is_error` is not true, else `""` | `final_text` |
| `structured_output` when not `None` | `structured_output_json` (key omitted otherwise) |
| `usage["input_tokens"]` / `["output_tokens"]` / `["cache_read_input_tokens"]` / `["cache_creation_input_tokens"]` (missing → 0) | `usage.input_tokens` / `output_tokens` / `cache_read_tokens` / `cache_write_tokens` |
| `total_cost_usd` (`None`, NaN or infinite → 0.0) | `usage.cost_usd` |
| init `model`, else `model` param | `usage.model` |
| subtype per D09; `RunHandle.abort_reason` overrides | `stop_reason` |
Budget (D10): `UsageTracker` adds `input_tokens + output_tokens` of each assistant message the first time its
`message_id` is seen; after each assistant message the runner checks `is_over_budget()`.

### 4.9 Gate flow (`ToolGate.decide`)
Cached decision for `tool_use_id` → return it. Else `ask_forge("gate.decide_tool_call", params)` inside
`asyncio.wait_for(…, gate_timeout_seconds)`, racing the run's abort; `read_gate_decision`; cache; emit
`gate_decision`. Host-written deny reasons (rule `sidecar_fail_closed`): `gate timeout after 5s`,
`gate error <code>: <message>`, `gate answer malformed`, `run aborted`, `sidecar shutting down`.
Capture stub (deny message): `Forge captured this call instead of running it (<reason>). The effect is recorded for review; continue without it.`
`gate_decision.decision` = `capture` | `allow` | `deny`.
Example gate request line: `{"jsonrpc":"2.0","id":1,"method":"gate.decide_tool_call","params":{"run_id":"run-20261128T090000-a1b2c3","phase":"build","profile_name":"builder","tool_name":"Write","input_json":{"file_path":".forge/judge/x","content":"y"}}}`

### 4.10 Errors
All are answered on stdout as JSON-RPC errors (codes from S09 §4.3).

| situation | code | message |
|---|---|---|
| bad JSON, bad UTF-8, line too long | -32700 | `parse error` / `line too long` |
| not a request object, batch, before hello | -32600 | `invalid request` / `sidecar.hello must be first` |
| unknown method | -32601 | `method not found: <method>` |
| bad params | -32602 | §4.4 table |
| handler crash | -32603 | `internal error` |
| capability not announced | -32001 | `capability not supported: <method>` |
| run aborted | -32002 | `run aborted` (data = result) |
| SDK failure / `error` stop | -32003 | `upstream SDK error: <exception type>: <message>` (data = result) |
| token budget | -32004 | `token budget exceeded: <used> > <budget>` (data = result) |

## 5. Changes in build order
All files are new, all under `sidecars/python/`. Code follows `.claude/rules/simple-code.md` (full-word names,
≤ 40-line functions, ≤ 2 nesting levels, early returns, a docstring on every public function and class).

1. `pyproject.toml`, `.gitignore`, `README.md` (venv set-up, `pip install -e '.[test]'`, how to run and test).
2. `forge_sidecar/__init__.py`, `version_check.py`, `__main__.py` + `tests/test_version_check.py`.
3. `json_rpc.py`, `protocol_types.py` + `tests/test_json_rpc.py`.
4. `line_transport.py`, `stdio_guard.py`, `logger.py` + tests; `tests/fakes/memory_streams.py`, `fake_clock.py`.
5. `request_validation.py` + test.
6. `sdk_types.py`, `sdk_loader.py`.
7. `options_mapper.py`, `event_mapper.py`, `result_mapper.py`, `usage_tracker.py` + tests.
8. `tool_gate.py` + test.
9. `host_services.py`, `agent_runner.py` + test with `tests/fakes/fake_sdk.py`.
10. `agent_handlers.py`, `capabilities.py`, `sidecar_host.py` + host tests.
11. `tests/fakes/fake_core_sdk.py` + `tests/test_conformance_replay.py`.
12. `main.py` + `tests/test_process.py`.
13. `docs/features/002-forge-v1/built/S16-agent-sidecar-python.md`.

## 6. Edge cases
| id | case | expected |
|---|---|---|
| E01 | line `{not json` | `{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"parse error"}}`; keeps serving |
| E02 | line of bytes `\xff\xfe` | -32700 `parse error` |
| E03 | batch array | -32600, `id: null` |
| E04 | `{"jsonrpc":"1.0","id":4,"method":"x"}` / `params: [1]` | -32600 (`id: 4`) |
| E05 | `agent.run` before hello | -32600 `sidecar.hello must be first` |
| E06 | hello with `protocol_version: true` | -32602 `invalid params: protocol_version must be an integer` |
| E07 | `text.extract` before S31 | -32001 `capability not supported: text.extract` |
| E08 | `agent.dance` | -32601 `method not found: agent.dance` |
| E09 | notification from Forge | nothing written |
| E10 | `claude_agent_sdk` not installed | capabilities `[]`, `sdk_version` `""`, warn log; `agent.run` -32001 |
| E11 | 9 MiB line then hello | -32700 `line too long`, then hello answered |
| E12 | `\r\n` endings, blank lines | handled as R01 |
| E13 | prompt with emoji and U+2028 | passed unchanged; frames one line each (`ensure_ascii=False` keeps them as UTF-8) |
| E14 | `max_turns: true`, `max_turns: 0`, `token_budget: -1`, blank `run_id` | -32602 for the first bad field. A request with only the five required fields (S09 transcript 02 shape) is valid: no `max_turns`, no `cwd`, no host budget, `tools=[]` |
| E15 | `allowed_tools: ["Bash"]`, `["Agent"]`, `["Read","Read"]` | -32602; no session opened |
| E16 | `output_schema_json: "x"`, `resume_session_id: "../state"`, `working_directory: "rel"` | -32602 each |
| E17 | unknown field `extra` | ignored |
| E18 | duplicate running `run_id` | -32602; first run unaffected |
| E19 | `CLINotFoundError` when the session opens | `error` event; -32003 `upstream SDK error: CLINotFoundError: …`; data `stop_reason: error` |
| E20 | `ResultError(subtype="error_max_turns", session_id="sess-1")` before any result | result `stop_reason: max_turns`, `session_id: sess-1` (R15) |
| E21 | result `error_during_execution`, then `ProcessError` | -32003 with the mapped result; the raise only logged |
| E22 | `success` with `is_error: True` | `stop_reason: error`, `final_text: ""`, -32003 |
| E23 | `error_max_structured_output_retries` | `stop_reason: error`, -32003 |
| E24 | response ends with no result | -32003 `upstream SDK error: RuntimeError: SDK ended without a result` |
| E25 | two assistant messages with the same `message_id` | tokens counted once |
| E26 | over budget mid-run | client closed; -32004 `token budget exceeded: <used> > <budget>`; data `stop_reason: budget` |
| E27 | gate answer after 5 s | denied `gate timeout after 5s`; late answer dropped |
| E28 | gate error -32603 | denied `gate error -32603: …` |
| E29 | gate `{"allow": 1}` or `{"allow": true, "capture": true}` | denied `gate answer malformed` (1 is not a bool) |
| E30 | gate capture | denied with the stub; `gate_decision` `capture` |
| E31 | hook and `can_use_tool` both fire for one `tool_use_id` | Forge asked once |
| E32 | `agent.abort` while a gate ask waits | ask denied `run aborted`; `{aborted:true}`; run -32002 |
| E33 | `agent.abort` unknown run or twice | `{aborted:false}` |
| E34 | `fork_session` raises `FileNotFoundError` / `ValueError` | -32003 `upstream SDK error: FileNotFoundError: …` |
| E35 | stdin EOF mid-run | run aborted, -32002 written, `main()` returns 0 |
| E36 | shutdown with a run that ignores cancel for 1 s | `{}` after 1 s, exit 0 |
| E37 | stdout reader gone (`BrokenPipeError`) | runs aborted, no traceback, exit 0 |
| E38 | a library calls `print("hi")` or `os.write(1, b"hi\n")` | `hi` on stderr; stdout frames only |
| E39 | tool_result with an image part | `text` contains `[image]` |
| E40 | 20 000-character assistant text | 8 192 characters + `…[truncated]` |
| E41 | 40 000-byte tool input | event input `{"truncated":true,"bytes":40000}`; gate gets the full input |
| E42 | response with an unknown id | dropped, debug log |
| E43 | `FORGE_LOG_LEVEL=verbose` | `warn` |
| E44 | Python 3.10 | stderr message, exit 1, empty stdout |
| E45 | `total_cost_usd` is `None` | `cost_usd: 0.0` |

## 7. Test plan (TDD order)
pytest only, no plugins: async code is tested with `asyncio.run()` inside plain test functions. Host tests use
`tests/fakes/memory_streams.py` (an in-memory `FrameWriter` target), `fake_clock.fixed_clock()` returning
2026-11-28 09:00:00 UTC (same instant as `internal/testutil` `FixedTime`) and `FakeAgentSdk`; gate and shutdown waits
are injected small through `HostServices`. Table-driven tests use `pytest.mark.parametrize`. No network, no SDK.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R24 | unit | test_is_supported_python_accepts_3_11_and_later | sidecars/python/tests/test_version_check.py | parametrize (3,10,14) false (E44), (3,11,0) true, (3,14,6) true |
| T02 | R05 | unit | test_parse_frame_classifies_every_frame_kind | sidecars/python/tests/test_json_rpc.py | E01, E03, E04, request, notification, response result/error |
| T03 | R01, R04 | unit | test_line_splitter_splits_chunks_strips_cr_and_skips_long_lines | sidecars/python/tests/test_line_transport.py | split frame over 3 chunks, multi-byte UTF-8 split, E11, E12, `finish()` |
| T04 | R03 | unit | test_frame_writer_writes_compact_frames_in_order_and_drains | sidecars/python/tests/test_line_transport.py | real `os.pipe()` pair inside `asyncio.run`; 1 000 frames read back in order; no raw newline inside a frame (E13) |
| T05 | R02 | process | test_stdio_guard_sends_print_and_fd1_writes_to_stderr | sidecars/python/tests/test_stdio_guard.py | child `python -c` calls the guard, `print`, `os.write(1, …)`, then writes a frame to the private fd (E38) |
| T06 | R26 | unit | test_create_logger_uses_level_and_defaults_to_warn | sidecars/python/tests/test_logger.py | parametrize debug/info/warn/error/None/`verbose` (E43) |
| T07 | R06, R07 | unit | test_host_answers_hello_first_and_refuses_methods_before_it | sidecars/python/tests/test_sidecar_host_dispatch.py | E05, E06; hello result with fake version `0.2.189` and three capabilities |
| T08 | R07, R08, R25, R29 | unit | test_host_without_sdk_announces_no_agent_capabilities | sidecars/python/tests/test_sidecar_host_dispatch.py | `AgentSdkLoad(None, "No module named claude_agent_sdk")`: E10, E07 |
| T09 | R08, R09 | unit | test_host_rejects_unknown_methods_ignores_notifications_and_reports_crashes | sidecars/python/tests/test_sidecar_host_dispatch.py | E08, E09; a fake SDK whose `version` property raises → -32603, no traceback on stdout, next request served |
| T10 | R29 | unit | test_registry_lists_agent_capabilities_in_order | sidecars/python/tests/test_capabilities.py | `announced_methods(True/False)`; every entry's method is in `PROTOCOL_METHODS`; no duplicates |
| T11 | R10 | unit | test_validate_agent_run_params_rejects_each_bad_field | sidecars/python/tests/test_request_validation.py | parametrize E14–E17 + one full valid request + one with only the five required fields |
| T12 | R12 | unit | test_to_query_options_maps_request_and_never_preapproves_tools | sidecars/python/tests/test_options_mapper.py | every §4.6 row through `QueryOptions`; no `output_schema`/`resume` when absent |
| T13 | R12, R25 | unit | test_sdk_bridge_builds_claude_agent_options | sidecars/python/tests/test_sdk_loader.py | `pytest.importorskip("claude_agent_sdk")` (reported as skipped, never as passed, when absent): `allowed_tools` empty, `permission_mode == "default"`, `setting_sources == []`, one PreToolUse `HookMatcher` with `on_failure == "block"`; `load_agent_sdk()` returns a reason when the import fails (monkeypatched `sys.modules`) |
| T14 | R13 | unit | test_to_forge_events_maps_assistant_user_and_other_messages | sidecars/python/tests/test_event_mapper.py | text, tool_use, thinking, tool_result str/parts (E39), unknown; E40, E41; `at` fixed |
| T15 | R14 | unit | test_to_agent_run_result_maps_every_subtype | sidecars/python/tests/test_result_mapper.py | 5 subtypes, E22, E45, abort override, S07 table |
| T16 | R19 | unit | test_usage_tracker_counts_each_message_once | sidecars/python/tests/test_usage_tracker.py | E25; budget 100: 60 + 60 over |
| T17 | R17 | unit | test_tool_gate_allows_only_on_valid_allow_and_asks_once | sidecars/python/tests/test_tool_gate.py | params equal the §4.9 example; E31 |
| T18 | R18 | unit | test_tool_gate_denies_on_timeout_error_malformed_abort_and_capture | sidecars/python/tests/test_tool_gate.py | parametrize E27–E30, E32; one `gate_decision` each |
| T19 | R13, R14 | unit | test_run_agent_streams_events_then_returns_completed_result | sidecars/python/tests/test_agent_runner.py | init, text, tool_use, gate allow, tool_result, success; order; no `run_started`/`usage`/`run_finished` |
| T20 | R15, R16 | unit | test_run_agent_maps_sdk_failures_and_keeps_result_before_trailing_raise | sidecars/python/tests/test_agent_runner.py | E19, E20, E21, E23, E24 |
| T21 | R19 | unit | test_run_agent_stops_a_run_over_its_token_budget | sidecars/python/tests/test_agent_runner.py | E26; fake session's `__aexit__` called |
| T22 | R11, R20 | unit | test_host_aborts_a_running_run_and_refuses_duplicate_run_ids | sidecars/python/tests/test_sidecar_host_runs.py | E18, E32, E33; blank `run_id` → -32602; abort answer before run's -32002 |
| T23 | R21 | unit | test_host_forks_a_session_through_the_sdk | sidecars/python/tests/test_sidecar_host_runs.py | `fork_session("sess-1", "/w")` → `{session_id: "sess-2"}`; blank → -32602; E34 |
| T24 | R27 | conformance | test_conformance_transcripts_replay_exactly | sidecars/python/tests/test_conformance_replay.py | parametrize over `../protocol/conformance/*.json`; `fake_core` → `FakeAgentSdk` (events → message dicts, `tool_calls` → gate hook calls in order, `result` → result dict, `error` → raise); `$any_*` placeholders; no extra keys in `result`; `01`–`08` pass; a transcript whose capabilities are not announced is reported as skipped by name |
| T25 | R22 | unit | test_host_shuts_down_after_aborting_runs | sidecars/python/tests/test_sidecar_host_lifecycle.py | `{}` last frame, `wants_to_stop()`, exit 0; E36 |
| T26 | R23 | unit | test_host_aborts_runs_on_end_and_broken_pipe | sidecars/python/tests/test_sidecar_host_lifecycle.py | E35, E37; pending gate ask denied `sidecar shutting down` |
| T27 | R28 | unit | test_host_drops_answers_to_unknown_requests | sidecars/python/tests/test_sidecar_host_runs.py | E42; late gate answer dropped |
| T28 | R02, R07, R22, R24 | process | test_real_sidecar_answers_hello_and_shutdown_with_only_frames | sidecars/python/tests/test_process.py | `subprocess.Popen([sys.executable, "-m", "forge_sidecar"])`: hello, `{not json`, shutdown; every stdout line parses; `agent.run` announced iff `importlib.util.find_spec("claude_agent_sdk")`; exit 0 within 2 s |
| T29 | R23 | process | test_real_sidecar_exits_zero_when_stdin_closes | sidecars/python/tests/test_process.py | hello, close stdin → exit 0; SIGTERM variant → exit 0 |
| T30 | R27 | e2e (handed to wire-wave-2, S20) | Go starts the real Python host through S09's client with `FORGE_CORE=sidecar-py`, runs hello and shutdown; prints `NOT RUN (python missing)` when Python ≥ 3.11 is absent | tests/e2e/wave_02_e2e_test.go | the Go client and the Python host agree |

## 8. Out of scope
- `text.extract` (S31 adds `text_extract*.py` and one `capabilities.py` entry), the Go client (S09), `NewSidecarCoreAdapter` and the `FORGE_CORE` factory (S17), gate rules (S08), redaction (S13).
- `make test-sidecars` (S02 owns the Makefile): it must run `python3 -m pytest` in `sidecars/python` and print `NOT RUN (python missing)`, `NOT RUN (python < 3.11)` or `NOT RUN (pytest missing)`.
- Creating the venv / installing `claude-agent-sdk` on a user's machine (install docs, release spec).
- Wiring (S17 / S20): `sidecar.ProcessSpec{Language: "python", Command: [<python>, "-m", "forge_sidecar"], WorkingDirectory: "<home>/python"}` with `<python>` as §4.2; fill `phase` in `agent.run`; add `run_started`, `usage`, `run_finished` (D11); map -32002/-32003/-32004 `data` to stop reasons.
- Windows support, threads, streaming input beyond one prompt, MCP servers, subagents, `AskUserQuestion`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | `num_turns` (S07 `AgentRunResult.NumTurns`) is not in S09's result schema. | Not sent; added from `ResultMessage.num_turns` when S09's schema gains it. |
| Q02 | `success` with `is_error: True` is not in S07's table. | `error` (fail closed). |
| Q03 | What counts toward `token_budget`? | Deduplicated input + output tokens; cache tokens not counted. |
| Q04 | Exit code after SIGTERM / broken pipe. | 0 (Forge caused it). |
| Q05 | Which interpreter S17 starts. | `<home>/python/.venv/bin/python` if it exists, else `python3`. |
| Q06 | Should the host enforce `write_allowlist`? | No; the S08 gate is the authority. |
| Q07 | `schema_version` on events (S07 has it, S09's example has not). | Sent as 1 (S09 allows extra keys outside `result`). |

## 10. Verification
```bash
cd sidecars/python && python3 --version                 # >= 3.11
cd sidecars/python && python3 -m pytest -q              # T13 reported as skipped without the SDK (NOT RUN, not passed)
cd sidecars/python && python3 -m venv .venv && .venv/bin/pip install -e '.[test]' && .venv/bin/python -m pytest -q   # needs network
make test-sidecars
make verify
```

## 11. Research notes
Details are in `.work/S16/research.md`.
- `ClaudeSDKClient` for interrupts and `can_use_tool` → D01, D16.
- `tools` restricts, `allowed_tools` auto-approves; PreToolUse hook with `on_failure="block"` → D02, D03.
- StreamReader 64 KiB default limit → own `LineSplitter` with the S09 8 MiB cap (D13, D14).
- fd-level stdout guard (`os.dup`/`os.dup2`) → D12, R02.
- `pytest-asyncio` rejected; `asyncio.run()` in plain tests → D19.
