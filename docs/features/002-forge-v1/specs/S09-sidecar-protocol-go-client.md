# S09 · Sidecar protocol and Go client

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 1 · **Depends on:** S02
- **Requirements covered:** REQ-C03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge is a Go binary, but its agent core (the Claude Agent SDK) and some helpers (text extraction) live in
TypeScript and Python (03-answers.json Q02, decisions.md D02). Nothing connects the two today: there is no
`internal/sidecar` package and no `sidecars/` folder (`.work/S09/findings.md` "Build and tests"). Every agent phase
(S17 onward) needs one safe way to start a sidecar, call it, receive its events, answer its tool-gate questions and
stop it, and both hosts (S15 TypeScript, S16 Python) need one written protocol and recorded transcripts to prove
they speak it (05-architecture.md §4, PRD §5.1 CoreAdapter rule).

This spec writes the language-neutral protocol in `sidecars/protocol/` (JSON Schemas, error codes, conformance
transcripts) and the generic Go client in `internal/sidecar/` that knows nothing about agents or claims
(05-architecture.md §2), plus `internal/config/sidecar_config.go` and the sidecar errors.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL publish in `sidecars/protocol/` one JSON Schema (draft 2020-12) for the params and the result of every method of 06-contracts.md §6, an envelope schema, `error_codes.json`, a README with the rules of §4.1, and the conformance transcripts of §4.6 in the format of §4.5. |
| R02 | WHEN `Start` is called with a valid `ProcessSpec` THE SYSTEM SHALL start the command (in its own process group on Unix), send `sidecar.hello` with `forge_version` and `protocol_version: 1`, and return a `Client` once a valid hello result arrives within `HandshakeTimeout`. |
| R03 | IF the `ProcessSpec` has an unknown language, an empty or blank command, a working directory that is not a folder, or a negative duration or size THEN `Start` SHALL return `ErrInvalidInput` (exit 2) naming the field and start nothing. |
| R04 | IF the command cannot be started, exits before answering hello, does not answer within `HandshakeTimeout`, answers hello with an error, or answers with a result that is not a valid hello result THEN `Start` SHALL stop the process and return `ErrSidecarUnavailable` (exit 9) with the reason. |
| R05 | IF the hello result's `protocol_version` is not 1 or its `language` differs from `ProcessSpec.Language` THEN `Start` SHALL stop the process and return `ErrSidecarProtocolMismatch` (exit 9). |
| R06 | THE SYSTEM SHALL write each message as one compact JSON object followed by `\n`, and IF an outgoing message is longer than `MaxLineBytes` THEN `Call` SHALL return `ErrSidecarMessageTooLarge` (exit 1) without writing anything. |
| R07 | WHEN a line arrives on the sidecar's stdout THE SYSTEM SHALL accept a trailing `\r`, skip blank lines, and log (warn) and ignore a line that is not a JSON object, a JSON array, a response with an unknown or non-integer id; IF a line is longer than `MaxLineBytes` THEN it SHALL treat the sidecar as broken: kill it and fail every pending and later call with `ErrSidecarProtocolViolation` (exit 9). |
| R08 | WHEN `Call` is used THE SYSTEM SHALL give each request a new integer id starting at 1, send it under one write lock, wait for the response with that id, decode `result` into the caller's value, and allow many `Call`s at the same time. |
| R09 | IF `Call` names a method other than `sidecar.hello` and `sidecar.shutdown` that is not in the hello `capabilities` THEN THE SYSTEM SHALL return `ErrCapabilityNotSupported` (exit 9) without sending it. |
| R10 | WHEN a response carries an error THE SYSTEM SHALL return `ErrCapabilityNotSupported` for -32001, `ErrSidecarRunAborted` (exit 10) for -32002, `ErrSidecarUpstream` (exit 9) for -32003, `ErrSidecarBudgetExceeded` (exit 10) for -32004 and `ErrSidecarCallFailed` (exit 1) for every other code, each keeping the response's `error.data` unchanged (nil when absent) and returning it from `ErrorData() json.RawMessage`; IF a response has both or neither of `result` and `error` THEN it SHALL return `ErrSidecarProtocolViolation` to that call. |
| R11 | IF the call's context is cancelled THEN `Call` SHALL return `ErrSidecarCallCancelled` (exit 10), and IF its deadline passes THEN `ErrSidecarCallTimedOut` (exit 9); a response that arrives later SHALL be dropped. |
| R12 | WHEN a notification arrives THE SYSTEM SHALL call `Handlers.OnNotification` on the reader goroutine in arrival order; IF it is nil THEN the notification SHALL be dropped. |
| R13 | WHEN the sidecar sends a request THE SYSTEM SHALL call `Handlers.OnRequest` on the reader goroutine and answer with its result, or with error -32603 when it returns an error or its result cannot be encoded, or with -32601 when `OnRequest` is nil. |
| R14 | WHEN the sidecar writes to stderr THE SYSTEM SHALL log each line at debug level on `ProcessSpec.Logger` with the language, cutting lines longer than 4 KiB, and never parse stderr as protocol. |
| R15 | IF the sidecar's stdout closes or the process exits while the client is open THEN THE SYSTEM SHALL fail every pending and later call with `ErrSidecarCrashed` (exit 9) carrying the exit status. |
| R16 | WHEN `Close` is called THE SYSTEM SHALL send `sidecar.shutdown`, close stdin, wait up to `ShutdownGrace` for the process to exit, then kill its process group; later calls SHALL return `ErrSidecarClosed` (exit 1); a second `Close` SHALL return nil and do nothing. |
| R17 | IF the context given to `Start` is cancelled THEN THE SYSTEM SHALL kill the process and fail pending calls with `ErrSidecarCallCancelled`. |
| R18 | WHEN `LoadSidecarConfig` runs THE SYSTEM SHALL use `FORGE_SIDECAR_HOME` when set (made absolute), else `<dir of the forge binary>/../sidecars` when that folder exists, else `./sidecars` made absolute; and `FORGE_SIDECAR_TIMEOUT` parsed as a Go duration (default `30s`), both read through S02's shared readers `readEnvOrDefault` and `readDurationEnvOrDefault`; IF the timeout is not a duration or is ≤ 0 THEN it SHALL return `ErrInvalidInput` (exit 2) with field `FORGE_SIDECAR_TIMEOUT` and S02's reason text `must be a positive duration such as 30s`. |
| R19 | THE SYSTEM SHALL replay the sidecar side of every conformance transcript against the Go client through a fake sidecar and get exactly the Forge-side messages the transcript records. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | JSON-RPC 2.0, one object per line on stdin/stdout, UTF-8; stderr is logs only; `protocol_version: 1`. | 06-contracts.md §6; 05-architecture.md §4 |
| D02 | No batches: a JSON array line is ignored by Go and answered by hosts with -32600 and id null. Parse errors are answered by hosts with -32700 and id null. | https://www.jsonrpc.org/specification (`.work/S09/research.md` 1) |
| D03 | Stray non-JSON stdout lines are logged and ignored, not fatal; an over-long line is fatal (the stream can no longer be trusted). | https://modelcontextprotocol.io/specification/2025-06-18/basic/transports (research 2); 05-architecture.md §8.1 |
| D04 | Hello first, version checked, disconnect on mismatch; shutdown = `sidecar.shutdown`, close stdin, wait, kill. No SIGTERM step. | https://modelcontextprotocol.io/specification/2025-06-18/basic/lifecycle (research 3) |
| D05 | Only the reader goroutine reads stdout and only it calls `cmd.Wait`, after stdout reaches EOF; `cmd.WaitDelay` bounds the wait on pipes; stderr is an `io.Writer` that os/exec copies. | https://pkg.go.dev/os/exec (research 4) |
| D06 | On Unix the sidecar runs in its own process group (`Setpgid`) and kill means killing the group, because the SDK starts child processes that can hold the pipes open. Elsewhere it is a plain `Kill`. | golang/go#38268, #69060 (research 5); Q06 |
| D07 | Concurrency: one reader goroutine per sidecar, one write mutex, one mutex for the pending-call map, one buffered channel per pending call. Every wait also selects on a context. No other goroutine is started by this package. | 05-architecture.md §6; decisions.md D06 |
| D08 | `OnNotification` and `OnRequest` run on the reader goroutine, so events and gate questions are handled in order. They must be quick and must not call the `Client` (that would wait on the reader it is running on). The 5 s gate timeout is enforced by the host, which denies on timeout or error. | 06-contracts.md §6 (`timeout (5 s) or error ⇒ deny`); 05-architecture.md §6 ("one reader goroutine per sidecar") |
| D09 | Error codes are those of 06-contracts.md §6; their exit codes follow 06-contracts.md §3 (capability missing/upstream broken → 9, aborted/budget → 10). | 06-contracts.md §3, §6 |
| D10 | Wire field names are snake_case of the Go names of S07 and S08; raw JSON fields stay raw JSON (`output_schema_json`, `structured_output_json`, `input_json`, `data`), never base64. `gate.decide_tool_call` params add `run_id`; `agent.run` params add `phase`; `sidecar.hello` params add `protocol_version`. These wire names differ from S07's own json tags (`output_schema`, `structured_output`, used in scripts and `.forge/` files, S07 D02); S17 owns the wire structs and maps between the two (S17 D12). | 06-contracts.md §6 ("snake_case JSON of §5 S07"); S08 §4.2 (`input_json`, `rule`); S07 D02; S17 D12 |
| D11 | Max line size 8 MiB both ways, shutdown grace 2 s, handshake timeout from `FORGE_SIDECAR_TIMEOUT` (30 s). Zero values in `ProcessSpec` mean these defaults. | 06-contracts.md §4; Q01, Q02 |
| D12 | The client logs only sidecar stderr (debug) and protocol warnings (warn), on the logger given in `ProcessSpec.Logger` (nil = discard). It never logs params or results. | 05-architecture.md §4 ("Forge forwards sidecar stderr lines to its own logger at debug level"); §8.3 |
| D13 | `cmd.Env` is `os.Environ()` followed by `ProcessSpec.Env`, so a spec entry wins over the inherited one. | https://pkg.go.dev/os/exec (`Cmd.Env`: last duplicate key wins) |
| D14 | Tests use a fake sidecar: the test binary re-executes itself (`TestHelperProcess`) and plays a scripted or transcript role. No Node or Python is needed by Go tests. | 05-architecture.md §4 ("Go tests never need Node or Python"); SPEC-NOTES S09 |
| D15 | Transcript 06 sends the reserved method `test.not_a_capability`, not a real one. Every host replays every transcript, so a real method (such as `text.extract`, which S31 makes the Python host announce) would fail the replay on the host that has it. | S31 §8 note; S16 T24; cross-spec S09 |

