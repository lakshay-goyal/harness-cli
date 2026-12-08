# S69 · Pipeline orchestrator (`forge new`, `forge resume`, `forge research`)

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 9 · **Depends on:** S03, S29, S30, S31, S37, S38, S44, S46, S49, S51, S54, S62
- **Requirements covered:** REQ-C09, REQ-NF01
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Every phase has its own command and service after waves 2–8: intake and signing (S29), research facets (S30), quote
checks (S31), gaps (S37), design (S38), build (S46), verify with the fix loop (S54, S62), simulation (S44) and acceptance
(S49). A user still has to know the order and type nine commands. PRD §13 asks for `forge new "<goal>"` to run the whole
pipeline and pause at each gate (REQ-C09), and §15 asks that every phase resumes after a crash from `.forge/state.json`
(REQ-NF01). S03 already keeps per-phase status and turns a second `StartPhase` of a running phase into a resume
(S03-phase-state-machine.md:28-31), so what is missing is the orchestrator that walks the phases, asks the one gate no
service asks (signing the intent), stops with the right exit code, prints the cost as it goes, and never deploys.
06-contracts.md §5 fixes its interface: `RunNew(ctx, goal, prompter, sink) error` and `Resume(ctx, prompter, sink) error`.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `RunPipeline` is called THE SYSTEM SHALL check, before any write: mode is `new`, `resume` or `research`; for `new` the goal is not blank after trimming and is ≤ 500 runes; `StopAfter` is blank or one of `intake`, `research`, `design`, `build`, `verify`, `simulate`; the prompter and the sink are not nil. IF a check fails THEN it SHALL return `ErrInvalidInput` naming `mode`, `goal`, `stop_after`, `prompter` or `sink`. |
| R02 | WHEN mode is `new` and `PhaseService.CurrentState` returns `ErrProjectNotFound` THE SYSTEM SHALL build `requests.InitProjectRequest{Name: PipelineProjectName(settings.ProjectDirectory), Goal: <goal>}`, call its `Validate()`, then `ProjectService.InitProject(request)`, and pass every error through unchanged. |
| R03 | IF mode is `new` and the project exists with any of the six pipeline phases not `pending` THEN THE SYSTEM SHALL return `ErrPipelineAlreadyStarted` (exit 4) naming the first such phase and the hint `run "forge resume"`, and change nothing. WHEN every phase is `pending` THE SYSTEM SHALL continue with the given goal. |
| R04 | THE SYSTEM SHALL run the steps in the fixed order `intake`, `research`, `design`, `build`, `verify`, `simulate` (`PipelinePhases`) and SHALL never call a deploy, undeploy or run method (S51). |
| R05 | WHEN mode is `new` THE SYSTEM SHALL start at `intake`. WHEN mode is `resume` THE SYSTEM SHALL read `CurrentState` (errors unchanged, e.g. exit 3 with no project) and start at the first phase of `PipelinePhases` whose status is not `passed` (`NextPipelinePhase`). |
| R06 | IF mode is `resume` and every pipeline phase is `passed` THEN THE SYSTEM SHALL run no step, emit one `pipeline_finished` event with status `finished`, and return no error. |
| R07 | WHEN the intake step runs and `IntentService.GetIntent` finds no intent THE SYSTEM SHALL call `IntakeService.RunIntake(ctx, IntakeRequest{Goal: <goal or state goal>, AnswersPath, UseDefaults}, prompter)`, then ask the sign question of §4.5. |
| R08 | WHEN the intake step runs and an unsigned intent exists THE SYSTEM SHALL not interview again and SHALL ask the sign question. WHEN a signed intent exists THE SYSTEM SHALL call `SignIntent` without asking (S29's sign-repair rule records the gate and completes the phase). |
| R09 | WHEN the sign question is answered `yes` THE SYSTEM SHALL call `IntakeService.SignIntent(ctx, SignIntentRequest{SignedBy: requests.DefaultSignerName})` and pass its errors through unchanged (5, 8, 9, 10 …). WHEN it is answered `no` THE SYSTEM SHALL not sign and SHALL pause (R15). |
| R10 | WHEN the research step runs in mode `new` or `resume` THE SYSTEM SHALL call `PhaseService.StartPhase(research)`, load the intent, call `ResearchFacetService.RunFacets(ctx, intent)`, then `ResearchRepository.FindClaims()` and call `QuoteVerifierService.VerifyClaims(ctx, <every claim whose status is blank or unverified>)` only when that list is not empty, then `GapService.LoadOrAnalyzeGaps(ctx, false)`, then `GapService.DecideGaps(prompter)`. IF `CurrentState` shows research already `passed` just before `DecideGaps` THEN THE SYSTEM SHALL skip `DecideGaps` (S37 R24 would return `ErrGapsAlreadyDecided`, exit 4) and go on to the post-step check (defensive: a research step normally starts from a phase that is not `passed`). |
| R11 | WHEN mode is `research` THE SYSTEM SHALL call `StartPhase(research)` first (exit 5 when intake has not passed), then `ResearchFacetService.ResetFacets()`, then the research step of R10 with `LoadOrAnalyzeGaps(ctx, true)`, and SHALL stop after research whatever `StopAfter` says. |
| R12 | WHEN the design step runs THE SYSTEM SHALL call `DesignService.RunDesign(ctx, 3, prompter)`; the build step `BuildService.Build(ctx)`; the verify step `FixLoopService.VerifyUntilGreen(ctx, requests.VerifyRequest{})`; the simulate step `SimulationService.SimulatePhase(ctx, requests.SimulateRequest{Window: requests.DefaultSimulationWindow, Faults: true, Seed: DefaultSimulationSeed})` and then `AcceptanceService.CollectAcceptance(ctx, <run id>, prompter)`. |
| R13 | IF a step's service returns an error THEN THE SYSTEM SHALL emit a `pipeline_step` event with status `stopped`, the error's exit code (`apperrors.ExitCodeFor`) and error code, log it, and return the error unchanged, so `forge new` exits with the service's own code (5 gate, 6 check failed, 7 blocked, 8 refused, 9 dependency, 10 cancelled, …). |
| R14 | WHEN a step returns without an error THE SYSTEM SHALL read `CurrentState` and continue only if that phase is `passed`. |
| R15 | IF after a step the phase is `running` or `pending` (a user gate was not approved, for example the intent not signed; for design this is defensive only, because S38 R18–R19 return an error for every no-pick case when a prompter is given) THEN THE SYSTEM SHALL emit status `paused` with the resume hint of §4.5 and return `ErrPipelinePaused` (exit 5) naming the phase and gate. |
| R16 | IF after a step the phase is `blocked` or `stale` THEN THE SYSTEM SHALL emit status `stopped` and return `ErrPipelinePhaseBlocked` (exit 7) naming the phase and its blocked reason. |
| R17 | IF the context is cancelled before a step starts THEN THE SYSTEM SHALL start no further step, emit status `stopped` with exit code 10, and return `ErrPipelineCancelled` (exit 10). |
| R18 | WHEN `StopAfter` names a phase before `simulate` and that phase has passed THE SYSTEM SHALL start no later step, emit `pipeline_finished` with status `stopped_after`, and return no error. `StopAfter` `simulate` means the same as blank: R19 applies (status `finished`). |
| R19 | WHEN the simulate step passes THE SYSTEM SHALL emit `pipeline_finished` with status `finished` and the hint `forge deploy --target local-cron`, and return no error; it SHALL NOT deploy. |
| R20 | WHEN a step starts and when it ends THE SYSTEM SHALL emit a `pipeline_step` event (§4.3) holding the step number, the step count, the phase, the status, the phase cost and the total cost, where total = `state.BuildCostUSD` and phase cost = total now minus total when the step started. |
| R21 | THE SYSTEM SHALL send every pipeline event to the caller's sink and to `dependencies.EventLog`; IF either `Emit` fails THEN THE SYSTEM SHALL log a warning and continue. |
| R22 | WHEN `RunPipeline` returns THE SYSTEM SHALL return a `PipelineResult` with the run id, mode, status (`finished`, `stopped_after`, `paused`, `stopped`), the last phase reached, the total cost and every emitted step record; `RunNew`, `Resume` and `RunResearch` SHALL return only its error. |
| R23 | WHEN the user runs `forge new "<goal>"` THE SYSTEM SHALL call `RunPipeline` with `PipelineRequest{Mode: new, Goal, AnswersPath, UseDefaults}` (the same path `RunNew` takes), a prompter built from `--answers` (answer file) or the terminal, and a sink that prints each `pipeline_step` and `pipeline_finished` event as one line of §4.7 on stdout. |
| R24 | WHEN the user runs `forge resume` THE SYSTEM SHALL call `Resume`; WHEN the user runs `forge research` THE SYSTEM SHALL call `RunResearch`; both print the same lines. |
| R25 | IF `--answers` names a file the answer-file prompter cannot load THEN THE SYSTEM SHALL return that error (S19) and call no service. |
| R26 | WHEN a pipeline event holds text from stored data (the goal, a blocked reason) THE printing sink SHALL replace control characters with `?`. |
| R27 | WHEN a step ends (with or without an error) and the step's phase status in `CurrentState` differs from its status when the step started THE SYSTEM SHALL emit one S07 `phase_changed` event (`adapters.EventTypePhaseChanged`, Data `adapters.PhaseChangedData{Phase, Status: <new status>}`) through the same path as R21, before the step's end `pipeline_step` event. IF `CurrentState` fails at that point THEN THE SYSTEM SHALL log a warning, emit no `phase_changed`, and keep the step's own result. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The orchestrator owns no phase rules. Each phase service starts, gates, completes or blocks its own phase; the pipeline only calls them in order and reads `state.json` afterwards. | 05-architecture.md §9 (shape every phase copies); S29 R33, S37 R22–R23, S38 R02/R21, S46 R02/R22, S54 R05/R20, S44 R30, S49 R19/R24 |
| D02 | Resume is "first of the six phases that is not `passed`", read from `state.json`. A `stale` phase is re-run like a pending one. | REQ-NF01; S03 R07–R10; research.md #1 (resume at the first step with no completion record) |
| D03 | A step that returns no error but leaves its phase un-passed is a pause (exit 5) or a block (exit 7), never "carry on". | 05-architecture.md §8.1 (fail closed); research.md #1 (halt rather than guess) |
| D04 | Step errors pass through unchanged so `forge new` exits with the phase's own code. | SPEC-NOTES S69 ("stopping at blocked/refused with the right exit code"); 06-contracts.md §3 |
| D05 | Signing the intent is the only gate the pipeline asks itself (one confirm question, default `no`); every other user gate is asked by its service through the same prompter. | S29 §4 (`SignIntent` does not ask; `forge intent sign` is a separate command); S37 `DecideGaps(prompter)`, S38 `RunDesign(…, prompter)`, S49 `CollectAcceptance(…, prompter)` |
| D06 | No auto-deploy: the pipeline ends after `simulate` and prints the deploy command as a hint. | SPEC-NOTES S69; 05-architecture.md §8.4 (no live external writes before deploy) |
| D07 | The live cost is `state.json` `build_cost_usd` read before and after each step; no new cost bookkeeping. | 06-contracts.md §5 S03 (`BuildCostUSD`); REFINEMENTS S30/S37/S46 (no `AddBuildCost`; the S07 event log adds it) |
| D08 | Progress travels as S07 `Event`s of a new type `pipeline_step` / `pipeline_finished` to the caller's sink (terminal printer here, JSONL in S72) and to the event log. | 06-contracts.md §5 (`RunNew(ctx, goal, prompter, sink)`); S07 §4 `Event`, `EventSink` |
| D09 | `RunPipeline(ctx, request, prompter, sink) (PipelineResult, error)` is added so S72 gets `StopAfter`, answers and a result; `RunNew` and `Resume` keep the 06-contracts signatures and call it. | 06-contracts.md §5 (owners may add methods); 06-contracts.md §1 (S72 `--stop-after phase`) |
| D10 | `forge research` = reset facets, run facets, verify unverified claims, re-analyse gaps (`refresh=true`) and decide gaps, so the research phase can pass; starting it marks later phases stale. | SPEC-NOTES S69; S30 §4 `ResetFacets`; S37 §4 `LoadOrAnalyzeGaps(ctx, refresh)`; 06-contracts.md §1 (re-run marks later phases stale) |
| D11 | Every claim with a blank or `unverified` status is sent to the quote verifier, so a crash between facets and verification is repaired on resume. | S06 §4 (`FindClaims`, `ClaimStatusUnverified`); S31 §4 (`VerifyClaims` saves the merged list) |
| D12 | The design step asks for 3 variants (the `forge design` default); the simulate step uses the same settings as the S54 L3 layer: 7-day window, faults on, seed `DefaultSimulationSeed`. | S38 §4 command table (`--variants` default 3); S44 §4 (`DefaultSimulationWindow`, `DefaultSimulationSeed`); REFINEMENTS S54 (L3 runs Simulate 7d with faults, seed 1) |
| D13 | The verify step calls `FixLoopService.VerifyUntilGreen` with a full-run request, so the fix loop of S62 runs inside the pipeline with its own budget. | 06-contracts.md §5 (S62 `VerifyUntilGreen`); SPEC-NOTES S69 ("verify + fix S54/S62") |
| D14 | Event sink failures are logged and ignored, so a closed terminal cannot stop a build half-way; the phase state is the source of truth. | REQ-NF01; Q06 |
| D15 | No request, DTO or mapper file: shape checks are service guards (R01) and the commands print progress through a sink, as S49 does. | 08-workflow.md:94 Owns; S49 D12 precedent |
| D16 | The run id of the pipeline's events uses `NewLiveRunID` (`run-<UTC>-<6 hex>`). | 06-contracts.md §8; S51 §4 |
| D17 | The pipeline owns emitting S07 `phase_changed`: S03 has no sink and no other spec emits it, so the pipeline compares each step's phase status before and after the step (R27). Phase commands run on their own emit none (Q09). | S07 §4 `EventTypePhaseChanged`, `PhaseChangedData`; S03 Q04; CROSS-SPEC (phase_changed owner) |

## 4. Contracts

### 4.1 Models (`internal/models/pipeline.go`)
```go
// PipelineMode says which command started the pipeline.
type PipelineMode string

const (
    PipelineModeNew      PipelineMode = "new"
    PipelineModeResume   PipelineMode = "resume"
    PipelineModeResearch PipelineMode = "research"
)

// PipelinePhases are the phases forge new walks, in order. deploy and monitor are never run by the pipeline.
var PipelinePhases = []ProjectPhase{PhaseIntake, PhaseResearch, PhaseDesign, PhaseBuild, PhaseVerify, PhaseSimulate}

// Event types the pipeline emits (S07 Event.Type values).
const (
    PipelineEventTypeStep     = "pipeline_step"
    PipelineEventTypeFinished = "pipeline_finished"
)

// PipelineStepStatus is the state carried by one pipeline_step event.
type PipelineStepStatus string

const (
    PipelineStepStatusStarted PipelineStepStatus = "started"
    PipelineStepStatusPassed  PipelineStepStatus = "passed"
    PipelineStepStatusPaused  PipelineStepStatus = "paused"
    PipelineStepStatusStopped PipelineStepStatus = "stopped"
)

// PipelineStatus is how a whole pipeline run ended.
type PipelineStatus string

const (
    PipelineStatusFinished     PipelineStatus = "finished"
    PipelineStatusStoppedAfter PipelineStatus = "stopped_after"
    PipelineStatusPaused       PipelineStatus = "paused"
    PipelineStatusStopped      PipelineStatus = "stopped"
)

// PipelineRequest is the input of one pipeline run (S72 fills StopAfter, AnswersPath, UseDefaults).
type PipelineRequest struct {
    Mode        PipelineMode
    Goal        string       // mode new only
    AnswersPath string       // passed to S29's IntakeRequest; "" = terminal
    UseDefaults bool         // passed to S29's IntakeRequest
    StopAfter   ProjectPhase // "" = simulate
}

// PipelineStepData is the Data of a pipeline_step event (and of pipeline_finished, with Status a PipelineStatus).
type PipelineStepData struct {
    Step         int     `json:"step"`       // 1-based position in PipelinePhases
    StepCount    int     `json:"step_count"` // 6
    Phase        string  `json:"phase"`
    Status       string  `json:"status"`
    PhaseCostUSD float64 `json:"phase_cost_usd"`
    TotalCostUSD float64 `json:"total_cost_usd"`
    Message      string  `json:"message,omitempty"`
    Hint         string  `json:"hint,omitempty"`
    ExitCode     int     `json:"exit_code"`
    ErrorCode    string  `json:"error_code,omitempty"`
}

// PipelineResult is what RunPipeline returns.
type PipelineResult struct {
    RunID        string
    Mode         PipelineMode
    Status       PipelineStatus
    LastPhase    ProjectPhase
    TotalCostUSD float64
    StartedAt    time.Time
    FinishedAt   time.Time
    Steps        []PipelineStepData
}
```

### 4.2 Service (`internal/services/pipeline_service.go`)
```go
// PipelineService runs the phases of a Forge project in order, pausing at user gates.
type PipelineService interface {
    // RunNew creates the project if needed and runs every phase from intake (06-contracts.md §5).
    RunNew(ctx context.Context, goal string, prompter Prompter, sink adapters.EventSink) error
    // Resume continues from the first phase that has not passed (06-contracts.md §5).
    Resume(ctx context.Context, prompter Prompter, sink adapters.EventSink) error
    // RunResearch re-runs the research phase from scratch.
    RunResearch(ctx context.Context, prompter Prompter, sink adapters.EventSink) error
    // RunPipeline is the full form used by the three above and by S72.
    RunPipeline(ctx context.Context, request models.PipelineRequest, prompter Prompter, sink adapters.EventSink) (models.PipelineResult, error)
}

// PipelineDependencies are the services the pipeline calls. It holds no repository except the claims reader.
type PipelineDependencies struct {
    ProjectService        ProjectService
    PhaseService          PhaseService
    IntentService         IntentService
    IntakeService         IntakeService
    ResearchFacetService  ResearchFacetService
    ResearchRepository    repositories.ResearchRepository
    QuoteVerifierService  QuoteVerifierService
    GapService            GapService
    DesignService         DesignService
    BuildService          BuildService
    FixLoopService        FixLoopService
    SimulationService     SimulationService
    AcceptanceService     AcceptanceService
    EventLog              adapters.EventSink // S07 EventLogService
    Logger                *slog.Logger
    Clock                 func() time.Time
    RandomSource          io.Reader
}

// PipelineSettings are fixed for the process.
type PipelineSettings struct {
    ProjectDirectory string // absolute FORGE_PROJECT_DIR; its base name becomes the project name
}

// NewPipelineService builds the orchestrator.
func NewPipelineService(dependencies PipelineDependencies, settings PipelineSettings) PipelineService
```

`internal/services/pipeline_steps.go` (pure helpers and one method per step, each ≤ 40 lines):
```go
const (
    pipelineDesignVariantCount = 3
    pipelineDefaultProjectName = "workflow"
    pipelineMaxGoalRunes       = 500
    maxPipelineProjectNameLength = 60
    PipelineSignQuestionID     = "pipeline.sign_intent"
)

// PipelineProjectName turns a folder path into a project name: base name, lower case, every run of
// characters outside [a-z0-9] becomes one "-", trimmed of "-", cut to 60; "" → "workflow".
func PipelineProjectName(projectDirectory string) string

// NextPipelinePhase returns the first phase of PipelinePhases whose status is not passed, and false when all passed.
func NextPipelinePhase(state *models.ProjectState) (models.ProjectPhase, bool)

// PipelineResumeHint returns the hint printed when a phase pauses (§4.5).
func PipelineResumeHint(phase models.ProjectPhase) string

// step methods (unexported): runIntakeStep, runResearchStep, runDesignStep, runBuildStep, runVerifyStep, runSimulateStep;
// runStep(ctx, phase, run) picks one with a plain switch; checkPhaseAfterStep(phase) applies R14–R16.
```

### 4.3 Events
Every event is an S07 `adapters.Event{At: clock(), RunID: <pipeline run id>, Type, Data, SchemaVersion: adapters.CurrentEventSchemaVersion}`.
Example lines (as S72 would print them):
```json
{"at":"2026-11-28T09:00:00Z","run_id":"run-20261128T090000-0a1b2c","type":"pipeline_step","data":{"step":2,"step_count":6,"phase":"research","status":"started","phase_cost_usd":0,"total_cost_usd":0.42,"exit_code":0},"schema_version":1}
{"at":"2026-11-28T09:06:00Z","run_id":"run-20261128T090000-0a1b2c","type":"pipeline_step","data":{"step":2,"step_count":6,"phase":"research","status":"passed","phase_cost_usd":0.4,"total_cost_usd":0.82,"exit_code":0},"schema_version":1}
{"at":"2026-11-28T09:07:00Z","run_id":"run-20261128T090000-0a1b2c","type":"pipeline_step","data":{"step":3,"step_count":6,"phase":"design","status":"paused","phase_cost_usd":0.31,"total_cost_usd":1.13,"hint":"pick a variant with \"forge design pick <a|b|c>\", then run \"forge resume\"","exit_code":5,"error_code":"pipeline_paused"},"schema_version":1}
{"at":"2026-11-28T09:40:00Z","run_id":"run-20261128T090000-0a1b2c","type":"pipeline_finished","data":{"step":6,"step_count":6,"phase":"simulate","status":"finished","phase_cost_usd":0.2,"total_cost_usd":2.95,"hint":"forge deploy --target local-cron","exit_code":0},"schema_version":1}
```

### 4.4 Step table
| # | phase | calls (in order) | user gate asked by |
|---|---|---|---|
| 1 | intake | `IntentService.GetIntent` → (no intent) `IntakeService.RunIntake` → sign question → `IntakeService.SignIntent`; (signed intent) `SignIntent` only | the pipeline (§4.5) |
| 2 | research | `PhaseService.StartPhase(research)` → `IntentService.GetIntent` → `ResearchFacetService.RunFacets` → `ResearchRepository.FindClaims` → `QuoteVerifierService.VerifyClaims` (non-empty only) → `GapService.LoadOrAnalyzeGaps(ctx, false)` → `GapService.DecideGaps(prompter)` | S37 |
| 3 | design | `DesignService.RunDesign(ctx, 3, prompter)` | S38 |
| 4 | build | `BuildService.Build(ctx)` | — (verifier gate) |
| 5 | verify | `FixLoopService.VerifyUntilGreen(ctx, requests.VerifyRequest{})` | — (verifier gate) |
| 6 | simulate | `SimulationService.SimulatePhase(ctx, …)` → `AcceptanceService.CollectAcceptance(ctx, run.RunID, prompter)` | S49 |

`forge research` (mode `research`): `StartPhase(research)` → `ResetFacets()` → row 2 with `refresh=true`.
A missing intent at step 2 returns S04's `ErrIntentNotFound` (exit 3) unchanged.

### 4.5 Sign question and resume hints
```go
models.Question{
    ID:          PipelineSignQuestionID,
    Slot:        "",
    Kind:        models.QuestionKindConfirm,
    Text:        "Sign the intent contract in .forge/intent.yaml and start research?",
    Why:         "<n> success criteria · autonomy <L> · trigger <type>. Signing fixes what Forge will build; review it with \"forge intent show\".",
    Default:     models.ConfirmAnswerNo,
    Recommended: models.ConfirmAnswerYes,
}
```
`yes` = `Answer.Values` is exactly `[models.ConfirmAnswerYes]`; anything else is `no`.

| phase paused | hint |
|---|---|
| intake | `sign the intent with "forge intent sign", then run "forge resume"` |
| research | `decide the open gaps with "forge gaps decide", then run "forge resume"` |
| design | `pick a variant with "forge design pick <a|b|c>", then run "forge resume"` |
| build, verify | `run "forge resume"` |
| simulate | `review the samples with "forge accept", then run "forge resume"` |

### 4.6 Errors (`internal/apperrors/pipeline_errors.go`)
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrPipelineAlreadyStarted` | Phase, Status | 4 | `pipeline_already_started` | `this project already started (phase <p> is <status>); run "forge resume"` |
| `ErrPipelinePaused` | Phase, Gate, Hint | 5 | `pipeline_paused` | `paused at <phase> (gate <gate> not approved): <hint>` |
| `ErrPipelinePhaseBlocked` | Phase, Status, Reason | 7 | `pipeline_phase_blocked` | `phase <phase> is <status>: <reason>; fix it, then run "forge resume"` |
| `ErrPipelineCancelled` | Phase | 10 | `pipeline_cancelled` | `pipeline cancelled before <phase>; run "forge resume" to continue` |
| `ErrPreparingPipeline` | Err | 1 | `pipeline_prepare_failed` | `could not prepare the pipeline run: <err>` (run id) |

Validation uses the existing `apperrors.NewErrInvalidInput`. Every other error comes from a step service and is returned unchanged.

### 4.7 Commands
```go
func newNewCommand(pipelineService services.PipelineService) *cobra.Command      // internal/cli/new_command.go
func newResumeCommand(pipelineService services.PipelineService) *cobra.Command   // internal/cli/resume_command.go
func newResearchCommand(pipelineService services.PipelineService) *cobra.Command // internal/cli/research_command.go
// new_command.go also holds the printing sink and the prompter choice shared by the three commands:
type pipelineProgressPrinter struct{ output io.Writer }                      // implements adapters.EventSink
func newPipelineProgressPrinter(output io.Writer) *pipelineProgressPrinter
func choosePipelinePrompter(command *cobra.Command, answersPath string) (services.Prompter, error)
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge new` | `"<goal>"` (exactly 1) | `--answers file`, `--use-defaults` | progress lines | 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10 |
| `forge resume` | none | `--answers file` | progress lines | 0, 1, 2, 3, 5, 6, 7, 8, 9, 10 |
| `forge research` | none | `--answers file` | progress lines | 0, 1, 2, 3, 5, 6, 7, 9, 10 |

`--answers` given → `adapters.NewAnswerFilePrompter(path)`; else `cli.NewTerminalPrompter(command.InOrStdin(), command.OutOrStdout())`.
`RunNew` does not take `--use-defaults` or `--answers` directly; `forge new` therefore calls `RunPipeline` with
`PipelineRequest{Mode: new, Goal, AnswersPath, UseDefaults}` and ignores the result (only the error matters).
Printed lines (one per event; costs with 2 decimals):
```
[1/6] intake started · total $0.00
[1/6] intake passed · phase $0.42 · total $0.42
[2/6] research started · total $0.42
[2/6] research passed · phase $0.40 · total $0.82
[3/6] design paused · phase $0.31 · total $1.13 · pick a variant with "forge design pick <a|b|c>", then run "forge resume"
Done: workflow verified and simulated · total $2.95 · next: forge deploy --target local-cron
```
A `stopped` line ends with the error code; `Execute` then prints the error once (`Error: …`). Events of other types (including `phase_changed`) are ignored.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/pipeline.go | new | model | §4.1 | internal/models/project_state.go |
| 2 | internal/apperrors/pipeline_errors.go | new | errors | §4.6 | internal/apperrors/project_errors.go |
| 3 | internal/services/pipeline_steps.go (+ `pipeline_steps_test.go`) | new | service | §4.2 helpers, the six step methods, sign question, post-step check | internal/services/project_service_guards.go |
| 4 | internal/services/pipeline_service.go (+ `pipeline_service_test.go`, `pipeline_service_fakes_test.go`) | new | service | §4.2 interface, ctor, `RunPipeline`, guards, events | internal/services/project_service.go |
| 5 | internal/cli/new_command.go (+ `new_command_test.go`) | new | cli | `forge new`, printing sink, prompter choice | internal/cli/init_command.go (S02 shape) |
| 6 | internal/cli/resume_command.go (+ `resume_command_test.go`) | new | cli | `forge resume` | internal/cli/init_command.go |
| 7 | internal/cli/research_command.go (+ `research_command_test.go`) | new | cli | `forge research` | internal/cli/init_command.go |
| 8 | docs/features/002-forge-v1/built/S69-pipeline-orchestrator.md | new | docs | what was built | — |

The fakes file holds one small fake per step service that records calls in order into a shared `[]string` log and,
when told, moves the phase on a real S03 `PhaseService` built on `storage.NewMemoryFileStore()` (start, gate, complete or
block), so the post-step checks read real state.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `forge new ""` or `"   "` | exit 2, field `goal`, no project created |
| E02 | goal of 501 runes; goal with emoji and accents ≤ 500 runes | 501 → exit 2; unicode ≤ 500 passes to S29 unchanged |
| E03 | project folder `/home/a/My Weekly Posts!` | project name `my-weekly-posts` |
| E04 | project folder `/` or `/tmp/日本` | name `workflow` |
| E05 | `forge new` after `forge init` (all phases pending) | continues; `InitProject` not called |
| E06 | `forge new` when research is `passed` | exit 4 `pipeline_already_started`, names `intake`; nothing changed |
| E07 | `forge resume` with no project | exit 3 from `CurrentState` |
| E08 | `forge resume` when all six phases passed | no step runs; `Done:` line; exit 0 |
| E09 | crash during build (build `running`) then `forge resume` | starts at build; S46 re-enters (S03 R10) |
| E10 | `forge research` after design passed | design, build, verify, simulate become `stale` (S03 R09); facets reset; stops after research |
| E11 | `forge research` before intake passed | exit 5 from `StartPhase`; `ResetFacets` not called |
| E12 | resume with unsigned draft | no second interview; sign question asked |
| E13 | resume with signed intent, intake `running` (crash after sign save) | `SignIntent` called, no question (S29 R30 repair) |
| E14 | sign answered `no` / answer file without the question id (default `no`) | exit 5 `pipeline_paused` with the intake hint |
| E15 | use policy refuses the goal | S29 error unchanged, exit 8; `stopped` line |
| E16 | must gap rejected | S37 `ErrMustGapRejected`, exit 7 |
| E17 | `RunDesign` returns no error and no pick (design still `running`); defensive only, S38 R18 never does this with a prompter (fake only) | exit 5 with the design hint |
| E18 | L1 failure in build | S46 error, exit 6 |
| E19 | fix budget spent in verify | S62 error unchanged (exit 7); verify `blocked` |
| E20 | step returns nil but phase is `blocked` | exit 7 `pipeline_phase_blocked` with the reason |
| E21 | simulation rejected by the user | S49 `ErrSimulationRejected`, exit 7 |
| E22 | Ctrl-C between steps | exit 10 `pipeline_cancelled`; the finished phase stays `passed` |
| E23 | Ctrl-C inside a step | that service's own error (usually exit 10) passes through |
| E24 | `StopAfter: research` (S72) | design never called; `pipeline_finished` `stopped_after`; exit 0 |
| E25 | `StopAfter: deploy` | exit 2, field `stop_after` |
| E26 | sink `Emit` fails | warning logged; steps continue; result unchanged |
| E27 | no unverified claims after facets | `VerifyClaims` not called |
| E28 | goal holds `\x1b[2J` | printed line shows `?[2J` |
| E29 | `--answers missing.yaml` | S19 error, no service call |
| E30 | `NewLiveRunID` fails (random source error) | exit 1 `pipeline_prepare_failed`, nothing written |
| E31 | pipeline completes | `DeployService` is not a dependency at all; hint line printed |
| E33 | research already `passed` just before `DecideGaps` (fake moves the phase) | `DecideGaps` not called; step continues to the post-step check |
| E34 | build moves from `pending` to `passed`; build returns an error and the phase becomes `blocked` | one `phase_changed` `{build, passed}` / `{build, blocked}` before the end `pipeline_step`; no `phase_changed` when the status did not change |
| E35 | answer file has no `design.pick_variant` entry (no default) | S19 `ErrAnswerMissing` from `RunDesign` unchanged, exit 2; design stays `running` |
| E32 | fixed clock | event `at` equals `testutil.FixedTime`; phase costs from the fake event-log cost |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R02 | unit | TestPipelineProjectNameMakesASimpleName | internal/services/pipeline_steps_test.go | table: E03, E04, long names cut to 60 |
| T02 | R05, R06 | unit | TestNextPipelinePhaseReturnsFirstPhaseNotPassed | internal/services/pipeline_steps_test.go | table: all pending, stale, blocked, running, all passed |
| T03 | R15 | unit | TestPipelineResumeHintNamesTheCommandForEachPhase | internal/services/pipeline_steps_test.go | §4.5 table |
| T04 | R01 | unit | TestRunPipelineWithBadRequestReturnsInvalidInput | internal/services/pipeline_service_test.go | table: E01, E02, E25, nil prompter, nil sink, bad mode; nothing written |
| T05 | R02, R03 | unit | TestRunNewInitsProjectOnlyWhenNoneExists | internal/services/pipeline_service_test.go | init called once; E05; E06 exit 4 |
| T06 | R04, R07, R09, R10, R12, R19 | unit | TestRunNewRunsEveryPhaseInOrderAndNeverDeploys | internal/services/pipeline_service_test.go | call log equals the §4.4 order; sign question asked once; `pipeline_finished` finished; E31 |
| T07 | R08 | unit | TestRunPipelineIntakeStepSkipsInterviewWhenIntentExists | internal/services/pipeline_service_test.go | E12, E13 |
| T08 | R09, R15 | unit | TestRunNewWithSignAnsweredNoPausesAtIntake | internal/services/pipeline_service_test.go | E14; exit 5; research not called |
| T09 | R13 | unit | TestRunNewPassesStepErrorsThroughUnchanged | internal/services/pipeline_service_test.go | table: E15 (8), E16 (7), E18 (6), E19 (7), E21 (7), a 9; `stopped` event carries the code |
| T10 | R14, R15, R16 | unit | TestRunNewChecksThePhaseAfterEveryStep | internal/services/pipeline_service_test.go | E17 (fake design) → 5; E20 → 7 |
| T11 | R17 | unit | TestRunNewCancelledBetweenStepsReturnsCancelled | internal/services/pipeline_service_test.go | E22; no later step |
| T12 | R18 | unit | TestRunPipelineStopsAfterTheRequestedPhase | internal/services/pipeline_service_test.go | E24 |
| T13 | R05, R06 | unit | TestResumeStartsAtTheFirstPhaseNotPassed | internal/services/pipeline_service_test.go | E07, E08, E09, stale phase |
| T14 | R10, R11 | unit | TestRunResearchResetsFacetsAndRefreshesGaps | internal/services/pipeline_service_test.go | E10, E11, E27; refresh true; stops after research |
| T15 | R10 | unit | TestResearchStepVerifiesEveryUnverifiedClaim | internal/services/pipeline_service_test.go | blank + unverified sent, verified not sent (D11) |
| T15b | R10 | unit | TestResearchStepSkipsDecideWhenResearchAlreadyPassed | internal/services/pipeline_service_test.go | E33; no `ErrGapsAlreadyDecided` |
| T15c | R27 | unit | TestRunNewEmitsPhaseChangedWhenAStepMovesItsPhase | internal/services/pipeline_service_test.go | E34; sink and event log both get it; order before the end `pipeline_step` |
| T16 | R20, R22 | unit | TestRunNewEmitsCostPerPhase | internal/services/pipeline_service_test.go | fake cost bumps `build_cost_usd` 0.42 then 0.40 → phase/total match; result steps equal events |
| T17 | R21 | unit | TestRunNewContinuesWhenTheSinkFails | internal/services/pipeline_service_test.go | E26 |
| T18 | R01 | unit | TestRunNewWithFailingRandomSourceReturnsPrepareError | internal/services/pipeline_service_test.go | E30 |
| T19 | R23, R26 | command | TestNewCommandPrintsProgressLines | internal/cli/new_command_test.go | fake service emits §4.3 events; §4.7 lines; E28 |
| T20 | R23, R13 | command | TestNewCommandExitsWithTheStepErrorCode | internal/cli/new_command_test.go | fake returns `ErrPipelinePaused` → exit 5, `Error:` once on stderr |
| T21 | R25 | command | TestNewCommandWithMissingAnswersFileCallsNoService | internal/cli/new_command_test.go | E29 |
| T22 | R24 | command | TestResumeCommandCallsResume | internal/cli/resume_command_test.go | prints lines; exit code passes through |
| T23 | R24 | command | TestResearchCommandCallsRunResearch | internal/cli/research_command_test.go | prints lines; exit code passes through |
| T24 | R04, R19 | e2e (handed to wire-wave-9) | TestNewRunsTheFullPipelineWithScriptedCore | tests/e2e/wave_09_e2e_test.go | real binary, `FORGE_CORE=scripted`, `FORGE_JUDGE=scripted`, `--answers` file approving every gate: exit 0, six `passed` lines, `Done:` line, state.json simulate `passed`, deploy `pending` |
| T25 | R05, R13 | e2e (handed to wire-wave-9) | TestResumeAfterPauseContinuesFromDesign | tests/e2e/wave_09_e2e_test.go | first `forge new` with answers that do not pick a variant → exit 2 `answer_missing` (E35), design `running`; then `forge design pick a` and `forge resume` → exit 0 |
| T26 | R11 | e2e (handed to wire-wave-9) | TestResearchMarksLaterPhasesStale | tests/e2e/wave_09_e2e_test.go | after a full run, `forge research` → `forge status` shows design…simulate `stale` |
| T27 | R10, R11 | e2e (handed to wire-wave-9; S31 T34) | TestResearchVerifiesQuotesWithThePythonExtractor | tests/e2e/wave_09_e2e_test.go | real binary + Python sidecar + scripted judge + local fixture server: `forge research` leaves one `verified` and one `rejected` claim in `claims.jsonl`; NOT RUN (reported, never passed) when Python is missing |
| T28 | R10, R11 | e2e (handed to wire-wave-9; S31 T35) | TestResearchVerifiesQuotesWithoutPython | tests/e2e/wave_09_e2e_test.go | same with no Python on PATH: Go extractor used, same statuses |

## 8. Out of scope
- `forge exec` (S72) and its JSONL sink; `--persona`; output schemas. Deploy, canary and monitoring (S51, S55): the
  pipeline only prints the deploy hint. A combined "re-run one phase" command (each phase command already does it).
- Changing any step service's behaviour; parallel phases (phases are sequential by design).
- **Wiring for S71 (wire-wave-9):** build `services.NewPipelineService(PipelineDependencies{ProjectService, PhaseService,
  IntentService, IntakeService, ResearchFacetService, ResearchRepository, QuoteVerifierService, GapService, DesignService,
  BuildService, FixLoopService, SimulationService, AcceptanceService, EventLog: <S07 EventLogService>, Logger, Clock: time.Now,
  RandomSource: crypto/rand.Reader}, PipelineSettings{ProjectDirectory: abs(FORGE_PROJECT_DIR)})`; register
  `newNewCommand`, `newResumeCommand`, `newResearchCommand` in `root_command.go`; add T24–T28 with scripted-core entries
  for every agent call of one simple task.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | What name does `forge new` give the project it creates? | Slug of the project folder's base name, `workflow` when empty (R02). |
| Q02 | On resume of `simulate`, should an existing simulation run be reused instead of simulating again? | Simulate again (seeded and deterministic, S44); reuse would need to know the run belongs to this phase attempt. |
| Q03 | Is "status blank" a not-yet-verified claim? | Yes: blank and `unverified` both go to the verifier (D11). |
| Q04 | Default answer of the sign question? | `no` (fail closed); the answer file or the user must say `yes`. |
| Q05 | Should `forge research` also ask the gap decisions? | Yes, so research can pass; with an answer file the decisions come from it (S37). |
| Q06 | Should a failed progress `Emit` stop the pipeline? | No (D14); state.json is the record, events are a view. |
| Q07 | Should `forge resume` accept `--use-defaults`? | No; only `forge new` runs a fresh interview. |
| Q08 | `forge new` must call `RunPipeline` to pass `--answers`/`--use-defaults`, since `RunNew(ctx, goal, prompter, sink)` has no place for them. Is that acceptable? | Yes (D09); `RunNew` stays for callers with no intake options. |
| Q09 | Should a phase command run on its own (`forge build`, …) also emit `phase_changed`? | No for v1: only the pipeline emits it (D17); phase commands print their own result. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/models/... ./internal/services/... ./internal/cli/...
make verify
```

## 11. Research notes
- Resume at the first phase without a completion record; steps re-entrant; a step that ends without passing halts
  instead of guessing; the non-idempotent deploy is never run by the pipeline (`.work/S69/research.md` #1).
