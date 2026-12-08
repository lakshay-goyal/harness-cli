# S70 · A/B paired runner and ship rule

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 9 · **Depends on:** S66, S67
- **Requirements covered:** REQ-F13
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Every change to Forge itself (a new interviewer prompt, a tool, a model) must go through a paired run on ForgeBench
before it ships (PRD §11.3). S59 gives the tasks and personas, S67 runs one task with one Forge build, and S66 turns runs
into a scorecard. Nothing yet runs **two** Forge builds on the same tasks, controls the run order, compares the two
scorecards, or says "ship" or "do not ship". Without it a candidate can lower a metric, raise the false-pass rate, or hide
an infrastructure failure inside an average, and nobody notices.

PRD §11.3 fixes the rule: same tasks for both arms, counterbalanced run order (pi rejected seeded shuffling because it
biased the order), ship only if no metric regresses, the false-pass rate is not above the baseline, and no pair is blocked
by an infrastructure failure; if any pair is blocked, no headline number is published (fail-closed). 06-contracts.md §1
names the command `forge bench ab --baseline <binary> --candidate <binary>` with "exit 6 if it must not ship", and §3 lists
the A/B ship rule under exit 6. Today the repo has only `init`, `status` and `version` (06-context.md "Entry and wiring").

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `BenchABRequest.Validate()` is called THE SYSTEM SHALL return `ErrInvalidInput` (exit 2) for the first broken rule in §4.3, in table order, and nil when every rule holds. |
| R02 | WHEN an A/B run starts THE SYSTEM SHALL resolve each arm's binary with `ProcessRunner.LookPath`, make it absolute, and run `<binary> version` with a 30 s timeout; IF the lookup fails, the run fails, the timeout ends it, the exit code is not 0, or the first output line is blank THEN THE SYSTEM SHALL return `ErrBenchArmUnavailable` (exit 9) naming the arm, before any task runs and without writing any file. |
| R03 | WHEN tasks are selected THE SYSTEM SHALL call `BenchRunnerService.LoadBenchTasks(TaskDirectory, Filter)` once (S67: embedded tasks when blank; comma list of ids or categories), sort the tasks by id in byte order, and return any error it gives unchanged (S67: no task kept → exit 3, bad task → 2), before any process runs and without writing a file. |
| R04 | THE SYSTEM SHALL make one pair per selected task, in the sorted order, and give pair `i` (0-based) the order baseline-then-candidate when `i` is even and candidate-then-baseline when `i` is odd. It SHALL NOT use any random or seeded order. |
| R05 | WHEN an arm of a pair runs THE SYSTEM SHALL call `BenchRunnerService.RunTasks` with exactly that one task and the options `BinaryPath` = the arm's absolute path, `Parallelism` 1, `Label` `ab-baseline` or `ab-candidate`, `TasksDirectory` = the request's `TaskDirectory`, and the request's `Filter`, `OutputDirectory` and `TaskTimeout`, so every arm of every pair gets its own S67 run id and task folder `<out>/runs/<bench-run-id>/<task-id>/`, never shared. |
| R06 | WHEN pairs run THE SYSTEM SHALL run the two arms of one pair one after the other in the pair's order, and run at most `Workers` pairs at the same time through `services.RunBounded`. |
| R07 | WHEN `RunTasks` returns THE SYSTEM SHALL take the arm's status from the one task in the returned run (an `ErrBenchTasksInfraFailed` returned with the run is expected and not an A/B error). IF it returns no run, the run has not exactly one task, or the task status is not `completed` THEN THE SYSTEM SHALL record that arm as `error_infra` with the S67 infra reason or the error text, never as a pass or a fail, and still run every other arm. |
| R08 | IF any arm of any pair is not `completed` THEN THE SYSTEM SHALL set the verdict to `no_headline`, leave `headline` null, list each blocked pair in `reasons`, skip scoring, save the result, and return it together with `ErrABNoHeadline` (exit 6). |
| R09 | WHEN every arm completed THE SYSTEM SHALL score each arm's one-task S67 run with `BenchScorecardService.ScoreRun(ctx, ScoreRunRequest{RunDirectory: <that run's folder>, TasksDirectory, TaskIDs: [<task id>], InfraBlockedTasks: BenchInfraBlockedTasks(<run>)})`; IF any returned task row has status `infra_blocked` THEN the pair is blocked and R08 applies with that row's `BlockedReason`; OTHERWISE it SHALL build one headline per arm with `BuildScorecardHeadline(<that arm's task rows in pair order>)`. |
| R10 | WHEN two headlines are compared THE SYSTEM SHALL compare every metric of §4.5 in table order, using its direction, and mark it `regressed` when the candidate is worse by more than `shipRuleFloatEpsilon` (1e-9), `improved` when better by more than it, else `unchanged`. |
| R11 | IF the candidate's `false_pass_rate` is unavailable (no denominator) while the baseline's is available, or is above the baseline's by more than the epsilon THEN THE SYSTEM SHALL mark it `regressed`, so the rule "false-pass ≤ baseline" holds for every shipped candidate. |
| R12 | IF a metric's candidate value is unavailable while the baseline value is available, or a value is NaN or infinite THEN THE SYSTEM SHALL mark it `regressed` with a reason (fail closed). WHEN a metric is unavailable in the baseline THE SYSTEM SHALL mark it `not_compared`. |
| R13 | WHEN no metric is `regressed` THE SYSTEM SHALL set the verdict to `ship` and return the result with a nil error; OTHERWISE it SHALL set `must_not_ship`, list every regressed metric in `reasons`, save, and return the result together with `ErrCandidateMustNotShip` (exit 6). |
| R14 | WHEN a run ends with any verdict THE SYSTEM SHALL write `<out>/ab/<run-id>/ab_result.json` atomically through `ABResultRepository`, as the last file of the run, with `schema_version` 1. |
| R15 | IF saving the result fails THEN THE SYSTEM SHALL log the error and return `ErrSavingABResult` (exit 1); the arm folders stay on disk. |
| R16 | IF the context is cancelled before every arm finished THEN THE SYSTEM SHALL mark arms that did not start, and arms whose `RunTasks` call returned `ErrBenchRunCancelled` or a task status `cancelled` while the run context is done, as `not_run`, set the verdict to `cancelled`, leave `headline` null, save the result, and return it together with `ErrBenchABCancelled` (exit 10). |
| R17 | IF a `ScoreRun` call fails THEN THE SYSTEM SHALL set the verdict to `no_headline` with the reason `scoring <arm> of pair <i> failed: <error>`, save the result, and return it together with `ErrBenchABScoringFailed` (exit 1). |
| R18 | THE SYSTEM SHALL log (stderr, through the service logger) the run start with run id and pair count, each finished arm with task id, arm and status, and the verdict; it SHALL NOT log task requests, persona text or reasons longer than 200 bytes. |
| R19 | WHEN `forge bench ab` finishes THE SYSTEM SHALL print the result summary (§4.7) to standard output, also when the service returned an error together with a result, and then return that error so `cli.Execute` prints it once and exits with its code. |
| R20 | WHEN `--json` is given THE SYSTEM SHALL print the `ABResultDTO` as indented JSON instead of the text summary, with the same exit code. |
| R21 | IF any `RunTasks` call returns `ErrInvalidInput` (S67 option guard) THEN THE SYSTEM SHALL record no arm status for it, let the other started calls return, and return that error (exit 2) without saving a result. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The command is `forge bench ab --baseline <binary> --candidate <binary>`, with extra flags `--tasks`, `--filter`, `--out`, `--task-timeout` (same meaning and defaults as S67's `forge bench run`), `--workers`, `--json` (a refinement, nothing renamed). | 06-contracts.md §1; S67 R26 |
| D02 | Run order alternates by pair index over tasks sorted by id: even pairs run the baseline first, odd pairs the candidate first. No random or seeded order, ever. | PRD §11.3 ("counterbalanced run order"; pi rejected seeded shuffling); research.md #1 |
| D03 | A pair is blocked when any arm is not `completed`; then no scorecard is compared and no headline is published. A runner error is `error_infra`, never pass or fail. | PRD §11.3 ("fail-closed"); 05-architecture.md §8.1 |
| D04 | Exit 6 for both `must_not_ship` and `no_headline`: a check ran and the candidate may not ship. | 06-contracts.md §1 and §3 (6 includes "A/B ship rule"); SPEC-NOTES S70 |
| D05 | A missing or broken arm binary is exit 9 and is found by a `version` preflight before any task runs. | 06-contracts.md §3 (9 = needed tool missing or broken); research.md #2 |
| D06 | The service returns the full result **and** the typed error; the command prints the result, then returns the error. | S12 D09 (S12-lint-engine-graph-rules.md:54); S54 R21 |
| D07 | The metrics compared are the fields of S66's `ScorecardHeadline`, each with a fixed direction in S70's `ship_rule.go`; a `ScorecardRate` with a nil `Value` is unavailable. Arms are scored per one-task run and aggregated with S66's own `BuildScorecardHeadline`, so S70 never recomputes a metric. | S66 §4.1–§4.2 (`ScorecardHeadline`, `ScorecardRate.Value` nil when denominator 0, `BuildScorecardHeadline`); 05-architecture.md §8.1 |
| D08 | Zero tolerance: any change worse than the float epsilon 1e-9 is a regression, for every metric including cost and wall time. | PRD §11.3 ("no metric regresses"); §9 Q03 |
| D09 | `false_pass_rate` gets its own rule: an unavailable candidate value against an available baseline is a regression, because "false-pass ≤ baseline" cannot be shown. | PRD §11.3; 05-architecture.md §8.1 |
| D10 | Pairs run through `services.RunBounded` with `--workers` (default 1, max 8); each task closure writes only its own pair slot. Arms inside a pair are sequential. | 05-architecture.md §6 (RunBounded for bench tasks); S02 R09–R11, D09 |
| D11 | Each arm of each pair is one S67 `RunTasks` call with one task, so isolation, fake credentials, the exec command and infra classification are S67's, unchanged. The A/B result goes to `<out>/ab/<run-id>/ab_result.json` in the project store beside S67's `<out>/runs/`, written last; the A/B run id uses `services.NewLiveRunID`. | S67 §4 (`RunTasks` "S70 passes its own order", `BenchRunOptions` "S70 fills them per arm", `<out>/runs/` layout); 06-contracts.md §8; S51 §4; 05-architecture.md §7 |
| D12 | Every arm keeps running after a blocked pair, so one A/B run shows every infrastructure problem at once. | PRD §11.3 (blocked pairs are reported, not hidden); research.md #1 (report per-pair results) |
| D13 | Tasks are loaded once with S67's `LoadBenchTasks` (its filter rule and task guards) and the same `models.BenchTask` value goes to both arms, so both arms see identical tasks. | PRD §11.3 ("same tasks, both arms"); S67 R04–R08 |

## 4. Contracts

### 4.0 Names used from S59, S66, S67 and S02/S18/S51
S67 (written): `services.BenchRunnerService{LoadBenchTasks(tasksDirectory, filter) ([]models.BenchTask, error);
RunTasks(ctx, models.BenchRunOptions, []models.BenchTask) (*models.BenchRun, error)}`; `models.BenchRunOptions{TasksDirectory,
Filter, OutputDirectory, Parallelism, TaskTimeout, BinaryPath, Label}`; `models.BenchRun{RunID, Tasks []BenchTaskRun, …}`;
`models.BenchTaskRun{TaskID, Status, InfraReason, TaskFolder, …}`; `models.BenchTaskStatusCompleted`, `…ErrorInfra`, `…Cancelled`;
`apperrors.ErrBenchTasksInfraFailed` (9), `ErrBenchRunCancelled` (10), `ErrNoBenchTasks` (3); `DefaultBenchOutputDirectory`
(`.forge-bench`); `repositories.BenchTaskFolder(out, runID, taskID)`; `newBenchCommand` (wiring adds `ab`).
S59: `models.BenchTask`. S02: `services.RunBounded`. S18: `adapters.ProcessRunner`. S51: `services.NewLiveRunID`.

S66 (written): `services.BenchScorecardService{ScoreRun(ctx, ScoreRunRequest) (*models.Scorecard, error)}`,
`services.ScoreRunRequest{RunDirectory, TasksDirectory, TaskIDs, SkipCitationCheck, InfraBlockedTasks}`,
`services.BuildScorecardHeadline([]models.ScorecardTask) models.ScorecardHeadline`, `models.Scorecard{Tasks, …}`,
`models.ScorecardTask{TaskID, Status, BlockedReason, …}`, `models.ScorecardTaskInfraBlocked`, `models.ScorecardHeadline`,
`models.ScorecardRate{Numerator, Denominator, Value *float64}`. S67: `BenchInfraBlockedTasks(run)` feeds `InfraBlockedTasks`;
`repositories.BenchRunFolder(out, runID)` gives `RunDirectory` (§9 Q02).

### 4.1 Model — `internal/models/ab_result.go`
```go
// CurrentABResultSchemaVersion is the schema_version of ab_result.json.
const CurrentABResultSchemaVersion = 1

// ABResultFileName is the result file inside ab/<run-id>/.
const ABResultFileName = "ab_result.json"

// Arms of an A/B run.
const (
    ABArmBaseline  = "baseline"
    ABArmCandidate = "candidate"
)

// Verdicts of an A/B run.
const (
    ABVerdictShip        = "ship"
    ABVerdictMustNotShip = "must_not_ship"
    ABVerdictNoHeadline  = "no_headline"
    ABVerdictCancelled   = "cancelled"
)

// ABArmStatusNotRun marks an arm that never started because the run was cancelled.
const ABArmStatusNotRun = "not_run"

// Metric comparison statuses.
const (
    ABComparisonImproved    = "improved"
    ABComparisonUnchanged   = "unchanged"
    ABComparisonRegressed   = "regressed"
    ABComparisonNotCompared = "not_compared"
)

// Metric directions.
const (
    MetricDirectionHigherIsBetter = "higher_is_better"
    MetricDirectionLowerIsBetter  = "lower_is_better"
)

// ABResult is the saved outcome of one paired A/B run (PRD §11.3).
type ABResult struct {
    SchemaVersion       int         `json:"schema_version"`
    RunID               string      `json:"run_id"`
    ResultPath          string      `json:"result_path"` // slash path of this file relative to the project folder
    StartedAt           time.Time   `json:"started_at"`
    FinishedAt          time.Time   `json:"finished_at"`
    Baseline            ABArm       `json:"baseline"`
    Candidate           ABArm       `json:"candidate"`
    TaskDirectory       string      `json:"task_directory"` // "" = embedded tasks
    Filter              string      `json:"filter"`
    OutputDirectory     string      `json:"output_directory"` // relative to the project folder, e.g. ".forge-bench"
    TaskTimeoutSeconds  int         `json:"task_timeout_seconds"`
    Workers             int         `json:"workers"`
    BaselineFirstCount  int         `json:"baseline_first_count"`
    CandidateFirstCount int         `json:"candidate_first_count"`
    Pairs               []ABPair    `json:"pairs"`   // never nil, sorted by Index
    Verdict             string      `json:"verdict"`
    Reasons             []string    `json:"reasons"` // never nil
    Headline            *ABHeadline `json:"headline"` // nil (JSON null) unless every arm completed and both arms were scored
}

// ABArm is one Forge build under test.
type ABArm struct {
    BinaryPath string `json:"binary_path"` // absolute
    Version    string `json:"version"`     // first line of `<binary> version`, at most 200 bytes
}

// ABPair is one task run by both arms.
type ABPair struct {
    Index     int      `json:"index"`
    TaskID    string   `json:"task_id"`
    FirstArm  string   `json:"first_arm"` // ABArmBaseline or ABArmCandidate
    Baseline  ABArmRun `json:"baseline"`
    Candidate ABArmRun `json:"candidate"`
}

// ABArmRun is what one arm did on one task.
type ABArmRun struct {
    Order         int    `json:"order"`  // 1 = ran first in the pair, 2 = second
    Status        string `json:"status"` // completed | error_infra | not_run
    InfraReason   string `json:"infra_reason,omitempty"`
    BenchRunID    string `json:"bench_run_id,omitempty"` // S67 run id of this arm's one-task run ("" when not_run or no run came back)
    TaskFolder    string `json:"task_folder,omitempty"`  // S67 task folder, slash path relative to the project folder
}

// ABHeadline holds the metric comparison, published only when no pair is blocked.
type ABHeadline struct {
    Baseline    ScorecardHeadline    `json:"baseline"`  // S66 headline over the baseline arm's task rows
    Candidate   ScorecardHeadline    `json:"candidate"` // same for the candidate arm
    Comparisons []ABMetricComparison `json:"comparisons"` // §4.5 order
}

// ABMetricComparison compares one scorecard metric between the arms.
type ABMetricComparison struct {
    Name               string  `json:"name"`
    Direction          string  `json:"direction"`
    BaselineAvailable  bool    `json:"baseline_available"`
    BaselineValue      float64 `json:"baseline_value"`
    CandidateAvailable bool    `json:"candidate_available"`
    CandidateValue     float64 `json:"candidate_value"`
    Status             string  `json:"status"`
    Reason             string  `json:"reason,omitempty"`
}
```
A NaN or infinite value is never written: the comparison keeps `*_available` false for it, sets `regressed` and the
reason `<arm> value is not a number` (so `encoding/json` never fails on it).

### 4.2 Example `.forge-bench/ab/run-20261128T090000-a1b2c3/ab_result.json` (must not ship)
```json
{
  "schema_version": 1,
  "run_id": "run-20261128T090000-a1b2c3",
  "result_path": ".forge-bench/ab/run-20261128T090000-a1b2c3/ab_result.json",
  "started_at": "2026-11-28T09:00:00Z",
  "finished_at": "2026-11-28T09:00:00Z",
  "baseline": {"binary_path": "/opt/forge-0.9.0/forge", "version": "forge 0.9.0"},
  "candidate": {"binary_path": "/work/bin/forge", "version": "forge 0.10.0-dev"},
  "task_directory": "",
  "filter": "",
  "output_directory": ".forge-bench",
  "task_timeout_seconds": 1800,
  "workers": 1,
  "baseline_first_count": 1,
  "candidate_first_count": 1,
  "pairs": [
    {"index": 0, "task_id": "email-outreach", "first_arm": "baseline",
     "baseline": {"order": 1, "status": "completed", "bench_run_id": "run-20261128T090001-b00001", "task_folder": ".forge-bench/runs/run-20261128T090001-b00001/email-outreach"},
     "candidate": {"order": 2, "status": "completed", "bench_run_id": "run-20261128T090002-c00001", "task_folder": ".forge-bench/runs/run-20261128T090002-c00001/email-outreach"}},
    {"index": 1, "task_id": "job-search", "first_arm": "candidate",
     "baseline": {"order": 2, "status": "completed", "bench_run_id": "run-20261128T090004-b00001", "task_folder": ".forge-bench/runs/run-20261128T090004-b00001/job-search"},
     "candidate": {"order": 1, "status": "completed", "bench_run_id": "run-20261128T090003-c00001", "task_folder": ".forge-bench/runs/run-20261128T090003-c00001/job-search"}}
  ],
  "verdict": "must_not_ship",
  "reasons": ["verified_rate regressed: 0.5000 -> 0.0000"],
  "headline": {"comparisons": [
    {"name": "false_pass_rate", "direction": "lower_is_better", "baseline_available": true, "baseline_value": 0,
     "candidate_available": true, "candidate_value": 0, "status": "unchanged"},
    {"name": "verified_rate", "direction": "higher_is_better", "baseline_available": true, "baseline_value": 0.5,
     "candidate_available": true, "candidate_value": 0, "status": "regressed", "reason": "verified_rate regressed: 0.5000 -> 0.0000"}
  ]}
}
```
With a blocked pair the same file has `"verdict": "no_headline"`, `"headline": null` and a reason such as
`pair 1 (job-search) blocked: candidate error_infra: dependency_unavailable`.

### 4.3 Request — `internal/requests/bench_ab_request.go`
```go
const (
    maxBenchABPathLength = 4096
    minBenchABWorkers    = 1
    maxBenchABWorkers    = 8
    defaultBenchABWorkers = 1
)

// BenchABRequest is the input of `forge bench ab`.
type BenchABRequest struct {
    BaselineBinary  string
    CandidateBinary string
    TaskDirectory   string        // "" = embedded tasks (S67 rule)
    Filter          string        // S67 rule: comma list of ids or categories; "" = every task
    OutputDirectory string        // S67 rule; default models.DefaultBenchOutputDirectory
    TaskTimeout     time.Duration // S67 rule; default 30m
    Workers         int
}

// Validate checks the shape of the request.
func (request BenchABRequest) Validate() error
```
| # | rule | field | reason |
|---|---|---|---|
| 1 | not blank (`validators.RequireNotBlank`) | `baseline` | `is required` |
| 2 | at most 4096 bytes, no NUL byte | `baseline` | `must be at most 4096 bytes` / `must not contain a NUL byte` |
| 3 | not blank | `candidate` | `is required` |
| 4 | at most 4096 bytes, no NUL byte | `candidate` | as row 2 |
| 5 | 1 ≤ `Workers` ≤ 8 | `workers` | `must be between 1 and 8` |

`TaskDirectory` and `Filter` are checked by S67's `LoadBenchTasks`; `OutputDirectory` and `TaskTimeout` by S67's
`guardBenchRunOptions`, which every `RunTasks` call runs before it starts a process or writes a file (S67 R01). S70 does
not repeat those rules; R21 turns a rejected option into exit 2. The same path for both arms is allowed (an A/A run
measures noise).

### 4.4 Service — `internal/services/bench_ab_service.go` (+ `bench_ab_service_pairs.go`, `bench_ab_service_scoring.go`)
```go
// BenchABService runs a paired A/B comparison of two Forge builds on ForgeBench.
type BenchABService interface {
    // RunAB runs every selected task with both binaries and applies the ship rule.
    // The request must already be validated. On must_not_ship, no_headline, cancelled and scoring
    // failures it returns the saved result together with the typed error.
    RunAB(ctx context.Context, request requests.BenchABRequest) (*models.ABResult, error)
}

// BenchABDependencies are everything NewBenchABService needs.
type BenchABDependencies struct {
    BenchRunner        BenchRunnerService // S67
    ScorecardService   BenchScorecardService // S66
    ProcessRunner      adapters.ProcessRunner
    ABResultRepository repositories.ABResultRepository
    RandomSource       io.Reader // crypto/rand.Reader in production
    Logger             *slog.Logger
    CurrentTime        func() time.Time
}

// NewBenchABService is the factory for BenchABService.
func NewBenchABService(dependencies BenchABDependencies) BenchABService

const benchABPreflightTimeout = 30 * time.Second
const benchABVersionMaxBytes = 200
```
`RunAB` steps (each a helper of ≤ 40 lines):
1. `preflightArm(ctx, ABArmBaseline, path)` then the candidate: `LookPath` → `filepath.Abs` → `Run{Command: [abs, "version"], Timeout: 30s, MaxOutputBytes: 4096}`; first line of stdout, trimmed, cut to 200 bytes.
2. `LoadBenchTasks(request.TaskDirectory, request.Filter)`, then sort by `ID` (R03).
3. `NewLiveRunID(CurrentTime(), RandomSource)`; error → `ErrPreparingABRun` (exit 1).
4. `PlanPairs(taskIDs)` (§4.6).
5. `RunBounded(ctx, one closure per pair, request.Workers)`; each closure calls `runPair`, which runs the arms in `ArmOrder(index)`; `runArm` builds the one-task `BenchRunOptions` (R05) and turns the `RunTasks` outcome into an `ABArmRun` (R07, R16).
6. `ctx.Err() != nil` → verdict `cancelled` (R16). Any non-`completed` arm → `no_headline` (R08). Else score every arm run and build the two headlines (R09, R17) and call `EvaluateShipRule` (§4.5).
7. Set `FinishedAt` and `ResultPath`, save through `ABResultRepository` (R14, R15), log the verdict, return result and error per verdict.

### 4.5 Ship rule — `internal/services/ship_rule.go`
```go
// shipRuleFloatEpsilon absorbs float rounding only; it is not a tolerance.
const shipRuleFloatEpsilon = 1e-9

// ShipRuleMetric is one headline value with its name and direction.
type ShipRuleMetric struct { Name, Direction string; Available bool; Value float64 }

// ShipRuleOutcome is the verdict, reasons and comparisons of one ship-rule check.
type ShipRuleOutcome struct {
    Verdict     string // ABVerdictShip or ABVerdictMustNotShip
    Reasons     []string // never nil
    Comparisons []models.ABMetricComparison
}

// HeadlineMetrics lists the §4.5 metrics of one S66 headline in table order (a rate with nil Value is unavailable).
func HeadlineMetrics(headline models.ScorecardHeadline) []ShipRuleMetric

// EvaluateShipRule compares two headlines metric by metric (no I/O, no clock).
func EvaluateShipRule(baseline models.ScorecardHeadline, candidate models.ScorecardHeadline) ShipRuleOutcome
```
Metric table (S66 `ScorecardHeadline` json names; table order is the comparison order). `tasks_scored` is not compared:
both arms score the same tasks.

| # | metric | from | direction |
|---|---|---|---|
| 1 | `false_pass_rate` | `FalsePassRate.Value` | lower |
| 2 | `hidden_requirement_recall` | `HiddenRequirementRecall.Value` | higher |
| 3 | `question_efficiency` | `QuestionEfficiency.Value` | higher |
| 4 | `gap_recall` | `GapRecall.Value` | higher |
| 5 | `gap_precision` | `GapPrecision.Value` | higher |
| 6 | `citation_support_rate` | `CitationSupportRate.Value` | higher |
| 7 | `spec_validity_rate` | `SpecValidityRate.Value` | higher |
| 8 | `verified_rate` | `VerifiedRate.Value` | higher |
| 9 | `oracle_success_rate` | `OracleSuccessRate.Value` | higher |
| 10 | `latency_target_met_rate` | `LatencyTargetMetRate.Value` | higher |
| 11 | `total_cost_usd` | `TotalCostUSD` | lower |
| 12 | `mean_cost_usd` | `MeanCostUSD` | lower |
| 13 | `mean_wall_minutes` | `MeanWallMinutes` | lower |
| 14 | `max_wall_minutes` | `MaxWallMinutes` | lower |

Per metric, first matching row wins:

| case | status | reason |
|---|---|---|
| a value is NaN or ±Inf | regressed | `<name> <arm> value is not a number` |
| baseline unavailable | not_compared | `<name> has no baseline value` |
| candidate unavailable | regressed | `<name> has no candidate value` |
| worse by more than epsilon | regressed | `<name> regressed: <b %.4f> -> <c %.4f>` |
| better by more than epsilon | improved | (none) |
| otherwise | unchanged | (none) |

Verdict `ship` only when no comparison is `regressed`; `Reasons` are the reasons of the regressed rows in table order.

### 4.6 Counterbalance — `internal/services/counterbalance.go`
```go
// PlanPairs returns one pair per task id in the given (already sorted) order with its first arm set.
func PlanPairs(taskIDs []string) []models.ABPair
// ArmOrder returns the two arms in run order for pair index: even → baseline, candidate; odd → candidate, baseline.
func ArmOrder(pairIndex int) []string
// CountFirstArms returns how many pairs run the baseline first and how many run the candidate first.
func CountFirstArms(pairs []models.ABPair) (baselineFirst int, candidateFirst int)
```
For `n` pairs the baseline goes first in `ceil(n/2)` pairs and the candidate in `floor(n/2)`.

### 4.7 Repository, DTO, mapper and command
```go
// internal/repositories/ab_result_repository.go
// ABResultRepository saves A/B results beside S67's bench runs.
type ABResultRepository interface {
    // SaveABResult writes <outputDirectory>/ab/<run-id>/ab_result.json with json.MarshalIndent + "\n", atomically.
    SaveABResult(outputDirectory string, result *models.ABResult) error
}
func NewABResultRepository(projectFileStore storage.FileStore) ABResultRepository // the store rooted at FORGE_PROJECT_DIR, like S67's
func ABResultPath(outputDirectory string, runID string) string // path.Join(outputDirectory, "ab", runID, "ab_result.json")

// internal/dtos/ab_result_dto.go
type ABResultDTO struct { /* the same fields and json tags as models.ABResult */ }
// (ABArmDTO, ABPairDTO, ABArmRunDTO, ABMetricComparisonDTO mirror the model structs field by field)

// internal/mappers/ab_result_mapper.go
func ToABResultDTO(result *models.ABResult) dtos.ABResultDTO // nil Pairs/Reasons become empty slices

// internal/cli/bench_ab_command.go
func newBenchABCommand(benchABService services.BenchABService) *cobra.Command // Use: "ab"; child of S67's `bench`
```

| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge bench ab` | none (`cobra.NoArgs`) | `--baseline <binary>` (required), `--candidate <binary>` (required), `--tasks <dir>` (default embedded), `--filter <ids-or-categories>`, `--out <dir>` (default `.forge-bench`), `--task-timeout <duration>` (default `30m`), `--workers <n>` (default 1), `--json` | text summary or `ABResultDTO` JSON on stdout; logs on stderr | 0 ship · 2 bad input or invalid task (S67) · 3 no task matches (S67 `ErrNoBenchTasks`) · 6 must not ship or no headline · 9 arm binary unavailable · 10 cancelled · 1 save, scoring or run-id failure |

The service sets `ResultPath` to `ABResultPath(request.OutputDirectory, runID)` before saving and puts the same path in
its errors; the command prints it from the DTO.

Text summary (ship case; the metric table is left out when `headline` is null):
```
A/B run run-20261128T090000-a1b2c3: 2 pairs (baseline first in 1, candidate first in 1)
baseline:  /opt/forge-0.9.0/forge (forge 0.9.0)
candidate: /work/bin/forge (forge 0.10.0-dev)
pair  task            first      baseline     candidate
0     email-outreach  baseline   completed    completed
1     job-search      candidate  completed    completed
metric                     baseline  candidate  status
false_pass_rate            0.0000    0.0000     unchanged
verified_rate              0.5000    1.0000     improved
Verdict: ship
Result: .forge-bench/ab/run-20261128T090000-a1b2c3/ab_result.json
```
An unavailable value prints `n/a`. When `reasons` is not empty a `Reasons:` line block follows the verdict, one `- <reason>` per line.

### 4.8 Errors — `internal/apperrors/ab_paired_runner_errors.go`
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrCandidateMustNotShip` | `RunID, ResultPath string; RegressedMetrics []string` | 6 | `ab_must_not_ship` | `candidate must not ship: 2 metrics regressed (verified_rate, mean_cost_usd); result: <path>` (`1 metric` singular) |
| `ErrABNoHeadline` | `RunID, ResultPath string; BlockedTaskIDs []string` | 6 | `ab_no_headline` | `no headline: 1 pair blocked by infrastructure (job-search); result: <path>` |
| `ErrBenchArmUnavailable` | `Arm, BinaryPath, Reason string; Err error` | 9 | `bench_arm_unavailable` | `candidate binary "/work/bin/forge" cannot run: version exited 2` (Unwrap → Err) |
| `ErrBenchABScoringFailed` | `Arm, ResultPath string; Err error` | 1 | `ab_scoring_failed` | `scoring the baseline arm failed: <err>; result: <path>` |
| `ErrBenchABCancelled` | `RunID, ResultPath string` | 10 | `ab_cancelled` | `A/B run run-… was cancelled; result: <path>` |
| `ErrSavingABResult` | `Err error` | 1 | `ab_result_save_failed` | `could not save the A/B result: <err>` |
| `ErrPreparingABRun` | `Err error` | 1 | `ab_prepare_failed` | `could not prepare the A/B run: <err>` |
Each has `NewErr<What>(…) error`, shape copied from `internal/apperrors/project_errors.go:6-73`.

## 5. Changes in build order
Owns cell (08-workflow.md:97, which already holds the request, repository, DTO and mapper files approved by decisions.md
D22) plus the implicit D16 errors file. No other spec in wave 9 touches them.

| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/apperrors/ab_paired_runner_errors.go` (+ `_test.go`) | new | errors | §4.8 | `internal/apperrors/project_errors.go` |
| 2 | `internal/models/ab_result.go` | new | model | §4.1 | `internal/models/project_state.go` |
| 3 | `internal/requests/bench_ab_request.go` (+ `_test.go`) *(Owns extension)* | new | request | §4.3 | `internal/requests/init_project_request.go` |
| 4 | `internal/repositories/ab_result_repository.go` (+ `_test.go`) *(Owns extension)* | new | repository | §4.7 | `internal/repositories/project_repository.go` |
| 5 | `internal/services/counterbalance.go` (+ `_test.go`) | new | service | §4.6 | pure functions, no struct |
| 6 | `internal/services/ship_rule.go` (+ `_test.go`) | new | service | §4.5 | pure functions, no struct |
| 7 | `internal/services/bench_ab_service.go`, `bench_ab_service_pairs.go`, `bench_ab_service_scoring.go` (+ `bench_ab_service_test.go`) | new | service | §4.4 | `internal/services/project_service.go` |
| 8 | `internal/dtos/ab_result_dto.go` *(Owns extension)* | new | dto | §4.7 | `internal/dtos/project_status_dto.go` |
| 9 | `internal/mappers/ab_result_mapper.go` (+ `_test.go`) *(Owns extension)* | new | mapper | §4.7 | `internal/mappers/project_mapper.go` |
| 10 | `internal/cli/bench_ab_command.go` (+ `_test.go`) | new | command | §4.7, R19, R20 | `internal/cli/init_command.go` (S02 shape) |
| 11 | `docs/features/002-forge-v1/built/S70-ab-paired-runner.md` | new | docs | what was built, checks run | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `--baseline` missing | exit 2, `Error: invalid input for baseline: is required`; no process runs |
| E02 | `--workers 0` or `9` | exit 2, `workers: must be between 1 and 8` |
| E03 | baseline path does not exist | exit 9, `baseline binary "<path>" cannot run: not found: <err>`; candidate not checked; no file written |
| E04 | candidate `version` exits 2 | exit 9, reason `version exited 2`; no task runs |
| E05 | `version` prints nothing | exit 9, reason `version printed nothing` |
| E06 | `version` hangs past 30 s | exit 9, reason `version timed out after 30s` |
| E07 | bare name `forge` on PATH | resolved by `LookPath`, stored absolute in `binary_path` |
| E08 | same path for both arms | allowed; runs as an A/A comparison |
| E09 | `--filter zzz` matches nothing | S67 `ErrNoBenchTasks` returned unchanged, exit 3; no process, no file |
| E10 | a task folder fails to load or has a bad enum | S67's error returned unchanged (exit 2); nothing runs |
| E11 | one task | one pair, baseline first; counts 1 and 0 |
| E12 | five tasks | baseline first in pairs 0, 2, 4; candidate in 1, 3; counts 3 and 2 |
| E13 | `RunTasks` for the candidate of pair 1 returns the run with task status `error_infra` (reason `timed_out`) and `ErrBenchTasksInfraFailed` | that arm `error_infra`, reason `timed_out`; every other arm still runs; verdict `no_headline`; exit 6; `headline` null |
| E14 | `RunTasks` returns an error and no run, or a run with zero or two tasks | arm `error_infra` with the error text or `expected 1 task, got <n>` |
| E15 | both arms completed but one `ScoreRun` fails | verdict `no_headline`, reason `scoring candidate of pair 0 failed: …`, exit 1 |
| E16 | S66 marks a task row `infra_blocked` (`no_simulation_run`) | pair blocked; verdict `no_headline`; exit 6; reason names the pair and `no_simulation_run` |
| E17 | `gap_precision` has no denominator in the baseline | `not_compared`; no effect on the verdict |
| E18 | `false_pass_rate` available in the baseline, nil in the candidate | `regressed` (R11) |
| E19 | `false_pass_rate` nil in both arms | `not_compared`; `verified_rate` decides whether the candidate lost ground |
| E20 | values differ by 1e-12 | `unchanged` |
| E21 | candidate `mean_cost_usd` 0.31 vs baseline 0.30 | `regressed` (zero tolerance, D08) |
| E22 | value NaN | `regressed`, `<name> candidate value is not a number`; JSON still encodes |
| E23 | context cancelled during pair 2 of 4 | arms that finished keep their status; arms that did not start or whose runner returned the context error are `not_run` (reason `cancelled`); verdict `cancelled`; exit 10; result saved |
| E24 | saving the result fails (disk full) | exit 1 `could not save the A/B result: …`; arm folders stay; error logged |
| E25 | `--workers 8` with 2 tasks | at most 2 pairs run at once; result identical in content to `--workers 1` except `workers` |
| E26 | `--out` is `.forge` or holds `..` | the first `RunTasks` returns S67's `ErrInvalidInput` for `out`; the A/B run returns it, exit 2; no `ab_result.json` (R21) |
| E27 | `--json` on a must-not-ship run | JSON DTO printed, then `Error: candidate must not ship: …` on stderr, exit 6 |
| E28 | a reason or version longer than 200 bytes | version cut to 200 bytes; reasons stored whole but logged cut to 200 bytes |

## 7. Test plan (TDD order)
Fakes live in the test files: `fakeBenchRunnerService` (implements S67's `BenchRunnerService`; `LoadBenchTasks` returns
scripted tasks or an error; `RunTasks` records `(arm label, binary, task id)` in order and returns scripted runs and errors
per `arm/task`, and can cancel a context after N calls), `fakeBenchScorecardService` (records requests; returns scripted one-row scorecards or an error),
`fakeProcessRunner` (scripted `LookPath` and `Run`). With `--workers` above 1 (T16) the fake runner only returns fixed
runs and records nothing, so test code needs no `sync`. Stores are `storage.NewMemoryFileStore()` and
`testutil.FailingFileStore`; clock `testutil.FixedClock()`; random source `bytes.NewReader([]byte{0xa1, 0xb2, 0xc3})`.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit (table) | TestBenchABRequestValidateRejectsEachBrokenRule | internal/requests/bench_ab_request_test.go | §4.3 rows 1–5 in order (row 2 and 4 both the length and the NUL reason), field and reason |
| T02 | R01 | unit | TestBenchABRequestValidateAcceptsSamePathForBothArms | internal/requests/bench_ab_request_test.go | A/A allowed (E08) |
| T03 | R04 | unit (table) | TestArmOrderAlternatesByPairIndex | internal/services/counterbalance_test.go | 0,2,4 baseline first; 1,3 candidate first |
| T04 | R04 | unit (table) | TestPlanPairsCountsFirstArmsForOneTwoAndFiveTasks | internal/services/counterbalance_test.go | E11, E12 counts; no randomness (two calls equal) |
| T05 | R10 | unit (table) | TestEvaluateShipRuleComparesByDirection | internal/services/ship_rule_test.go | higher/lower better, improved/unchanged/regressed, epsilon (E20, E21) |
| T06 | R11 | unit (table) | TestEvaluateShipRuleHoldsFalsePassAtOrBelowBaseline | internal/services/ship_rule_test.go | higher, nil candidate, nil both (E18, E19) |
| T07 | R12 | unit (table) | TestEvaluateShipRuleFailsClosedOnMissingOrNonNumberValues | internal/services/ship_rule_test.go | NaN, Inf, candidate unavailable → regressed; baseline unavailable → not_compared (E17, E22) |
| T08 | R10, R13 | unit | TestHeadlineMetricsListsTableInOrder | internal/services/ship_rule_test.go | 14 metrics in §4.5 order, nil rate → unavailable; reasons never nil |
| T09 | R14 | unit | TestSaveABResultWritesIndentedJSONAtABRunPath | internal/repositories/ab_result_repository_test.go | path, schema_version 1, null headline round-trips |
| T10 | R15 | unit | TestSaveABResultOnFailingStoreReturnsError | internal/repositories/ab_result_repository_test.go | error returned, nothing logged by the repository |
| T11 | R02 | unit (table) | TestRunABWithBrokenArmBinaryReturnsArmUnavailable | internal/services/bench_ab_service_test.go | not found, run error, timeout, exit≠0, blank output → exit 9; no `LoadBenchTasks` or `RunTasks` call, store empty (E03–E06) |
| T12 | R02 | unit | TestRunABResolvesBareBinaryNameToAbsolutePath | internal/services/bench_ab_service_test.go | E07; version cut to 200 bytes (E28) |
| T13 | R03 | unit | TestRunABPassesLoadBenchTasksErrorsThrough | internal/services/bench_ab_service_test.go | fake `LoadBenchTasks` errors (`ErrNoBenchTasks`, `ErrInvalidInput`) returned unchanged; no `RunTasks` call, no result (E09, E10) |
| T14 | R21 | unit | TestRunABWhenRunTasksRejectsOptionsReturnsInvalidInput | internal/services/bench_ab_service_test.go | `ErrInvalidInput` from `RunTasks` → exit 2, no result saved (E26) |
| T15 | R03, R04, R05, R06 | unit | TestRunABRunsBothArmsOfEachPairInCounterbalancedOrder | internal/services/bench_ab_service_test.go | tasks loaded in order c,a,b run as a,b,c; `RunTasks` call order b,c,c,b,b,c with workers 1; each call has one task, `Parallelism` 1, the arm's absolute binary, label `ab-<arm>`, the request's out and timeout; both arms get equal task values |
| T16 | R06 | unit | TestRunABWithMoreWorkersThanPairsProducesSamePairs | internal/services/bench_ab_service_test.go | E25 |
| T17 | R07, R08 | unit | TestRunABWithInfraBlockedPairReturnsNoHeadline | internal/services/bench_ab_service_test.go | table: status `error_infra` with `ErrBenchTasksInfraFailed`, error with no run, run with 0 tasks → error_infra; all arms ran; scorer not called; headline nil; `ErrABNoHeadline` exit 6 (E13, E14) |
| T18 | R09, R13 | unit | TestRunABWithNoRegressionShips | internal/services/bench_ab_service_test.go | `ScoreRun` once per arm per pair with the run folder, `[task id]`, `InfraBlockedTasks` from the run; headlines built from rows in pair order; verdict ship; nil error; result saved with both headlines |
| T19 | R13 | unit | TestRunABWithRegressedMetricReturnsMustNotShip | internal/services/bench_ab_service_test.go | `ErrCandidateMustNotShip` exit 6 with metric names; result saved with reasons |
| T20 | R09, R17 | unit | TestRunABWhenScoringFailsOrBlocksSavesNoHeadline | internal/services/bench_ab_service_test.go | `ScoreRun` error → exit 1 (E15); row `infra_blocked` → `ErrABNoHeadline` exit 6 (E16) |
| T21 | R16 | unit | TestRunABCancelledMidRunMarksUnstartedArmsNotRun | internal/services/bench_ab_service_test.go | E23, exit 10, saved |
| T22 | R15 | unit | TestRunABWhenSavingFailsReturnsSavingError | internal/services/bench_ab_service_test.go | E24 exit 1 |
| T23 | R14 | unit | TestRunABWritesResultLastAfterEveryArm | internal/services/bench_ab_service_test.go | store has no result before the last runner call returns |
| T24 | R18 | unit | TestRunABLogsStartArmsAndVerdictWithoutTaskText | internal/services/bench_ab_service_test.go | logger to a buffer: run id, pair count, verdict; no `Request` text |
| T25 | R20 | unit | TestToABResultDTOCopiesFieldsAndEmptySlices | internal/mappers/ab_result_mapper_test.go | nil slices → empty; every field copied |
| T26 | R19 | command | TestBenchABCommandPrintsSummaryAndExitsZeroOnShip | internal/cli/bench_ab_command_test.go | `runCommandForTest` with a fake service; §4.7 text |
| T27 | R19 | command | TestBenchABCommandPrintsSummaryThenErrorOnMustNotShip | internal/cli/bench_ab_command_test.go | stdout summary, stderr one `Error:` line, exit 6; no metric table on no_headline |
| T28 | R20 | command | TestBenchABCommandWithJSONPrintsDTO | internal/cli/bench_ab_command_test.go | JSON parses into `ABResultDTO`; E27 |
| T29 | R01 | command | TestBenchABCommandWithoutBaselineReturnsInvalidInput | internal/cli/bench_ab_command_test.go | exit 2, service not called (E01, E02) |
| T30 | R08, R13 | unit (table) | TestABErrorsHaveExitCodesAndMessages | internal/apperrors/ab_paired_runner_errors_test.go | every §4.8 row: exit, code, message, Unwrap |
| T31 | R02, R08, R13 | e2e (handed to wire-wave-9) | TestBenchABWithTwoScriptedBuildsShipsAndWithBrokenCandidateExits9 | tests/e2e/wave_09_e2e_test.go | S71: build forge twice into temp dirs, `forge bench ab --baseline A --candidate B --filter email` with `FORGE_CORE=scripted`, `FORGE_JUDGE=scripted`; exit 0 and `ab_result.json` exists; then `--candidate /nonexistent` → exit 9 and no `ab/` folder |

## 8. Out of scope
- Running a task, isolation, fake credentials and stubbed connectors (S67); computing scorecard metrics (S66);
  `forge exec` (S72); ablations (PRD §11.3 "run without research") and statistics such as confidence intervals.
- Wiring (S71, wire-wave-9): build `repositories.NewABResultRepository(application.ProjectFileStore)` and
  `services.NewBenchABService(services.BenchABDependencies{BenchRunner: <S67 BenchRunnerService>, ScorecardService: <S66
  BenchScorecardService>, ProcessRunner: adapters.NewProcessRunner(), ABResultRepository: …, RandomSource:
  crypto/rand.Reader, Logger: app logger, CurrentTime: time.Now})`, then add `newBenchABCommand(benchABService)` to S67's
  `newBenchCommand(...)` in `root_command.go` (S67 §4: "wiring adds … `ab` (S70)"), and add e2e T31.
- Publishing results anywhere outside `<out>/ab/`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | S67 runs a whole option set per call; is one `RunTasks` call per arm per pair (one task each) the intended use? | Yes: S67 §4 says `RunTasks` "runs the given tasks in the given order (S70 passes its own order)". Cost: one `run.json` per arm per pair, which keeps every arm isolated. |
| Q02 | Is `RunDirectory` for `ScoreRun` the path `repositories.BenchRunFolder(out, runID)` gives (relative to the project folder)? | Yes; S66 reads the run the way its own `forge bench score` command does. If S66 needs an absolute path, the builder joins it with the project folder. |
| Q03 | Should noisy metrics (wall time, cost) get a tolerance? | No: zero tolerance beyond 1e-9 for all 14 metrics (PRD "no metric regresses"). A tolerance needs a product decision. |
| Q04 | A metric unavailable in both arms, or only in the baseline: regression? | Baseline unavailable → `not_compared` (nothing to regress from); candidate-only missing → `regressed`. `false_pass_rate` follows the same rule (nil in both arms → `not_compared`, E19). |
| Q05 | The Owns cell has no request, repository, DTO or mapper file, but the layer rules need them. | Resolved by decisions.md D22 (cell extended). Add `internal/requests/bench_ab_request*`, `internal/repositories/ab_result_repository*`, `internal/dtos/ab_result_dto.go`, `internal/mappers/ab_result_mapper*` to the S70 cell (precedent decisions.md D18). No wave-9 spec owns them. |
| Q06 | Stop the whole run at the first infra-blocked pair to save cost? | No: run every arm (D12) so all infra problems show in one run. |
| Q07 | Default parallelism? | `--workers 1`: sequential pairs avoid cross-arm resource contention; max 8. |
| Q08 | What does `--filter` match? | S67's rule (comma list of ids or categories), applied once by `LoadBenchTasks`. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/requests/... ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/apperrors/... ./internal/cli/...
go test -race ./internal/services/ -run 'TestRunAB'
make verify
```

## 11. Research notes
- Alternating order by pair index and per-pair results in the file (`.work/S70/research.md` #1).
- `version` preflight of both binaries before any task, versions stored for provenance (`.work/S70/research.md` #2).