## 4. Contracts
Refines 06-contracts.md §5 S09 and §6: it adds fields to `ProcessSpec` and `Handlers`, one method to `Client`, and the wire shapes. Nothing is renamed.

### 4.1 Protocol rules (`sidecars/protocol/README.md`)
- Transport: stdin (Forge → sidecar) and stdout (sidecar → Forge), UTF-8, one JSON object per line, `\n` after each,
  no newline inside a message, at most 8 MiB per line. stderr is free-form logs. Nothing else may be written to stdout.
- Envelope: `{"jsonrpc":"2.0","id":<int>,"method":"…","params":{…}}` request; `{"jsonrpc":"2.0","method":"…","params":{…}}`
  notification; `{"jsonrpc":"2.0","id":<same>,"result":{…}}` or `{"jsonrpc":"2.0","id":<same>,"error":{"code":<int>,"message":"…","data":{…}}}` response.
  Forge's ids are integers from 1. Sidecar→Forge request ids are any JSON string or integer and are echoed back.
- Order: the first message Forge sends is `sidecar.hello`. A host must answer any other method before hello with -32600.
- `params` is always an object (`{}` when empty). Unknown params fields are ignored by hosts (forward compatibility); unknown methods are -32601, except the reserved name `test.not_a_capability`, which no host ever announces and every host answers with -32001 (D15).
- Shutdown: on `sidecar.shutdown` the host answers `{}`, flushes stdout and exits 0 within 2 s. On stdin EOF it exits too.
- Gate: before every tool call the host sends `gate.decide_tool_call` and waits at most 5 s. Timeout, an error response or
  `allow: false` means the tool does not run. `capture: true` means the tool does not run and the host answers the model with a stub.
