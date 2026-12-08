# S17 · Sidecar core adapter

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 2 · **Depends on:** S07, S08, S09
- **Requirements covered:** REQ-C02, REQ-C03, REQ-SAFE03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge's phases talk to the agent core only through `adapters.CoreAdapter` (S07 §4.1, PRD §5.1: "run(prompt, agentProfile)
→ events, … onToolCall gate, fork, abort"). Today the only implementation is the scripted fake (S07 §4.4). S09 gives a
generic JSON-RPC client (`sidecar.Start`, `Client.Call`, `Handlers`) that knows nothing about agents. Nothing yet turns an
`AgentRunRequest` into an `agent.run` call, turns `agent.event` notifications into Forge events, or answers the host's
`gate.decide_tool_call` requests with the tool-call gate (S08). Without this piece, the real Claude Agent SDK in the
TypeScript or Python host (03-answers.json Q02) cannot be used, and the PRD's harness-safety rule "the tool-call gate
intercepts every external_write outside deploy, and fails closed" (PRD §14, `00-prd.md:802-804`) has no Go end.

This spec also adds the factory that picks the core named by `FORGE_CORE` (`sidecar-ts`, `sidecar-py`, `scripted`,
06-contracts.md §4) and builds the `sidecar.ProcessSpec`. The repo today has no adapters package at all
(06-context.md: `internal/` holds only the `project` domain), so every file here is new.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL provide `NewSidecarCoreAdapter(starter, decider)` returning a `ClosableCoreAdapter`, and SHALL NOT start the sidecar until the first `Run` or `Fork`. |
| R02 | WHEN `Run` or `Fork` needs the sidecar and none is running THE SYSTEM SHALL start exactly one through `SidecarStarter.StartSidecar` with the adapter's own handlers, and every later call SHALL reuse it. IF starting fails THEN the call SHALL return the starter's error unchanged, keep nothing, and try again on the next call. |
| R03 | IF the started sidecar's capabilities do not include both `agent.run` and `agent.abort` THEN THE SYSTEM SHALL close it and return `ErrCapabilityNotSupported` (exit 9) naming the first missing one. |
| R04 | IF a run request has a blank or badly formed `RunID`, a `ProfileName` that is not one of S08's seven profiles, a blank `Prompt`, a blank `Model`, a `WorkingDirectory` that is not an absolute path, or a nil sink THEN `Run` SHALL return `ErrInvalidInput` naming the field, start nothing and emit nothing. |
| R05 | IF the context is already done when `Run` is called THEN THE SYSTEM SHALL return a result with stop reason `aborted` and the context's error, and emit nothing. |
| R06 | IF a run with the same `RunID` is already active on this adapter THEN `Run` SHALL return `ErrInvalidInput` naming `run_id` and emit nothing. |
| R07 | WHEN a run starts THE SYSTEM SHALL emit `run_started` (`RunStartedData{ProfileName, Model, ResumeSessionID}`) and then call `agent.run` with the wire params of §4.3, where `phase` comes from the profile (§4.4) and never from the caller or the host. |
| R08 | WHEN `agent.run` returns a valid result THE SYSTEM SHALL emit one `usage` event and one `run_finished` event built from it and return it as an `AgentRunResult`, filling a blank usage model with the request's `Model`. |
| R09 | IF the `agent.run` result has a session id that breaks `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`, a stop reason outside the five S07 values, a negative token count, a negative or non-finite cost, or (with stop reason `completed` and an output schema in the request) no `structured_output_json` THEN THE SYSTEM SHALL treat it as a failed run and return `ErrSidecarProtocolViolation` (exit 9) naming the field. |
| R10 | WHEN an `agent.event` notification arrives for an active run with type `assistant_text`, `tool_call`, `tool_result` or `error` and a JSON-object `data` THE SYSTEM SHALL emit it to that run's sink with the run's id, a zero `At` and the same type and data, in arrival order. |
| R11 | IF an `agent.event` notification names a run id that is not active, or cannot be decoded THEN THE SYSTEM SHALL drop it without emitting anything. |
| R12 | IF an `agent.event` for an active run has a type outside the four of R10 and other than `gate_decision`, a `data` that is not a JSON object, or an inner `event.run_id` that differs from the outer `run_id` THEN THE SYSTEM SHALL NOT forward it and SHALL emit instead one `error` event with code `sidecar_event_rejected` naming the type and the reason. |
| R13 | WHEN the host sends a `gate_decision` event THE SYSTEM SHALL drop it without emitting anything, because Forge records its own decision (R16). |
| R14 | WHEN a `gate.decide_tool_call` request arrives THE SYSTEM SHALL answer with a `ToolCallDecision` and never with an error; it SHALL deny (allow false, capture false) with rule `invalid_request` when the params cannot be decoded, the run is not active, or the request's `phase` or `profile_name` differs from the run's, and with rule `tool_not_allowed` when the tool is not in the run's `AllowedTools`. |
| R15 | WHEN a gate request passes R14 THE SYSTEM SHALL ask `ToolCallDecider.DecideToolCall` with the run's own phase and profile name and the host's tool name, input, target path and effect class, SHALL turn any answer with `Capture` true into `Allow` false, and SHALL answer with the decider's rule and reason. IF the decider is nil THEN it SHALL deny with rule `gate_misconfigured`. |
| R16 | WHEN a gate request for an active run is answered THE SYSTEM SHALL emit one `gate_decision` event (`allow`, `deny` or `capture`, with the reason) before answering; IF that emit fails THEN the answer SHALL be a deny and the run SHALL stop as in R17. |
| R17 | IF the caller's context is cancelled or a sink emit fails inside a handler THEN THE SYSTEM SHALL cancel the pending `agent.run` call, send `agent.abort` for the run with a fresh 5-second context, and return per §4.5. |
| R18 | WHEN a run ends without a valid result THE SYSTEM SHALL emit, unless the sink already failed, an `error` event (except for caller cancellation and budget stops), one `usage` event and one `run_finished` event with the stop reason of §4.5. Session id, usage, final text and structured output SHALL come from the partial result the host put in the error's `data` when it passes R09's session-id and usage checks; otherwise the usage SHALL be zero (model = request `Model`) and the session id the request's `ResumeSessionID`, or `sidecar-failed-<run id>` when that is blank. |
| R19 | WHEN `agent.run` fails with `ErrSidecarUpstream` THE SYSTEM SHALL return stop reason `error` and `ErrCoreUpstream` (exit 9) carrying the host's message; with `ErrSidecarBudgetExceeded` (the host's token budget) stop reason `budget` and no error; with `ErrSidecarRunAborted` stop reason `aborted` and that error; with any other error stop reason `error` and the error unchanged. |
| R20 | IF sending `agent.abort` fails THEN THE SYSTEM SHALL still return the outcome of §4.5 and SHALL record the failure as an `error` event with code `abort_failed`. |
| R21 | WHEN `Fork(sessionID)` is called with an id matching the session pattern THE SYSTEM SHALL call `agent.fork` and return the new id; IF the given id breaks the pattern THEN it SHALL return `ErrInvalidInput` naming `session_id`; IF the returned id breaks the pattern or equals the given id THEN it SHALL return `ErrSidecarProtocolViolation`; an `ErrSidecarUpstream` SHALL become `ErrCoreUpstream`. |
| R22 | WHEN `Close` is called THE SYSTEM SHALL close the running sidecar if any; a second `Close` SHALL return nil; after `Close`, `Run` and `Fork` SHALL return `ErrSidecarClosed` (exit 1) without starting a sidecar. |
| R23 | THE SYSTEM SHALL keep the events of one run from overlapping: no two sink calls for one run SHALL run at the same time; `run_started` SHALL be emitted while `stateMutex` is held by the registration of the run; `Run` and `Fork` SHALL NOT hold `stateMutex` while calling `Client.Call`, and handlers SHALL never take `startMutex`. |
| R24 | WHEN `NewCoreAdapterFromConfig` is called THE SYSTEM SHALL return the scripted adapter (with a no-op `Close`) for `scripted`, a lazily started sidecar adapter for `sidecar-ts` or `sidecar-py`, and `ErrInvalidInput` naming `FORGE_CORE` for any other value, `FORGE_CORE_SCRIPT` for `scripted` with a blank path, and `tool_call_decider` for a sidecar core with a nil decider. |
| R25 | WHEN `SidecarProcessSpecFor` is called for `sidecar-ts` or `sidecar-py` THE SYSTEM SHALL return the exact `ProcessSpec` of §4.6 built from `SidecarConfig`. |
| R26 | IF the host entry file of §4.6 does not exist when the process starter runs THEN it SHALL return `ErrSidecarUnavailable` (exit 9) naming the language and the missing path, and start no process. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The constructor keeps the name and the decider of 06-contracts.md §5 S17, but its first parameter is a `SidecarStarter`, not a running `sidecar.Client`. S09's `Start` takes the `Handlers` before any client exists, so an adapter given a ready client could never receive its events or gate requests. The adapter starts the client itself with its own methods as handlers. 06-contracts.md must be updated (Q05). | S09 §4.4 (`Start(ctx, spec, handlers)`), S09 D08 |
| D02 | The sidecar starts lazily, on the first `Run` or `Fork`. `app.go` builds every service once for every command (06-context.md: `internal/app/app.go:35-40`), so an eager start would make `forge status` need Node and fail with exit 9. | `internal/app/app.go:35`; AGENTS.md §3 (`internal/app` builds every service once) |
| D03 | `AgentRunRequest` has no phase field (S07 §4.1), but the wire and the gate need one (S09 §4.2, S08 §4.2). The adapter derives it from the profile (§4.4). No profile maps to `deploy`, so an agent run can never get a live external write. | S08 R13/D08 (external writes live only in deploy); PRD §14; 05-architecture.md §8 (fail closed) |
| D04 | The host is untrusted. The gate uses the run's own phase and profile, kept by Forge, and denies a request whose claimed phase or profile differs, or whose run is unknown. Any decode problem is a deny, never an error. | S09 refinement (REFINEMENTS.md S09: "S17 checks phase/profile match the run"); S09 §4.1 ("error response … means the tool does not run"); PRD §14 |
| D05 | Forge emits the framing events itself: `run_started`, exactly one `usage`, `run_finished`, and `gate_decision` (Forge made the decision). The hosts never send the first three (S15/S16). From the host it forwards only `assistant_text`, `tool_call`, `tool_result` and `error`. The hosts also send `gate_decision` (S15 §4, S16 §4); Forge drops those silently, so each tool call has exactly one decision record and it is the trusted one. | S07 D04 (exactly one usage event per run); S07 §4.4 (scripted emits the framing events); S07 D14 (adapters leave `At` zero); S16-agent-sidecar-python.md:347,364-368 |
| D06 | A forbidden or malformed host event becomes an `error` event with code `sidecar_event_rejected`, because adapters never log and the event log is where a human looks. | S07 §4.1 package doc ("Adapters … never log"); 05-architecture.md §2 |
| D07 | Token budget: the host enforces it and answers -32004 with the partial result (S07 D08; S15 D12; S16 D09). The adapter maps that to stop reason `budget` with the partial usage and no error. It has no own token counter, because hosts send no `usage` events. | S07 D08; S15-agent-sidecar-typescript.md:67 (D12); SPEC-NOTES S17 ("token-budget stop") |
| D08 | Stopping a run: cancel the pending call, then send `agent.abort` with `context.WithTimeout(context.WithoutCancel(ctx), 5s)`. The host may ignore it; the late `agent.run` response is dropped by S09. | https://pkg.go.dev/context (research.md #1); https://microsoft.github.io/language-server-protocol/specifications/lsp/3.17/specification/ (research.md #3); S09 R11 |
| D09 | A run that ends without a result still emits `usage` and `run_finished`, so its cost reaches the build cost (S07 R19). The hosts put the partial `AgentRunResult` in the JSON-RPC error's `data` for -32002/-32003/-32004 (S15 D12, S16 D09); S09's four remote errors keep `error.data` unchanged and return it from `ErrorData() json.RawMessage` (S09 R10, §4.8), so the adapter reads it through the `errorWithData` interface found with `errors.As`. Without usable data (crash, timeout, cancellation) there is no session id, so the record uses `ResumeSessionID`, else `sidecar-failed-<run id>`, the same rule S07 uses for scripted failures. | S07 §4.4 (`scripted-failed-<entry index>`); https://code.claude.com/docs/en/agent-sdk/sessions ("connection or process failures yield no result message", research.md #2) |
| D10 | Caller cancellation returns the raw context error; the phase service maps it. A budget stop is a result (stop reason `budget`), not an error, exactly like a scripted result. | S07 §4.8 ("Context cancellation is returned as the raw context error"); S07 R07 |
| D11 | Host errors keep S09's typed errors, except `ErrSidecarUpstream`, which becomes S07's `ErrCoreUpstream` so callers see the same error from every core. S17 owns no errors file and adds no error. | 08-workflow.md S17 Owns; S07 §4.8; S09 §4.8 |
| D12 | Wire structs live in this package with S09's snake_case names and the `_json` suffix (`output_schema_json`, `structured_output_json`); S07's own json tags (`output_schema`) are not used on the wire. | S09 §4.2 and §4.4 ("S17 owns the Go structs and maps them") |
| D13 | Concurrency: two `sync.Mutex` values, `startMutex` (start and close) and `stateMutex` (active runs and every sink call made from a handler). Handlers run on S09's reader goroutine and must not wait on a start that is waiting for hello. No goroutine is added. ADR 0005 (S01) must list both mutexes. | decisions.md D06; S09 D08; S07 D20 |
| D14 | Fork must return a non-blank id that differs from the source; the SDK gives a fork its own id and leaves the original unchanged. | https://code.claude.com/docs/en/agent-sdk/sessions (research.md #2) |
| D15 | Host commands are the ones the host specs publish: TypeScript `node <home>/typescript/bin/forge-sidecar.mjs` in `<home>/typescript`; Python `<python> -m forge_sidecar` in `<home>/python`, where `<python>` is `<home>/python/.venv/bin/python` when that file exists, else `python3`. The starter checks the entry file first, so a wrong `FORGE_SIDECAR_HOME` gives a clear exit-9 message instead of a crash. | S15-agent-sidecar-typescript.md:136-138; S16-agent-sidecar-python.md:139-141 (S16 Q05); 06-contracts.md §3 row 9 |
| D18 | `working_directory` must be an absolute path: both hosts answer -32602 otherwise (S15 §4, S16 E16), so the adapter refuses it up front with a clear `ErrInvalidInput`. `agent.fork`'s optional `working_directory` is not sent, because `CoreAdapter.Fork` takes only a session id (S07 §4.1). | S15-agent-sidecar-typescript.md:268; S16-agent-sidecar-python.md:307 |
| D16 | A host without `agent.abort` is refused at start: without it Forge could not stop a run, which breaks fail-closed. | 05-architecture.md §8; S09 R09 (calls outside capabilities are refused) |
| D17 | Tests live in package `adapters_test` with a fake `sidecar.Client` and a fake starter in a `_test.go` file; the fake calls the captured handlers synchronously from inside `Call`, like S09's reader would, so no test needs a process, Node or Python. | S07 D21; WRITER-BRIEF §4 (Go tests never need Node or Python); SPEC-NOTES S17 ("Fake client in tests") |

