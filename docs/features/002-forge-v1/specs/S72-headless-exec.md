# S72 · Headless exec (`forge exec --json`)

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 10 · **Depends on:** S07, S19, S59, S69
- **Requirements covered:** REQ-C10
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
CI jobs and the ForgeBench runner need to run the whole Forge pipeline without a person at a terminal (PRD §13
"`forge exec --json --output-schema …` Headless; used by CI and ForgeBench"; §5.2 headless-rpc-mode: "approvals forced to
never, JSONL events, --output-schema"; §6 "forge exec --json · CI · meta-eval runner"). S69 gives `forge new`, which
asks its questions in a terminal and prints progress for people. S67 already starts
`forge exec --json --persona <file> --stop-after simulate -- "<goal>"` for every bench task and counts a task as
completed only when every stdout line is a JSON object (S67 R18). Nothing implements that command yet: today the CLI has
only `init`, `status` and `version` (06-context.md "Entry and wiring"), and errors are printed once on stderr by
`internal/cli/execute.go:48`, which keeps stdout free for machine output.

Running headless is also a safety problem. A headless run has no person to approve a gate, so the rules must make sure a
gate is approved only where the answer file or persona says so, and a rejected must gap is never overridden
(05-architecture.md §8.1 fail closed; S37 R19). With `--persona`, the persona's explicit `gates` block (S59 R18–R19) is
the only thing that approves a gate (03-answers.json Q04/Q05, decisions D25/D26).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `ExecRequest.Validate()` is called THE SYSTEM SHALL return `ErrInvalidInput` (exit 2) for the first broken rule in §4.2, in table order, and nil when every rule holds. |
| R02 | WHEN `Exec` starts THE SYSTEM SHALL create the exec run id with `NewLiveRunID`, read the `--output-schema` file (when given), and open the answer source (answer file, persona, or none) before the pipeline starts; IF one of them fails THEN THE SYSTEM SHALL write one `result` line with status `failed` and return the error unchanged (S19 answer-file errors 2/3/1, `ErrExecPersonaInvalid` 2, `ErrExecOutputSchemaInvalid` 2, `ErrExecInputNotFound` 3, `ErrReadingExecInput` 1). IF `NewLiveRunID` fails THEN THE SYSTEM SHALL return `ErrPreparingExecRun` (exit 1) and write the result line with a blank `exec_run_id`. |
| R03 | WHEN the inputs are ready THE SYSTEM SHALL call `PipelineService.RunPipeline(ctx, PipelineRequest{Mode: new, Goal, AnswersPath: <--answers or "">, UseDefaults: false, StopAfter}, <headless prompter>, <JSONL sink>)` exactly once. |
| R04 | WHEN any event reaches the JSONL sink THE SYSTEM SHALL write exactly one line to stdout: the §4.3 envelope `{"schema_version":1,"kind":"event","seq":n,"event":{…}}` with `seq` counting from 1, the S07 event unchanged except for redaction, and a trailing `\n`. |
| R05 | WHEN `Exec` ends, with or without an error, after R02 has started THE SYSTEM SHALL write exactly one `result` line (§4.4) as the last stdout line, holding status, exit code, error code, phases and question counts. |
| R06 | WHEN the pipeline returns THE SYSTEM SHALL return its error unchanged, so `forge exec` exits with the same code as `forge new` (0, 5 paused, 6, 7, 8, 9, 10, …); the result line's `exit_code` SHALL equal `apperrors.ExitCodeFor(err)` and `error_code` the error's `ErrorCode()` (blank when nil or when the error has none). |
| R07 | WHEN the headless prompter is asked a `confirm` question whose `ID` or `Slot` ends with `_override` THE SYSTEM SHALL answer `no` without asking the answer source, record an override with rule `never_override_must_gap`, and emit an `answer` event saying so. |
| R08 | IF the answer source answers a `confirm` question with `yes` that came from the question's default (`UsedDefault` true) THEN THE SYSTEM SHALL replace it with `no`, record an override with rule `default_never_approves`, and emit an `answer` event saying so. |
| R09 | WHEN neither `--answers` nor `--persona` is given THE SYSTEM SHALL answer a question that has a default with that default (S19 `DefaultAnswer`) and return `ErrExecAnswerRequired` (exit 2) for a question without one; R08 still applies to defaults. |
| R10 | WHEN `--persona` is given THE SYSTEM SHALL load it with S59's `NewBenchTaskRepository(os.DirFS(<folder of the file>), ".").FindPersona(<file name>)`, check it with `adapters.CheckPersona`, and answer with `adapters.NewPersonaPrompter(persona, <tee of event log and JSONL sink>, <exec run id>, clock)`; a missing file (`fs.ErrNotExist`) is `ErrExecInputNotFound{Flag: "persona"}` (3), and a file error from S59's repository, a `CheckPersona` error or a `NewPersonaPrompter` error is wrapped in `ErrExecPersonaInvalid` (2) without naming the S59 error type; the result line SHALL list the persona's `RevealedRequirementIDs()` and `ApprovedGates()` (R20). |
| R11 | WHEN the answer source is the answer file or the defaults-only prompter THE SYSTEM SHALL emit an S07 `question` event before asking and an `answer` event after, both to the event log and the JSONL sink, with the exec run id. |
| R12 | WHEN `--output-schema` is given THE SYSTEM SHALL check the result object (without its `output_schema` block) against the schema with S40's `CheckOutputSchema(<result JSON>, "output_schema", map[string]models.JSONSchemaSubset{"output_schema": <schema>})`, and put `{path, valid, failures}` in the result line. IF it fails and the pipeline returned no error THEN THE SYSTEM SHALL return `ErrExecOutputSchemaMismatch` (exit 6) naming the failure count; a pipeline error keeps priority. |
| R13 | IF writing to stdout fails THEN THE SYSTEM SHALL stop writing, keep the first write error, log it, and, when the pipeline returned no error, return `ErrExecOutputFailed` (exit 1). |
| R14 | WHEN a line is written THE SYSTEM SHALL pass the encoded line through the redactor; IF the redacted text is not valid JSON THEN THE SYSTEM SHALL write instead an `error` event with code `event_redaction_failed` (or, for the result, the minimal result of §4.4 with error code `result_redaction_failed`). |
| R15 | THE SYSTEM SHALL write logs only to stderr and never write anything but envelope lines to stdout; the command SHALL never print a human summary. |
| R16 | WHEN the run ends THE SYSTEM SHALL fill `phases` from `PhaseService.CurrentState()` in `models.PipelinePhases` order (the six S69 phases; deploy and monitor are not listed); IF there is no project or reading fails THEN `phases` SHALL be `[]` and the failure logged, never turning a success into a failure. |
| R17 | WHEN `forge exec` runs THE SYSTEM SHALL take the goal as the one positional argument (also after `--`), build the request from the flags, call `Validate`, then `Exec` with `command.OutOrStdout()`, and return the error so `cli.Execute` prints it once on stderr. |
| R18 | IF the context is cancelled THEN THE SYSTEM SHALL let the pipeline return its own cancel error (S69 `ErrPipelineCancelled`, exit 10) and still write the result line with status `stopped`. |
| R19 | WHILE `--persona` is the answer source THE SYSTEM SHALL approve only the gates the persona's `gates` block lists: it SHALL pass the persona's gate answer through unchanged (S59 R19, `UsedDefault` false), still answer every `_override` confirm `no` without asking the persona (R07), still turn a default `yes` into `no` (R08), and keep every gate the block does not list unapproved (a confirm gate is `no`, fail closed). IF the persona returns S59's `ErrPersonaGateUnanswered` (exit 5, an unlisted or unavailable design pick) THEN THE SYSTEM SHALL return it unchanged to the asking service, count the question as asked, and record no answer, so the pipeline stops with exit 5. |
| R20 | WHEN the run ends THE SYSTEM SHALL set the result's `persona_approved_gates` to the persona's `ApprovedGates()` (unique gate ids in byte order, for example `["design_pick","sign_intent"]`) with `--persona`, and to `[]` otherwise; it SHALL never be nil, including in the R14 minimal result. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The command is `forge exec --json [--answers file] [--persona file] [--output-schema file] [--stop-after phase] "<goal>"`; `--json` is required because it is the only output mode. | 06-contracts.md §1; PRD §13 |
| D02 | `Exec` drives S69's `RunPipeline` with mode `new`; `StopAfter` passes through (`""` = simulate, `deploy` refused by S69 and by §4.2). | S69 §4 (`RunPipeline` "used by … S72"; `PipelineRequest` "S72 fills StopAfter, AnswersPath, UseDefaults"); S69 R01, R18 |
| D03 | Exit codes are the pipeline's own: the service returns the pipeline error unchanged. | SPEC-NOTES S72 ("same exit codes"); S69 R13 |
| D04 | stdout carries only versioned envelope lines (`schema_version`, `kind`, `seq`), one `result` line last; readers ignore unknown kinds and fields. | research.md #1, #2 (`codex exec --json`; stream without a version marker); S67 R18 |
| D05 | A must-gap override is always answered `no` in headless mode, whatever the answers say. | SPEC-NOTES S72 ("never must-gap overrides"); S37 R19 (`<gap id>_override` confirm) |
| D06 | A default never approves: a `yes` that came from a default becomes `no`. Gates are confirm questions with default `no` today (S69 §4.5, S49 R21, S37 R19); this keeps it true for any later confirm. | SPEC-NOTES S72 ("gates approve only where answers say"); 05-architecture.md §8.1; S59 Q03 (untouched confirm → `no`) |
| D07 | Pipeline events go only to the JSONL sink, because S69 already writes them to the event log; prompter events (persona, answer file, overrides) go to both. | S69 D08 (events go "to the caller's sink … and to the event log") |
| D08 | The persona is loaded the way S59 §8 says and checked with `CheckPersona`. | S59 §8 (S59-forgebench-tasks-personas.md:401-410) |
| D09 | The output schema is S05's `JSONSchemaSubset` (strict decode, unknown keyword → exit 2), checked with S40's `CheckOutputSchema`; no new dependency. | S05 §4 (`JSONSchemaSubset`); S40 §4 (`CheckOutputSchema`); ADR 0002 (stdlib only) |
| D10 | Redaction runs on each encoded line through the S07 `EventRedactor` port (S13 fills it through wiring). | S07 §4.7 (`EventRedactor`, `NewPassThroughEventRedactor`); 05-architecture.md §8.3 |
| D11 | Input errors found by `Validate` print nothing on stdout (only `Error:` on stderr); every later failure writes a `result` line, so a consumer always sees why. | internal/cli/execute.go:48; S67 R18 (empty stdout is `malformed_output`) |
| D12 | With `--persona`, S72 approves exactly the gates the persona's `gates` block lists and nothing else; it adds no gate policy of its own. The override rule (D05) and the default rule (D06) stay in front of the persona, so a listed gate can approve, while an override or a default can never approve. A gate the block does not list stays unapproved (fail closed). The result line names the gates the persona approved, so a bench reader can tell a persona approval from a human one. | 03-answers.json Q04/Q05, decisions D25/D26; S59 R18–R21, D15–D17 |

## 4. Contracts

### 4.1 Names used from other specs
S69: `services.PipelineService.RunPipeline(ctx, models.PipelineRequest, Prompter, adapters.EventSink) (models.PipelineResult, error)`,
`models.PipelineModeNew`, `models.PipelineResult{RunID, Status, LastPhase, TotalCostUSD, …}`, statuses `finished`,
`stopped_after`, `paused`, `stopped`; errors in `apperrors/pipeline_errors.go`. S07: `adapters.Event`, `EventSink`,
`EventTypeQuestion`, `EventTypeAnswer`, `EventTypeError`, `QuestionData`, `AnswerData`, `ErrorData`,
`CurrentEventSchemaVersion`, `services.EventRedactor`, `services.EventLogService`. S19: `services.Prompter`,
`adapters.NewAnswerFilePrompter`, `adapters.DefaultAnswer`, `models.QuestionKindConfirm`, `ConfirmAnswerYes/No`.
S59: `repositories.NewBenchTaskRepository`, `adapters.CheckPersona`, `adapters.NewPersonaPrompter`,
`(*PersonaPrompter).RevealedRequirementIDs`, `(*PersonaPrompter).ApprovedGates`, `apperrors.ErrPersonaGateUnanswered` (exit 5, passed through only). S03: `services.PhaseService.CurrentState`. S69: `models.PipelinePhases` (a `var`, not a function).
S05: `models.JSONSchemaSubset`. S40: `services.CheckOutputSchema`. S21: `models.CheckFailure`. S51: `services.NewLiveRunID`.

### 4.2 Request — `internal/requests/exec_request.go`
```go
const (
    maxExecGoalRunes  = 500  // S69 R01
    maxExecPathLength = 4096
)

// ExecStopAfterPhases are the phases --stop-after accepts (S69 R01).
var ExecStopAfterPhases = []string{"intake", "research", "design", "build", "verify", "simulate"}

// ExecRequest is the input of `forge exec`.
type ExecRequest struct {
    Goal             string
    JSON             bool
    AnswersPath      string
    PersonaPath      string
    OutputSchemaPath string
    StopAfter        string // "" = simulate (S69)
}

// Validate checks the shape of the request.
func (request ExecRequest) Validate() error
```
| # | rule | field | reason |
|---|---|---|---|
| 1 | `JSON` is true | `json` | `forge exec needs --json (it is the only output mode)` |
| 2 | goal not blank after trimming | `goal` | `is required` |
| 3 | goal at most 500 runes | `goal` | `must be at most 500 characters` |
| 4 | not both `AnswersPath` and `PersonaPath` | `answers` | `use --answers or --persona, not both` |
| 5 | each path at most 4096 bytes, no NUL byte | `answers` / `persona` / `output-schema` | `must be at most 4096 bytes` / `must not contain a NUL byte` |
| 6 | `StopAfter` blank or in `ExecStopAfterPhases` | `stop-after` | `must be one of intake, research, design, build, verify, simulate` |

### 4.3 JSONL sink — `internal/adapters/jsonl_event_sink.go` (+ `jsonl_event_sink_tee.go`)
```go
// CurrentExecLineSchemaVersion is the version of one forge exec stdout line.
const CurrentExecLineSchemaVersion = 1

// Kinds of stdout line.
const (
    ExecLineKindEvent  = "event"
    ExecLineKindResult = "result"
)

// ExecLine is one stdout line of forge exec.
type ExecLine struct {
    SchemaVersion int         `json:"schema_version"`
    Kind          string      `json:"kind"`
    Sequence      int         `json:"seq"`
    Event         *Event      `json:"event,omitempty"`
    Result        *ExecResult `json:"result,omitempty"`
}

// TextRedactor removes secrets from text (S07's services.EventRedactor has this method).
type TextRedactor interface { RedactText(text string) string }

// JSONLEventSink writes events and one final result as JSON lines. Not safe for concurrent use.
type JSONLEventSink struct {
    writer     io.Writer
    redactor   TextRedactor
    sequence   int
    writeError error // the first write error; later writes are skipped
}
func NewJSONLEventSink(writer io.Writer, redactor TextRedactor) *JSONLEventSink
func (sink *JSONLEventSink) Emit(event Event) error             // R04, R13, R14
func (sink *JSONLEventSink) WriteResult(result ExecResult) error // R05, R13, R14
func (sink *JSONLEventSink) WriteError() error                   // the first write error, or nil

// TeeEventSink sends each event to every sink in order; it returns the first error after trying all.
type TeeEventSink struct { sinks []EventSink }
func NewTeeEventSink(sinks ...EventSink) *TeeEventSink
func (sink *TeeEventSink) Emit(event Event) error
```
Example stdout (persona run stopped after research; lines shortened with `…` inside `data` only):
```
{"schema_version":1,"kind":"event","seq":1,"event":{"at":"2026-11-28T09:00:00Z","run_id":"run-20261128T090000-0a1b2c","type":"pipeline_step","data":{"step":1,"step_count":6,"phase":"intake","status":"started","phase_cost_usd":0,"total_cost_usd":0,"exit_code":0},"schema_version":1}}
{"schema_version":1,"kind":"event","seq":2,"event":{"at":"2026-11-28T09:00:00Z","run_id":"run-20261128T090000-a1b2c3","type":"question","data":{"question_id":"q3","text":"How much should run without you?","slot":"autonomy","kind":"single_choice"},"schema_version":1}}
{"schema_version":1,"kind":"event","seq":3,"event":{"at":"2026-11-28T09:00:00Z","run_id":"run-20261128T090000-a1b2c3","type":"answer","data":{"question_id":"q3","text":"L1","used_default":false,"revealed_requirement_ids":["H2"]},"schema_version":1}}
{"schema_version":1,"kind":"result","seq":4,"result":{"schema_version":1,"exec_run_id":"run-20261128T090000-a1b2c3","pipeline_run_id":"run-20261128T090000-0a1b2c","status":"stopped_after","exit_code":0,"stop_after":"research","last_phase":"research","total_cost_usd":0.82,"phases":[{"phase":"intake","status":"passed"},{"phase":"research","status":"passed"},{"phase":"design","status":"pending"},{"phase":"build","status":"pending"},{"phase":"verify","status":"pending"},{"phase":"simulate","status":"pending"}],"questions_asked":7,"answers_from_defaults":0,"overrides":[],"revealed_requirement_ids":["H2"],"started_at":"2026-11-28T09:00:00Z","finished_at":"2026-11-28T09:00:00Z"}}
```

### 4.4 Result — `internal/adapters/jsonl_event_sink_result.go`
```go
// CurrentExecResultSchemaVersion is the version of the result object.
const CurrentExecResultSchemaVersion = 1

// Exec result statuses: the S69 pipeline status, or failed when the pipeline never ran or gave no status.
const ExecStatusFailed = "failed"

// ExecResult is the last stdout line of forge exec.
type ExecResult struct {
    SchemaVersion          int                    `json:"schema_version"`
    ExecRunID              string                 `json:"exec_run_id"`
    PipelineRunID          string                 `json:"pipeline_run_id,omitempty"`
    Status                 string                 `json:"status"` // finished | stopped_after | paused | stopped | failed
    ExitCode               int                    `json:"exit_code"`
    ErrorCode              string                 `json:"error_code,omitempty"`
    ErrorMessage           string                 `json:"error_message,omitempty"` // redacted, at most 2000 bytes
    StopAfter              string                 `json:"stop_after,omitempty"`
    LastPhase              string                 `json:"last_phase,omitempty"`
    TotalCostUSD           float64                `json:"total_cost_usd"`
    Phases                 []ExecPhaseStatus      `json:"phases"`                   // never nil
    QuestionsAsked         int                    `json:"questions_asked"`
    AnswersFromDefaults    int                    `json:"answers_from_defaults"`
    Overrides              []ExecOverride         `json:"overrides"`                // never nil
    RevealedRequirementIDs []string               `json:"revealed_requirement_ids"` // never nil; persona only
    PersonaApprovedGates   []string               `json:"persona_approved_gates"`   // never nil; persona only (R20)
    OutputSchema           *ExecOutputSchemaCheck `json:"output_schema,omitempty"`
    StartedAt              time.Time              `json:"started_at"`
    FinishedAt             time.Time              `json:"finished_at"`
}

// ExecPhaseStatus is one phase's status at the end of the run.
type ExecPhaseStatus struct { Phase string `json:"phase"`; Status string `json:"status"` }

// Headless override rules.
const (
    ExecOverrideNeverOverrideMustGap = "never_override_must_gap"
    ExecOverrideDefaultNeverApproves = "default_never_approves"
)

// ExecOverride records one answer the headless rules changed.
type ExecOverride struct { QuestionID string `json:"question_id"`; From string `json:"from"`; To string `json:"to"`; Rule string `json:"rule"` }

// ExecOutputSchemaCheck is the result of --output-schema.
type ExecOutputSchemaCheck struct { Path string `json:"path"`; Valid bool `json:"valid"`; Failures []string `json:"failures"` }
```
Status: the `PipelineResult.Status` when it is set; `failed` when the pipeline did not run or returned no status. On
cancel S69 sets `stopped` (R18). `From` is the source's answer (`yes`, or `not asked` for R07). The minimal result of
R14 is `{"schema_version":1,"exec_run_id":…,"status":…,"exit_code":…,"error_code":"result_redaction_failed","phases":[],"overrides":[],"revealed_requirement_ids":[],"persona_approved_gates":[]}`.

### 4.5 Output schema file — `internal/adapters/jsonl_event_sink_output_schema.go`
```go
// MaxOutputSchemaFileBytes is the largest --output-schema file Forge reads (1 MiB).
const MaxOutputSchemaFileBytes = 1 << 20

// ReadOutputSchemaFile reads a JSON Schema in S05's subset. The top level may also hold "$schema", "$id" and "title".
func ReadOutputSchemaFile(path string) (models.JSONSchemaSubset, error)
```
Decoding uses `DisallowUnknownFields`, so `additionalProperties`, `oneOf` and other keywords outside the subset are
refused instead of being silently ignored. Errors: missing file → `ErrExecInputNotFound{Flag: "output-schema"}` (3);
too large, not JSON, unknown keyword, data after the object, `type` not `object` at the top →
`ErrExecOutputSchemaInvalid{Path, Reason}` (2); other read failure → `ErrReadingExecInput` (1).

Example `result-schema.json`:
```json
{"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object",
 "required": ["status", "exit_code"],
 "properties": {"status": {"type": "string", "enum": ["finished", "stopped_after"]}, "exit_code": {"type": "integer"}}}
```

### 4.6 Service — `internal/services/exec_service.go` (+ `exec_service_prompter.go`, `exec_service_inputs.go`, `exec_service_result.go`)
```go
// ExecService runs the Forge pipeline headless with JSON lines on stdout.
type ExecService interface {
    // Exec runs the pipeline for request.Goal and writes events and one result to standardOutput.
    // The request must already be validated. It returns the pipeline's error unchanged.
    Exec(ctx context.Context, request requests.ExecRequest, standardOutput io.Writer) (adapters.ExecResult, error)
}

// ExecInputOpener opens the files forge exec reads (tests swap it).
type ExecInputOpener interface {
    OpenAnswerFile(path string) (Prompter, error)                   // adapters.NewAnswerFilePrompter
    OpenPersona(path string) (*models.Persona, error)               // R10; missing → ErrExecInputNotFound (3); bad → ErrExecPersonaInvalid (2)
    ReadOutputSchema(path string) (models.JSONSchemaSubset, error)  // adapters.ReadOutputSchemaFile
}
// NewExecInputOpener returns the opener over the real file system.
func NewExecInputOpener() ExecInputOpener

// ExecDependencies are everything NewExecService needs.
type ExecDependencies struct {
    PipelineService PipelineService    // S69
    PhaseService    PhaseService       // S03
    EventLog        adapters.EventSink // S07 EventLogService
    InputOpener     ExecInputOpener
    Redactor        EventRedactor      // S07 port; S13 in production, NewPassThroughEventRedactor until then
    RandomSource    io.Reader          // crypto/rand.Reader in production
    Logger          *slog.Logger
    CurrentTime     func() time.Time
}
// NewExecService is the factory for ExecService.
func NewExecService(dependencies ExecDependencies) ExecService

// headlessPrompter applies R07–R09 and R11 around the answer source (exec_service_prompter.go).
type headlessPrompter struct {
    source              Prompter
    eventSink           adapters.EventSink // tee of event log and JSONL sink
    emitQuestionEvents  bool               // false for the persona, which emits its own (S59 R14)
    runID               string
    clock               func() time.Time
    questionsAsked      int
    answersFromDefaults int
    overrides           []adapters.ExecOverride
}
func (prompter *headlessPrompter) Ask(question models.Question) (models.Answer, error)

// defaultsOnlyPrompter answers from question defaults only (R09).
type defaultsOnlyPrompter struct{}
func (prompter defaultsOnlyPrompter) Ask(question models.Question) (models.Answer, error)

const maxExecErrorMessageBytes = 2000
```
`Exec` steps (each a helper of ≤ 40 lines): (1) run id, JSONL sink on `standardOutput`, `StartedAt`; (2) read the schema,
open the answer source (R02); (3) wrap it in `headlessPrompter`; (4) `RunPipeline` (R03); (5) build the result from the
`PipelineResult`, the error, `CurrentState` and the prompter counts (R06, R16); (6) check the schema (R12); (7)
`WriteResult`, then pick the returned error: pipeline error, else schema mismatch, else output failure, else nil.

Override event (R07/R08): `answer` with data `{"question_id":"<id>","text":"no","used_default":<bool>,"overridden_rule":"<rule>","from":"<from>"}`.
Questions asked counts every `Ask` call; answers from defaults counts answers with `UsedDefault` true after the rules.

### 4.7 Command — `internal/cli/exec_command.go`
```go
// newExecCommand builds `forge exec --json [flags] "<goal>"`.
func newExecCommand(execService services.ExecService) *cobra.Command
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge exec` | `<goal>` (exactly one; `--` allowed before it) | `--json` (required), `--answers <file>`, `--persona <file>`, `--output-schema <file>`, `--stop-after <phase>` | JSONL envelope lines (§4.3) on stdout, last one the result; logs on stderr | the pipeline's code (0, 5, 6, 7, 8, 9, 10, 1) · 2 bad input, answer missing, bad persona or schema · 3 input file missing · 6 schema mismatch · 1 stdout write failure |

### 4.8 Errors — `internal/apperrors/exec_errors.go`
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrExecAnswerRequired` | `QuestionID, Slot string` | 2 | `exec_answer_required` | `question "q4" (slot "accounts") needs an answer and has no default; pass --answers <file> or --persona <file>` |
| `ErrExecPersonaInvalid` | `Path string; Err error` | 2 | `exec_persona_invalid` | `persona file "p.yaml" cannot be used: <err>` (Unwrap) |
| `ErrExecOutputSchemaInvalid` | `Path, Reason string; Err error` | 2 | `exec_output_schema_invalid` | `output schema "s.json" is not valid: <reason>` (Unwrap, may be nil) |
| `ErrExecInputNotFound` | `Flag, Path string` | 3 | `exec_input_not_found` | `--persona file "p.yaml" does not exist` |
| `ErrReadingExecInput` | `Flag, Path string; Err error` | 1 | `exec_input_read_failed` | `could not read --output-schema file "s.json": <err>` (Unwrap) |
| `ErrExecOutputSchemaMismatch` | `Path string; FailureCount int` | 6 | `exec_output_schema_mismatch` | `the result does not match output schema "s.json" (2 problems)` (`1 problem` singular) |
| `ErrExecOutputFailed` | `Err error` | 1 | `exec_output_failed` | `could not write to standard output: <err>` (Unwrap) |
| `ErrPreparingExecRun` | `Err error` | 1 | `exec_prepare_failed` | `could not prepare the exec run: <err>` (Unwrap) |
Each has `NewErr<What>(…) error`; shape copies `internal/apperrors/project_errors.go:6-73`.

## 5. Changes in build order
Only the Owns cell (08-workflow.md:97) plus the D16 errors file.

| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/apperrors/exec_errors.go` (+ `exec_errors_test.go`) | new | errors | §4.8 | `internal/apperrors/project_errors.go` |
| 2 | `internal/requests/exec_request.go` (+ `_test.go`) | new | request | §4.2 | `internal/requests/init_project_request.go` |
| 3 | `internal/adapters/jsonl_event_sink.go`, `jsonl_event_sink_tee.go`, `jsonl_event_sink_result.go` (+ `jsonl_event_sink_test.go`) | new | adapter | §4.3, §4.4 | S07 `internal/adapters/events.go` (shape of event structs) |
| 4 | `internal/adapters/jsonl_event_sink_output_schema.go` (+ `_test.go`) | new | adapter | §4.5 | S19 `internal/adapters/answer_file_prompter.go` (size cap, strict decode) |
| 5 | `internal/services/exec_service_prompter.go` (+ `_test.go`) | new | service | §4.6 headless rules | `internal/services/project_service.go` |
| 6 | `internal/services/exec_service_inputs.go` (+ `_test.go`) | new | service | `NewExecInputOpener` | — |
| 7 | `internal/services/exec_service.go`, `exec_service_result.go` (+ `exec_service_test.go`) | new | service | §4.6 `Exec` | `internal/services/project_service.go` |
| 8 | `internal/cli/exec_command.go` (+ `exec_command_test.go`) | new | command | §4.7 | `internal/cli/init_command.go` (S02 shape) |
| 9 | `docs/features/002-forge-v1/built/S72-headless-exec.md` | new | docs | what was built, checks run | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `forge exec "x"` without `--json` | exit 2, `Error: invalid input for json: forge exec needs --json …`; stdout empty |
| E02 | `--answers a.json --persona p.yaml` | exit 2 field `answers`; stdout empty |
| E03 | `--stop-after deploy` | exit 2 field `stop-after`; stdout empty |
| E04 | goal of 501 runes | exit 2 field `goal` |
| E05 | `forge exec --json -- "--weird goal"` | goal is `--weird goal` (Cobra stops flag parsing at `--`) |
| E06 | `--persona missing.yaml` | result `failed`, exit 3 `exec_input_not_found`; pipeline not called |
| E07 | persona fails `CheckPersona` | result `failed`, exit 2 `exec_persona_invalid` |
| E08 | schema uses `additionalProperties` | result `failed`, exit 2 `exec_output_schema_invalid`, reason names the decode error |
| E09 | answer file not JSON | S19 `ErrAnswerFileInvalid` unchanged, exit 2; result `failed` |
| E10 | gap override question `G3_override`, answer file says `yes` | answered `no`; override `never_override_must_gap` with `from: "not asked"`; S37 then blocks with exit 7; result `stopped`, exit 7 |
| E11 | sign question with no answer in the file | S19 uses the default `no` → S69 pauses, exit 5, result `paused` |
| E12 | a confirm with default `yes` and no answer | answered `no`, override `default_never_approves`, `from: "yes"` |
| E13 | no `--answers`/`--persona`, question with no default | `ErrExecAnswerRequired` returned by the prompter; S69 passes it up; exit 2; result `stopped` |
| E14 | `--stop-after research` and research passes | S69 returns no error, status `stopped_after`; exit 0 |
| E15 | schema requires `status` = `finished` but run stopped after research | `output_schema.valid` false with failures; exit 6 `exec_output_schema_mismatch` |
| E16 | pipeline exit 7 and the schema also fails | exit 7 (pipeline error first); result shows both |
| E17 | stdout closed (broken pipe) | first error kept, later lines skipped, logged; exit 1 when the pipeline succeeded, else the pipeline's code |
| E18 | redactor turns a secret inside JSON into text that breaks JSON | that line becomes an `error` event `event_redaction_failed`; `seq` still counts |
| E19 | Ctrl-C during design | S69 returns `ErrPipelineCancelled`; result `stopped`, exit 10 |
| E20 | project already exists in `FORGE_DIR` | S69's behaviour for mode `new` passes through unchanged |
| E21 | error message 5 000 bytes | cut to 2000 bytes in the result |
| E22 | no project when phases are read (failure before intake) | `phases: []`, logged, exit code unchanged |
| E23 | `seq` across events and result | strictly increasing from 1 with no gaps; the result has the highest number |
| E24 | random source fails while making the run id | exit 1 `exec_prepare_failed`; one `failed` result line with blank `exec_run_id`; pipeline not called |
| E25 | `--persona` bench run with a seed persona (`gates: {sign_intent: approve, design_pick: recommended}`) | sign question `yes`, design pick the recommended letter, both from the block; acceptance `no` (not listed, default kept); when build and verify pass, S69 pauses in simulate (exit 5, result `paused`); `persona_approved_gates` `["design_pick","sign_intent"]` |
| E26 | `--persona` with no `gates` block | sign question `no` (fail closed); S69 pauses at intake, exit 5, result `paused`, `persona_approved_gates` `[]` |
| E27 | `--persona` with `gates: {sign_intent: approve}` only; design asks its pick | persona returns `ErrPersonaGateUnanswered`; passed through unchanged; S69 stops with exit 5; result `stopped`, `persona_approved_gates` `["sign_intent"]` |
| E28 | persona answers a gate confirm `no` with `UsedDefault` true; persona answers `yes` from its block | first kept `no`, no override recorded; second kept `yes` (not a default, R08 does not fire) |
| E29 | persona file lists `G1_override: approve` | S59 `CheckPersona` refuses it → `ErrExecPersonaInvalid` (exit 2), pipeline not called |
| E30 | `--answers` run (no persona) | `persona_approved_gates` `[]` |

## 7. Test plan (TDD order)
Fakes live in the test files: `fakePipelineService` (records the request, emits scripted events to the sink, asks scripted
questions through the prompter, returns a scripted `PipelineResult` and error), `fakePhaseService` (`CurrentState`),
`fakeExecInputOpener`, `recordingEventSink`, `failingWriter` (returns an error after N bytes), `fakeRedactor`
(replaces a word). Clock `testutil.FixedClock()`; random source `bytes.NewReader([]byte{0xa1, 0xb2, 0xc3})`.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit (table) | TestExecRequestValidateRejectsEachBrokenRule | internal/requests/exec_request_test.go | rows 1–6 in order (E01–E04) |
| T02 | R04 | unit | TestJSONLEventSinkWritesVersionedEnvelopesWithSequence | internal/adapters/jsonl_event_sink_test.go | envelope, `seq` 1..n, one line each, event unchanged (E23) |
| T03 | R05 | unit | TestJSONLEventSinkWritesResultAsLastLine | internal/adapters/jsonl_event_sink_test.go | `kind` result, nil slices → `[]` |
| T04 | R13 | unit | TestJSONLEventSinkKeepsFirstWriteErrorAndSkipsLaterLines | internal/adapters/jsonl_event_sink_test.go | E17 |
| T05 | R14 | unit (table) | TestJSONLEventSinkRedactsAndReplacesBrokenLines | internal/adapters/jsonl_event_sink_test.go | redacted text; broken JSON → error event / minimal result (E18) |
| T06 | R11 | unit | TestTeeEventSinkEmitsToEverySinkAndReturnsFirstError | internal/adapters/jsonl_event_sink_test.go | order, all tried |
| T07 | R02 | unit (table) | TestReadOutputSchemaFileAcceptsSubsetAndRejectsOthers | internal/adapters/jsonl_event_sink_output_schema_test.go | `$schema` ok; `additionalProperties`, not JSON, too large, top type not object → 2; missing → 3; a directory path (read failure) → 1 `ErrReadingExecInput` (E08) |
| T08 | R07 | unit | TestHeadlessPrompterAnswersMustGapOverrideNo | internal/services/exec_service_prompter_test.go | source never asked; override recorded; event emitted (E10) |
| T09 | R08 | unit (table) | TestHeadlessPrompterTurnsDefaultYesIntoNo | internal/services/exec_service_prompter_test.go | default yes → no; explicit yes kept; non-confirm untouched (E12) |
| T10 | R09 | unit | TestDefaultsOnlyPrompterUsesDefaultOrReturnsAnswerRequired | internal/services/exec_service_prompter_test.go | E13, exit 2 |
| T11 | R11 | unit | TestHeadlessPrompterEmitsQuestionAndAnswerEventsForAnswerFile | internal/services/exec_service_prompter_test.go | both events with exec run id; none when `emitQuestionEvents` false |
| T12 | R10 | unit | TestOpenPersonaLoadsFromFolderAndChecksIt | internal/services/exec_service_inputs_test.go | temp dir persona ok; missing → 3; broken → 2 (E06, E07) |
| T13 | R02 | unit | TestExecWithBadInputsWritesFailedResultWithoutRunningPipeline | internal/services/exec_service_test.go | table over opener errors and an empty random source (`ErrPreparingExecRun`, exit 1, E24); pipeline not called; one result line `failed` |
| T14 | R03 | unit | TestExecCallsRunPipelineWithNewModeAndRequestFields | internal/services/exec_service_test.go | mode new, goal, AnswersPath, UseDefaults false, StopAfter |
| T15 | R05, R06 | unit (table) | TestExecReturnsPipelineErrorUnchangedAndReportsItsExitCode | internal/services/exec_service_test.go | nil → 0 `finished`; paused → 5; blocked → 7; refused → 8 (E11, E14) |
| T16 | R10 | unit | TestExecWithPersonaListsRevealedRequirements | internal/services/exec_service_test.go | fake pipeline asks persona questions; ids in result |
| T17 | R12 | unit (table) | TestExecChecksResultAgainstOutputSchema | internal/services/exec_service_test.go | valid; mismatch → exit 6; mismatch + pipeline error → pipeline error (E15, E16) |
| T18 | R13 | unit | TestExecWhenStdoutFailsReturnsOutputFailed | internal/services/exec_service_test.go | E17 |
| T19 | R16 | unit | TestExecFillsPhasesInPipelineOrderOrEmptyOnFailure | internal/services/exec_service_test.go | E22 |
| T20 | R18 | unit | TestExecWhenCancelledWritesStoppedResult | internal/services/exec_service_test.go | E19, exit 10 |
| T21 | R15 | unit | TestExecWritesOnlyEnvelopeLinesToStdout | internal/services/exec_service_test.go | every stdout line parses as `ExecLine` with a known kind; logs go to the logger buffer |
| T22 | R17 | command | TestExecCommandPassesGoalAfterDoubleDashAndFlags | internal/cli/exec_command_test.go | `runCommandForTest` with a fake service (E05) |
| T23 | R17, R01 | command | TestExecCommandWithoutJSONFlagReturnsInvalidInput | internal/cli/exec_command_test.go | exit 2, stdout empty, service not called |
| T24 | R06 | unit (table) | TestExecErrorsHaveExitCodesAndMessages | internal/apperrors/exec_errors_test.go | every §4.8 row |
| T25 | R03, R05, R06 | e2e (handed to wire-wave-10) | TestExecJSONWithScriptedCoreStopsAfterResearchAndPrintsResult | tests/e2e/wave_10_e2e_test.go | S73: `FORGE_CORE=scripted`, `FORGE_JUDGE=scripted`, answers file; `forge exec --json --answers a.json --stop-after research -- "<goal>"`; exit 0, every stdout line JSON, last line `kind` result `stopped_after`, stderr has no JSON |
| T26 | R07, R10 | e2e (handed to wire-wave-10) | TestExecWithPersonaNeverOverridesMustGap | tests/e2e/wave_10_e2e_test.go | S73: job-search seed persona; must gap rejected → exit 7, override `never_override_must_gap` in the result |
| T27 | R19 | unit | TestHeadlessPrompterApprovesOnlyTheGatesThePersonaLists | internal/services/exec_service_prompter_test.go | real S59 `PersonaPrompter` with a gates block: E25 answers, E26, E27 (error passed through unchanged, no answer recorded), E28; an `_override` confirm is `no` without asking the persona |
| T28 | R20, R14 | unit | TestExecResultListsThePersonaApprovedGates | internal/services/exec_service_test.go | E25 and E27 lists in byte order; E30 and the R14 minimal result → `[]` never null |
| T29 | R10 | unit | TestOpenPersonaRefusesAnOverrideGate | internal/services/exec_service_inputs_test.go | E29 → `ErrExecPersonaInvalid`, exit 2 |

## 8. Out of scope
- The pipeline itself (S69), task isolation (S67), persona matching (S59), scoring (S66), RPC or SDK embedding (PRD §6
  "SDK / RPC"), a human-readable mode for `forge exec`, and `forge exec` resume.
- Wiring (S73, wire-wave-10-closeout): build `services.NewExecService(services.ExecDependencies{PipelineService: <S69>,
  PhaseService: <S03>, EventLog: <S07 EventLogService>, InputOpener: services.NewExecInputOpener(), Redactor: <S13
  redactor or services.NewPassThroughEventRedactor()>, RandomSource: crypto/rand.Reader, Logger: app logger, CurrentTime:
  time.Now})` and register `newExecCommand(execService)` in `root_command.go`; add e2e T25–T26.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should a confirm `yes` from a default ever approve in headless mode? | No (D06). An answer file or persona must say `yes` itself. |
| Q02 | Does S69 pass the answer-file path to S29 and also use the given prompter for intake? | Exec sets `AnswersPath` only for `--answers` and always passes the headless prompter; S69 decides how intake uses them. With a persona, `AnswersPath` is blank. |
| Q03 | Should `forge exec` without `--json` print a human summary? | No: `--json` is required (D01); `forge new` is the human mode. |
| Q04 | Should overrides also go to `audit.jsonl`? | No: they are events and result fields; S37 audits the gap decision it receives. |
| Q05 | Is the S05 schema subset enough for CI users? | Yes for v1; other keywords are refused (exit 2), never ignored. |
| Q06 | S07 lists eleven event types; S69 adds `pipeline_step`/`pipeline_finished`. | The sink copies any event type unchanged; readers ignore unknown types (D04). |
| Q07 | With `--persona` (every ForgeBench task), who approves the pipeline gates (sign intent, design pick, acceptance)? | Answered (03-answers.json Q04/Q05, decisions D25/D26): the persona's explicit `gates` block (S59 R18–R19). S72 approves only the listed gates (R19, D12); unlisted gates stay fail closed, overrides are always `no`, and a default `yes` is `no`. The seed personas reach simulate and pause at acceptance (E25). |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/requests/... ./internal/adapters/... ./internal/services/... ./internal/apperrors/... ./internal/cli/...
make verify
```

## 11. Research notes
- Flag names and the events-on-stdout split follow `codex exec --help` (`.work/S72/research.md` #1).
- Versioned envelope with `kind` and `seq`, one final result line (`.work/S72/research.md` #2).