- Capabilities: a host lists in hello only methods whose transcripts pass in its own suite.

### 4.2 Methods and wire shapes (one params + one result schema each in `sidecars/protocol/schemas/`)
| method | direction | params (required fields **bold**) | result |
|---|---|---|---|
| `sidecar.hello` | Forge → sidecar | **forge_version**, **protocol_version** | **protocol_version**, **language** (`typescript`\|`python`), **sdk_version**, **capabilities** (string array) |
| `agent.run` | Forge → sidecar | **run_id**, **phase**, **profile_name**, system_prompt, **prompt**, **model**, allowed_tools, write_allowlist, max_turns, token_budget, output_schema_json, resume_session_id, working_directory | **session_id**, final_text, structured_output_json, **usage** {model, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_usd}, **stop_reason** (`completed`\|`max_turns`\|`budget`\|`aborted`\|`error`) |
| `agent.fork` | Forge → sidecar | **session_id**, working_directory | **session_id** |
| `agent.abort` | Forge → sidecar | **run_id** | **aborted** (bool) |
| `text.extract` | Forge → sidecar (Python) | **html**, **url** | **text**, title |
| `sidecar.shutdown` | Forge → sidecar | (empty object) | (empty object) |
| `agent.event` | sidecar → Forge, notification | **run_id**, **event** {**at** (RFC 3339 UTC), **run_id**, **type** (06-contracts.md §5 S07 list), data (object)} | — |
| `gate.decide_tool_call` | sidecar → Forge, request | **run_id**, **phase**, **profile_name**, **tool_name**, **input_json** (object), target_path, effect_class (`read`\|`write`\|`external_write`\|`unknown`) | **allow**, **capture**, **rule**, **reason** (S08 §4.2) |