## 4. Contracts
Refines 06-contracts.md §5 S17 (see D01). Every name below is new and lives in `internal/adapters`. The package imports
only the standard library and `harness_cli/internal/{sidecar,models,config,apperrors}` (S07 R01).

### 4.1 Public API (`internal/adapters/sidecar_core_adapter.go`)
```go
// ToolCallDecider answers one agent tool call. S08's ToolGateService satisfies it.
type ToolCallDecider interface {
    DecideToolCall(request models.ToolCallRequest) models.ToolCallDecision
}

// SidecarStarter starts one sidecar process whose notifications and requests go to handlers.
type SidecarStarter interface {
    Language() string // sidecar.LanguageTypeScript or sidecar.LanguagePython
    StartSidecar(ctx context.Context, handlers sidecar.Handlers) (sidecar.Client, error)
}

// ClosableCoreAdapter is a CoreAdapter that may own a child process, which Close stops.
type ClosableCoreAdapter interface {
    CoreAdapter
    Close(ctx context.Context) error
}

// NewSidecarCoreAdapter returns a core that runs agents in a sidecar host. The sidecar starts on first use.
func NewSidecarCoreAdapter(starter SidecarStarter, decider ToolCallDecider) ClosableCoreAdapter

// Codes used in ErrorData.Code of the error events this adapter emits.
const (
    SidecarEventRejectedCode = "sidecar_event_rejected"
    AbortFailedCode          = "abort_failed"
)
```
Unexported constants: `methodAgentRun = "agent.run"`, `methodAgentFork = "agent.fork"`, `methodAgentAbort = "agent.abort"`,
`notificationAgentEvent = "agent.event"`, `requestGateDecideToolCall = "gate.decide_tool_call"`,
`abortCallTimeout = 5 * time.Second`, `failedRunSessionPrefix = "sidecar-failed-"`,
`runIdentifierPattern = "^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$"` (so the placeholder session id stays ≤ 128 characters),
`sessionIdentifierPattern = "^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"` (S07 §4.7), `maxRejectedTypeRunes = 40`.

