# S07 · Core adapter contract

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 1 · **Depends on:** S02
- **Requirements covered:** REQ-C02, REQ-NF03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Every Forge phase after intake runs an AI agent (researcher, architect, builder, judge). The PRD keeps the agent core
swappable behind one adapter, so Forge never codes against SDK types (PRD §5.1), and it shows build cost live (PRD §15, §5.2).
Today there is no `internal/adapters/` package at all, no event log and no session record. The only stored files are
`state.json` (`internal/repositories/project_repository.go:15`) and FileStore cannot append yet (`internal/storage/file_store.go:15-21`;
S02 adds `AppendFile`). The only settings are `FORGE_DIR` and `FORGE_LOG_LEVEL` (`internal/config/config.go:20-23`).

This spec defines the contract every later agent call goes through: `CoreAdapter`, `JudgeAdapter` and the `Event` model
(`06-contracts.md` §5 S07). It adds scripted adapters that replay a JSON script, so every test and e2e run is offline and
deterministic. It adds the core settings (`FORGE_CORE`, `FORGE_CORE_SCRIPT`, models) and the `EventLogService`, which appends
events to `.forge/events.jsonl`, keeps one record per agent session in `.forge/sessions/`, and adds each run's cost to the
project's build cost through S03's `AddBuildCost`. The real sidecar core (S17) and the codex judge (S18) implement this contract later.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL define `CoreAdapter`, `JudgeAdapter`, `EventSink`, the request, result, usage and event types, the stop-reason and event-type constants and one payload struct per event type in `internal/adapters`, exactly as in §4.1–§4.3, and no file in `internal/adapters` SHALL import a package outside the Go standard library and `harness_cli/internal/...`. |
| R02 | WHEN `LoadCoreConfig()` is called THE SYSTEM SHALL read `FORGE_CORE` (default `sidecar-ts`), `FORGE_CORE_SCRIPT` (default empty), `FORGE_BUILDER_MODEL` (default `claude-opus-5-5`) and `FORGE_HELPER_MODEL` (default `claude-haiku-5-5`) through S02's shared readers (`readChoiceEnvOrDefault` for `FORGE_CORE`, `readEnvOrDefault` for the others). An unset or empty value takes the default; values are not trimmed, like every other Forge setting. |
| R03 | IF `FORGE_CORE` is not exactly `sidecar-ts`, `sidecar-py` or `scripted` THEN `LoadCoreConfig` SHALL return `ErrInvalidInput` naming `FORGE_CORE`. IF `FORGE_CORE` is `scripted` and `FORGE_CORE_SCRIPT` is blank (empty or only spaces) THEN it SHALL return `ErrInvalidInput` naming `FORGE_CORE_SCRIPT`. |
| R04 | WHEN `NewScriptedCoreAdapter(scriptPath)` or `NewScriptedJudgeAdapter(scriptPath)` is called THE SYSTEM SHALL read and check the whole script file once (format §4.5) and return an adapter. |
| R05 | IF the script file is missing or unreadable, is not valid JSON, has an unknown field, has a `schema_version` other than 1, or breaks an entry rule of §4.5 THEN the constructor SHALL return `ErrCoreScriptInvalid` (exit 2) naming the path and the reason, and no adapter. |
| R06 | WHEN the scripted core's `Run` is called THE SYSTEM SHALL pick the first `core` entry in file order whose `profile` equals the request's `ProfileName`, whose `prompt_contains` is a substring of `Prompt`, and whose `max_uses` is 0 or not yet spent. |
| R07 | WHEN a core entry with a `result` matches THE SYSTEM SHALL emit, in order, `run_started`, each of the entry's events, one `usage` event and one `run_finished` event, and return the entry's result. A blank usage `model` SHALL be filled with the request's `Model`. |
| R08 | IF no core entry matches THEN `Run` SHALL emit nothing and return `ErrScriptedCallUnmatched` (exit 9) naming the profile, the first 80 characters (runes) of the prompt and the script path. |
| R09 | IF the request has `OutputSchemaJSON` and the matched entry's result has no `structured_output` THEN `Run` SHALL emit nothing and return `ErrCoreScriptInvalid` naming the entry index. |
| R10 | WHEN a core entry with a `failure` matches THE SYSTEM SHALL emit `run_started`, an `error` event, a `usage` event and a `run_finished` event with stop reason `error`, and return a result with stop reason `error` plus `ErrCoreUpstream` (exit 9) carrying the failure message. |
| R11 | IF the context is already cancelled, or is cancelled between two events, THEN `Run` SHALL emit no further event and return a result with stop reason `aborted` and the context's error. |
| R12 | IF `sink.Emit` returns an error THEN `Run` SHALL stop emitting and return that error unchanged. |
| R13 | WHEN the scripted core's `Fork(sessionID)` is called with a non-blank id THE SYSTEM SHALL return `<sessionID>-fork-<n>`, where n counts this adapter's forks from 1. IF the id is blank THEN it SHALL return `ErrInvalidInput` naming `session_id`. |
| R14 | WHEN the scripted judge's `Judge` is called THE SYSTEM SHALL pick the first `judge` entry in file order whose `rubric_contains` is a substring of `RubricText`, whose `materials_contains` is a substring of `MaterialsJSON`, and whose `max_uses` is 0 or not spent, and return its result. IF none matches THEN it SHALL return `ErrScriptedCallUnmatched`. IF the entry has a `failure` THEN it SHALL return `ErrCoreUpstream`. IF the context is cancelled THEN it SHALL return the context's error. |
| R15 | WHEN `EventLogService.Emit(event)` is called with a valid event THE SYSTEM SHALL set `At` to the service clock when it is zero, set `schema_version` 1, pass `Data` through the redactor, and append the event as one JSON line ending in `\n` to `.forge/events.jsonl` with one `AppendFile` call. Empty `Data` SHALL be stored as `{}`. |
| R16 | IF the event has a blank `RunID`, a `Type` that is not one of the twelve event types, or `Data` that is not a JSON object THEN `Emit` SHALL log and return `ErrInvalidEvent` (exit 1) naming the field, and write nothing. |
| R17 | IF the redacted `Data` is not a JSON object THEN `Emit` SHALL store `{"redaction_failed":true}` instead. IF the redacted `Data` is larger than 65 536 bytes THEN it SHALL store `{"truncated":true,"original_bytes":<n>}` instead. |
| R18 | IF appending to `events.jsonl` fails THEN `Emit` SHALL log and return `ErrSavingEvent` (exit 1) with the cause kept. |
| R19 | WHEN a `run_finished` event is emitted THE SYSTEM SHALL check its payload, then (after the event line is appended) save `sessions/<session_id>.json`, then add the run's cost increment (§4.7) to the build cost through `BuildCostRecorder.AddBuildCost`. An increment of 0 SHALL not call the recorder. |
| R20 | IF a `run_finished` payload has a blank `session_id`, or a `session_id` or `resumed_from_session_id` that does not match `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`, or a negative or non-finite `cost_usd` THEN `Emit` SHALL return `ErrInvalidEvent` naming the field and write nothing (no event line, no session file). |
| R21 | IF saving the session record fails THEN `Emit` SHALL log and return `ErrSavingSession` (exit 1) and not add cost. IF `AddBuildCost` fails THEN `Emit` SHALL log and return `ErrRecordingBuildCost` (exit 1) with the cause kept. |
| R22 | WHEN the run resumed session P (`resumed_from_session_id` = P) and P has a session record THE SYSTEM SHALL compute the increment as reported cost minus P's `last_reported_cost_usd` when the reported cost is at least that value, and as the reported cost otherwise. Without a resumed session, or without P's record, the increment SHALL be the reported cost. |
| R23 | WHEN `ListEvents(runID)` is called THE SYSTEM SHALL return the events of that run in file order (all events when `runID` is blank). A missing file SHALL give an empty, non-nil list. |
| R24 | IF an `events.jsonl` line is blank, not valid JSON, not an object, or has a `schema_version` other than 1, or reading fails THEN `ListEvents` SHALL log and return `ErrLoadingEvents` (exit 1), naming the 1-based line number when a line is at fault. |
| R25 | WHEN `FindSession(sessionID)` is called THE SYSTEM SHALL return the saved record. IF the id breaks the R20 pattern THEN it SHALL return `ErrInvalidInput` naming `session_id`. IF there is no record THEN it SHALL return `ErrSessionNotFound` (exit 3). IF loading fails THEN it SHALL log and return `ErrLoadingSession` (exit 1). |
| R26 | THE SYSTEM SHALL give every core error an `Error()` message, an `ExitCode()` and an `ErrorCode()` as listed in §4.8, and every wrapping error SHALL implement `Unwrap()`. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Names and fields are the `06-contracts.md` §5 S07 block. This spec adds json tags, `NumTurns` on `AgentRunResult`, `SchemaVersion` on `Event`, constants, payload structs, `SessionRecord`, the repositories, the config and the errors. | 06-contracts.md §5 S07 (owner refines) |
| D02 | The `[]byte` JSON fields (`OutputSchemaJSON`, `StructuredOutputJSON`, `MaterialsJSON`, `VerdictJSON`) are declared as `json.RawMessage`. A `[]byte` value is still assignable to them, so callers written against the contract compile, and scripts and stored files hold real JSON instead of base64. These json tags (`output_schema`, `structured_output`) are the names used in scripts (§4.5) and `.forge/` files only. The sidecar wire uses S09's names with the `_json` suffix (`output_schema_json`, `structured_output_json`, S09 D10); S17 owns the wire structs and maps between the two (S17 D12). | 06-contracts.md §6; S09 D10; S17 D12 |
| D03 | Forge's Go code never imports an SDK. Adapters speak only Forge types; a test parses every `internal/adapters/*.go` file and fails on any import outside the standard library and `harness_cli/internal/`. | PRD §5.1; 05-architecture.md §1; REQ-C02 |
| D04 | A run emits exactly one `usage` event, carrying the run's final totals, and cost is accounted once, on `run_finished`. Per-step sums are never added up. | https://code.claude.com/docs/en/agent-sdk/cost-tracking (research.md #2) |
| D05 | Resume rule for cost (R22): subtract the resumed session's last reported cost when the new report is at least that large, otherwise take the report as is. This is right both for SDK versions that report cumulative session totals and for older ones that start at zero. | https://code.claude.com/docs/en/agent-sdk/cost-tracking (research.md #2) |
| D06 | Build cost is labelled an estimate (the SDK's `total_cost_usd` is "not authoritative billing data"). It is never used for billing. | https://code.claude.com/docs/en/agent-sdk/cost-tracking (research.md #2) |
| D07 | Stop reasons are `completed`, `max_turns`, `budget`, `aborted`, `error`. Sidecar adapters map SDK result subtypes as in §4.1 (`success`→`completed`, `error_max_turns`→`max_turns`, `error_max_budget_usd`→`budget`, abort→`aborted`, any other error subtype→`error`). | 06-contracts.md §5 S07; https://code.claude.com/docs/en/agent-sdk/typescript (research.md #1) |
| D08 | `TokenBudget` stays a token cap. The SDK only has a USD cap (`maxBudgetUsd`), so the sidecars (S15/S16) enforce tokens themselves. Nothing here enforces it. | https://code.claude.com/docs/en/agent-sdk/typescript (research.md #1) |
| D09 | The scripted script is JSON with `schema_version: 1`, read with `DisallowUnknownFields`, so a typo such as `prompt_contain` fails loudly instead of matching every prompt. | 05-architecture.md §8.1 (fail closed); SPEC-NOTES S07 ("unmatched = clear error") |
| D10 | Matching is first entry in file order, by exact profile plus prompt substring, with optional `max_uses`. That keeps scripts deterministic and lets one script serve a whole pipeline. | SPEC-NOTES S07 ("match profile + prompt substring") |
| D11 | The scripted adapter never fills in a structured output it was not given (R09); a missing one is a script bug, not an agent answer. | 05-architecture.md §8.1 (unknown ≠ pass) |
| D12 | An unmatched scripted call and a scripted `failure` both use exit 9, "a needed tool is broken": the core could not serve the call. | 06-contracts.md §3 row 9 (Q04 records the choice) |
| D13 | `ErrCoreScriptInvalid` uses exit 2: the script is input given through `FORGE_CORE_SCRIPT`. | 06-contracts.md §3 row 2; `internal/config/config.go:44-46` (bad env value → `ErrInvalidInput`) |
| D14 | `EventLogService` stamps `At` with its injected clock when an adapter leaves it zero; adapters do not hold a clock. | `internal/services/project_service.go:39` (clock injection); 05-architecture.md §2 (adapters hold no business rules) |
| D15 | Event data passes through an `EventRedactor` before it is stored. S13 supplies the real one through wiring; until then the wiring passes `NewPassThroughEventRedactor()`. A redaction that breaks the JSON stores a marker, never the raw text. | 06-contracts.md §5 S07 ("redaction-ready (S13 hooks in via wiring)"); 05-architecture.md §8.3 |
| D16 | Order on `run_finished`: append event, save session, add cost. The event log is the record of what happened; a later failure is reported, never hidden. | 05-architecture.md §7 (JSONL is append-only); REQ-NF03 |
| D17 | Session ids must match `^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$` before they become a file name, so `../state` can never escape `sessions/`. | 05-architecture.md §8.1; 06-contracts.md §2 (`sessions/<session-id>.json`) |
| D18 | `SessionRecord` lives in `internal/adapters` because S07 owns no models file (Q01). | 08-workflow.md S07 Owns |
| D19 | The build-cost dependency is a local interface `BuildCostRecorder{AddBuildCost(costUSD float64) error}`, which S03's `PhaseService` satisfies. S07 relies only on that method shape from 06-contracts.md, because S03 is in the same wave. | 06-contracts.md §5 S03; WRITER-BRIEF §4 (same-wave rule) |
| D20 | The scripted adapters guard their use counters with a `sync.Mutex`, because research facets call the core from `RunBounded` workers. `internal/adapters` is a package where concurrency is allowed (Q06). | 05-architecture.md §6; decisions.md D06 |
| D21 | Adapter tests are in package `adapters_test`, because `internal/testutil/core_fakes.go` imports `adapters` and an in-package test would make an import cycle. | Go import rules; 05-architecture.md §3.6 (fakes in testutil) |
| D22 | `events.jsonl` lines are compact JSON with HTML escaping off; a blank line in the middle is corrupt, and only the empty piece after the final `\n` is ignored. | https://jsonlines.org/ (research.md #3) |
| D23 | `outcome_check` is the twelfth event type, because S54's agent-eval producer must write it and `Emit` rejects unknown types (R16). Its payload is named `OutcomeCheckPayload`, the name S54 §4.4 binds to. A script may not contain it: outcome checks are computed from the final state by the producer, never replayed from a script or taken from the agent's text. | S54 §4.4 and D14; S41 R05 (ignores the type); cross-spec S07 |

## 4. Contracts

### 4.1 Core adapter (`internal/adapters/core_adapter.go`)
```go
// Package adapters holds Forge's interfaces to things outside the process and their implementations.
// Adapters speak only Forge types, return raw or classification errors, and never log.
package adapters

// The reasons a run can stop.
const (
    StopReasonCompleted = "completed"
    StopReasonMaxTurns  = "max_turns"
    StopReasonBudget    = "budget"
    StopReasonAborted   = "aborted"
    StopReasonError     = "error"
)

// CoreAdapter runs one agent call on whichever agent core is configured.
type CoreAdapter interface {
    Run(ctx context.Context, request AgentRunRequest, sink EventSink) (AgentRunResult, error)
    Fork(ctx context.Context, sessionID string) (string, error) // returns the new session id
}

// AgentRunRequest is everything a core needs to run one agent call.
type AgentRunRequest struct {
    RunID            string          `json:"run_id"`
    ProfileName      string          `json:"profile_name"`
    SystemPrompt     string          `json:"system_prompt"`
    Prompt           string          `json:"prompt"`
    Model            string          `json:"model"`
    AllowedTools     []string        `json:"allowed_tools"`
    WriteAllowlist   []string        `json:"write_allowlist"`
    MaxTurns         int             `json:"max_turns"`
    TokenBudget      int             `json:"token_budget"`
    OutputSchemaJSON json.RawMessage `json:"output_schema,omitempty"`
    ResumeSessionID  string          `json:"resume_session_id,omitempty"`
    WorkingDirectory string          `json:"working_directory"`
}

// AgentRunResult is what a finished agent call returns.
type AgentRunResult struct {
    SessionID            string          `json:"session_id"`
    FinalText            string          `json:"final_text"`
    StructuredOutputJSON json.RawMessage `json:"structured_output,omitempty"`
    Usage                Usage           `json:"usage"`
    StopReason           string          `json:"stop_reason"`
    NumTurns             int             `json:"num_turns"`
}

// Usage is the token count and estimated cost of one run (an estimate, not billing data).
type Usage struct {
    Model            string  `json:"model"`
    InputTokens      int     `json:"input_tokens"`
    OutputTokens     int     `json:"output_tokens"`
    CacheReadTokens  int     `json:"cache_read_tokens"`
    CacheWriteTokens int     `json:"cache_write_tokens"`
    CostUSD          float64 `json:"cost_usd"`
}

// SessionRecord is what Forge keeps about one agent session in sessions/<session-id>.json.
// Builders may read it; judges never do.
type SessionRecord struct {
    SchemaVersion        int       `json:"schema_version"` // 1
    SessionID            string    `json:"session_id"`
    RunID                string    `json:"run_id"`          // the latest run that used the session
    ProfileName          string    `json:"profile_name"`
    ResumedFromSessionID string    `json:"resumed_from_session_id,omitempty"`
    StopReason           string    `json:"stop_reason"`
    RunCount             int       `json:"run_count"`
    LastReportedCostUSD  float64   `json:"last_reported_cost_usd"`
    Usage                Usage     `json:"usage"`
    CreatedAt            time.Time `json:"created_at"`
    UpdatedAt            time.Time `json:"updated_at"`
}

// CurrentSessionRecordSchemaVersion is the version of sessions/<id>.json.
const CurrentSessionRecordSchemaVersion = 1
```

How a sidecar core (S15/S16/S17) maps the Claude Agent SDK result (`SDKResultMessage`, https://code.claude.com/docs/en/agent-sdk/typescript):

| SDK field / subtype | Forge field |
|---|---|
| `session_id` | `SessionID` |
| `result` (success only) | `FinalText` |
| `structured_output` | `StructuredOutputJSON` |
| `num_turns` | `NumTurns` |
| `total_cost_usd` | `Usage.CostUSD` |
| `usage.input_tokens` / `output_tokens` / `cache_read_input_tokens` / `cache_creation_input_tokens` | `Usage.InputTokens` / `OutputTokens` / `CacheReadTokens` / `CacheWriteTokens` |
| subtype `success` / `error_max_turns` / `error_max_budget_usd` / aborted / any other `error_*` | `completed` / `max_turns` / `budget` / `aborted` / `error` |

### 4.2 Judge adapter (`internal/adapters/judge_adapter.go`)
```go
// JudgeAdapter asks an isolated judge for a verdict. It never sees builder sessions.
type JudgeAdapter interface {
    Judge(ctx context.Context, request JudgeRequest) (JudgeResult, error)
}

// JudgeRequest is one rubric, the materials to judge and the verdict schema.
type JudgeRequest struct {
    RunID            string          `json:"run_id"`
    RubricText       string          `json:"rubric_text"`
    MaterialsJSON    json.RawMessage `json:"materials"`
    OutputSchemaJSON json.RawMessage `json:"output_schema,omitempty"`
    Model            string          `json:"model"`
}

// JudgeResult is the verdict and which model family gave it.
type JudgeResult struct {
    VerdictJSON json.RawMessage `json:"verdict"`
    ModelFamily string          `json:"model_family"`
    FellBack    bool            `json:"fell_back"`
    Usage       Usage           `json:"usage"`
}
```

### 4.3 Events (`internal/adapters/events.go`)
```go
// CurrentEventSchemaVersion is the version of one line of events.jsonl.
const CurrentEventSchemaVersion = 1

// The event types. No other value is valid.
const (
    EventTypeRunStarted    = "run_started"
    EventTypeAssistantText = "assistant_text"
    EventTypeToolCall      = "tool_call"
    EventTypeToolResult    = "tool_result"
    EventTypeGateDecision  = "gate_decision"
    EventTypeUsage         = "usage"
    EventTypeRunFinished   = "run_finished"
    EventTypeError         = "error"
    EventTypePhaseChanged  = "phase_changed"
    EventTypeQuestion      = "question"
    EventTypeAnswer        = "answer"
    EventTypeOutcomeCheck  = "outcome_check" // a final-state check of one agent eval run (S54 §4.4, S41 R05)
)

// EventTypes lists every valid event type in a fixed order (used by checks and tests).
var EventTypes = []string{ /* the twelve constants above, in that order */ }

// Event is one thing that happened during a run: one line of events.jsonl.
type Event struct {
    At            time.Time       `json:"at"`
    RunID         string          `json:"run_id"`
    Type          string          `json:"type"`
    Data          json.RawMessage `json:"data"`
    SchemaVersion int             `json:"schema_version"`
}

// EventSink receives events while a run is going on.
type EventSink interface {
    Emit(event Event) error
}

// One payload struct per event type. Producers may add fields; readers ignore unknown ones.
type RunStartedData    struct { ProfileName string `json:"profile_name"`; Model string `json:"model"`; ResumeSessionID string `json:"resume_session_id,omitempty"` }
type AssistantTextData struct { Text string `json:"text"` }
type ToolCallData      struct { ToolUseID string `json:"tool_use_id"`; ToolName string `json:"tool_name"`; Input json.RawMessage `json:"input"` }
type ToolResultData    struct { ToolUseID string `json:"tool_use_id"`; IsError bool `json:"is_error"`; Text string `json:"text"` }
type GateDecisionData  struct { ToolName string `json:"tool_name"`; Decision string `json:"decision"` /*allow|deny|capture*/; Reason string `json:"reason"` }
type UsageData         struct { Usage Usage `json:"usage"` }
type RunFinishedData   struct { ProfileName string `json:"profile_name"`; SessionID string `json:"session_id"`
    ResumedFromSessionID string `json:"resumed_from_session_id,omitempty"`; StopReason string `json:"stop_reason"`; NumTurns int `json:"num_turns"`; Usage Usage `json:"usage"` }
type ErrorData         struct { Message string `json:"message"`; Code string `json:"code,omitempty"` }
type PhaseChangedData  struct { Phase string `json:"phase"`; Status string `json:"status"` }
type QuestionData      struct { QuestionID string `json:"question_id"`; Text string `json:"text"` }
type AnswerData        struct { QuestionID string `json:"question_id"`; Text string `json:"text"` }
type OutcomeCheckPayload struct { Assertion string `json:"assertion"`; Passed bool `json:"passed"`; Message string `json:"message"` }
```
(Each payload struct is written one field per line in the real file; the compact form above saves space.)

### 4.4 Scripted adapters (`internal/adapters/scripted_script.go`, `scripted_core_adapter.go`, `scripted_judge_adapter.go`)
```go
// NewScriptedCoreAdapter loads a script file and returns a core that replays it. Used by tests and e2e runs.
func NewScriptedCoreAdapter(scriptPath string) (CoreAdapter, error)
// NewScriptedJudgeAdapter loads a script file and returns a judge that replays its "judge" entries.
func NewScriptedJudgeAdapter(scriptPath string) (JudgeAdapter, error)

// Script file shapes (unexported; read with DisallowUnknownFields).
type scriptFile struct { SchemaVersion int `json:"schema_version"`; Core []scriptCoreEntry `json:"core"`; Judge []scriptJudgeEntry `json:"judge"` }
type scriptCoreEntry struct { Profile string `json:"profile"`; PromptContains string `json:"prompt_contains"`; MaxUses int `json:"max_uses"`
    Events []scriptEvent `json:"events"`; Result *AgentRunResult `json:"result"`; Failure *scriptFailure `json:"failure"` }
type scriptJudgeEntry struct { RubricContains string `json:"rubric_contains"`; MaterialsContains string `json:"materials_contains"`; MaxUses int `json:"max_uses"`
    Result *JudgeResult `json:"result"`; Failure *scriptFailure `json:"failure"` }
type scriptEvent struct { Type string `json:"type"`; Data json.RawMessage `json:"data"` }
type scriptFailure struct { Message string `json:"message"`; Usage Usage `json:"usage"` }
```
The adapter structs hold the loaded script, the path, one `sync.Mutex` and a `[]int` of uses per entry (D20). Only the
matching step holds the lock; events are emitted without it. Events emitted by the scripted core have a zero `At` (D14).
Payloads it builds: `run_started` = `RunStartedData{request.ProfileName, request.Model, request.ResumeSessionID}`;
`usage` = `UsageData{result.Usage}`; `run_finished` = `RunFinishedData{ProfileName, result.SessionID, request.ResumeSessionID,
result.StopReason, result.NumTurns, result.Usage}`; `error` = `ErrorData{Message: failure.Message, Code: "upstream"}`. For a failure the
`run_finished` session id is `request.ResumeSessionID` when set, else `scripted-failed-<entry index>`.

### 4.5 Script file format (`internal/testutil/testdata/scripts/core_pipeline.json`)
```json
{
  "schema_version": 1,
  "core": [
    {
      "profile": "researcher",
      "prompt_contains": "facet: legal",
      "max_uses": 1,
      "events": [
        { "type": "assistant_text", "data": { "text": "Checking anti-spam law" } },
        { "type": "tool_call", "data": { "tool_use_id": "t1", "tool_name": "WebFetch", "input": { "url": "https://example.com/law" } } },
        { "type": "tool_result", "data": { "tool_use_id": "t1", "is_error": false, "text": "page text" } }
      ],
      "result": {
        "session_id": "sess-legal-1",
        "final_text": "Found 2 claims",
        "structured_output": { "claims": [] },
        "stop_reason": "completed",
        "num_turns": 3,
        "usage": { "model": "", "input_tokens": 1200, "output_tokens": 300, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0315 }
      }
    },
    { "profile": "builder", "prompt_contains": "node: send_email", "failure": { "message": "upstream overloaded" } }
  ],
  "judge": [
    {
      "rubric_contains": "faithfulness",
      "materials_contains": "",
      "result": { "verdict": { "pass": true, "score": 0.9 }, "model_family": "gpt", "fell_back": false,
                  "usage": { "model": "gpt-5", "input_tokens": 800, "output_tokens": 60, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.004 } }
    }
  ]
}
```
Rules checked at load (each failure is `ErrCoreScriptInvalid` with this exact reason, `<i>` is the 0-based entry index):

| rule | reason |
|---|---|
| file can be read | `cannot read the script: <cause>` |
| valid JSON, no unknown field, one JSON value | `not a valid script: <cause>` |
| `schema_version` is 1 | `schema_version must be 1` |
| core entry has a non-blank `profile` | `core entry <i>: profile is required` |
| exactly one of `result` and `failure` (core and judge) | `core entry <i>: needs exactly one of result or failure` |
| `failure.message` is not blank | `core entry <i>: failure message is required` |
| `result.session_id` is not blank | `core entry <i>: result session_id is required` |
| `result.stop_reason` is one of the five stop reasons | `core entry <i>: unknown stop_reason "<value>"` |
| `max_uses` ≥ 0 | `core entry <i>: max_uses must be 0 or more` |
| each event type is a known type other than `run_started`, `usage`, `run_finished` (the adapter adds those) and `outcome_check` (D23) | `core entry <i>: event type "<value>" is not allowed in a script` |
| each event's `data` is a JSON object | `core entry <i>: event <j> data must be a JSON object` |
| judge `result.verdict` is a JSON object | `judge entry <i>: verdict must be a JSON object` |
| (at run time) structured output asked for but not scripted | `core entry <i>: request asks for structured output but the entry has none` |

The same file serves both adapters; a file may have only `core` or only `judge` entries. The path may be relative (to the
working folder) or absolute, and may contain spaces.

### 4.6 Core config (`internal/config/core_config.go`)
```go
// Core names FORGE_CORE accepts.
const (
    CoreSidecarTypeScript = "sidecar-ts"
    CoreSidecarPython     = "sidecar-py"
    CoreScripted          = "scripted"
)
// Environment variable names and defaults for the agent core.
const (
    CoreEnvName          = "FORGE_CORE"
    CoreScriptEnvName    = "FORGE_CORE_SCRIPT"
    BuilderModelEnvName  = "FORGE_BUILDER_MODEL"
    HelperModelEnvName   = "FORGE_HELPER_MODEL"
    DefaultCore          = CoreSidecarTypeScript
    DefaultBuilderModel  = "claude-opus-5-5"
    DefaultHelperModel   = "claude-haiku-5-5"
)
// CoreConfig is the agent-core settings.
type CoreConfig struct { Core string; ScriptPath string; BuilderModel string; HelperModel string }
// LoadCoreConfig reads the core settings from the environment.
func LoadCoreConfig() (CoreConfig, error)
```
It uses S02's shared readers in package `config` (S02 §4.6): `readChoiceEnvOrDefault(CoreEnvName, DefaultCore, allowedCores)` with
`allowedCores = []string{CoreSidecarTypeScript, CoreSidecarPython, CoreScripted}`, and `readEnvOrDefault` for the script path and the
two models. It adds no private env reader of its own. The script check is `strings.TrimSpace(ScriptPath) == ""`. Errors: `ErrInvalidInput{Field: "FORGE_CORE", Reason: "must be one of sidecar-ts, sidecar-py, scripted"}`
and `ErrInvalidInput{Field: "FORGE_CORE_SCRIPT", Reason: "is required when FORGE_CORE is scripted"}`. The script file itself is
read by `NewScriptedCoreAdapter`, not here.

### 4.7 Repositories and the event log service
```go
// internal/repositories/event_repository.go
const eventLogFileName = "events.jsonl"
// EventRepository appends to and reads .forge/events.jsonl.
type EventRepository interface {
    AppendEvent(event adapters.Event) error     // one compact JSON line, HTML escaping off, one AppendFile call
    ListEvents() ([]adapters.Event, error)       // file order; missing file → empty list; bad line → ErrEventLogCorrupt
}
func NewEventRepository(fileStore storage.FileStore) EventRepository

// internal/repositories/session_repository.go
const sessionsDirectory = "sessions"
// SessionRepository saves and loads sessions/<session-id>.json (pretty JSON, atomic WriteFile).
type SessionRepository interface {
    SaveSession(record *adapters.SessionRecord) error
    FindSession(sessionID string) (*adapters.SessionRecord, error) // missing → error matching fs.ErrNotExist
}
func NewSessionRepository(fileStore storage.FileStore) SessionRepository
```
The repositories take ids the service has already checked (R20). `ListEvents` returns `ErrEventLogCorrupt` for a blank,
undecodable or non-object line, or a `schema_version` other than 1, and the raw error for a read failure.

```go
// internal/services/event_log_service.go
// EventLogService is the EventSink every run writes to. It logs events, keeps session records and adds build cost.
type EventLogService interface {
    adapters.EventSink                                        // Emit(event adapters.Event) error
    ListEvents(runID string) ([]adapters.Event, error)
    FindSession(sessionID string) (*adapters.SessionRecord, error)
}
// BuildCostRecorder adds a run's cost to the project's build cost. S03's PhaseService satisfies it.
type BuildCostRecorder interface { AddBuildCost(costUSD float64) error }
// EventRedactor removes secrets from event text. S13 supplies the real one through wiring.
type EventRedactor interface { RedactText(text string) string }
// NewPassThroughEventRedactor returns a redactor that changes nothing (used until S13 is wired).
func NewPassThroughEventRedactor() EventRedactor
// NewEventLogService builds the service.
func NewEventLogService(eventRepository repositories.EventRepository, sessionRepository repositories.SessionRepository,
    buildCostRecorder BuildCostRecorder, redactor EventRedactor, logger *slog.Logger, clock func() time.Time) EventLogService
```
`EventLogService` is used by one goroutine at a time, like S03's `PhaseService` (S03 D23); it holds no lock. Fan-out callers buffer
events per worker and forward them after `RunBounded` returns (Q08).
Files: `event_log_service.go` (interface, constructor, `Emit`, `ListEvents`, `FindSession`), `event_log_service_guards.go`
(`guardEventIsValid`, `guardRunFinishedIsValid`, `guardSessionIdentifierIsSafe`), `event_log_service_sessions.go`
(`recordFinishedRun`, `computeCostIncrement`). Constants: `maxEventDataBytes = 65536`,
`sessionIdentifierPattern = "^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$"`.

Cost increment (R22), with `reported = data.Usage.CostUSD` and `previous` = the resumed session's `LastReportedCostUSD` (0 if none):
`increment = reported - previous` when `reported >= previous`, else `increment = reported`.
The saved record for `data.SessionID`: created with `CreatedAt = now` and `RunCount = 1`, or updated with `RunCount + 1`;
`RunID`, `ProfileName`, `ResumedFromSessionID`, `StopReason`, `Usage`, `LastReportedCostUSD = reported`, `UpdatedAt = now`.
When `SessionID == ResumedFromSessionID` (the SDK resumes in place), it is one record, read once and updated.

`events.jsonl` example (one line per event):
```json
{"at":"2026-11-28T09:00:00Z","run_id":"run-20261128T090000-a1b2c3","type":"run_started","data":{"profile_name":"researcher","model":"claude-opus-5-5"},"schema_version":1}
{"at":"2026-11-28T09:00:00Z","run_id":"run-20261128T090000-a1b2c3","type":"run_finished","data":{"profile_name":"researcher","session_id":"sess-legal-1","stop_reason":"completed","num_turns":3,"usage":{"model":"claude-opus-5-5","input_tokens":1200,"output_tokens":300,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.0315}},"schema_version":1}
```

`sessions/sess-legal-1.json` example:
```json
{
  "schema_version": 1,
  "session_id": "sess-legal-1",
  "run_id": "run-20261128T090000-a1b2c3",
  "profile_name": "researcher",
  "stop_reason": "completed",
  "run_count": 1,
  "last_reported_cost_usd": 0.0315,
  "usage": { "model": "claude-opus-5-5", "input_tokens": 1200, "output_tokens": 300, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0315 },
  "created_at": "2026-11-28T09:00:00Z",
  "updated_at": "2026-11-28T09:00:00Z"
}
```

### 4.8 Errors (`internal/apperrors/core_errors.go`)
| error (fields) | constructor | exit | ErrorCode | example message |
|---|---|---|---|---|
| `ErrCoreScriptInvalid{Path, Reason string}` | `NewErrCoreScriptInvalid(path, reason string)` | 2 | `core_script_invalid` | `core script testdata/x.json is invalid: core entry 1: profile is required` |
| `ErrScriptedCallUnmatched{Path, Kind, ProfileName, PromptExcerpt string}` | `NewErrScriptedCallUnmatched(path, kind, profileName, promptExcerpt string)` | 9 | `scripted_call_unmatched` | `scripted core has no entry for profile "builder" and prompt "Build node fetch_leads…" (script testdata/x.json)` |
| `ErrCoreUpstream{Message string}` | `NewErrCoreUpstream(message string)` | 9 | `core_upstream_error` | `the agent core failed: upstream overloaded` |
| `ErrInvalidEvent{Field, Reason string}` | `NewErrInvalidEvent(field, reason string)` | 1 | `invalid_event` | `invalid event: type "chat" is not a known event type` |
| `ErrEventLogCorrupt{LineNumber int; Reason string; Err error}` | `NewErrEventLogCorrupt(lineNumber int, reason string, err error)` | 1 | `event_log_corrupt` | `events.jsonl line 4 is corrupt: line is blank` |
| `ErrSavingEvent{Err error}` | `NewErrSavingEvent(err error)` | 1 | `event_save_failed` | `could not save the event: disk full` |
| `ErrLoadingEvents{Err error}` | `NewErrLoadingEvents(err error)` | 1 | `event_load_failed` | `could not load events: events.jsonl line 4 is corrupt: line is blank` |
| `ErrSessionNotFound{SessionID string}` | `NewErrSessionNotFound(sessionID string)` | 3 | `session_not_found` | `no session record for "sess-1"` |
| `ErrSavingSession{SessionID string; Err error}` | `NewErrSavingSession(sessionID string, err error)` | 1 | `session_save_failed` | `could not save session "sess-1": disk full` |
| `ErrLoadingSession{SessionID string; Err error}` | `NewErrLoadingSession(sessionID string, err error)` | 1 | `session_load_failed` | `could not load session "sess-1": <cause>` |
| `ErrRecordingBuildCost{Err error}` | `NewErrRecordingBuildCost(err error)` | 1 | `build_cost_record_failed` | `could not add the run cost to the build cost: <cause>` |

`Kind` is `core` or `judge`. Wrapping errors (`ErrEventLogCorrupt`, `ErrSavingEvent`, `ErrLoadingEvents`, `ErrSavingSession`,
`ErrLoadingSession`, `ErrRecordingBuildCost`) implement `Unwrap()`. `ErrInvalidInput` (exit 2) is reused for config and ids.
Context cancellation is returned as the raw context error; the calling phase service maps it to its cancel error.

### 4.9 Test fakes (`internal/testutil/core_fakes.go`)
```go
// RecordingEventSink keeps every event it is given. When FailOnCall > 0, that call (1-based) returns ErrDiskFull.
type RecordingEventSink struct { Events []adapters.Event; FailOnCall int; calls int }
func (sink *RecordingEventSink) Emit(event adapters.Event) error
// RecordingBuildCostRecorder keeps every cost it is given and returns Err when Err is set.
type RecordingBuildCostRecorder struct { AddedCostsUSD []float64; Err error }
func (recorder *RecordingBuildCostRecorder) AddBuildCost(costUSD float64) error
// ReplacingEventRedactor replaces every Secret with "[REDACTED]"; with BreakJSON set it returns "not json".
type ReplacingEventRedactor struct { Secret string; BreakJSON bool }
func (redactor ReplacingEventRedactor) RedactText(text string) string
```
Script fixtures in `internal/testutil/testdata/scripts/`: `core_pipeline.json` (§4.5), `core_max_uses.json` (two `builder` entries,
the first with `max_uses: 1`), `invalid_unknown_field.json` (`prompt_contain`), `invalid_schema_version.json` (`schema_version: 2`),
and `judge_only.json` (one judge entry, one judge failure entry).

No command or exit code is added. Environment variables are the four of `06-contracts.md` §4 owned by S07.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/adapters/core_adapter.go` | new | adapter contract | §4.1 types, constants, `SessionRecord` | `internal/models/project_state.go` (plain structs + constants) |
| 2 | `internal/adapters/judge_adapter.go` | new | adapter contract | §4.2 | same |
| 3 | `internal/adapters/events.go` | new | adapter contract | §4.3 constants, `EventTypes`, `Event`, `EventSink`, payload structs | same |
| 4 | `internal/apperrors/core_errors.go` | new | errors | the eleven errors of §4.8 | `internal/apperrors/project_errors.go` |
| 5 | `internal/config/core_config.go` | new | config | §4.6 | `internal/config/config.go:37-67` |
| 6 | `internal/config/core_config_test.go` | new | test | config rows of §7 (`t.Setenv`) | `internal/config/config_test.go` |
| 7 | `internal/testutil/core_fakes.go` | new | test helper | §4.9 fakes | `internal/testutil/testutil.go` |
| 8 | `internal/testutil/testdata/scripts/*.json` | new | test data | the five scripts of §4.9 | — |
| 9 | `internal/adapters/scripted_script.go` | new | adapter | script structs, `loadScript(path)`, one checker per rule, `promptExcerpt` (80 runes) | `internal/repositories/project_repository.go:46-57` (read + decode) |
| 10 | `internal/adapters/scripted_core_adapter.go` | new | adapter | `NewScriptedCoreAdapter`, `Run`, `Fork`, `findCoreEntry`, `emitEvent` (checks `ctx` before each emit) | — |
| 11 | `internal/adapters/scripted_judge_adapter.go` | new | adapter | `NewScriptedJudgeAdapter`, `Judge`, `findJudgeEntry` | — |
| 12 | `internal/adapters/scripted_core_adapter_test.go`, `scripted_judge_adapter_test.go`, `scripted_script_test.go`, `core_adapter_imports_test.go` | new | test | adapter rows of §7, package `adapters_test` (D21) | `internal/services/project_service_test.go` |
| 13 | `internal/repositories/event_repository.go` (+ `_test.go`) | new | repository | §4.7 append + list | `internal/repositories/project_repository.go` |
| 14 | `internal/repositories/session_repository.go` (+ `_test.go`) | new | repository | §4.7 save + find | `internal/repositories/project_repository.go` |
| 15 | `internal/services/event_log_service.go`, `event_log_service_guards.go`, `event_log_service_sessions.go` | new | service | §4.7; logs with `logger.Error` before each typed error | `internal/services/project_service.go`, `project_service_guards.go` |
| 16 | `internal/services/event_log_service_test.go` | new | test | service rows of §7; fakes `appendFailingFileStore`, `writeFailingFileStore`, `readFailingFileStore` embed `*storage.MemoryFileStore` | `internal/services/project_service_test.go` |
| 17 | `docs/features/002-forge-v1/built/S07-core-adapter-contract.md` | new | docs | what was built; build cost is an estimate (D06) | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | script `{}` (no `schema_version`) | `ErrCoreScriptInvalid`, reason `schema_version must be 1`, exit 2 |
| E02 | script field `prompt_contain` (typo) | `ErrCoreScriptInvalid`, reason starts `not a valid script: json: unknown field "prompt_contain"` |
| E03 | script path does not exist / has spaces | missing → `cannot read the script: …`, exit 2; a path with spaces loads normally |
| E04 | two core entries both match | the first in file order wins, every time |
| E05 | `max_uses: 1` entry called twice | first call uses it; second call uses the next matching entry, or is unmatched (exit 9) |
| E06 | unmatched prompt with 300 runes of `日本語` | excerpt is the first 80 runes plus `…`; valid UTF-8 |
| E07 | `prompt_contains: ""` | matches every prompt for that profile |
| E08 | profile `Builder` vs entry `builder` | no match (exact, case-sensitive) |
| E09 | request with `OutputSchemaJSON`, entry without `structured_output` | `ErrCoreScriptInvalid` naming the entry; no event emitted |
| E10 | context cancelled before `Run` | no events; result stop reason `aborted`; `errors.Is(err, context.Canceled)` |
| E11 | context cancelled after `run_started` (sink cancels on its first event) | only `run_started` emitted; stop reason `aborted` |
| E12 | sink fails on the 2nd event | `Run` returns `testutil.ErrDiskFull`; sink holds 1 event |
| E13 | `Fork("")` / `Fork("sess-1")` twice | `ErrInvalidInput` field `session_id` / `sess-1-fork-1` then `sess-1-fork-2` |
| E14 | scripted failure entry | events `run_started`, `error`, `usage`, `run_finished` (stop `error`); `ErrCoreUpstream` exit 9 |
| E15 | `FORGE_CORE=Scripted` or `" scripted"` | `ErrInvalidInput` naming `FORGE_CORE` (values are exact, not trimmed) |
| E16 | `FORGE_CORE=scripted`, `FORGE_CORE_SCRIPT="  "` | `ErrInvalidInput` naming `FORGE_CORE_SCRIPT` |
| E17 | `FORGE_BUILDER_MODEL=""` (set but empty) | `claude-opus-5-5` |
| E18 | event with zero `At` / with `At` in UTC+05:30 | stamped `testutil.FixedTime` / stored with its offset unchanged |
| E19 | event type `chat`, blank run id, data `"hello"` or `[1]` | `ErrInvalidEvent` naming `type` / `run_id` / `data`; nothing written |
| E20 | event with nil `Data` | stored as `"data":{}` |
| E21 | redactor turns data into `not json` | stored `{"redaction_failed":true}`; secret never stored |
| E22 | data of 70 000 bytes | stored `{"truncated":true,"original_bytes":70000}` |
| E23 | redactor with secret `sk-test-123` in assistant text | stored text has `[REDACTED]`, not the secret |
| E24 | `run_finished` with session id `../state` or `a/b` | `ErrInvalidEvent` field `session_id`; no event line, no file outside `sessions/` |
| E25 | `run_finished` with `cost_usd` -1 or NaN | `ErrInvalidEvent` field `usage.cost_usd`; nothing written |
| E26 | resume of P: P last 0.30, report 0.45 | increment 0.15 |
| E27 | resume of P: P last 0.30, report 0.10 (older SDK, starts at zero) | increment 0.10 |
| E28 | resume of unknown session | increment = report |
| E29 | `SessionID == ResumedFromSessionID` | one record, `run_count` 2, `last_reported_cost_usd` = report |
| E30 | cost 0 | recorder not called; session still saved |
| E31 | session save fails | `ErrSavingSession`; event line is in the log; recorder not called |
| E32 | recorder fails | `ErrRecordingBuildCost` wrapping the cause; event and session saved |
| E33 | `AppendFile` fails | `ErrSavingEvent`, `errors.Is(err, testutil.ErrDiskFull)`; no session file |
| E34 | `events.jsonl` missing | `ListEvents` → empty, non-nil |
| E35 | `events.jsonl` blank line 2 / truncated line 3 / `schema_version` 2 | `ErrLoadingEvents` wrapping `ErrEventLogCorrupt` with that line number |
| E36 | `FindSession("../x")` / unknown id / read fails | `ErrInvalidInput` exit 2 / `ErrSessionNotFound` exit 3 / `ErrLoadingSession` exit 1 |
| E37 | many concurrent `Run` calls on one scripted core (RunBounded, `-race`) | no data race; each `max_uses: 1` entry is used once |
| E38 | script event of type `outcome_check` | `ErrCoreScriptInvalid`, reason `core entry <i>: event type "outcome_check" is not allowed in a script`, exit 2 (D23) |
| E39 | `Emit` of an `outcome_check` event with data `{"assertion":"tracker has 3 rows","passed":true,"message":""}` | accepted; one line written; data decodes into `OutcomeCheckPayload` |

## 7. Test plan (TDD order)
Service and repository tests use `storage.NewMemoryFileStore()`, `testutil.FixedClock()` and `testutil.DiscardLogger()`.
Adapter tests read scripts from `../testutil/testdata/scripts/`, or write a script into `t.TempDir()`.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R26 | unit | TestCoreErrorsReportTheirExitAndErrorCodes | internal/services/event_log_service_test.go | table over the eleven errors: `apperrors.ExitCodeFor` and `ErrorCode()` match §4.8; wrapping ones unwrap to the cause (Q07) |
| T02 | R01 | unit | TestAdaptersImportOnlyTheStandardLibraryAndForge | internal/adapters/core_adapter_imports_test.go | `go/parser` over every non-test `.go` file: each import starts with `harness_cli/internal/`, or its first path element has no dot and is not `harness_cli` (standard library) |
| T03 | R01 | unit | TestEventTypesListsTwelveUniqueTypes | internal/adapters/core_adapter_imports_test.go | `EventTypes` has the twelve constants, no duplicates, `outcome_check` last |
| T04 | R01 | unit | TestAgentRunRequestEncodesAsSnakeCaseWithRawSchema | internal/adapters/core_adapter_imports_test.go | JSON keys match §4.1; `output_schema` is an object, not base64; a `[]byte` assigns to `OutputSchemaJSON` |
| T05 | R02 | unit | TestLoadCoreConfigUsesDefaultsForUnsetOrEmptyValues | internal/config/core_config_test.go | table: nothing set → defaults; empty model → default (E17); set values come back unchanged |
| T06 | R03 | unit | TestLoadCoreConfigRejectsBadCoreSettings | internal/config/core_config_test.go | table: `Scripted`, `" scripted"`, `node`, scripted with empty or spaces-only script (E15, E16) → `ErrInvalidInput` with the right field and reason |
| T07 | R04, R05 | unit | TestScriptedCoreRejectsInvalidScripts | internal/adapters/scripted_script_test.go | table over every rule of §4.5 plus E01–E03 and E38: exact reason, exit 2, nil adapter |
| T08 | R06, R07 | unit | TestScriptedCoreReplaysTheMatchingEntry | internal/adapters/scripted_core_adapter_test.go | `core_pipeline.json`: events in order `run_started`, 3 script events, `usage`, `run_finished`; result equal; blank model filled |
| T09 | R06 | unit | TestScriptedCoreMatchesFirstEntryAndCountsUses | internal/adapters/scripted_core_adapter_test.go | table: E04, E05, E07, E08 |
| T10 | R08 | unit | TestScriptedCoreWithoutAMatchReturnsUnmatched | internal/adapters/scripted_core_adapter_test.go | no events; `ErrScriptedCallUnmatched` fields; exit 9; 80-rune excerpt (E06) |
| T11 | R09 | unit | TestScriptedCoreRefusesToInventStructuredOutput | internal/adapters/scripted_core_adapter_test.go | E09 |
| T12 | R10 | unit | TestScriptedCoreFailureEntryEmitsErrorAndReturnsUpstream | internal/adapters/scripted_core_adapter_test.go | E14 events and stop reason; `errors.As` → `ErrCoreUpstream` |
| T13 | R11 | unit | TestScriptedCoreStopsWhenTheContextIsCancelled | internal/adapters/scripted_core_adapter_test.go | E10 and E11 |
| T14 | R12 | unit | TestScriptedCoreStopsWhenTheSinkFails | internal/adapters/scripted_core_adapter_test.go | `RecordingEventSink{FailOnCall: 2}` → E12 |
| T15 | R13 | unit | TestScriptedCoreForkNumbersForksAndRejectsBlankIds | internal/adapters/scripted_core_adapter_test.go | E13 |
| T16 | R06 | unit | TestScriptedCoreIsSafeUnderConcurrentRuns | internal/adapters/scripted_core_adapter_test.go | 8 runs through `services.RunBounded` (S02, worker limit 8) under `-race`, each worker with its own `RecordingEventSink` (S03 D23: sinks are never shared across workers); each `max_uses: 1` entry served once (E37); no goroutine is written in the test |
| T17 | R14 | unit | TestScriptedJudgeReplaysMatchesAndFailures | internal/adapters/scripted_judge_adapter_test.go | table on `judge_only.json`: match → verdict, unmatched → exit 9, failure → `ErrCoreUpstream`, cancelled ctx → `context.Canceled` |
| T18 | R15 | unit | TestEventRepositoryAppendsAndListsLinesInOrder | internal/repositories/event_repository_test.go | compact lines ending `\n`, one `AppendFile` per event, file order kept |
| T19 | R24 | unit | TestEventRepositoryRejectsACorruptLineWithItsNumber | internal/repositories/event_repository_test.go | table E35: `ErrEventLogCorrupt.LineNumber`; missing file → empty (E34) |
| T20 | R25 | unit | TestSessionRepositorySavesAndFindsARecord | internal/repositories/session_repository_test.go | round trip; file at `sessions/<id>.json`; missing → `fs.ErrNotExist` |
| T21 | R15 | unit | TestEmitStampsTimeVersionAndAppendsOneLine | internal/services/event_log_service_test.go | E18, E20; stored line decodes back equal |
| T22 | R16 | unit | TestEmitRejectsInvalidEvents | internal/services/event_log_service_test.go | table E19; nothing written |
| T23 | R17 | unit | TestEmitRedactsAndCapsEventData | internal/services/event_log_service_test.go | table E21, E22, E23 |
| T24 | R18 | unit | TestEmitReturnsSavingErrorWhenAppendFails | internal/services/event_log_service_test.go | E33 |
| T25 | R19 | unit | TestRunFinishedSavesTheSessionAndAddsTheCost | internal/services/event_log_service_test.go | session file per §4.7 example; recorder got 0.0315; E30 |
| T26 | R20 | unit | TestRunFinishedWithUnsafeIdsOrCostIsRejected | internal/services/event_log_service_test.go | table E24, E25: no event line, no session file |
| T27 | R22 | unit | TestRunFinishedAddsOnlyTheNewCostOfAResumedSession | internal/services/event_log_service_test.go | table E26–E29 |
| T28 | R21 | unit | TestRunFinishedReportsSessionAndCostFailures | internal/services/event_log_service_test.go | E31 (`writeFailingFileStore` for sessions), E32 |
| T29 | R23 | unit | TestListEventsFiltersByRunInFileOrder | internal/services/event_log_service_test.go | two runs interleaved; blank run id → all; missing file → empty |
| T30 | R24 | unit | TestListEventsReturnsLoadingErrorForCorruptOrUnreadableLog | internal/services/event_log_service_test.go | `ErrLoadingEvents` wrapping `ErrEventLogCorrupt` (line number) or `ErrDiskFull` |
| T31 | R25 | unit | TestFindSessionHandlesUnsafeMissingAndUnreadableIds | internal/services/event_log_service_test.go | table E36 |
| T32 | R07, R19 | unit | TestScriptedRunThroughEventLogAddsBuildCost | internal/services/event_log_service_test.go | scripted core + real service on a memory store: 6 lines in `events.jsonl`, one session file, recorder got 0.0315 |
| T33 | R03 | e2e (handed to wire-wave-1) | TestInvalidCoreSettingDoesNotBreakVersion | tests/e2e/wave_01_e2e_test.go | `FORGE_CORE=nope forge version` exits 0 (Q03); a command that builds the core exits 2 naming `FORGE_CORE` |
| T34 | R16, R01 | unit | TestEmitAcceptsAnOutcomeCheckEvent | internal/services/event_log_service_test.go | E39: `Emit` writes the line; it decodes into `OutcomeCheckPayload` with json keys `assertion`, `passed`, `message` |

## 8. Out of scope
- The sidecar core (S17), the sidecars (S15/S16), the protocol (S09), tool-call gating (S08), the codex and fallback judges (S18).
- Pricing usage that has no `cost_usd`, and projected run cost (S22); showing build cost in `forge status` (S03 owns the field).
- Secret scanning (S13 supplies a real `EventRedactor`); a judge read-denylist on `sessions/` (S08).
- Recording a fork's parent session (forks are counted as new sessions; Q05).
- Wiring (S11, wire-wave-1): call `config.LoadCoreConfig()` only where the core is built (Q03); build
  `repositories.NewEventRepository(fileStore)`, `repositories.NewSessionRepository(fileStore)` and
  `services.NewEventLogService(eventRepository, sessionRepository, phaseService, services.NewPassThroughEventRedactor(), logger, time.Now)`
  once in `app.go`; when `Core == scripted` build `adapters.NewScriptedCoreAdapter(ScriptPath)` and `adapters.NewScriptedJudgeAdapter(ScriptPath)`.
  The sidecar cores are built by S17's factory.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Where does `SessionRecord` live? S07 owns no models file. | `adapters.SessionRecord`; a later spec may move it to `models` with the migration skill. |
| Q02 | How large may event data be? | 65 536 bytes; larger data is replaced by `{"truncated":true,"original_bytes":N}` (R17). |
| Q03 | When does the app load core config? | Only where a core is built, so a bad `FORGE_CORE` never breaks `forge version`, `init` or `status` (T33). |
| Q04 | Which exit code for an unmatched scripted call? | 9: the core could not serve the call (D12). |
| Q05 | Does a fork carry its parent's cost? With the SDK it restores the parent's totals, so the first run on a fork may double count. | Forks are counted as new sessions; S17 may set `resumed_from_session_id` to the parent on a fork's first run, which makes R22 subtract it. Documented as an estimate (D06). |
| Q06 | `simple-code.md` allows only the `MemoryFileStore` mutex. Is the scripted adapters' mutex allowed? | Resolved: yes. 05-architecture.md §6 / decisions D06 allow `internal/adapters`, and S01 D06 makes ADR 0005 name "the scripted adapters' use-counter `sync.Mutex`" (checked by S01 T02). |
| Q07 | `08-workflow.md` gives S07 no `core_errors_test.go`. Where do error tests go? | In `internal/services/event_log_service_test.go` (owned `event_log_service*`) (T01). |
| Q08 | `AddBuildCost` (S03) under parallel research runs may lose an update. | Resolved by S03 D23: `PhaseService` is used by one goroutine at a time. So is `EventLogService` (it calls `AddBuildCost`). A caller that fans out with `RunBounded` gives each worker its own buffering sink and forwards the buffered events to `EventLogService.Emit` from the calling goroutine after `RunBounded` returns (S30 D03 pattern). |

## 10. Verification
```bash
gofmt -l internal/
go build ./... && go vet ./...
go test -race ./internal/adapters/... ./internal/services/... ./internal/repositories/... ./internal/config/...
go test -run 'Scripted|Emit|RunFinished|CoreConfig|Event|Session' -v ./internal/...
make verify
```

## 11. Research notes
Details are in `.work/S07/research.md`.
- SDK result fields and subtypes → stop-reason mapping table (§4.1, D07); USD-only budget → D08.
- SDK cost tracking (cumulative totals, resume restores spend, estimate only) → D04, D05, D06, R22.
- JSON Lines rules → D22, E35.