Not bold means optional: `working_directory`, `max_turns` and `token_budget` may be left out of `agent.run` and `agent.fork`
(`agent.fork` takes only `working_directory`), and a host uses its own default when they are missing (S15 and S16 treat them so).

Schema files: `envelope.schema.json`, and `<method>.params.schema.json` / `<method>.result.schema.json` for each row
(`agent.event` has params only). Result schemas use `"additionalProperties": false`; params schemas allow extra
fields. Example `agent.event` line:
```json
{"jsonrpc":"2.0","method":"agent.event","params":{"run_id":"run-20261128T090000-a1b2c3","event":{"at":"2026-11-28T09:00:01Z","run_id":"run-20261128T090000-a1b2c3","type":"assistant_text","data":{"text":"Reading the spec."}}}}
```

### 4.3 Error codes (`sidecars/protocol/error_codes.json`)
```json
{"schema_version":1,"codes":[
 {"code":-32700,"name":"parse_error"},{"code":-32600,"name":"invalid_request"},{"code":-32601,"name":"method_not_found"},
 {"code":-32602,"name":"invalid_params"},{"code":-32603,"name":"internal_error"},
 {"code":-32001,"name":"capability_not_supported"},{"code":-32002,"name":"run_aborted"},
 {"code":-32003,"name":"upstream_sdk_error"},{"code":-32004,"name":"budget_exceeded"}]}
```

### 4.4 Go client: `internal/sidecar/client.go`
```go
package sidecar

// ProtocolVersion is the only protocol version this client speaks.
const ProtocolVersion = 1

const (
    LanguageTypeScript = "typescript"
    LanguagePython     = "python"
    defaultHandshakeTimeout = 30 * time.Second
    defaultShutdownGrace    = 2 * time.Second
    defaultMaxLineBytes     = 8 * 1024 * 1024
    maxStderrLineBytes      = 4 * 1024
)

// Client is one running sidecar process.
type Client interface {
    Call(ctx context.Context, method string, params any, result any) error // params nil → {}; result nil → discarded
    Capabilities() []string                                                // copy of the hello capabilities
    Hello() HelloResult                                                    // the full hello answer
    Close(ctx context.Context) error                                       // idempotent; leaves no process behind
}

// Handlers receive what the sidecar sends on its own. Both run on the reader goroutine (D08).
type Handlers struct {
    OnNotification func(method string, params json.RawMessage)
    OnRequest      func(method string, params json.RawMessage) (any, error)
}

// ProcessSpec says how to start one sidecar. Zero durations and sizes mean the defaults above.
type ProcessSpec struct {
    Language         string   // typescript | python
    Command          []string // program and arguments, e.g. ["node", "<home>/typescript/src/main.ts"]
    WorkingDirectory string   // "" = Forge's own working directory
    Env              []string // added after os.Environ()
    HandshakeTimeout time.Duration
    ShutdownGrace    time.Duration
    MaxLineBytes     int
    Logger           *slog.Logger // stderr lines (debug) and protocol warnings (warn); nil = discard
}

// HelloParams and HelloResult are the sidecar.hello shapes.
type HelloParams struct {
    ForgeVersion    string `json:"forge_version"`    // version.Version (internal/version/version.go:7)
    ProtocolVersion int    `json:"protocol_version"`
}
type HelloResult struct {
    ProtocolVersion int      `json:"protocol_version"`
    Language        string   `json:"language"`
    SDKVersion      string   `json:"sdk_version"`
    Capabilities    []string `json:"capabilities"`
}

// Start spawns the sidecar, runs sidecar.hello and checks protocol_version and language.
func Start(ctx context.Context, spec ProcessSpec, handlers Handlers) (Client, error)
```
Other files: `messages.go` (envelope struct `wireMessage{JSONRPC string; ID json.RawMessage; Method string; Params, Result json.RawMessage; Error *wireError}`
and `wireError{Code int; Message string; Data json.RawMessage}`, the code constants of §4.3, `remoteError(method, wireError) error`),
`framing.go` (`writeLine`, a `bufio.Scanner` with `Buffer(…, MaxLineBytes)`), `pending_calls.go` (id counter, map, fail-all),
`reader.go` (the reader loop: classify response / notification / request), `stderr_writer.go` (line-splitting `io.Writer`),
`process_unix.go` (`//go:build unix`: `Setpgid`, kill group) and `process_other.go` (`//go:build !unix`: plain kill),
`process_spec.go` (validation and defaults). Wire types for `agent.*` and `gate.*` are **not** in this package: S17 owns
the Go structs and maps them; this package carries `json.RawMessage` only (05-architecture.md §2: no domain knowledge).