State (unexported):
```go
type sidecarCoreAdapter struct {
    starter     SidecarStarter
    decider     ToolCallDecider
    startMutex  sync.Mutex  // guards client and closed
    client      sidecar.Client
    closed      bool
    stateMutex  sync.Mutex  // guards activeRuns and every handler-side sink call
    activeRuns  map[string]*activeRun
}

type activeRun struct {
    runID, phase, profileName string
    allowedTools              []string
    sink                      EventSink
    cancelCall                context.CancelFunc
    sinkError                 error // first emit failure inside a handler
}
```

### 4.2 Run sequence
```
Run(ctx, request, sink)
  guardRunRequest ─(R04)→ ctx.Err() ─(R05)→ ensureClient ─(R02,R03,R22)→ registerRun ─(R06) + emit run_started  [stateMutex held for both]
  ─→ client.Call(callContext, "agent.run", params, &wireResult)     [no mutex held]
                         ▲ reader goroutine: handleNotification / handleGateRequest (stateMutex held while they emit)
  unregisterRun (snapshot sinkError) ─→ decideOutcome (§4.5)
  [stop needed] sendAbort (fresh 5 s context) ─→ emitClosingEvents (R08 or R18, R20) ─→ return
```
`registerRun` emits `run_started` before it releases `stateMutex`, so a host notification that names the new run id cannot
reach the sink at the same time (R23). If `run_started` fails to emit, the run is unregistered and `Run` returns stop
reason `error` with that error.
After unregistering, no handler touches the run, so the closing events are emitted without a mutex (R23).

