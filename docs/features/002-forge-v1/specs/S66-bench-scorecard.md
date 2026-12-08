# S66 · ForgeBench scorecard

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 8 · **Depends on:** S21, S59
- **Requirements covered:** REQ-F13, REQ-NF04
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
PRD §11 says Forge must measure whether it reliably produces good workflows, and §11.2 defines the scorecard:
hidden-requirement recall, question efficiency, gap recall and precision, citation support, spec validity on first
emit, verified rate, oracle success, false-pass rate ("the most important safety metric") and cost and wall time.
§11.3 adds a fail-closed rule: if any task is blocked by an infrastructure error, no headline number is published.
REQ-NF04 (PRD §15) sets the latency target, intake to verified in under 15 minutes, and 02-requirements.md says the
scorecard's wall-time metric is how it is measured.

S59 defines the tasks, personas, must-catch gaps and state oracles. S67 runs the tasks, but nothing turns a run's
artifacts into numbers. The code today has no bench domain at all (06-context.md: `internal/services/` holds only the
project service, `project_service.go:24`). This spec adds the scoring service, the models it returns, and
`forge bench score <run-dir>`. S70 compares two scorecards.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `ScoreRun(ctx, request)` is called with a blank `RunDirectory` THE SYSTEM SHALL return `ErrInvalidInput` field `run_directory` (exit 2); IF `TaskIDs` holds a blank or repeated id THEN `ErrInvalidInput` field `task` (exit 2). Nothing SHALL be read first. |
| R02 | WHEN `TaskIDs` is empty THE SYSTEM SHALL score every task id from `BenchTaskRepository.ListTaskIDs()` in that order; otherwise the given ids in the given order. The task set SHALL come from `OpenBenchTasks(request.TasksDirectory)` (blank = the embedded seed tasks). |
| R03 | WHEN a task is loaded with `FindTask` THE SYSTEM SHALL map a `fs.ErrNotExist` error to `ErrScorecardTaskNotFound` (exit 3), an error matching `*apperrors.ErrBenchTaskFileInvalid` (S59 D10, `errors.As`) to `ErrScorecardTaskInvalid` (exit 2), and any other error to `ErrScorecardInternal` reason `load_task` (exit 1), and stop. |
| R04 | WHEN a task is scored THE SYSTEM SHALL read its artifacts only through `OpenTaskArtifacts(<run-dir>/<task-id>/workspace/.forge)` (the task's FORGE_DIR, §4.4) and SHALL never write into the run directory. |
| R05 | THE SYSTEM SHALL mark a task `infra_blocked` with the first matching reason of §4.3 (runner-reported, no project state, unreadable artifact, interrupted phase, no events, verify infra error, simulation infra error, Forge pass without a simulation run, oracle window mismatch, bad simulation time zone), and SHALL fill no metric fields for it. Every other task SHALL be `scored`, including runs Forge refused, blocked or failed. |
| R06 | WHEN a task is scored THE SYSTEM SHALL count a persona hidden requirement as recalled WHEN the lower-cased JSON (no HTML escaping) of any intent field named in `Recall.Fields` contains any lower-cased phrase of `Recall.ContainsAny`; a missing intent recalls nothing. It SHALL record the recalled ids in persona order. |
| R07 | WHEN a task is scored THE SYSTEM SHALL count the questions asked as the number of `question` events in `events.jsonl`. |
| R08 | WHEN a task is scored THE SYSTEM SHALL count a must-catch gap as found WHEN any Forge gap (any severity) has `RequestSays + " " + PracticeSays` containing one of its keywords (case-insensitive), and SHALL count a Forge gap of severity `must` as matched WHEN its text contains a keyword of any must-catch gap. A missing `gaps.json` means no Forge gaps. |
| R09 | WHEN a task is scored and `SkipCitationCheck` is false THE SYSTEM SHALL re-check, with `QuoteVerifierService.CheckClaim`, the first 10 claims (file order) whose status is `verified`, and count a claim as supported WHEN at least one returned source has outcome `supported`. IF `CheckClaim` returns an error THEN scoring SHALL stop and return it unchanged. WHEN `SkipCitationCheck` is true no claim SHALL be checked and the citation rate SHALL be nil. |
| R10 | WHEN a task is scored THE SYSTEM SHALL count, for each variant letter `a`, `b`, `c` with a `variant.json`, one emitted variant, and count it valid on first emit WHEN its `Attempts` is 1 and its `lint.json` says `passed`. A missing `lint.json` makes the variant not valid. |
| R11 | WHEN a task is scored THE SYSTEM SHALL mark it verified WHEN the latest verify report's verdict is `pass` or `pass_with_warnings` and its `L4` layer status is `pass` or `warn`; no report means not verified. |
| R12 | WHEN a scored task has oracle checks and a latest simulation run THE SYSTEM SHALL evaluate each check with S44's `ParseLedgerRules` and `EvaluateLedgerRules` over the ledger entries with the check's connector and operation, in the run's window and time zone; oracle success SHALL mean every check passed. IF a rule does not parse THEN scoring SHALL stop with `ErrScorecardOracleRuleInvalid` (exit 2). A scored task without a simulation run SHALL have oracle success false. |
| R13 | WHEN a scored task is verified, has at least one oracle check and its oracle success is false THE SYSTEM SHALL mark it a false pass. |
| R14 | WHEN a task is scored THE SYSTEM SHALL take its cost from `state.json` `build_cost_usd` and its wall time from the first to the last event's `At`, and SHALL set `WithinLatencyTarget` WHEN the wall time is under 15 minutes. |
| R15 | WHEN every task has a status THE SYSTEM SHALL list the blocked task ids in task order; WHEN that list is empty it SHALL set `HeadlinePublished` true and fill `Headline` by §4.2 (micro averages over scored tasks; a rate whose denominator is 0 has a nil value); WHEN it is not empty it SHALL set `HeadlinePublished` false and `Headline` nil, and still return every task row. |
| R16 | THE SYSTEM SHALL return the scorecard with `SchemaVersion` 1, the run directory as given, `CreatedAt` from the injected clock (UTC) and `CitationCheck` `run` or `skipped`. |
| R17 | IF the context is cancelled THEN THE SYSTEM SHALL return `ErrScorecardCancelled` (exit 10) and no scorecard. |
| R18 | THE SYSTEM SHALL log, in the service only, one info line per task (`task_id`, `status`, `blocked_reason`) and one summary line (`scored`, `blocked`, `headline_published`); it SHALL never log persona text, hidden requirement text, claim text, quotes or URLs. |
| R19 | WHEN the user runs `forge bench score <run-dir> [--tasks dir] [--task id]… [--skip-citation-check]` THE SYSTEM SHALL call `ScoreRun` once, map the scorecard with `mappers.ToScorecardDTO` (§4.7) and print the DTO in the §4.6 format to stdout. IF the headline is withheld THEN it SHALL print the task rows and the withheld line, then return `ErrScorecardHeadlineWithheld` (exit 7). IF the argument count is not 1 THEN it SHALL return `ErrInvalidInput` field `arguments` (exit 2) without calling the service. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The nine metrics and their stage come from the PRD table. | PRD §11.2 |
| D02 | Any infra-blocked task withholds the headline; task rows are still returned. | PRD §11.3 ("Fail-closed headline"); REQ-F13 test "fail-closed headline" |
| D03 | Infra is never scored as a pass or a fail. Runs Forge finished (refused, blocked, failed) are scored; interrupted runs, missing or unreadable artifacts and `error`/`error_infra` results are blocked. | `.work/S66/research.md` #1, #2; S21 (mandatory infra → verdict `error`); 05-architecture.md §8.1 |
| D04 | Recall uses S59's `PersonaRecall` rule; must-catch gaps use S59's keyword rule (any case). | S59 §4.1 (`PersonaRecall`, `BenchGap.Keywords` comments name S66) |
| D05 | Question efficiency = recalled hidden requirements ÷ questions asked. | PRD §11.2 row "Question efficiency" |
| D06 | Citation support is re-checked at score time with S31's verifier, separate from the run that made the claims. | PRD §11.2 ("checked independently"); S31 §4.2 `CheckClaim` (does not save) |
| D07 | Verified = report verdict pass/pass_with_warnings and L4 pass/warn. | PRD §11.2 ("reaching L4 pass within the fix budget"); S21 verdict table |
| D08 | Oracle checks reuse S44's ledger grammar and evaluator. | S59 §4.1 (`Rule // S44 ledger grammar`); S44 §4.3 |
| D09 | False pass = Forge verified and the oracle fails, over verified tasks that have oracle checks. | PRD §11.2 row "False-pass rate"; Q03 |
| D10 | Every rate keeps numerator and denominator; denominator 0 → nil value ("n/a"). | `.work/S66/research.md` #3 |
| D11 | Wall time under 15 minutes is the NF04 check; the headline reports the rate for `easy` tasks. | PRD §15 line "Latency target"; REQ-NF04; Q04 |
| D12 | Cost is the project's `build_cost_usd` (the S07 event log adds every agent run to it). | 06-contracts.md §5 S03 `BuildCostUSD`; S30 note (event log adds cost) |
| D13 | Scoring only reads. It writes no file (no repository in Owns); S70 calls the service directly. | 08-workflow.md row S66 Owns |
| D14 | Artifacts are read through existing repositories opened per task by an injected opener; the app factory builds them. | AGENTS.md §3 (repositories load, app builds); 05-architecture.md §3.2 (hot spots belong to wiring) |
| D15 | The command is a constructor `newBenchScoreCommand`; S68 attaches it under S67's `bench` parent. | WRITER-BRIEF §4 (wiring is not yours); 08-workflow.md rows S66, S67 Owns |
| D16 | Argument errors return `ErrInvalidInput` field `arguments`, because a bare Cobra error maps to exit 1. | internal/cli/execute.go:48; internal/apperrors/validation_errors.go:12 |
| D17 | The command maps the returned `Scorecard` to `dtos.ScorecardDTO` with `mappers.ToScorecardDTO` and formats the DTO; it never prints or returns the model. | decisions.md D23 (S66 Owns gains the DTO and mapper); AGENTS.md §4, §9 |

## 4. Contracts

### 4.1 Models (`internal/models/scorecard.go`)
```go
// CurrentScorecardSchemaVersion is the version of a Scorecard.
const CurrentScorecardSchemaVersion = 1

// Task statuses on a scorecard.
const (
    ScorecardTaskScored       = "scored"
    ScorecardTaskInfraBlocked = "infra_blocked"
)

// Citation check modes.
const (
    ScorecardCitationCheckRun     = "run"
    ScorecardCitationCheckSkipped = "skipped"
)

// Scorecard is the result of scoring one ForgeBench run (PRD §11.2).
type Scorecard struct {
    SchemaVersion     int                `json:"schema_version"`
    RunDirectory      string             `json:"run_directory"`
    CreatedAt         time.Time          `json:"created_at"`
    CitationCheck     string             `json:"citation_check"`
    Tasks             []ScorecardTask    `json:"tasks"`
    BlockedTaskIDs    []string           `json:"blocked_task_ids"`
    HeadlinePublished bool               `json:"headline_published"`
    Headline          *ScorecardHeadline `json:"headline"` // nil when withheld
}

// ScorecardRate is a ratio that keeps its parts. Value is nil when Denominator is 0.
type ScorecardRate struct {
    Numerator   int      `json:"numerator"`
    Denominator int      `json:"denominator"`
    Value       *float64 `json:"value"`
}

// ScorecardTask is one task's row. Metric fields are zero for an infra-blocked task.
type ScorecardTask struct {
    TaskID                   string        `json:"task_id"`
    Category                 string        `json:"category"`
    Difficulty               string        `json:"difficulty"`
    Status                   string        `json:"status"`
    BlockedReason            string        `json:"blocked_reason,omitempty"`
    HiddenRequirementRecall  ScorecardRate `json:"hidden_requirement_recall"`
    RecalledRequirementIDs   []string      `json:"recalled_requirement_ids"`
    QuestionsAsked           int           `json:"questions_asked"`
    GapRecall                ScorecardRate `json:"gap_recall"`
    FoundGapIDs              []string      `json:"found_gap_ids"`
    GapPrecision             ScorecardRate `json:"gap_precision"`
    CitationSupport          ScorecardRate `json:"citation_support"`
    SpecValidity             ScorecardRate `json:"spec_validity"`
    VerifyVerdict            string        `json:"verify_verdict"` // "" when no report
    Verified                 bool          `json:"verified"`
    OracleChecks             ScorecardRate `json:"oracle_checks"`   // passed / checks
    OracleFailedCheckIDs     []string      `json:"oracle_failed_check_ids"`
    OracleSuccess            bool          `json:"oracle_success"`
    FalsePass                bool          `json:"false_pass"`
    CostUSD                  float64       `json:"cost_usd"`
    WallSeconds              float64       `json:"wall_seconds"`
    WithinLatencyTarget      bool          `json:"within_latency_target"`
}

// ScorecardHeadline is the aggregate over scored tasks (micro averages).
type ScorecardHeadline struct {
    TasksScored             int           `json:"tasks_scored"`
    HiddenRequirementRecall ScorecardRate `json:"hidden_requirement_recall"`
    QuestionEfficiency      ScorecardRate `json:"question_efficiency"` // recalled / questions
    GapRecall               ScorecardRate `json:"gap_recall"`
    GapPrecision            ScorecardRate `json:"gap_precision"`
    CitationSupportRate     ScorecardRate `json:"citation_support_rate"`
    SpecValidityRate        ScorecardRate `json:"spec_validity_rate"`
    VerifiedRate            ScorecardRate `json:"verified_rate"`
    OracleSuccessRate       ScorecardRate `json:"oracle_success_rate"`
    FalsePassRate           ScorecardRate `json:"false_pass_rate"`
    TotalCostUSD            float64       `json:"total_cost_usd"`
    MeanCostUSD             float64       `json:"mean_cost_usd"`
    MeanWallMinutes         float64       `json:"mean_wall_minutes"`
    MaxWallMinutes          float64       `json:"max_wall_minutes"`
    LatencyTargetMetRate    ScorecardRate `json:"latency_target_met_rate"` // easy tasks only
}
```

### 4.2 Metrics (`internal/services/scorecard_metrics.go`, pure functions)
```go
const (
    latencyTarget              = 15 * time.Minute
    maxCitationChecksPerTask   = 10
    scorecardFirstEmitAttempts = 1
)
// NewScorecardRate builds a rate; Value is nil when denominator is 0.
func NewScorecardRate(numerator int, denominator int) models.ScorecardRate
// HiddenRequirementRecalled applies S59's PersonaRecall rule to the intent's fields (lower-cased JSON, no HTML escaping).
func HiddenRequirementRecalled(requirement models.HiddenRequirement, intentFields map[string]json.RawMessage) bool
// IntentFieldsForRecall encodes the intent without HTML escaping and splits it into its top-level json fields. nil intent → empty map.
func IntentFieldsForRecall(intent *models.IntentContract) (map[string]json.RawMessage, error)
// MustCatchGapFound reports whether any Forge gap's text holds one of the gap's keywords (any case).
func MustCatchGapFound(mustCatchGap models.BenchGap, forgeGaps []models.Gap) bool
// ForgeGapMatchesAny reports whether a Forge gap's text holds a keyword of any must-catch gap.
func ForgeGapMatchesAny(forgeGap models.Gap, mustCatchGaps []models.BenchGap) bool
// CountQuestionEvents counts events of type question.
func CountQuestionEvents(events []adapters.Event) int
// EventWallTime returns last At minus first At; false when there are no events.
func EventWallTime(events []adapters.Event) (time.Duration, bool)
// IsForgeVerified applies R11.
func IsForgeVerified(report *models.VerifyReport) bool
// BuildScorecardHeadline sums scored tasks (blocked rows are ignored).
func BuildScorecardHeadline(tasks []models.ScorecardTask) models.ScorecardHeadline
```
Headline sums (scored tasks only; Σ over tasks):

| headline field | numerator | denominator |
|---|---|---|
| `HiddenRequirementRecall` | Σ recalled | Σ hidden requirements |
| `QuestionEfficiency` | Σ recalled | Σ questions asked |
| `GapRecall` | Σ found must-catch gaps | Σ must-catch gaps |
| `GapPrecision` | Σ matched Forge `must` gaps | Σ Forge `must` gaps |
| `CitationSupportRate` | Σ supported | Σ checked (nil value when skipped) |
| `SpecValidityRate` | Σ valid on first emit | Σ variants emitted |
| `VerifiedRate` | count verified | tasks scored |
| `OracleSuccessRate` | count oracle success | scored tasks with ≥ 1 oracle check |
| `FalsePassRate` | count false pass | verified tasks with ≥ 1 oracle check |
| `LatencyTargetMetRate` | easy tasks within 15 min | easy tasks |

Costs: `TotalCostUSD` = Σ cost; `MeanCostUSD`, `MeanWallMinutes` = Σ ÷ tasks scored (0 when none); `MaxWallMinutes` = largest.
Worked example (T07): task A recalls 2 of 3 with 4 questions; task B recalls 1 of 1 with 0 questions → recall 3/4 = 0.75,
efficiency 3/4 = 0.75; A has must-catch 1/1 found and Forge must gaps 1/2 matched, B has no must-catch gaps and no
must gaps → gap recall 1/1, precision 1/2; A verified with oracle pass, B verified with oracle fail → verified 2/2,
oracle 1/2, false pass 1/2.

### 4.3 Service (`internal/services/bench_scorecard_service.go`)
```go
// Reasons a task is infra-blocked, checked in this order.
const (
    ScorecardBlockedRunnerPrefix         = "runner:"             // + the runner's reason
    ScorecardBlockedNoProjectState       = "no_project_state"
    ScorecardBlockedUnreadablePrefix     = "unreadable:"         // + state.json | intent.yaml | events.jsonl | research/gaps.json | research/claims.jsonl | variants/<x> | reports | sim
    ScorecardBlockedInterruptedPrefix    = "interrupted:"        // + the phase whose status is running
    ScorecardBlockedNoEvents             = "no_events"
    ScorecardBlockedVerifyInfraError     = "verify_infra_error"  // latest report verdict "error"
    ScorecardBlockedSimulationInfraError = "simulation_infra_error" // latest sim run layer status error_infra
    ScorecardBlockedNoSimulationRun      = "no_simulation_run"   // verified, oracle checks exist, no sim run
    ScorecardBlockedOracleWindowMismatch = "oracle_window_mismatch" // oracle window set and ≠ run window
    ScorecardBlockedSimulationTimeZone   = "simulation_time_zone"   // run time zone does not load
)

// ScoreRunRequest says which run and tasks to score.
type ScoreRunRequest struct {
    RunDirectory      string
    TasksDirectory    string            // "" = the embedded seed tasks
    TaskIDs           []string          // empty = every task of the task set
    SkipCitationCheck bool
    InfraBlockedTasks map[string]string // task id → reason from the runner (S70 fills it from S67's records); nil from the command
}

// ScorecardTaskArtifacts are the repositories over one task's FORGE_DIR.
type ScorecardTaskArtifacts struct {
    ProjectRepository    repositories.ProjectRepository    // state.json
    IntentRepository     repositories.IntentRepository     // S04
    ResearchRepository   repositories.ResearchRepository   // S06
    EventRepository      repositories.EventRepository      // S07
    VariantRepository    repositories.VariantRepository    // S38
    ReportRepository     repositories.ReportRepository     // S21
    SimulationRepository repositories.SimulationRepository // S44
}

// BenchScorecardDependencies groups what the service uses (all required).
type BenchScorecardDependencies struct {
    OpenBenchTasks       func(tasksDirectory string) repositories.BenchTaskRepository // S59 repository; "" → embedded
    OpenTaskArtifacts    func(forgeDirectory string) ScorecardTaskArtifacts
    QuoteVerifierService QuoteVerifierService // S31
}

// BenchScorecardService turns a ForgeBench run's artifacts into a scorecard.
type BenchScorecardService interface {
    // ScoreRun scores every requested task and builds the headline, or withholds it when any task is infra-blocked.
    ScoreRun(ctx context.Context, request ScoreRunRequest) (*models.Scorecard, error)
}

// NewBenchScorecardService builds the service.
func NewBenchScorecardService(dependencies BenchScorecardDependencies, logger *slog.Logger,
    currentTime func() time.Time) BenchScorecardService
```
`ScoreRun` steps (methods on `*benchScorecardService`, ≤ 40 lines each): `validateScoreRunRequest` (R01) →
`resolveTaskIDs` (R02) → per task: ctx check (R17) → `loadBenchTask` (R03) → `loadTaskEvidence` (reads every artifact;
an unreadable one sets the blocked reason, R05) → `classifyTask` (R05) → `scoreTask` (R06–R14, calling
`checkCitations` and `checkOracle`) → `BuildScorecardHeadline` (R15) → `logScorecard` (R18).
Reading rules: `ProjectStateExists` false → `no_project_state`; `FindIntent`, `FindGaps`, `FindLatestReport`,
`FindVariantRecord`, `FindVariantLint`, `FindLatestRun` returning `fs.ErrNotExist` mean "absent", not unreadable;
any other error from them, from `FindProjectState`, `ListEvents`, `FindClaims`, `FindOutputs` or `IntentFieldsForRecall` → `unreadable:<file>`.

### 4.4 Run directory layout read by this spec
```text
<run-dir>/
  <task-id>/workspace/.forge/  the task's FORGE_DIR after forge exec: state.json, intent.yaml, events.jsonl,
                          research/claims.jsonl, research/gaps.json, variants/<x>/variant.json + lint.json,
                          reports/verify-<…>.json, sim/latest.json, sim/<run-id>/result.json + ledger.jsonl
```
Example: `.forge-bench/runs/run-20261128T090000-ab12cd/social-posting-x/workspace/.forge/state.json`. S67 leaves the
task's FORGE_DIR at `<task-id>/workspace/.forge/` (S67 D02/D18, Q01; S44 R03 needs `<project>/.forge`). The runner's own files
(`<task-id>/stdout.jsonl`, `stderr.log`, `task.json`, `persona.yaml`, `tmp/`, the workspace's compiled project) and `<run-dir>/run.json` are never read; runner outcomes reach S66 only through
`ScoreRunRequest.InfraBlockedTasks`, which S70 fills with S67's `BenchInfraBlockedTasks(run)` (values `<status>:<reason>`,
so a blocked reason reads `runner:error_infra:timeout`).

### 4.5 Errors (`internal/apperrors/bench_scorecard_errors.go`)
| error | constructor | exit | ErrorCode | message |
|---|---|---|---|---|
| `ErrScorecardHeadlineWithheld{BlockedTaskIDs []string}` | `NewErrScorecardHeadlineWithheld(blockedTaskIDs []string)` | 7 | `scorecard_headline_withheld` | `no headline published: 2 tasks were blocked by infrastructure (invoicing-monthly, job-search-scrape); fix them and score again` |
| `ErrScorecardTaskNotFound{TaskID string}` | `NewErrScorecardTaskNotFound(taskID string)` | 3 | `scorecard_task_not_found` | `no ForgeBench task "ghost" in the task set` |
| `ErrScorecardTaskInvalid{TaskID string; Err error}` | `NewErrScorecardTaskInvalid(taskID string, err error)` | 2 | `scorecard_task_invalid` | `ForgeBench task "x" cannot be used: <cause>` (`Unwrap`) |
| `ErrScorecardOracleRuleInvalid{TaskID, CheckID, Rule string}` | `NewErrScorecardOracleRuleInvalid(taskID, checkID, rule string)` | 2 | `scorecard_oracle_rule_invalid` | `task "x" oracle check O2 has a rule the ledger grammar does not know: "posts arrive eventually"` |
| `ErrScorecardCancelled{Err error}` | `NewErrScorecardCancelled(err error)` | 10 | `scorecard_cancelled` | `scoring cancelled` (`Unwrap`) |
| `ErrScorecardInternal{Reason string; Err error}` | `NewErrScorecardInternal(reason string, err error)` | 1 | `scorecard_internal` | `scoring failed (load_task): <cause>` (`Unwrap`) |

`ErrInvalidInput` (existing, `validation_errors.go:12`) covers fields `run_directory`, `task` and `arguments`.
Errors from `CheckClaim` (S31) pass through with their own codes (for example 9 when the network is down).

### 4.6 Command (`internal/cli/bench_score_command.go`)
```go
// newBenchScoreCommand returns "score", which S68 adds under S67's "forge bench" command.
func newBenchScoreCommand(benchScorecardService services.BenchScorecardService) *cobra.Command
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge bench score` | `<run-dir>` (exactly 1) | `--tasks dir` (default: embedded tasks) · `--task id` (repeatable) · `--skip-citation-check` | §4.6 text | 0, 1, 2, 3, 7, 9, 10 |

Output (stdout, exact shape; rates print `n/d`, headline values print `0.75 (3/4)` or `n/a (0/0)`; money `$%.2f`; minutes `%.1f min`):
```text
ForgeBench scorecard: .forge-bench/runs/run-20261128T090000-ab12cd (2 tasks: 2 scored, 0 blocked)
social-posting-x: recall 2/3 · questions 4 · gaps found 1/1 · gap precision 1/2 · citations 9/10 · spec valid 2/3 · verified yes · oracle 2/2 pass · false pass no · $1.42 · 11.5 min
invoicing-monthly: recall 1/1 · questions 0 · gaps found 0/0 · gap precision 0/0 · citations 4/4 · spec valid 3/3 · verified yes · oracle 1/2 fail (O2) · false pass YES · $0.98 · 16.0 min (over 15 min)
Hidden-requirement recall: 0.75 (3/4)
Question efficiency: 0.75 (3/4)
Gap recall: 1.00 (1/1)
Gap precision: 0.50 (1/2)
Citation support: 0.93 (13/14)
Spec validity on first emit: 0.83 (5/6)
Verified rate: 1.00 (2/2)
Oracle success: 0.50 (1/2)
False-pass rate: 0.50 (1/2)
Cost: $2.40 total, $1.20 per task
Wall time: 13.8 min mean, 16.0 min max
Under 15 min (easy tasks): n/a (0/0)
```
A blocked task prints `<task-id>: BLOCKED (<reason>)`. With `--skip-citation-check` the task part reads
`citations skipped` and the headline line `Citation support: not run`. When withheld, the headline lines are replaced
by `Headline withheld: 1 task blocked by infrastructure (fail-closed).` and the command returns
`ErrScorecardHeadlineWithheld`.

### 4.7 DTO and mapper (`internal/dtos/scorecard_dto.go`, `internal/mappers/scorecard_mapper.go`, D17)
```go
package dtos

// ScorecardDTO is what forge bench score prints.
type ScorecardDTO struct {
    RunDirectory      string
    CitationCheck     string // run | skipped
    ScoredCount       int
    BlockedCount      int
    Tasks             []ScorecardTaskDTO
    BlockedTaskIDs    []string
    HeadlinePublished bool
    Headline          *ScorecardHeadlineDTO // nil when withheld
}

// ScorecardRateDTO is a rate with its parts; Value is nil for n/a.
type ScorecardRateDTO struct {
    Numerator   int
    Denominator int
    Value       *float64
}

// ScorecardTaskDTO is one printed task row.
type ScorecardTaskDTO struct {
    TaskID, Status, BlockedReason                                          string
    Recall, GapRecall, GapPrecision, Citations, SpecValidity, OracleChecks ScorecardRateDTO
    QuestionsAsked                                                         int
    Verified, OracleSuccess, FalsePass, WithinLatencyTarget                bool
    OracleFailedCheckIDs                                                   []string
    CostUSD, WallMinutes                                                   float64 // WallMinutes = WallSeconds / 60
}

// ScorecardHeadlineDTO is the printed headline.
type ScorecardHeadlineDTO struct {
    HiddenRequirementRecall, QuestionEfficiency, GapRecall, GapPrecision, CitationSupportRate ScorecardRateDTO
    SpecValidityRate, VerifiedRate, OracleSuccessRate, FalsePassRate, LatencyTargetMetRate     ScorecardRateDTO
    TotalCostUSD, MeanCostUSD, MeanWallMinutes, MaxWallMinutes                                float64
}
```
```go
package mappers

// ToScorecardDTO copies a scorecard into its printed shape (counts scored and blocked rows; no I/O).
func ToScorecardDTO(scorecard *models.Scorecard) dtos.ScorecardDTO
```

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/scorecard.go | new | model | §4.1 structs and consts | internal/models/project_state.go |
| 2 | internal/apperrors/bench_scorecard_errors.go | new | errors | §4.5 | internal/apperrors/project_errors.go |
| 3 | internal/services/scorecard_metrics.go | new | service | §4.2 pure functions | internal/services/project_service_guards.go (small functions) |
| 4 | internal/services/bench_scorecard_service.go | new | service | §4.3 types, constructor, `ScoreRun`, evidence loading, classification | internal/services/project_service.go |
| 5 | internal/services/bench_scorecard_service_scoring.go | new | service | `scoreTask`, `checkCitations`, `checkOracle` | internal/services/project_service.go |
| 5a | internal/dtos/scorecard_dto.go | new | dto | §4.7 DTO structs | internal/dtos/project_status_dto.go |
| 5b | internal/mappers/scorecard_mapper.go, scorecard_mapper_test.go | new | mapper | `ToScorecardDTO` | internal/mappers/project_mapper.go |
| 6 | internal/cli/bench_score_command.go | new | cli | `newBenchScoreCommand` + text formatting of the DTO | internal/cli/init_command.go |
| 7 | docs/features/002-forge-v1/built/S66-bench-scorecard.md | new | docs | what was built, wiring needed | — |

Tests: `internal/services/scorecard_metrics_test.go`, `internal/services/bench_scorecard_service_test.go`, fakes in
`internal/services/bench_scorecard_service_fakes_test.go` (an `OpenTaskArtifacts` that builds the real S03/S04/S06/S07/
S21/S38/S44 repositories over one `storage.NewMemoryFileStore()` per task id, seeded by helper writers; S59
`NewBenchTaskRepository(fstest.MapFS{…}, ".")`; a fake `QuoteVerifierService`), `internal/cli/bench_score_command_test.go`
via `runCommandForTest` (S02) with a fake service.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `forge bench score` with no argument, or two | `ErrInvalidInput` field `arguments`, exit 2, service not called |
| E02 | `--task a --task a` | `ErrInvalidInput` field `task`, exit 2, nothing read |
| E03 | `--task ghost` | `ErrScorecardTaskNotFound`, exit 3 |
| E04 | task folder with a corrupt `task.yaml` | `ErrScorecardTaskInvalid`, exit 2, cause kept |
| E05 | `<task>/workspace/.forge/` missing (task never started) | row `BLOCKED (no_project_state)`; headline withheld; exit 7 |
| E06 | `state.json` shows `verify` still `running` | `BLOCKED (interrupted:verify)` |
| E07 | `events.jsonl` corrupt line | `BLOCKED (unreadable:events.jsonl)` |
| E08 | latest report verdict `error` | `BLOCKED (verify_infra_error)` |
| E09 | latest sim run layer `error_infra` | `BLOCKED (simulation_infra_error)` |
| E10 | Forge refused the request (no intent, no report) | scored: recall 0/n, verified no, oracle fail, false pass no |
| E11 | verdict `fail` after the fix budget | scored, verified no |
| E12 | runner map says `timeout` for a task with good artifacts | `BLOCKED (runner:timeout)` (runner wins, first reason) |
| E13 | persona with 0 hidden requirements, 0 questions | recall 0/0 (nil), efficiency contributes 0/0 |
| E14 | hidden requirement phrase `hubspot`, intent `inputs` holds `"HubSpot CRM"` | recalled (case-insensitive) |
| E15 | phrase `<weekend>` and intent text `<weekend>` | recalled (no HTML escaping) |
| E16 | unicode keyword `über`, gap text `ÜBER limits` | found (`strings.ToLower`) |
| E17 | no `gaps.json` | gaps found 0/k, precision 0/0 |
| E18 | variant `b` with attempts 2 and lint passed; `c` absent | emitted 2 (a, b); `b` not valid on first emit |
| E19 | oracle rule `posts arrive eventually` | `ErrScorecardOracleRuleInvalid`, exit 2, no scorecard |
| E20 | verified, oracle checks exist, no sim run | `BLOCKED (no_simulation_run)` |
| E21 | not verified, no sim run | scored, oracle success false, no false pass |
| E22 | oracle window `7d`, run window `14d` | `BLOCKED (oracle_window_mismatch)` |
| E23 | 14 verified claims | only the first 10 are checked |
| E24 | `CheckClaim` returns a network error (exit 9) | error passes through, exit 9, no scorecard |
| E25 | ctx cancelled between tasks | `ErrScorecardCancelled`, exit 10 |
| E26 | events from 09:00:00 to 09:14:59 | wall 899 s, within target; 09:15:00 → not within |
| E27 | one event only | wall 0 s, within target |
| E28 | `--skip-citation-check` | no `CheckClaim` call; `citation_check: skipped`; headline citation value nil |
| E29 | run directory with spaces | passed as one argument; opener gets `<run-dir>/<task>/workspace/.forge` via `filepath.Join` |
| E30 | logs | contain task ids, statuses, reasons and counts only |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R15 | unit | TestNewScorecardRateIsNilForZeroDenominator | internal/services/scorecard_metrics_test.go | 3/4 → 0.75; 0/0 → nil; 0/2 → 0 |
| T02 | R06 | unit | TestHiddenRequirementRecalledUsesListedIntentFields | internal/services/scorecard_metrics_test.go | table: E14, E15, phrase in an unlisted field → false, nil intent → false |
| T03 | R08 | unit | TestMustCatchGapMatchingIsCaseInsensitive | internal/services/scorecard_metrics_test.go | table: E16, RequestSays or PracticeSays match, `should` gap counts for recall, only `must` gaps for precision |
| T04 | R07, R14 | unit | TestCountQuestionEventsAndEventWallTime | internal/services/scorecard_metrics_test.go | E26, E27, no events → false |
| T05 | R11 | unit | TestIsForgeVerifiedNeedsPassVerdictAndL4 | internal/services/scorecard_metrics_test.go | table: pass+L4 pass, pass_with_warnings+L4 warn → true; pass without L4, fail, blocked, error, nil → false |
| T06 | R10 | unit | TestSpecValidityCountsFirstEmitPassesOnly | internal/services/scorecard_metrics_test.go | E18; missing lint → not valid |
| T07 | R13, R15 | unit | TestBuildScorecardHeadlineSumsScoredTasks | internal/services/scorecard_metrics_test.go | the §4.2 worked example; blocked rows ignored; cost and wall sums; easy-task latency rate |
| T08 | R01 | unit | TestScoreRunRejectsBlankRunDirectoryAndRepeatedTasks | internal/services/bench_scorecard_service_test.go | E02; opener never called |
| T09 | R02, R03 | unit | TestScoreRunLoadsTasksFromTheTaskSet | internal/services/bench_scorecard_service_test.go | empty ids → `ListTaskIDs` order; given order kept; E03, E04, other error → `ErrScorecardInternal` `load_task` |
| T10 | R04, R06–R14, R16 | unit | TestScoreRunScoresACompleteTask | internal/services/bench_scorecard_service_test.go | one seeded task: every row field; `CreatedAt` = FixedTime; opener path `<run>/<task>/workspace/.forge`; stores unchanged after scoring |
| T11 | R05 | unit | TestScoreRunBlocksTasksWithInfraEvidence | internal/services/bench_scorecard_service_test.go | table E05–E09, E12, E20, E22, bad time zone; metric fields zero |
| T12 | R05, R12, R13 | unit | TestScoreRunScoresRefusedAndFailedRuns | internal/services/bench_scorecard_service_test.go | E10, E11, E21 |
| T13 | R12 | unit | TestScoreRunEvaluatesOracleChecksOnTheLedger | internal/services/bench_scorecard_service_test.go | entries filtered by connector+operation; one failing check → failed ids, success false; E19 |
| T14 | R09 | unit | TestScoreRunRechecksAtMostTenVerifiedClaims | internal/services/bench_scorecard_service_test.go | E23; unverified claims skipped; supported counting; E24; E28 |
| T15 | R15 | unit | TestScoreRunWithholdsHeadlineWhenAnyTaskIsBlocked | internal/services/bench_scorecard_service_test.go | 2 tasks, 1 blocked → `HeadlinePublished` false, `Headline` nil, both rows present, blocked ids |
| T16 | R17 | unit | TestScoreRunCancelledReturnsCancelled | internal/services/bench_scorecard_service_test.go | E25; `errors.Is(err, context.Canceled)`; exit 10 |
| T17 | R18 | unit | TestScoreRunLogsIdsAndCountsOnly | internal/services/bench_scorecard_service_test.go | logger on a buffer; E30 (persona and claim text absent) |
| T18 | R19 | unit | TestScorecardErrorsCarryExitCodesAndMessages | internal/services/bench_scorecard_service_test.go | §4.5 messages; `apperrors.ExitCodeFor` 7, 3, 2, 2, 10, 1; `Unwrap` |
| T18a | R19 | unit | TestToScorecardDTOCopiesRowsHeadlineAndCounts | internal/mappers/scorecard_mapper_test.go | scored/blocked counts; nil headline stays nil; nil rate value stays nil; wall seconds → minutes |
| T19 | R19 | command | TestBenchScoreCommandPrintsScorecard | internal/cli/bench_score_command_test.go | fake service returns the §4.6 scorecard → exact stdout; flags reach the request (`--tasks`, two `--task`, `--skip-citation-check`) |
| T20 | R19 | command | TestBenchScoreCommandWithheldHeadlineExitsBlocked | internal/cli/bench_score_command_test.go | blocked row + withheld line on stdout, exit 7, `Error:` once; E01 exit 2 without a service call |
| T21 | R19, R15 | e2e (handed to wire-wave-8) | TestBenchScoreReadsASeededRunDirectory | tests/e2e/wave_08_e2e_test.go (S68) | real binary over a fixture run dir with one complete task and one missing `workspace/.forge/` folder: stdout has the blocked row and the withheld line, exit 7; with only the complete task (`--task`) and `--skip-citation-check`: exit 0 and the headline lines |

## 8. Out of scope
- Running tasks, isolation, timeouts and the runner's infra classification (S67); the paired A/B comparison and ship rule (S70).
- Writing a scorecard file (no repository in Owns); S70 keeps what it needs.
- An LLM judge for recall or gap matching (S59 Q01 defers an LLM matcher).
- **Wiring (S68, wire-wave-8) must:** build `services.NewBenchScorecardService(services.BenchScorecardDependencies{OpenBenchTasks: func(dir) — "" → repositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory), else repositories.NewBenchTaskRepository(os.DirFS(dir), "."); OpenTaskArtifacts: func(forgeDirectory) — the seven repositories over storage.NewLocalFileStore(forgeDirectory); QuoteVerifierService}, logger, time.Now)`; add `newBenchScoreCommand(benchScorecardService)` under S67's `bench` command; add T21.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Where does S67 leave a task's FORGE_DIR? | `<run-dir>/<task-id>/workspace/.forge/` (§4.4, S67 D02). |
| Q02 | What is a false alarm for gap precision? | A Forge gap of severity `must` that matches no must-catch gap; `should`/`could` gaps are not counted. |
| Q03 | False-pass denominator? | Verified tasks that have oracle checks. |
| Q04 | Which tasks are "simple" for NF04? | Difficulty `easy`; every task still reports its own wall time. |
| Q05 | Wall time without user think time? | First to last event of the task's `events.jsonl` (personas answer at once). |
| Q06 | How many claims does the citation check sample? | The first 10 verified claims per task (cost bound). |
| Q07 | Exit code when the headline is withheld? | 7 (`ExitCodeBlocked`) after printing the rows. |
| Q08 | How are runner timeouts and crashes seen? | Through `InfraBlockedTasks` (S70 from S67's records); the command alone sees only artifacts. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/services/ -run 'Scorecard|ScoreRun|HiddenRequirement|MustCatchGap|CountQuestion|IsForgeVerified|SpecValidity'
go test ./internal/cli/ -run BenchScore
make verify
```

## 11. Research notes
- Infra-blocked tasks are never pass or fail, and any one withholds the headline (`.work/S66/research.md` #1).
- Finished-but-failed runs are scored; blocked task ids are reported, not dropped (`.work/S66/research.md` #2).
- Rates keep numerator and denominator; 0/0 is "n/a" (`.work/S66/research.md` #3).