### 4.5 Conformance transcript format (`sidecars/protocol/conformance/<nn>_<name>.json`)
```json
{
  "schema_version": 1,
  "name": "agent_run_with_events",
  "description": "agent.run streams two events and returns a result",
  "requires_capabilities": ["agent.run"],
  "fake_core": {
    "events": [{"type": "assistant_text", "data": {"text": "Hello"}}],
    "tool_calls": [],
    "result": {"session_id": "sess-1", "final_text": "Hello", "stop_reason": "completed",
               "usage": {"model": "claude-opus-5-5", "input_tokens": 10, "output_tokens": 5, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0001}}
  },
  "steps": [
    {"from": "forge",   "message": {"jsonrpc": "2.0", "id": 1, "method": "sidecar.hello", "params": {"forge_version": "dev", "protocol_version": 1}}},
    {"from": "sidecar", "message": {"jsonrpc": "2.0", "id": 1, "result": {"protocol_version": 1, "language": "$any_string", "sdk_version": "$any_string", "capabilities": "$any_array"}}},
    {"from": "forge",   "message": {"jsonrpc": "2.0", "id": 2, "method": "agent.run", "params": {"run_id": "run-20261128T090000-a1b2c3", "phase": "build", "profile_name": "builder", "prompt": "Say hello", "model": "claude-opus-5-5"}}},
    {"from": "sidecar", "message": {"jsonrpc": "2.0", "method": "agent.event", "params": {"run_id": "run-20261128T090000-a1b2c3", "event": {"at": "$any_timestamp", "run_id": "run-20261128T090000-a1b2c3", "type": "assistant_text", "data": {"text": "Hello"}}}}},
    {"from": "sidecar", "message": {"jsonrpc": "2.0", "id": 2, "result": {"session_id": "sess-1", "final_text": "Hello", "stop_reason": "completed", "usage": {"model": "claude-opus-5-5", "input_tokens": 10, "output_tokens": 5, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0001}}}}
  ]
}
```
Rules: `fake_core` is a language-neutral script that each host turns into its stubbed SDK (events to emit, tool calls
to attempt in order, final result or `"error": {"code": …}`). `steps` are in wire order. A `"raw"` step
(`{"from": "forge", "raw": "not json"}`) sends a literal line. Placeholders match any value of a kind: `$any_string`,
`$any_timestamp` (RFC 3339), `$any_number`, `$any_array`, `$any_object`. Objects match when every recorded key matches;
a sidecar message may not have extra keys in `result`. Hosts replay the `forge` steps and assert the `sidecar` steps;
the Go test replays the `sidecar` steps through the fake sidecar and asserts the `forge` steps.

### 4.6 Transcript set (`sidecars/protocol/conformance/`)
| file | proves |
|---|---|
| `01_hello.json` | hello request and result shape |
| `02_agent_run_with_events.json` | events as notifications before the result (example above) |
| `03_gate_deny.json` | host asks `gate.decide_tool_call` for `Write` to `.forge/judge/x`; Forge answers `allow: false, rule: read_denied`; host does not run the tool; result `completed` |
| `04_gate_error_denies.json` | Forge answers the gate request with error -32603; the tool does not run |
| `05_agent_abort.json` | `agent.run` (id 2) then `agent.abort` (id 3) → `{aborted: true}` and id 2 answered with error -32002 |
| `06_capability_not_supported.json` | `test.not_a_capability` (announced by no host, D15) → error -32001 |
| `07_malformed_line.json` | a `raw` line `{not json` → host answers `{"jsonrpc":"2.0","id":null,"error":{"code":-32700,…}}` and keeps serving |
| `08_shutdown.json` | `sidecar.shutdown` → `{}` and the host exits 0 |

### 4.7 Config: `internal/config/sidecar_config.go`
```go
const (
    sidecarHomeEnvName    = "FORGE_SIDECAR_HOME"
    sidecarTimeoutEnvName = "FORGE_SIDECAR_TIMEOUT"
    defaultSidecarTimeout = 30 * time.Second
    sidecarFolderName     = "sidecars"
)

// SidecarConfig says where the sidecar hosts live and how long a handshake may take.
type SidecarConfig struct {
    Home             string        // absolute
    HandshakeTimeout time.Duration
}

// LoadSidecarConfig reads FORGE_SIDECAR_HOME and FORGE_SIDECAR_TIMEOUT (R18).
func LoadSidecarConfig() (SidecarConfig, error)
```
`LoadSidecarConfig` calls an unexported `loadSidecarConfigWith(executablePath func() (string, error), isDirectory func(string) bool, workingDirectory string)`
so tests replace the binary location and the file system check; tests set the variables with `t.Setenv`. It reads
`FORGE_SIDECAR_HOME` with S02's `readEnvOrDefault(sidecarHomeEnvName, "")` and the timeout with
`readDurationEnvOrDefault(sidecarTimeoutEnvName, defaultSidecarTimeout)` (S02 §4.6; reason `must be a positive duration such as 30s`).
It adds no env reader of its own.