### 4.3 Wire shapes (`internal/adapters/sidecar_core_adapter_wire.go`, S09 §4.2)
```go
type agentRunParams struct {
    RunID            string          `json:"run_id"`
    Phase            string          `json:"phase"`
    ProfileName      string          `json:"profile_name"`
    SystemPrompt     string          `json:"system_prompt,omitempty"`
    Prompt           string          `json:"prompt"`
    Model            string          `json:"model"`
    AllowedTools     []string        `json:"allowed_tools"`   // never null: [] when empty
    WriteAllowlist   []string        `json:"write_allowlist"` // never null: [] when empty
    MaxTurns         int             `json:"max_turns,omitempty"`
    TokenBudget      int             `json:"token_budget,omitempty"`
    OutputSchemaJSON json.RawMessage `json:"output_schema_json,omitempty"`
    ResumeSessionID  string          `json:"resume_session_id,omitempty"`
    WorkingDirectory string          `json:"working_directory"`       // absolute (R04)
}
type agentRunWireResult struct {
    SessionID            string          `json:"session_id"`
    FinalText            string          `json:"final_text"`
    StructuredOutputJSON json.RawMessage `json:"structured_output_json,omitempty"`
    Usage                Usage           `json:"usage"`
    StopReason           string          `json:"stop_reason"`
}
// errorWithData is the optional method the adapter looks for (errors.As) to read error.data (Q08).
type errorWithData interface { ErrorData() json.RawMessage } // data is decoded into agentRunWireResult
type agentForkParams struct { SessionID string `json:"session_id"` }
type agentForkWireResult struct { SessionID string `json:"session_id"` }
type agentAbortParams struct { RunID string `json:"run_id"` }
type agentAbortWireResult struct { Aborted bool `json:"aborted"` }
type agentEventParams struct { RunID string `json:"run_id"`; Event agentWireEvent `json:"event"` }
type agentWireEvent struct { RunID string `json:"run_id"`; Type string `json:"type"`; Data json.RawMessage `json:"data"` } // host "at" is ignored (S07 D14)
type gateRequestParams struct {
    RunID       string          `json:"run_id"`
    Phase       string          `json:"phase"`
    ProfileName string          `json:"profile_name"`
    ToolName    string          `json:"tool_name"`
    InputJSON   json.RawMessage `json:"input_json"`
    TargetPath  string          `json:"target_path,omitempty"`
    EffectClass string          `json:"effect_class,omitempty"`
}
```
The gate answer is `models.ToolCallDecision` (S08 §4.2 json tags `allow`, `capture`, `rule`, `reason`). `NumTurns` stays 0:
the S09 result schema has no `num_turns` (Q02). A `structured_output_json` of `null` counts as missing.

Example `agent.run` params sent for a builder run:
```json
{"run_id":"run-20261128T090000-a1b2c3","phase":"build","profile_name":"builder","prompt":"Build node draft_post","model":"claude-opus-5-5","allowed_tools":["Read","Glob","Grep","Write","Edit"],"write_allowlist":["src/nodes/*/body.ts","prompts/**"],"max_turns":60,"token_budget":300000,"working_directory":"/work/demo"}
```
Example gate exchange and the event Forge emits:
```json
{"run_id":"run-20261128T090000-a1b2c3","phase":"build","profile_name":"builder","tool_name":"Write","input_json":{"file_path":".forge/judge/x","content":"…"}}
{"allow":false,"capture":false,"rule":"protected_path","reason":"Write to .forge/judge/x is a protected path"}
{"at":"0001-01-01T00:00:00Z","run_id":"run-20261128T090000-a1b2c3","type":"gate_decision","data":{"tool_name":"Write","decision":"deny","reason":"Write to .forge/judge/x is a protected path"},"schema_version":0}
```
(The sink stamps `at` and `schema_version`, S07 R15.) A rejected host event becomes:
```json
{"run_id":"run-20261128T090000-a1b2c3","type":"error","data":{"message":"dropped a \"run_finished\" event from the sidecar: only Forge sends this type","code":"sidecar_event_rejected"}}
```

### 4.4 Phase of each profile (`phaseForProfile(profileName string) string`, a `switch`)
| profile (S08 §4.1) | phase sent (S03 `models.Phase*`) |
|---|---|
| interviewer | intake |
| researcher | research |
| architect, spec_reviewer | design |
| builder | build |
| verifier, judge | verify |
| anything else | "" → `Run` refuses with `ErrInvalidInput{Field: "profile_name"}` (R04) |

### 4.5 Outcome table (`decideOutcome`, first matching row wins)
| # | what happened | stop reason | error returned | abort sent | `error` event |
|---|---|---|---|---|---|
| 1 | a handler's sink emit failed | `error` | that sink error | yes | no (sink is broken; no further events at all) |
| 2 | `Call` returned a result that passes R09 | the result's | nil | no | no |
| 3 | `Call` returned a result that fails R09 | `error` | `ErrSidecarProtocolViolation{Language, Reason}` | no | yes |
| 4 | the caller's `ctx` is done | `aborted` | `ctx.Err()` | yes | no |
| 5 | `ErrSidecarBudgetExceeded` | `budget` | nil | no | no |
| 6 | `ErrSidecarRunAborted` | `aborted` | that error (exit 10) | no | yes |
| 7 | `ErrSidecarUpstream` | `error` | `apperrors.NewErrCoreUpstream(message)` (exit 9) | no | yes |
| 8 | any other error (crash, timeout, closed, call failed, too large) | `error` | unchanged | no | yes |
Rows 3–8 return `AgentRunResult{StopReason, SessionID, FinalText, StructuredOutputJSON, Usage}` taken from the partial result
in the error's `data` when it is usable (R18), else `SessionID: ""` and zero usage, and emit R18's closing events
(`run_finished.session_id` is then the placeholder of R18).
The `error` event is `ErrorData{Message: err.Error(), Code: <the error's ErrorCode(), or "sidecar_error">}`.

### 4.6 Factory (`internal/adapters/core_adapter_factory.go`)
```go
// NewCoreAdapterFromConfig builds the core FORGE_CORE names. A sidecar core starts on first use.
func NewCoreAdapterFromConfig(coreConfig config.CoreConfig, sidecarConfig config.SidecarConfig,
    decider ToolCallDecider, logger *slog.Logger) (ClosableCoreAdapter, error)

// SidecarProcessSpecFor returns how to start the host for core sidecar-ts or sidecar-py.
func SidecarProcessSpecFor(core string, sidecarConfig config.SidecarConfig, logger *slog.Logger) (sidecar.ProcessSpec, error)

// SidecarEntryPathFor returns the file that must exist before the host can start.
func SidecarEntryPathFor(core string, sidecarConfig config.SidecarConfig) (string, error)

// NewProcessSidecarStarter returns a starter that checks entryPath exists, then calls sidecar.Start.
func NewProcessSidecarStarter(spec sidecar.ProcessSpec, entryPath string) SidecarStarter
```
| core | Language | Command | WorkingDirectory | entry file checked |
|---|---|---|---|---|
| `sidecar-ts` | `typescript` | `["node", "<home>/typescript/bin/forge-sidecar.mjs"]` | `<home>/typescript` | `<home>/typescript/bin/forge-sidecar.mjs` |
| `sidecar-py` | `python` | `["<home>/python/.venv/bin/python", "-m", "forge_sidecar"]` when that file exists, else `["python3", "-m", "forge_sidecar"]` | `<home>/python` | `<home>/python/forge_sidecar/__main__.py` |
`<home>` is `SidecarConfig.Home` (absolute, S09 §4.7); paths use `filepath.Join`. `Env` is nil, `HandshakeTimeout` is
`SidecarConfig.HandshakeTimeout`, `ShutdownGrace` and `MaxLineBytes` are 0 (S09 defaults), `Logger` is the given logger.
Any other core → `ErrInvalidInput{Field: "FORGE_CORE", Reason: "must be sidecar-ts or sidecar-py"}`.
`scripted` → `NewScriptedCoreAdapter(coreConfig.ScriptPath)` (S07 §4.4) wrapped in `scriptedClosableCoreAdapter`, whose
`Close` returns nil. A missing entry file → `apperrors.NewErrSidecarUnavailable(language, "<path> does not exist (check FORGE_SIDECAR_HOME)", statErr)`.