### 4.8 Errors: `internal/apperrors/sidecar_errors.go`
| error | fields | exit | ErrorCode |
|---|---|---|---|
| `ErrSidecarUnavailable` | Language, Reason; Cause (Unwrap) | 9 | `sidecar_unavailable` |
| `ErrSidecarProtocolMismatch` | Language, Field, Expected, Got | 9 | `sidecar_protocol_mismatch` |
| `ErrSidecarCrashed` | Language, ExitStatus; Cause (Unwrap) | 9 | `sidecar_crashed` |
| `ErrSidecarProtocolViolation` | Language, Reason | 9 | `sidecar_protocol_violation` |
| `ErrSidecarClosed` | Language | 1 | `sidecar_closed` |
| `ErrSidecarCallTimedOut` | Method; Cause (Unwrap) | 9 | `sidecar_call_timed_out` |
| `ErrSidecarCallCancelled` | Method; Cause (Unwrap) | 10 | `sidecar_call_cancelled` |
| `ErrSidecarMessageTooLarge` | Method; Size, Limit int | 1 | `sidecar_message_too_large` |
| `ErrCapabilityNotSupported` | Language, Capability | 9 | `capability_not_supported` |
| `ErrSidecarRunAborted` | Method, Message; Data json.RawMessage | 10 | `sidecar_run_aborted` |
| `ErrSidecarUpstream` | Method, Message; Data json.RawMessage | 9 | `sidecar_upstream_error` |
| `ErrSidecarBudgetExceeded` | Method, Message; Data json.RawMessage | 10 | `sidecar_budget_exceeded` |
| `ErrSidecarCallFailed` | Method, Message; Code int; Data json.RawMessage | 1 | `sidecar_call_failed` |
Messages name the language or method, e.g. `the typescript sidecar is unavailable: it exited before answering sidecar.hello (exit status 1)`.
The four remote errors above also have `ErrorData() json.RawMessage`, which returns `Data`: the response's `error.data` exactly as
received, or nil when the response had none. The client never decodes it (no domain knowledge); S17 reads the partial
`AgentRunResult` from it for -32002/-32003/-32004 (S17 D09, `errorWithData`). It is never put into `Error()` text or logs.
Exit codes 9 and 10 are S02's `ExitCodeDependencyUnavailable` and `ExitCodeCancelled`. Bad `ProcessSpec` or config values use the existing `ErrInvalidInput`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | sidecars/protocol/README.md | new | protocol | §4.1 rules, §4.2 table, §4.5 format | — |
| 2 | sidecars/protocol/schemas/*.schema.json, sidecars/protocol/error_codes.json | new | protocol | §4.2, §4.3 | — |
| 3 | sidecars/protocol/conformance/01…08_*.json | new | protocol | §4.6 | §4.5 example |
| 4 | internal/apperrors/sidecar_errors.go | new | errors | §4.8 | internal/apperrors/project_errors.go |
| 5 | internal/config/sidecar_config.go (+ `_test.go`) | new | config | §4.7 | internal/config/config.go |
| 6 | internal/sidecar/messages.go, framing.go, process_spec.go | new | sidecar | envelope, lines, validation + defaults | — |
| 7 | internal/sidecar/process_unix.go, process_other.go | new | sidecar | process group start and kill | — |
| 8 | internal/sidecar/pending_calls.go, reader.go, stderr_writer.go | new | sidecar | ids, reader loop, stderr lines | — |
| 9 | internal/sidecar/client.go | new | sidecar | `Start`, `Call`, `Capabilities`, `Hello`, `Close` | — |
| 10 | internal/sidecar/fake_sidecar_test.go | new | test | `TestHelperProcess` with modes and transcript replay | — |
| 11 | internal/sidecar/*_test.go | new | test | §7 rows | internal/services/project_service_test.go (layout) |
| 12 | docs/features/002-forge-v1/built/S09-sidecar-protocol-go-client.md | new | docs | what was built, how hosts use the transcripts | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `Command` is `[]` or `[" "]` | `ErrInvalidInput` field `command`, exit 2, no process |
| E02 | `Language: "ruby"` | `ErrInvalidInput` field `language` |
| E03 | program not on PATH | `ErrSidecarUnavailable`, reason `could not start`, cause kept |
| E04 | fake exits 1 before hello | `ErrSidecarUnavailable`, reason names exit status |
| E05 | fake never answers hello (timeout 200 ms in test) | `ErrSidecarUnavailable`, process killed (no zombie: `Wait` returned) |
| E06 | hello `protocol_version: 2` | `ErrSidecarProtocolMismatch` field `protocol_version`, expected 1, got 2 |
| E07 | hello `language: python` for a typescript spec | `ErrSidecarProtocolMismatch` field `language` |
| E08 | hello result `{"capabilities": "x"}` | `ErrSidecarUnavailable`, reason `invalid hello result` |
| E09 | fake prints `npm WARN …` on stdout between messages | logged at warn, ignored; the call still succeeds |
| E10 | fake writes a 9 MiB line | `ErrSidecarProtocolViolation` to the pending call and to the next call; process killed |
| E11 | `params` encodes to more than `MaxLineBytes` | `ErrSidecarMessageTooLarge`, nothing written, client still usable |
| E12 | `\r\n` line endings, blank lines | accepted |
| E13 | response id 99 that nobody waits for | logged at warn, ignored |
| E14 | response with both `result` and `error` | that call gets `ErrSidecarProtocolViolation` |
| E15 | 50 concurrent `Call`s against the echo fake under `-race` | every result matches its own params |
| E16 | fake crashes while a call is pending | `ErrSidecarCrashed` with exit status; later `Call` same error |
| E17 | `Call` after `Close` | `ErrSidecarClosed`, exit 1 |
| E18 | `Close` twice | second returns nil |
| E19 | fake ignores `sidecar.shutdown` and keeps running | killed after `ShutdownGrace`; `Close` returns nil; process gone |
| E20 | call ctx cancelled mid-call; response arrives after | `ErrSidecarCallCancelled`; late response dropped; next call works |
| E21 | call ctx deadline | `ErrSidecarCallTimedOut` |
| E22 | `Start` ctx cancelled after start | process killed; pending call → `ErrSidecarCallCancelled` |
| E23 | gate request with nil `OnRequest` | answered with -32601 |
| E24 | `OnRequest` returns an error / a channel value (not encodable) | answered with -32603 |
| E25 | stderr line of 10 KiB, and a last line without `\n` at exit | logged cut to 4 KiB; last partial line still logged |
| E26 | `text.extract` called but not in capabilities | `ErrCapabilityNotSupported`, nothing sent |
| E27 | `FORGE_SIDECAR_TIMEOUT` = `abc`, `0s`, `-1s` | `ErrInvalidInput` field `FORGE_SIDECAR_TIMEOUT`, reason `must be a positive duration such as 30s` (S02 E23), exit 2 |
| E28 | `FORGE_SIDECAR_HOME` relative | made absolute against the working directory |
| E29 | no `sidecars` beside the binary | `./sidecars` made absolute |
| E30 | Unicode and `\n` inside a string param | encoded as `\n` escape; one line on the wire |
| E31 | -32004 error with `data` `{"session_id":"s1","usage":{…}}` / -32003 without `data` | `ErrSidecarBudgetExceeded.ErrorData()` returns those exact bytes / `ErrSidecarUpstream.ErrorData()` returns nil; `Error()` does not contain the data |
| E32 | transcript 06 sends `test.not_a_capability` | the sidecar step answers -32001; no host lists the name in hello, so every host replays it the same way (D15) |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R18 | unit | TestLoadSidecarConfigUsesDefaultsAndOverrides | internal/config/sidecar_config_test.go | table with `t.Setenv`: env set, beside binary, fallback, relative home (E28, E29) |
| T02 | R18 | unit | TestLoadSidecarConfigRejectsBadTimeout | internal/config/sidecar_config_test.go | E27: field and exact S02 reason text |
| T03 | R01 | unit | TestProtocolHasSchemasForEveryMethod | internal/sidecar/protocol_files_test.go | each §4.2 method has params (and result) schema; every schema is JSON with `$schema` draft 2020-12 |
| T04 | R01 | unit | TestErrorCodesFileListsEveryCode | internal/sidecar/protocol_files_test.go | §4.3 codes equal the Go constants |
| T05 | R01 | unit | TestConformanceTranscriptsAreWellFormed | internal/sidecar/protocol_files_test.go | §4.6 set present; every message's method has a schema; required fields of top-level params/result present |
| T06 | R03 | unit | TestStartRejectsInvalidProcessSpec | internal/sidecar/client_test.go | table E01, E02, missing folder, negative durations |
| T07 | R02 | unit | TestStartCompletesHelloAndReportsCapabilities | internal/sidecar/client_test.go | hello params sent, capabilities copied |
| T08 | R04 | unit | TestStartReturnsUnavailableWhenSidecarFailsHandshake | internal/sidecar/client_test.go | table E03, E04, E05, E08, hello error |
| T09 | R05 | unit | TestStartReturnsProtocolMismatchForWrongVersionOrLanguage | internal/sidecar/client_test.go | E06, E07 |
| T10 | R06 | unit | TestCallWritesOneCompactLinePerMessage | internal/sidecar/framing_test.go | E30; ends with `\n` |
| T11 | R06 | unit | TestCallRejectsMessageLargerThanMaxLine | internal/sidecar/client_test.go | E11 |
| T12 | R07 | unit | TestReaderIgnoresStrayLinesAndAcceptsCRLF | internal/sidecar/client_test.go | E09, E12, E13 + warn log |
| T13 | R07 | unit | TestOverlongLineBreaksTheClient | internal/sidecar/client_test.go | E10 |
| T14 | R08 | unit | TestConcurrentCallsGetTheirOwnResults | internal/sidecar/client_test.go | E15 (run with `-race`) |
| T15 | R09 | unit | TestCallToMissingCapabilityFailsWithoutSending | internal/sidecar/client_test.go | E26 |
| T16 | R10 | unit | TestRemoteErrorsBecomeTypedErrors | internal/sidecar/client_test.go | table -32001…-32004, -32603, 7 → type + exit code; `ErrorData()` keeps `error.data` (E31); E14 |
| T17 | R11 | unit | TestCallCancelledOrTimedOutReturnsTypedError | internal/sidecar/client_test.go | E20, E21 |
| T18 | R12 | unit | TestNotificationsArriveInOrder | internal/sidecar/client_test.go | 100 notifications in order; nil handler drops |
| T19 | R13 | unit | TestSidecarRequestsAreAnsweredByHandler | internal/sidecar/client_test.go | result, E23, E24 |
| T20 | R14 | unit | TestStderrLinesAreLoggedAtDebug | internal/sidecar/stderr_writer_test.go | E25 via `logger.NewWithWriter` buffer |
| T21 | R15 | unit | TestCrashFailsPendingAndLaterCalls | internal/sidecar/client_test.go | E16 |
| T22 | R16 | unit | TestCloseShutsDownGracefullyThenKills | internal/sidecar/client_test.go | E17, E18, E19 |
| T23 | R17 | unit | TestStartContextCancelKillsSidecar | internal/sidecar/client_test.go | E22 |
| T24 | R19 | unit | TestGoClientReplaysEveryConformanceTranscript | internal/sidecar/conformance_test.go | for each §4.6 file the fake plays the sidecar steps; Forge steps match (gate steps answered by a test `OnRequest`); file 06 uses `test.not_a_capability` (E32) |

No e2e row: this spec adds no command. The real-binary path appears when S15/S17 run an agent through a real host.

## 8. Out of scope
- The hosts: S15 (TypeScript, Agent SDK, replays these transcripts with `node --test`) and S16 (Python, pytest).
  S15/S16 must also enforce the 5 s gate timeout and deny on any gate error (D08), and S15 must route every SDK
  tool call to `gate.decide_tool_call` (S08 D19).
- Go wire structs for `agent.*` and `gate.*`, choosing a host from `FORGE_CORE`, building `ProcessSpec.Command`
  from `SidecarConfig.Home`, checking that gate `phase`/`profile_name` match the run, sending `agent.abort` on
  cancel (S17). Nothing to wire in `app.go` for this spec: S17's factory calls `config.LoadSidecarConfig` and `sidecar.Start`.
- Adding `-race` to `make test` (Makefile is a hot spot; S09 runs it in §10 only).
- Windows process-group kill.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Maximum line size? | 8 MiB both directions |
| Q02 | Shutdown grace? | 2 s |
| Q03 | What if the sidecar stops reading stdin? | `Call` blocks in write until its context ends or `Close` kills the process; no separate write deadline |
| Q04 | Generic cancel notification? | none; S17 sends `agent.abort` when a run's context is cancelled |
| Q05 | `-race` in `make verify`? | Resolved by S02: `make test-race` is part of `make verify` (S02 R21); S09 adds no Makefile change. |
| Q06 | Windows support? | plain `Kill`, no process group |

## 10. Verification
```bash
go build ./... && go vet ./...
go test -race ./internal/sidecar/... ./internal/config/...
go test ./internal/apperrors/...
make verify
```
`make test-sidecars` is not affected by this spec alone; it starts replaying these transcripts when S15/S16 land.

## 11. Research notes
- Notifications unanswered, one of result/error, id null for parse errors, no batches (D02) — `.work/S09/research.md` 1.
- No stray stdout, stderr for logs, tolerate stray lines (D03) — research 2.
- Hello first, version check, shutdown sequence (D04) — research 3.
- Reader owns `Wait`, `WaitDelay`, process-group kill (D05, D06) — research 4, 5.