### 4.7 Errors and exit codes
No new error type and no command. Errors used: `ErrInvalidInput` (2), S07 `ErrCoreUpstream` (9) and `ErrCoreScriptInvalid`
(2, from the scripted constructor), S09 `ErrCapabilityNotSupported` (9), `ErrSidecarProtocolViolation` (9),
`ErrSidecarUnavailable` (9), `ErrSidecarClosed` (1), `ErrSidecarRunAborted` (10), and S09's others passed through unchanged.
Message examples: `invalid profile_name: must be one of architect, builder, interviewer, judge, researcher, spec_reviewer, verifier`;
`invalid run_id: run "run-20261128T090000-a1b2c3" is already running`;
`the typescript sidecar broke the protocol: agent.run returned stop_reason "done"`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/adapters/sidecar_core_adapter_wire.go | new | adapter | §4.3 structs, `toAgentRunParams`, `toAgentRunResult`, `checkAgentRunResult` (R09) | S07 `internal/adapters/core_adapter.go` (struct style) |
| 2 | internal/adapters/sidecar_core_adapter_runs.go | new | adapter | `activeRun`, `registerRun`, `unregisterRun`, `phaseForProfile` (§4.4), `guardRunRequest` (R04) | internal/services/project_service_guards.go (guard style) |
| 3 | internal/adapters/sidecar_core_adapter_handlers.go | new | adapter | `handlers()`, `handleNotification` (R10–R13), `handleGateRequest` (R14–R16), `denyDecision` | — |
| 4 | internal/adapters/sidecar_core_adapter_outcome.go | new | adapter | `decideOutcome` (§4.5), `sendAbort` (R17, R20), `emitClosingEvents` (R08, R18) | — |
| 5 | internal/adapters/sidecar_core_adapter.go | new | adapter | §4.1 interfaces, constructor, `Run`, `Fork`, `Close`, `ensureClient` (R01–R03, R21, R22) | S07 `internal/adapters/scripted_core_adapter.go` |
| 6 | internal/adapters/core_adapter_factory.go | new | adapter | §4.6 | — |
| 7 | internal/adapters/sidecar_core_adapter_fakes_test.go | new | test | `fakeSidecarClient`, `fakeSidecarStarter`, `recordingToolCallDecider` | internal/testutil/testutil.go (fake style) |
| 8 | internal/adapters/sidecar_core_adapter_test.go, sidecar_core_adapter_gate_test.go, core_adapter_factory_test.go | new | test | §7 rows | internal/services/project_service_test.go |
| 9 | docs/features/002-forge-v1/built/S17-sidecar-core-adapter.md | new | docs | what was built, the outcome table, what S15/S16 hosts must send | — |
Every function stays ≤ 40 lines and ≤ 2 levels of `if` nesting; `Run` is the sequence of §4.2 calling the helpers above.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `RunID` "" or `"../x"` | `ErrInvalidInput{Field: "run_id"}`, exit 2, no start, no event |
| E02 | `ProfileName` "admin" | `ErrInvalidInput{Field: "profile_name"}`, no start |
| E03 | blank `Prompt` / blank `Model` / `WorkingDirectory` "" or `rel/dir` / nil sink | `ErrInvalidInput` naming `prompt` / `model` / `working_directory` / `sink` |
| E04 | context cancelled before `Run` | result `aborted`, `context.Canceled`, starter never called, no event |
| E05 | starter fails (node missing) | the starter's `ErrSidecarUnavailable` (exit 9), no event; the next `Run` calls the starter again |
| E06 | capabilities `["agent.run"]` only | client closed, `ErrCapabilityNotSupported` naming `agent.abort`, exit 9 |
| E07 | two `Run` calls in a row | starter called once |
| E08 | same run id while the first is active (the fake's `agent.run` step calls `Run` again with that id before it returns) | the inner `Run` returns `ErrInvalidInput{Field: "run_id"}` and emits nothing; the outer run finishes normally |
| E09 | host result `stop_reason: "done"` | `ErrSidecarProtocolViolation`, stop reason `error`, events: run_started, error, usage, run_finished(`sidecar-failed-<run id>`) |
| E10 | host result session id `"../state"` or "" | same as E09, naming `session_id` |
| E11 | result usage `cost_usd: -1` or input tokens -5 | same as E09, naming `usage` |
| E12 | output schema given, result `completed` with no / `null` structured output | same as E09, naming `structured_output_json` |
| E13 | result `max_turns` with no structured output | accepted (only `completed` needs it) |
| E14 | blank usage model in result | filled with request `Model` |
| E15 | `agent.event` for unknown run id | dropped, no event anywhere |
| E16 | `agent.event` params not JSON object / method `agent.other` | dropped |
| E17 | event type `run_finished`, `usage`, `question` or `chat` | one `error` event, code `sidecar_event_rejected`; a 300-rune type is cut to 40 runes in the message |
| E18 | event data `"text"` (a string) or `[1]` | rejected as E17, reason `data must be a JSON object`; missing data is forwarded as `{}` |
| E19 | inner `event.run_id` differs | rejected as E17, reason `event run_id does not match` |
| E20 | host answers -32004 with data `{session_id:"sess-9", usage:{…, cost_usd:0.4}, stop_reason:"budget"}` | result `budget`, `SessionID` `sess-9`, nil error; closing events usage (cost 0.4) + run_finished(`sess-9`, `budget`); no error event |
| E21 | host sends `gate_decision` or `usage` event | `gate_decision` dropped silently; `usage` rejected as E17 |
| E22 | sink fails on a forwarded event | run stops: abort sent, result `error` with the sink error, no further `Emit` calls |
| E23 | sink fails on `run_started` | `Run` returns that error, `agent.run` never called, run unregistered |
| E24 | sink fails on closing `usage` | `Run` returns that error; `run_finished` not attempted |
| E25 | gate params `{bad json` / `input_json` missing | deny `invalid_request`; decider not called |
| E26 | gate for unknown run | deny `invalid_request`, no event |
| E27 | gate claims `phase: "deploy"` for a build run | deny `invalid_request`, `gate_decision` deny event |
| E28 | gate claims profile `judge` for a builder run | deny `invalid_request` |
| E29 | gate tool `Bash` not in request `AllowedTools` | deny `tool_not_allowed`; decider not called |
| E30 | decider returns `Allow: true, Capture: true` | answered `allow: false, capture: true`; event decision `capture` |
| E31 | decider nil | every gate request denied `gate_misconfigured` |
| E32 | `gate_decision` emit fails on an allow | answered deny `invalid_request` with reason `the decision could not be recorded`, run stops (E22) |
| E33 | unknown sidecar request method `fs.write` | `OnRequest` returns `ErrInvalidInput{Field: "method"}` (S09 answers -32603) |
| E34 | `agent.abort` itself fails | outcome unchanged; one extra `error` event with code `abort_failed` |
| E35 | host returns `ErrSidecarUpstream("overloaded")` | `ErrCoreUpstream` "the agent core failed: overloaded", exit 9, stop `error` |
| E36 | host returns -32004 / -32002 | `budget` + nil / `aborted` + `ErrSidecarRunAborted` (exit 10) |
| E37 | sidecar crashes mid-run (`ErrSidecarCrashed`) | stop `error`, error unchanged (exit 9), closing events emitted |
| E38 | `ResumeSessionID` "sess-1" and the run fails | `run_finished.session_id` = `sess-1`, `resumed_from_session_id` = `sess-1` |
| E39 | `Fork("")`, `Fork("a/b")` | `ErrInvalidInput{Field: "session_id"}`, no start |
| E40 | fork returns "" or the same id | `ErrSidecarProtocolViolation` |
| E41 | `Close` before any run / twice | nil, starter never called / nil |
| E42 | `Run` after `Close` | `ErrSidecarClosed` (exit 1), starter not called |
| E43 | events from run A arrive while run B is active | only A's sink gets them |
| E44 | nil `AllowedTools` / `WriteAllowlist` | sent as `[]` |
| E45 | `FORGE_CORE=sidecar-ts`, home without `typescript/bin/forge-sidecar.mjs` | factory returns no error; first `Run` returns `ErrSidecarUnavailable` naming the path, exit 9 |
| E46 | `FORGE_CORE=pi` / `scripted` with blank path / sidecar core with nil decider | `ErrInvalidInput` naming `FORGE_CORE` / `FORGE_CORE_SCRIPT` / `tool_call_decider` |
| E47 | the host sends an `agent.event` for a run id while `Run` is registering it | the event waits for `stateMutex`; `run_started` is the first event the sink sees, never overlapped |

## 7. Test plan (TDD order)
All tests are in package `adapters_test`, use `testutil.RecordingEventSink` (S07 §4.9), `testutil.AllowAllToolCallDecider`
/ `DenyAllToolCallDecider` (S08) and the fakes of §5 row 7. The fake client's `Call` for `agent.run` plays a per-test list of
steps (`notify` params, `gate` params, `cancel-check`, `return` result or error) by calling the captured handlers
synchronously; on a cancelled context it returns `apperrors.NewErrSidecarCallCancelled(method, ctx.Err())`. Table-driven where
3+ cases share a shape.

| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestNewSidecarCoreAdapterDoesNotStartTheSidecar | internal/adapters/sidecar_core_adapter_test.go | starter call count 0 after construction |
| T02 | R04 | unit | TestRunWithInvalidRequestReturnsInvalidInputAndStartsNothing | internal/adapters/sidecar_core_adapter_test.go | table E01–E03; field names; no events; starter 0 |
| T03 | R05 | unit | TestRunWithCancelledContextReturnsAbortedWithoutEvents | internal/adapters/sidecar_core_adapter_test.go | E04 |
| T04 | R02 | unit | TestRunStartsTheSidecarOnceAndReusesIt | internal/adapters/sidecar_core_adapter_test.go | E07; handlers passed are non-nil |
| T05 | R02 | unit | TestRunReturnsStarterErrorAndRetriesOnNextCall | internal/adapters/sidecar_core_adapter_test.go | E05; exit 9 |
| T06 | R03 | unit | TestRunRefusesSidecarWithoutAgentAbort | internal/adapters/sidecar_core_adapter_test.go | E06; fake client closed once |
| T07 | R07, R08 | unit | TestRunSendsWireParamsAndReturnsMappedResult | internal/adapters/sidecar_core_adapter_test.go | §4.3 example params byte-equal; result fields; events run_started, usage, run_finished in order |
| T08 | R07 | unit | TestRunSendsPhaseDerivedFromProfile | internal/adapters/sidecar_core_adapter_test.go | table of §4.4 (seven rows) |
| T09 | R08 | unit | TestRunFillsBlankUsageModelAndSendsEmptyListsNotNull | internal/adapters/sidecar_core_adapter_test.go | E14, E44 |
| T10 | R09, R18 | unit | TestRunWithInvalidWireResultReturnsProtocolViolation | internal/adapters/sidecar_core_adapter_test.go | table E09–E12; closing events with `sidecar-failed-<run id>` |
| T11 | R09 | unit | TestRunAcceptsMaxTurnsResultWithoutStructuredOutput | internal/adapters/sidecar_core_adapter_test.go | E13 |
| T12 | R06 | unit | TestRunWithActiveRunIdentifierReturnsInvalidInput | internal/adapters/sidecar_core_adapter_test.go | E08 (fake step calls `Run` with the same id before returning) |
| T13 | R10 | unit | TestRunForwardsAllowedHostEventsInOrder | internal/adapters/sidecar_core_adapter_test.go | four types forwarded with the run id and zero `At`; missing data → `{}` |
| T14 | R11 | unit | TestNotificationsForUnknownRunsOrBadParamsAreDropped | internal/adapters/sidecar_core_adapter_test.go | E15, E16 |
| T15 | R12 | unit | TestForbiddenOrMalformedHostEventsBecomeRejectionErrors | internal/adapters/sidecar_core_adapter_test.go | table E17–E19; code `sidecar_event_rejected`; 40-rune cut |
| T16 | R18, R19 | unit | TestRunUsesPartialResultFromHostErrorData | internal/adapters/sidecar_core_adapter_test.go | E20 and the -32002/-32003 variants: session id, usage and cost from `data`; bad `data` (session id `../x`) falls back to the placeholder; uses S09's `ErrSidecarBudgetExceeded`/`ErrSidecarRunAborted`/`ErrSidecarUpstream` with `Data` set |
| T17 | R13 | unit | TestHostGateDecisionEventsAreDroppedSilently | internal/adapters/sidecar_core_adapter_test.go | E21 |
| T18 | R17, R18 | unit | TestRunCancelledMidRunAbortsAndRecordsCost | internal/adapters/sidecar_core_adapter_test.go | caller cancels in a step; abort sent; `context.Canceled`; usage + run_finished(`aborted`), no error event |
| T19 | R17 | unit | TestRunStopsWhenSinkFailsInsideHandler | internal/adapters/sidecar_core_adapter_test.go | E22: abort sent; returns sink error; Emit call count stops |
| T20 | R07, R18 | unit | TestRunSinkFailuresOnFramingEvents | internal/adapters/sidecar_core_adapter_test.go | E23, E24 |
| T21 | R19 | unit | TestRunMapsHostErrorsToStopReasons | internal/adapters/sidecar_core_adapter_test.go | table E35–E37 + `ErrSidecarCallFailed`; error types and exit codes; error event codes |
| T22 | R18 | unit | TestFailedRunUsesResumeSessionIdentifier | internal/adapters/sidecar_core_adapter_test.go | E38 |
| T23 | R20 | unit | TestAbortFailureIsRecordedAndOutcomeKept | internal/adapters/sidecar_core_adapter_test.go | E34 |
| T24 | R14 | unit | TestGateDeniesRequestsThatDoNotMatchTheRun | internal/adapters/sidecar_core_adapter_gate_test.go | table E25–E29; decider call count 0 |
| T25 | R15 | unit | TestGateAsksDeciderWithTheRunsPhaseAndProfile | internal/adapters/sidecar_core_adapter_gate_test.go | recorded request has Forge's phase/profile and host tool/input/path/effect; answer equals decider's |
| T26 | R15 | unit | TestGateTurnsCaptureIntoNoAllowAndDeniesWithoutDecider | internal/adapters/sidecar_core_adapter_gate_test.go | E30, E31 |
| T27 | R16 | unit | TestGateEmitsOneDecisionEventPerAnswer | internal/adapters/sidecar_core_adapter_gate_test.go | allow / deny / capture → `gate_decision` data; no input in event |
| T28 | R16 | unit | TestGateDeniesWhenDecisionCannotBeRecorded | internal/adapters/sidecar_core_adapter_gate_test.go | E32 |
| T29 | R14 | unit | TestUnknownSidecarRequestReturnsError | internal/adapters/sidecar_core_adapter_gate_test.go | E33 |
| T30 | R21 | unit | TestForkValidatesIdentifiersAndMapsErrors | internal/adapters/sidecar_core_adapter_test.go | happy path; E39, E40; upstream → `ErrCoreUpstream` |
| T31 | R22 | unit | TestCloseIsIdempotentAndBlocksLaterCalls | internal/adapters/sidecar_core_adapter_test.go | E41, E42 |
| T32 | R23 | unit | TestEventsOfOneRunNeverReachAnotherRunsSink | internal/adapters/sidecar_core_adapter_test.go | E43 (run B's step sends A's run id while A is active through a blocking fake); E47 (a sink that records overlap sees `run_started` and a host event for the same run id never at once) |
| T33 | R23 | unit | TestSidecarCoreAdapterIsRaceFree | internal/adapters/sidecar_core_adapter_test.go | two runs on two goroutines with a `sync.WaitGroup` under `go test -race`; both results correct |
| T34 | R24 | unit | TestNewCoreAdapterFromConfigPicksTheCore | internal/adapters/core_adapter_factory_test.go | scripted (with S07 `core_pipeline.json`, `Close` nil), sidecar-ts, sidecar-py; E46 table |
| T35 | R25 | unit | TestSidecarProcessSpecForBuildsExactSpecs | internal/adapters/core_adapter_factory_test.go | §4.6 table for both cores, with a `t.TempDir()` home, Python with and without `.venv/bin/python` |
| T36 | R26 | unit | TestProcessStarterWithMissingEntryReturnsSidecarUnavailable | internal/adapters/core_adapter_factory_test.go | E45: exit 9, message names the path, no process |
| T37 | R26, R24 | e2e (handed to wire-wave-2) | TestAgentCommandWithMissingSidecarHomeExitsNine | tests/e2e/wave_02_e2e_test.go | real binary, `FORGE_CORE=sidecar-ts`, empty `FORGE_SIDECAR_HOME`: `forge status` exits 0 (lazy start) and the first command that runs an agent exits 9 naming `typescript/bin/forge-sidecar.mjs` |

## 8. Out of scope
- The TypeScript and Python hosts (S15, S16) and their SDK calls; this spec only defines what Go sends and accepts.
- The gate's rules (S08) and the event log, sessions and cost (S07).
- Retrying, restarting a crashed sidecar, or pooling several hosts (Q04).
- `text.extract` (S31 adds its own adapter over the Python host).
- Wiring. wire-wave-2 (S20) must, in `internal/app/app.go`: load `config.LoadCoreConfig()` and `config.LoadSidecarConfig()`,
  build `toolGateService` (S08), then `adapters.NewCoreAdapterFromConfig(coreConfig, sidecarConfig, toolGateService, logger)`,
  keep it on `App` as `CoreAdapter adapters.ClosableCoreAdapter`, and call `Close(ctx)` once when `cli.Execute` finishes.
  It must also add T37 to `tests/e2e/wave_02_e2e_test.go`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should `AgentRunRequest` carry the phase (a field owned by S07), so `builder` in `simulate` is labelled correctly? | Derive the phase from the profile (§4.4); no profile maps to `deploy`, so the gate never allows a live external write from an agent. |
| Q02 | Should S09's `agent.run` result schema gain `num_turns` (S07's `AgentRunResult.NumTurns`)? | `NumTurns` is 0 for sidecar runs. |
| Q03 | Should the `node` and `python3` commands be configurable (`FORGE_NODE_COMMAND` belongs to S34, wave 4; no Python variable exists)? | Fixed `node` and `python3` from `PATH`. |
| Q04 | Should the adapter restart a sidecar that crashed? | No: later calls return S09's crash or closed error (exit 9 or 1) until the process ends. |
| Q05 | Closed: 06-contracts.md §5 S17 now shows `NewSidecarCoreAdapter(starter SidecarStarter, decider ToolCallDecider)`. | This spec's `SidecarStarter` form (D01). |
| Q06 | A run that ends without a result is recorded under `sidecar-failed-<run id>`. Is a session file for a session that does not exist acceptable? | Yes, as S07 does for scripted failures; it keeps the cost in the build cost. |
| Q07 | Host contract for S15/S16 (they already say so): never send `run_started`, `usage` or `run_finished`; put the partial result in `error.data` for -32002/-32003/-32004; provide the entry files of §4.6. | Assumed; anything else is rejected (R12); host `gate_decision` events are dropped (R13). |
| Q08 | Closed: S09 R10 and §4.8 now give the four remote errors `Data json.RawMessage` and `ErrorData() json.RawMessage`. | The adapter reads `data` through `ErrorData()` (D09); a remote error without data uses zero usage and the placeholder session id (R18). |

## 10. Verification
```bash
gofmt -l internal/adapters
go build ./... && go vet ./...
go test -race ./internal/adapters/...
make verify
```
No Node or Python is needed for these tests. `make test-sidecars` is not affected (no host code changes).

## 11. Research notes
- `context.WithoutCancel` for the abort call after the caller cancelled (D08) — `.work/S17/research.md` #1.
- No result message on process failures → placeholder session id keeps the cost (D09); fork ids differ (D14) — #2.
- Dropped: a Go-side token backstop on host `usage` events (hosts send none and enforce the budget themselves, D07).
- A cancelled request still gets a response and the cancel may be ignored → always send `agent.abort`, never wait on it (D08) — #3.
