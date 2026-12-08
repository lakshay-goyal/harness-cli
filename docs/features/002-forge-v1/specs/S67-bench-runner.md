# S67 · Bench runner (`forge bench run`)

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 8 · **Depends on:** S18, S59
- **Requirements covered:** REQ-F13
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
ForgeBench tasks and personas exist after S59 (`repositories.BenchTaskRepository`, `models.BenchTask`, `models.Persona`),
but nothing runs them. PRD §11.1 (00-prd.md:668-672) says each task runs through `forge exec --json` "in an isolated
container per task. Credentials are fakes and all connectors are stubbed." The scorecard (S66) and the paired A/B runner
(S70) both need a runner that starts one Forge process per task in its own fresh folder, keeps real credentials out,
stops before deploy, bounds how many tasks run at once and how long each may take, keeps every artifact on disk, and
tells an infrastructure failure apart from a Forge result (05-architecture.md §8.1: an infra error is `error_infra`,
never pass or fail). Today there is no `bench` command and no process runner use outside S18/S34/S51 (06-context.md
"Entry and wiring"; S18 §4 `adapters.ProcessRunner`).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `RunTasks` or `RunBench` is called THE SYSTEM SHALL check the options before doing anything else: `Parallelism` 1–8, `TaskTimeout` 1 m–6 h, `Filter` ≤ 100 bytes of printable UTF-8, `Label` blank or `^[a-z0-9][a-z0-9-]{0,39}$`, `OutputDirectory` relative, already clean (`filepath.Clean` gives it back unchanged), not `.`, without a `..` element, and not inside the Forge folder (`settings.ForgeDirectory`); IF a rule fails THEN it SHALL return `ErrInvalidInput` naming the field (`parallel`, `task-timeout`, `filter`, `label`, `out`) and write nothing. |
| R02 | WHEN `BinaryPath` is blank THE SYSTEM SHALL use `settings.ForgeBinaryPath`; WHEN it is relative THE SYSTEM SHALL make it absolute against `settings.ProjectDirectory`. |
| R03 | IF `ProcessRunner.LookPath(<absolute binary>)` fails THEN THE SYSTEM SHALL return `ErrForgeBinaryUnavailable` (exit 9) naming the path and write nothing. |
| R04 | WHEN `TasksDirectory` is blank THE SYSTEM SHALL read tasks from `dependencies.EmbeddedTaskRepository`; otherwise it SHALL make the folder absolute against `settings.ProjectDirectory` and read tasks from `dependencies.OpenTaskDirectory(<absolute folder>)`. |
| R05 | WHEN tasks are loaded THE SYSTEM SHALL call `ListTaskIDs` once and `FindTask` for every id, in the order `ListTaskIDs` returns. IF either returns an error matching `fs.ErrNotExist` THEN it SHALL return `ErrBenchTasksNotFound` (exit 3); IF it returns an error matching `*apperrors.ErrBenchTaskFileInvalid` (S59 D10, `errors.As`) THEN `ErrInvalidBenchTask` (exit 2) wrapping it; any other error `ErrLoadingBenchTasks` (exit 1) wrapping it. |
| R06 | WHEN `Filter` is not blank THE SYSTEM SHALL split it on commas, trim each term, drop blank terms, and keep a task when any term equals its `ID` or its `Category`; the kept tasks SHALL keep the load order. |
| R07 | IF no task is kept THEN THE SYSTEM SHALL return `ErrNoBenchTasks` (exit 3) naming the filter and the task source, and write nothing. |
| R08 | WHEN a kept task is checked THE SYSTEM SHALL require `Request` not blank, `Category` one of the seven `models.BenchCategory*` values, `Difficulty` one of `models.BenchDifficulty*`, `Feasibility` one of `models.BenchFeasibility*`, and `adapters.CheckPersona(task.Persona)` to pass; IF a rule fails THEN it SHALL return `ErrInvalidBenchTask` (exit 2) naming the task id and the rule, and write nothing. |
| R09 | IF two tasks given to `RunTasks` share an `ID` THEN THE SYSTEM SHALL return `ErrInvalidBenchTask` naming the id and write nothing. |
| R10 | WHEN the checks pass THE SYSTEM SHALL create a run id with `services.NewLiveRunID(clock(), dependencies.RandomSource)` (pattern `run-<UTC yyyymmddThhmmss>-<6 hex>`, 06-contracts.md §8); IF that fails THEN it SHALL return `ErrPreparingBenchRun` (exit 1). |
| R11 | IF `<out>/runs/<run-id>/run.json` already exists THEN THE SYSTEM SHALL return `ErrBenchRunExists` (exit 4) and change nothing. |
| R12 | WHEN a run starts THE SYSTEM SHALL save `run.json` with status `running`, every task as status `pending`, and no `finished_at`, before any task starts. |
| R13 | WHEN a task starts THE SYSTEM SHALL write, under `<out>/runs/<run-id>/<task-id>/`, the task's persona as `persona.yaml`, the marker `workspace/.forge-bench-workspace` and `tmp/.keep`; the workspace SHALL hold nothing else from the runner, and `task.yaml`, `reference_spec.yaml` and the state oracle SHALL never be written anywhere under the run folder. |
| R14 | WHEN a task's program is started THE SYSTEM SHALL pass `Command = [<absolute binary>, "exec", "--json", "--persona", <absolute persona.yaml>, "--stop-after", "simulate", "--", <task.Request>]`, `WorkingDirectory` = the absolute workspace folder, `Timeout` = `TaskTimeout`, `MaxOutputBytes` = 16 MiB, no stdin, and never a shell. |
| R15 | WHEN the environment for a task is built THE SYSTEM SHALL start from an empty list, copy only the allowlisted names of §4.3 that are set in `settings.BaseEnvironment`, turn the path-valued ones that are relative into absolute paths against `settings.ProjectDirectory`, then set `FORGE_DIR`, `FORGE_PROJECT_DIR`, `FORGE_DEPLOYER=fake` and `TMPDIR` to the task's folders, and return the list sorted by name and never nil. |
| R16 | IF the run context is already cancelled when a task would start THEN THE SYSTEM SHALL not start it and SHALL record it as `cancelled`. |
| R17 | WHEN a task's program ends THE SYSTEM SHALL classify it with `ClassifyBenchTaskOutcome` (§4.4): cancelled run context → `cancelled`; timeout → `error_infra`/`timeout`; any other start or wait error → `error_infra`/`start_failed`; truncated stdout → `error_infra`/`output_truncated`; then the exit-code table of §4.4. |
| R18 | WHEN the exit code is 0, 5, 6, 7, 8 or 10 THE SYSTEM SHALL count the task `completed` only if stdout has at least one non-blank line and every non-blank line is a JSON object; otherwise `error_infra`/`malformed_output`. |
| R19 | WHEN a task ends in any status THE SYSTEM SHALL save the program's stdout as `stdout.jsonl` and stderr as `stderr.log` (empty files when the program never started), after replacing every value of the secret-bearing variables of §4.3 that is at least 8 bytes long with `[redacted]`. |
| R20 | WHEN a task ends THE SYSTEM SHALL save `task.json` (`BenchTaskRun`) with status, infra reason, exit code (-1 when the program did not exit by itself or never started), start and finish times from the injected clock, wall seconds, the number of event lines and the task folder, and log one `Info` line with run id, task id, status, reason and exit code. |
| R21 | IF writing a task's persona, marker or `tmp/.keep` fails THEN THE SYSTEM SHALL not start the program and SHALL record the task as `error_infra`/`workspace_failed`. |
| R22 | THE SYSTEM SHALL run at most `Parallelism` tasks at the same time through `services.RunBounded`, and each task SHALL write only its own folder and its own slot of the result list. |
| R23 | WHEN every task has ended THE SYSTEM SHALL save `run.json` again with `finished_at`, every `BenchTaskRun`, the counts, and status `cancelled` if the run context was cancelled or any task is `cancelled`, else `incomplete` if any task is `error_infra`, else `completed`. |
| R24 | WHEN the final status is `completed` THE SYSTEM SHALL return the run and no error; `incomplete` → the run and `ErrBenchTasksInfraFailed` (exit 9) naming how many tasks failed and the `run.json` path; `cancelled` → the run and `ErrBenchRunCancelled` (exit 10). |
| R25 | IF saving `task.json` or `run.json` fails THEN THE SYSTEM SHALL log the failure, still try to save the final `run.json`, and return the run with `ErrSavingBenchRun` (exit 1) wrapping the first save error. |
| R26 | WHEN the user runs `forge bench run` THE SYSTEM SHALL pass `--tasks`, `--filter`, `--out` (default `.forge-bench`), `--parallel` (default 2), `--task-timeout` (default 30m), `--binary` and `--label` to `RunBench`, and WHEN a run is returned (with or without an error) SHALL print the summary of §4.6 to stdout before the error is printed once by `Execute`. |
| R27 | WHEN the user runs `forge bench` with no sub-command THE SYSTEM SHALL print the help listing `run` and exit 0. |
| R28 | WHEN `BenchInfraBlockedTasks(run)` is called THE SYSTEM SHALL return a map from task id to `<status>:<reason>` (`error_infra:timeout`, `cancelled:`) for every task that is not `completed`, and an empty non-nil map when all completed, so S70 can pass it as S66's `ScoreRunRequest.InfraBlockedTasks`. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The runner drives the real `forge exec --json --persona <file> --stop-after simulate` (S72's contract line) as a child process through S18's `adapters.ProcessRunner`; Go tests use a fake runner and never need S72, Node or a model. | 06-contracts.md §1 (`forge exec` row); SPEC-NOTES S67; S18 §4 D12 (ProcessRunner is generic, reused) |
| D02 | Isolation in v1 is a fresh folder per task plus an allowlist environment, not a container. The child's `FORGE_PROJECT_DIR` and working directory are `<task>/workspace/` and its `FORGE_DIR` is `<task>/workspace/.forge/` (S44 R03/D10 refuses to simulate unless `FORGE_DIR` is `<project>/.forge`); both are fresh. Agents in the child cannot reach `persona.yaml` or other task folders because S08 R14 denies every path tool outside the project and Forge folders. | SPEC-NOTES S67 ("per task isolated temp dir"); PRD §11.1; 05-architecture.md §7 (two FileStores); S66 §4.4 and §9 Q01 (the scorer reads `<run-dir>/<task-id>/workspace/.forge/`); S44 R03; S08 R14 |
| D03 | The per-task folder lives under the run's output folder (`<out>/runs/<run>/<task>/`) instead of `os.TempDir`, so artifacts need no copy and the service does no raw file I/O outside the FileStore. | SPEC-NOTES S67 (artifacts in `.forge-bench/runs/<run>/<task>/`); .claude/rules/go-layers.md (storage behind FileStore) |
| D04 | `persona.yaml` sits beside `workspace/`, never inside it; `task.yaml`, `reference_spec.yaml` and the oracle are never copied. The persona reaches the child only as the `--persona` path. | S59 §8 ("S67 must place task.yaml, reference_spec.yaml and the persona outside the run's project and FORGE_DIR"); 05-architecture.md §8.5 |
| D05 | The environment is an explicit allowlist and never nil, because a nil `Env` inherits the whole parent environment; set values come last so they win. | research.md #2 (https://pkg.go.dev/os/exec: nil Env inherits; last duplicate wins); S18 §4 (`Env nil = Forge's environment`) |
| D06 | "Connectors are stubbed" is met by `--stop-after simulate` (the simulator captures every effect in the ledger) plus `FORGE_DEPLOYER=fake`; "credentials are fakes" by dropping every variable not on the allowlist, so no real connector token reaches the child. No fake values are injected (Q07). | PRD §11.1; 05-architecture.md §8.4 (no live external_write before deploy); 06-contracts.md §4 (`FORGE_DEPLOYER` fake) |
| D07 | Every task gets an explicit status `completed` · `error_infra` · `cancelled` with a reason for `error_infra`. The runner never scores and never turns a missing result into a fail; S66 scores `completed` tasks only. | research.md #1 (harness errors folded into "incorrect" hide infra failures); 05-architecture.md §8.1 |
| D08 | Exit codes 0, 5, 6, 7, 8, 10 of the child are Forge outcomes (finished, gate not approved, check failed, blocked, refused, budget abort) and are `completed`; 1 and 9 are infra; 2, 3, 4 mean the runner called exec wrongly (`harness_error`); -1 or any other code is `crashed`. | 06-contracts.md §3 (meaning of each code); Q03 |
| D09 | Output checking is only "every non-blank stdout line is a JSON object". The runner does not read event fields, because S72 (wave 10) defines them. | 06-contracts.md §1 (S72: "JSONL events on stdout"); 05-architecture.md §3 rule "depend only on earlier waves" |
| D10 | The `forge` binary path is resolved to an absolute path before the child's working directory changes; relative names would fail with `exec.ErrDot` or point at the wrong file. | research.md #2 (ErrDot since Go 1.19) |
| D11 | Parallelism uses `services.RunBounded`; each task writes its own folder and its own result slot, so there is no shared write. | 05-architecture.md §6 (RunBounded allowed for bench tasks); S02 R09–R11 |
| D12 | The run id is `services.NewLiveRunID` (S51), the shared `run-<UTC>-<6 hex>` format. | 06-contracts.md §8; S51 §4 |
| D13 | Tasks come from S59's repository: the embedded one for no `--tasks`, or one over `os.DirFS(<dir>)` built by the wiring-supplied `OpenTaskDirectory` function. Enum and persona checks are S67 guards. | S59 §8 and §9 Q04; S59 D10 |
| D14 | No request, DTO or mapper file: shape checks are service guards and the command prints a fixed text summary from the returned run, as S49 does. | 08-workflow.md:92 Owns (no requests/dtos/mappers); S49 D12 precedent |
| D15 | A run with any `error_infra` task exits 9 (a needed tool was broken) after the summary is saved; a cancelled run exits 10. | 06-contracts.md §3 (codes 9, 10); D07 |
| D16 | Secret-bearing values passed to the child (`ANTHROPIC_API_KEY`, `OPENAI_API_KEY`) are scrubbed from saved stdout and stderr. | 05-architecture.md §8.3 (secrets redacted from logs, events, reports) |
| D18 | The task's Forge folder stays at `<run-dir>/<task-id>/workspace/.forge/` (its own `events.jsonl` inside, written by the child); the runner's copy of stdout is `<task-id>/stdout.jsonl`, outside the workspace, so the two never mix; runner-side failures are in `run.json`/`task.json` and in `BenchInfraBlockedTasks`. `forge bench score <run-dir>` (S66) is attached under `bench` by wiring. | S66 §4.4, §8, §9 Q01/Q08 (coordinator note 2026-11-28) |
| D17 | Default `--task-timeout` is 30 minutes, twice the PRD's 15-minute intake→verified target for a simple workflow. | REQ-NF04 (02-requirements.md:39); Q04 |

## 4. Contracts

### 4.1 Models (`internal/models/bench_run.go`)
```go
// CurrentBenchRunSchemaVersion is the version of run.json and task.json.
const CurrentBenchRunSchemaVersion = 1

// BenchRunStatus is the state of a whole bench run.
type BenchRunStatus string

const (
    BenchRunStatusRunning    BenchRunStatus = "running"
    BenchRunStatusCompleted  BenchRunStatus = "completed"  // every task completed
    BenchRunStatusIncomplete BenchRunStatus = "incomplete" // at least one error_infra, none cancelled
    BenchRunStatusCancelled  BenchRunStatus = "cancelled"
)

// BenchTaskStatus is the state of one task in a run.
type BenchTaskStatus string

const (
    BenchTaskStatusPending    BenchTaskStatus = "pending"
    BenchTaskStatusCompleted  BenchTaskStatus = "completed"   // Forge finished with a scorable result
    BenchTaskStatusErrorInfra BenchTaskStatus = "error_infra" // never scored
    BenchTaskStatusCancelled  BenchTaskStatus = "cancelled"
)

// BenchInfraReason says why a task is error_infra.
type BenchInfraReason string

const (
    BenchInfraReasonNone                  BenchInfraReason = ""
    BenchInfraReasonWorkspaceFailed       BenchInfraReason = "workspace_failed"
    BenchInfraReasonStartFailed           BenchInfraReason = "start_failed"
    BenchInfraReasonTimeout               BenchInfraReason = "timeout"
    BenchInfraReasonOutputTruncated       BenchInfraReason = "output_truncated"
    BenchInfraReasonMalformedOutput       BenchInfraReason = "malformed_output"
    BenchInfraReasonInternalError         BenchInfraReason = "internal_error"         // child exit 1
    BenchInfraReasonDependencyUnavailable BenchInfraReason = "dependency_unavailable" // child exit 9
    BenchInfraReasonHarnessError          BenchInfraReason = "harness_error"          // child exit 2, 3, 4
    BenchInfraReasonCrashed               BenchInfraReason = "crashed"                // -1 or an unknown code
)

// BenchRunOptions are the inputs of one bench run (flags of forge bench run; S70 fills them per arm).
type BenchRunOptions struct {
    TasksDirectory  string        // "" = embedded seed tasks
    Filter          string        // comma list of task ids or categories; "" = all
    OutputDirectory string        // relative to the project folder; default ".forge-bench"
    Parallelism     int           // 1..8
    TaskTimeout     time.Duration // 1m..6h
    BinaryPath      string        // "" = the running forge binary
    Label           string        // optional, e.g. "baseline" (S70)
}

// BenchTaskRun is one task's result, saved as task.json.
type BenchTaskRun struct {
    SchemaVersion int              `json:"schema_version"`
    RunID         string           `json:"run_id"`
    TaskID        string           `json:"task_id"`
    Category      string           `json:"category"`
    Difficulty    string           `json:"difficulty"`
    Status        BenchTaskStatus  `json:"status"`
    InfraReason   BenchInfraReason `json:"infra_reason,omitempty"`
    ExitCode      int              `json:"exit_code"` // -1 when it never exited by itself
    StartedAt     *time.Time       `json:"started_at,omitempty"`
    FinishedAt    *time.Time       `json:"finished_at,omitempty"`
    WallSeconds   float64          `json:"wall_seconds"`
    EventLines    int              `json:"event_lines"`
    TaskFolder    string           `json:"task_folder"` // slash path relative to the project folder
}

// BenchRunCounts counts tasks by final status.
type BenchRunCounts struct {
    Completed  int `json:"completed"`
    ErrorInfra int `json:"error_infra"`
    Cancelled  int `json:"cancelled"`
}

// BenchRun is a whole run, saved as run.json (first with status running, last with the result).
type BenchRun struct {
    SchemaVersion      int            `json:"schema_version"`
    RunID              string         `json:"run_id"`
    Label              string         `json:"label,omitempty"`
    Status             BenchRunStatus `json:"status"`
    BinaryPath         string         `json:"binary_path"`
    TasksDirectory     string         `json:"tasks_directory"` // "" = embedded
    Filter             string         `json:"filter"`
    OutputDirectory    string         `json:"output_directory"`
    Parallelism        int            `json:"parallelism"`
    TaskTimeoutSeconds int            `json:"task_timeout_seconds"`
    StartedAt          time.Time      `json:"started_at"`
    FinishedAt         *time.Time     `json:"finished_at,omitempty"`
    Tasks              []BenchTaskRun `json:"tasks"`
    Counts             BenchRunCounts `json:"counts"`
}
```

### 4.2 Files under the output folder (relative to `FORGE_PROJECT_DIR`)
```
.forge-bench/runs/<run-id>/run.json                          BenchRun (atomic; written at start and at end)
.forge-bench/runs/<run-id>/<task-id>/task.json               BenchTaskRun (atomic)
.forge-bench/runs/<run-id>/<task-id>/persona.yaml            the persona (S02 encodeYAML), outside the workspace
.forge-bench/runs/<run-id>/<task-id>/stdout.jsonl            child stdout (S72 JSONL), redacted
.forge-bench/runs/<run-id>/<task-id>/stderr.log              child stderr, redacted
.forge-bench/runs/<run-id>/<task-id>/tmp/.keep               TMPDIR of the child
.forge-bench/runs/<run-id>/<task-id>/workspace/.forge-bench-workspace   marker (content: task id + "\n")
.forge-bench/runs/<run-id>/<task-id>/workspace/.forge/…      FORGE_DIR of the child (state.json, intent.yaml, events.jsonl …); S66 scores from here
.forge-bench/runs/<run-id>/<task-id>/workspace/…             FORGE_PROJECT_DIR of the child (src/, tests/ …)
```
Example `run.json` after a run:
```json
{
  "schema_version": 1,
  "run_id": "run-20261128T090000-0a1b2c",
  "status": "incomplete",
  "binary_path": "/usr/local/bin/forge",
  "tasks_directory": "",
  "filter": "job-search-agent,social_posting",
  "output_directory": ".forge-bench",
  "parallelism": 2,
  "task_timeout_seconds": 1800,
  "started_at": "2026-11-28T09:00:00Z",
  "finished_at": "2026-11-28T09:30:05Z",
  "tasks": [
    {"schema_version": 1, "run_id": "run-20261128T090000-0a1b2c", "task_id": "job-search-agent",
     "category": "job_search", "difficulty": "hard", "status": "completed", "exit_code": 8,
     "started_at": "2026-11-28T09:00:00Z", "finished_at": "2026-11-28T09:04:10Z", "wall_seconds": 250,
     "event_lines": 42, "task_folder": ".forge-bench/runs/run-20261128T090000-0a1b2c/job-search-agent"},
    {"schema_version": 1, "run_id": "run-20261128T090000-0a1b2c", "task_id": "social-weekly-post",
     "category": "social_posting", "difficulty": "easy", "status": "error_infra", "infra_reason": "timeout",
     "exit_code": -1, "started_at": "2026-11-28T09:00:00Z", "finished_at": "2026-11-28T09:30:00Z",
     "wall_seconds": 1800, "event_lines": 17,
     "task_folder": ".forge-bench/runs/run-20261128T090000-0a1b2c/social-weekly-post"}
  ],
  "counts": {"completed": 1, "error_infra": 1, "cancelled": 0}
}
```

### 4.3 Isolation helpers (`internal/services/bench_isolation.go`, pure functions)
```go
const (
    BenchStopAfterPhase      = "simulate"
    benchMaxOutputBytes      = 16 * 1024 * 1024
    benchRedactedText        = "[redacted]"
    benchMinimumSecretLength = 8
)

// BenchPassThroughVariables are the only parent variables a task's child process may see.
var BenchPassThroughVariables = []string{
    "PATH", "HOME", "USER", "LOGNAME", "LANG", "LC_ALL", "TZ",
    "ANTHROPIC_API_KEY", "ANTHROPIC_BASE_URL", "OPENAI_API_KEY", "CODEX_HOME",
    "FORGE_LOG_LEVEL", "FORGE_CORE", "FORGE_CORE_SCRIPT", "FORGE_BUILDER_MODEL", "FORGE_HELPER_MODEL",
    "FORGE_SIDECAR_HOME", "FORGE_SIDECAR_TIMEOUT", "FORGE_JUDGE", "FORGE_CODEX_COMMAND",
    "FORGE_JUDGE_FALLBACK_MODEL", "FORGE_NODE_COMMAND", "FORGE_EVAL_LLM_FIXTURE",
    "FORGE_FIX_MAX_TRIES", "FORGE_FIX_TOKEN_BUDGET",
}

// BenchPathVariables hold paths; a relative value is made absolute against the project folder.
var BenchPathVariables = []string{"FORGE_CORE_SCRIPT", "FORGE_SIDECAR_HOME", "FORGE_EVAL_LLM_FIXTURE", "CODEX_HOME"}

// BenchSecretVariables hold secrets; their values are scrubbed from saved output.
var BenchSecretVariables = []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY"}

// BenchWorkspace is where one task runs. Absolute paths go to the child; relative ones to the repository.
type BenchWorkspace struct {
    TaskFolderRelative string // <out>/runs/<run>/<task> (slash path)
    TaskFolder         string // absolute
    WorkspaceFolder    string // absolute: <task>/workspace (child cwd and FORGE_PROJECT_DIR)
    ForgeFolder        string // absolute: <task>/workspace/.forge (child FORGE_DIR; S44 R03 needs <project>/.forge; S66 reads it there)
    TemporaryFolder    string // absolute: <task>/tmp (child TMPDIR)
    PersonaPath        string // absolute: <task>/persona.yaml
}

// PlanBenchWorkspace computes a task's folders. projectDirectory is absolute.
func PlanBenchWorkspace(projectDirectory string, outputDirectory string, runID string, taskID string) BenchWorkspace

// BuildBenchEnvironment returns the child's sorted, never-nil environment (R15).
func BuildBenchEnvironment(baseEnvironment []string, projectDirectory string, workspace BenchWorkspace) []string

// BuildBenchExecCommand returns the argv of R14.
func BuildBenchExecCommand(binaryPath string, workspace BenchWorkspace, request string) []string

// RedactBenchOutput replaces each secret value (≥ 8 bytes) found in environment with "[redacted]".
func RedactBenchOutput(output []byte, environment []string) []byte

// CountBenchEventLines returns the number of non-blank lines and whether every one is a JSON object.
func CountBenchEventLines(stdout []byte) (lines int, wellFormed bool)

// BenchInfraBlockedTasks maps every task that is not completed to "<status>:<reason>" (R28);
// S70 passes it as S66's ScoreRunRequest.InfraBlockedTasks.
func BenchInfraBlockedTasks(run *models.BenchRun) map[string]string
```
Child environment for task `job-search-agent` (parent had `PATH`, `HOME`, `ANTHROPIC_API_KEY`, `GITHUB_TOKEN`,
`FORGE_CORE_SCRIPT=fixtures/core.jsonl`; project folder `/work/p`):
```
ANTHROPIC_API_KEY=<parent value>
FORGE_CORE_SCRIPT=/work/p/fixtures/core.jsonl
FORGE_DEPLOYER=fake
FORGE_DIR=/work/p/.forge-bench/runs/run-20261128T090000-0a1b2c/job-search-agent/workspace/.forge
FORGE_PROJECT_DIR=/work/p/.forge-bench/runs/run-20261128T090000-0a1b2c/job-search-agent/workspace
HOME=<parent value>
PATH=<parent value>
TMPDIR=/work/p/.forge-bench/runs/run-20261128T090000-0a1b2c/job-search-agent/tmp
```
`GITHUB_TOKEN` is dropped. A parent `FORGE_DIR`, `FORGE_PROJECT_DIR`, `FORGE_DEPLOYER` or `TMPDIR` is never copied.

### 4.4 Classification (`internal/services/bench_isolation.go`)
```go
// ClassifyBenchTaskOutcome turns one finished child process into a status and reason (R17, R18).
func ClassifyBenchTaskOutcome(runContextError error, runError error, result adapters.ProcessResult) (models.BenchTaskStatus, models.BenchInfraReason)
```
Checked in this order; the first match wins:

| # | condition | status | reason |
|---|---|---|---|
| 1 | `runContextError != nil` | cancelled | — |
| 2 | `errors.Is(runError, context.DeadlineExceeded)` | error_infra | timeout |
| 3 | `runError != nil` | error_infra | start_failed |
| 4 | `result.StdoutTruncated` | error_infra | output_truncated |
| 5 | exit 0, 5, 6, 7, 8, 10 and `CountBenchEventLines` well formed with ≥ 1 line | completed | — |
| 6 | exit 0, 5, 6, 7, 8, 10 otherwise | error_infra | malformed_output |
| 7 | exit 1 | error_infra | internal_error |
| 8 | exit 9 | error_infra | dependency_unavailable |
| 9 | exit 2, 3, 4 | error_infra | harness_error |
| 10 | any other code (including -1) | error_infra | crashed |

### 4.5 Repository (`internal/repositories/bench_run_repository.go`, on the project FileStore)
```go
const (
    BenchRunsFolderName          = "runs"
    BenchRunFileName             = "run.json"
    BenchTaskRunFileName         = "task.json"
    BenchPersonaFileName         = "persona.yaml"
    BenchStdoutFileName          = "stdout.jsonl"
    BenchForgeFolderName         = ".forge" // inside workspace/
    BenchStderrFileName          = "stderr.log"
    BenchWorkspaceFolderName     = "workspace"
    BenchTemporaryFolderName     = "tmp"
    BenchWorkspaceMarkerFileName = ".forge-bench-workspace"
    BenchTemporaryKeepFileName   = ".keep"
)

// FindBenchRun returns *apperrors.ErrUnsupportedBenchRunVersion (§4.7, D16) when run.json has a schema version this binary does not know.

// BenchRunFolder returns "<out>/runs/<run-id>" as a slash path.
func BenchRunFolder(outputDirectory string, runID string) string
// BenchTaskFolder returns "<out>/runs/<run-id>/<task-id>" as a slash path.
func BenchTaskFolder(outputDirectory string, runID string, taskID string) string

// BenchRunRepository loads and saves bench run files. Raw errors only.
type BenchRunRepository interface {
    BenchRunExists(outputDirectory string, runID string) (bool, error)
    SaveBenchRun(outputDirectory string, run models.BenchRun) error              // run.json, MarshalIndent, atomic
    FindBenchRun(outputDirectory string, runID string) (*models.BenchRun, error) // fs.ErrNotExist when missing (S66, S70)
    SaveBenchTaskRun(outputDirectory string, taskRun models.BenchTaskRun) error  // task.json in the task folder
    SaveBenchPersona(outputDirectory string, runID string, taskID string, persona *models.Persona) error // S02 encodeYAML
    SaveBenchTaskOutput(outputDirectory string, runID string, taskID string, stdout []byte, stderr []byte) error // stdout.jsonl, stderr.log
    SaveBenchTaskMarkers(outputDirectory string, runID string, taskID string) error // workspace/.forge-bench-workspace (task id + "\n"), tmp/.keep
}

// NewBenchRunRepository stores bench runs in projectFileStore (root = FORGE_PROJECT_DIR).
func NewBenchRunRepository(projectFileStore storage.FileStore) BenchRunRepository
```
The repository writes only these fixed names (no caller-chosen file name, so it needs no validation and the workspace stays clean, R13).

### 4.6 Service (`internal/services/bench_runner_service.go`)
```go
const (
    DefaultBenchOutputDirectory = ".forge-bench"
    DefaultBenchParallelism     = 2
    MaxBenchParallelism         = 8
    DefaultBenchTaskTimeout     = 30 * time.Minute
    MinBenchTaskTimeout         = time.Minute
    MaxBenchTaskTimeout         = 6 * time.Hour
    maxBenchFilterLength        = 100
)

// BenchRunnerService runs ForgeBench tasks through forge exec, one isolated folder per task.
type BenchRunnerService interface {
    // LoadBenchTasks reads, filters and checks tasks (R04–R08).
    LoadBenchTasks(tasksDirectory string, filter string) ([]models.BenchTask, error)
    // RunBench is LoadBenchTasks followed by RunTasks.
    RunBench(ctx context.Context, options models.BenchRunOptions) (*models.BenchRun, error)
    // RunTasks runs the given tasks in the given order (S70 passes its own order).
    RunTasks(ctx context.Context, options models.BenchRunOptions, tasks []models.BenchTask) (*models.BenchRun, error)
}

// BenchRunnerDependencies are the ports the runner needs.
type BenchRunnerDependencies struct {
    ProcessRunner          adapters.ProcessRunner
    BenchRunRepository     repositories.BenchRunRepository
    EmbeddedTaskRepository repositories.BenchTaskRepository                                   // assets.BenchTaskFiles, assets.BenchTaskDirectory
    OpenTaskDirectory      func(absoluteDirectory string) repositories.BenchTaskRepository   // NewBenchTaskRepository(os.DirFS(dir), ".")
    Logger                 *slog.Logger
    Clock                  func() time.Time
    RandomSource           io.Reader // crypto/rand.Reader in production
}

// BenchRunnerSettings are fixed for the process. All paths are absolute.
type BenchRunnerSettings struct {
    ProjectDirectory string   // absolute FORGE_PROJECT_DIR
    ForgeDirectory   string   // absolute FORGE_DIR (out must not be inside it)
    ForgeBinaryPath  string   // os.Executable()
    BaseEnvironment  []string // os.Environ()
}

// NewBenchRunnerService builds the runner.
func NewBenchRunnerService(dependencies BenchRunnerDependencies, settings BenchRunnerSettings) BenchRunnerService
```
Guards live in `bench_runner_service_guards.go`: `guardBenchRunOptions`, `guardOutputDirectory`, `guardBenchTask`,
`guardUniqueTaskIDs`. `RunTasks` re-runs the option and task guards, so S70 gets them too.

Per task (one named method `runOneBenchTask(ctx, run, task, options, binaryPath) (models.BenchTaskRun, error)`, ≤ 40 lines,
helpers for workspace preparation and result saving): plan workspace → write persona, marker, `tmp/.keep` → build
environment and argv → `ProcessRunner.Run` → classify → redact and save `stdout.jsonl`, `stderr.log` → save `task.json` → log.
The returned error is only a save failure (R25). The `RunBounded` job list is built in a plain `for` loop: each job is one
short function literal that calls `runOneBenchTask` and stores the result in its own index (S02 shape). Every typed error the
service returns is logged once with `logger.Error` (task id and run id when known) before it is returned.

### 4.7 Errors (`internal/apperrors/bench_errors.go`)
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrForgeBinaryUnavailable` | Path, Err | 9 | `forge_binary_unavailable` | `forge binary "<path>" cannot be run: <err>` |
| `ErrBenchTasksNotFound` | Source, Err | 3 | `bench_tasks_not_found` | `no bench tasks found in <source>` |
| `ErrInvalidBenchTask` | TaskID, Reason, Err | 2 | `bench_task_invalid` | `bench task "<id>": <reason>` |
| `ErrLoadingBenchTasks` | Source, Err | 1 | `bench_tasks_load_failed` | `could not load bench tasks from <source>: <err>` |
| `ErrNoBenchTasks` | Filter, Source | 3 | `bench_tasks_none_match` | `no bench task in <source> matches filter "<filter>"` |
| `ErrPreparingBenchRun` | Err | 1 | `bench_run_prepare_failed` | `could not prepare the bench run: <err>` |
| `ErrBenchRunExists` | RunID | 4 | `bench_run_exists` | `bench run <id> already exists` |
| `ErrSavingBenchRun` | Path, Err | 1 | `bench_run_save_failed` | `could not save <path>: <err>` |
| `ErrUnsupportedBenchRunVersion` | Path; Version int | 1 | `bench_run_version_unsupported` | `<path> has schema_version <n>; this forge reads 1` |
| `ErrBenchTasksInfraFailed` | RunID, FailedCount, SummaryPath | 9 | `bench_tasks_infra_failed` | `<n> bench task(s) hit an infrastructure error; see <path>` |
| `ErrBenchRunCancelled` | RunID, SummaryPath | 10 | `bench_run_cancelled` | `bench run <id> was cancelled; see <path>` |

Wrapping errors implement `Unwrap()`. `<source>` is `embedded tasks` or the absolute tasks folder.

### 4.8 Command (`internal/cli/bench_command.go`)
```go
// newBenchCommand returns `forge bench` with its `run` sub-command; wiring adds `score` (S66) and `ab` (S70).
func newBenchCommand(benchRunnerService services.BenchRunnerService) *cobra.Command
func newBenchRunCommand(benchRunnerService services.BenchRunnerService) *cobra.Command
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge bench` | — | — | help listing `run` | 0 |
| `forge bench run` | none (extra args → `ErrInvalidInput` field `arguments`, exit 2; a bare Cobra error would exit 1) | `--tasks dir` (""), `--filter text` (""), `--out dir` (`.forge-bench`), `--parallel n` (2), `--task-timeout dur` (30m), `--binary path` (""), `--label name` ("") | summary below | 0, 1, 2, 3, 4, 9, 10 |

The command builds an unexported `benchRunSummary` struct from the returned `*models.BenchRun` in this file (`newBenchRunSummary`,
the S63/S64 output-struct precedent, since Owns has no dtos/mappers) and prints only that.
Summary (task id padded to the longest id; `exit n` for completed and cancelled tasks that exited, the reason for `error_infra`):
```
Bench run run-20261128T090000-0a1b2c: 2 tasks · 1 completed · 1 error_infra · 0 cancelled
  job-search-agent    completed    exit 8    250s
  social-weekly-post  error_infra  timeout   1800s
Results: .forge-bench/runs/run-20261128T090000-0a1b2c/run.json
```

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/bench_run.go | new | model | §4.1 | internal/models/project_state.go |
| 2 | internal/apperrors/bench_errors.go | new | errors | §4.7 (11 errors) | internal/apperrors/project_errors.go |
| 3 | internal/repositories/bench_run_repository.go (+ `_test.go`) | new | repository | §4.5 | internal/repositories/project_repository.go |
| 4 | internal/services/bench_isolation.go (+ `_test.go`) | new | service | §4.3, §4.4 pure functions | — (pure functions) |
| 5 | internal/services/bench_runner_service.go, bench_runner_service_guards.go (+ `bench_runner_service_test.go`, `bench_runner_service_fakes_test.go`) | new | service | §4.6; fakes: scripted `ProcessRunner`, tasks on `fstest.MapFS` through S59's repository | internal/services/project_service.go + project_service_guards.go |
| 6 | internal/cli/bench_command.go (+ `bench_command_test.go`) | new | cli | §4.8 | internal/cli/init_command.go (S02 shape) |
| 7 | docs/features/002-forge-v1/built/S67-bench-runner.md | new | docs | what was built | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `--parallel 0` or `9` | `ErrInvalidInput` field `parallel`, exit 2, no `.forge-bench` folder |
| E02 | `--task-timeout 30s` or `7h` | exit 2, field `task-timeout` |
| E03 | `--task-timeout abc` or `--parallel two` | Cobra flag parse error printed once by `Execute`, exit 1 (untyped flag errors, internal/cli/execute.go:48); service not called |
| E04 | `--out /tmp/bench`, `--out ../x`, `--out a/../b`, `--out .`, `--out ""` | exit 2, field `out` |
| E05 | `--out .forge/bench` (inside FORGE_DIR) | exit 2, field `out`, reason names the Forge folder |
| E06 | `--filter` of 101 bytes, or holding a control character | exit 2, field `filter` |
| E07 | `--filter " , ,"` (only blank terms) | treated as no filter: every task runs |
| E08 | `--filter nothing-matches` | `ErrNoBenchTasks`, exit 3, nothing written |
| E09 | `--filter job_search,job-search-agent` (both match one task) | the task runs once |
| E10 | `--tasks missing-dir` | `ErrBenchTasksNotFound`, exit 3 |
| E11 | a `task.yaml` with an unknown key | `ErrInvalidBenchTask` wrapping S59's `*apperrors.ErrBenchTaskFileInvalid`, exit 2, nothing written, even when the filter would skip that task |
| E12 | `difficulty: brutal` or `category: dating` | exit 2, `bench task "<id>": difficulty "brutal" is not easy, medium or hard` |
| E13 | persona fails `CheckPersona` | exit 2, the S59 rule text in the reason |
| E14 | `--binary ./forge-old` | made absolute against the project folder; LookPath fails → exit 9, nothing written |
| E15 | default binary missing (deleted after start) | exit 9 `forge_binary_unavailable` |
| E16 | task request starts with `-` (`"-x daily"`) | passed after `--`, so `forge exec` reads it as the goal |
| E17 | project folder path with spaces | argv items are passed as is, no shell; folders created as given |
| E18 | parent sets `GITHUB_TOKEN`, `SLACK_TOKEN`, `FORGE_DIR=/real/.forge` | none reach the child; `FORGE_DIR` is `<task>/workspace/.forge` |
| E19 | parent `FORGE_CORE_SCRIPT=fixtures/core.jsonl` (relative) | child gets `<project>/fixtures/core.jsonl` |
| E20 | `BaseEnvironment` empty | child env holds exactly the four set variables; not nil |
| E21 | child exits 0 with empty stdout | `error_infra`/`malformed_output` |
| E22 | child prints a log line on stdout (`level=INFO …`) | `error_infra`/`malformed_output`; stdout still saved |
| E23 | child exits 8 (use policy refused, e.g. ToS scraping task) with JSONL output | `completed`, exit 8 (a scorable outcome) |
| E24 | child exits 9 | `error_infra`/`dependency_unavailable`; run status `incomplete`; command exit 9 after the summary |
| E25 | child runs past `--task-timeout` | `error_infra`/`timeout`, exit code -1, stdout so far saved |
| E26 | stdout above 16 MiB | `error_infra`/`output_truncated`; first 16 MiB saved |
| E27 | user presses Ctrl-C mid-run | running tasks get the cancelled context and become `cancelled`; not-started tasks `cancelled` (S02 R11); final `run.json` status `cancelled`; exit 10 |
| E28 | stderr holds the `ANTHROPIC_API_KEY` value | saved `stderr.log` shows `[redacted]` instead |
| E29 | secret value shorter than 8 bytes | not scrubbed (would destroy unrelated text); logged nowhere |
| E30 | persona write fails (disk full) | task `error_infra`/`workspace_failed`, program never started; the following `task.json` save also fails → `ErrSavingBenchRun`, exit 1 |
| E31 | `run.json` start save fails | `ErrSavingBenchRun`, exit 1, no task started |
| E32 | run id already used | `ErrBenchRunExists`, exit 4, nothing changed |
| E33 | same command run twice | two run folders with different run ids; the first is untouched |
| E34 | `RunTasks` with an empty task list | `ErrNoBenchTasks`, exit 3 |
| E35 | `RunTasks` with two tasks of id `a` | `ErrInvalidBenchTask` "task id appears twice", exit 2 |
| E36 | fixed clock | `wall_seconds` 0; times equal `testutil.FixedTime` |
| E37 | `forge bench run extra` | `ErrInvalidInput` field `arguments`, exit 2, service not called |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R13 | unit | TestPlanBenchWorkspacePutsPersonaOutsideTheWorkspace | internal/services/bench_isolation_test.go | all folders under the task folder; persona not under workspace; E17 |
| T02 | R15 | unit | TestBuildBenchEnvironmentKeepsOnlyAllowlistedVariables | internal/services/bench_isolation_test.go | table: E18, E19, E20; sorted; never nil; set values win |
| T03 | R14 | unit | TestBuildBenchExecCommandPassesTheGoalAfterDoubleDash | internal/services/bench_isolation_test.go | exact argv; E16 |
| T04 | R19 | unit | TestRedactBenchOutputScrubsSecretValues | internal/services/bench_isolation_test.go | E28, E29; non-secret values untouched |
| T05 | R18 | unit | TestCountBenchEventLinesAcceptsOnlyJSONObjects | internal/services/bench_isolation_test.go | table: empty, blank lines, array line, log line, CRLF |
| T06 | R17, R18 | unit | TestClassifyBenchTaskOutcomeFollowsTheTable | internal/services/bench_isolation_test.go | one table row per §4.4 row; order matters (cancel beats timeout) |
| T07 | R11, R12, R23 | unit | TestBenchRunRepositorySavesAndFindsRunFile | internal/repositories/bench_run_repository_test.go | round trip; exists true/false; missing → fs.ErrNotExist |
| T08 | R23 | unit | TestFindBenchRunWithUnknownSchemaVersionReturnsUnsupported | internal/repositories/bench_run_repository_test.go | `*apperrors.ErrUnsupportedBenchRunVersion`, exit 1 |
| T09 | R13 | unit | TestSaveBenchPersonaWritesYAMLThatS59CanRead | internal/repositories/bench_run_repository_test.go | `NewBenchTaskRepository(fs, ".").FindPersona` reads it back equal |
| T10 | R13 | unit | TestSaveBenchTaskMarkersWritesOnlyMarkerAndKeep | internal/repositories/bench_run_repository_test.go | after markers + output the workspace holds only `.forge-bench-workspace`; stdout/stderr land beside it |
| T11 | R01 | unit | TestRunBenchWithBadOptionsReturnsInvalidInput | internal/services/bench_runner_service_test.go | table: E01, E02, E04, E05, E06, label; nothing written |
| T12 | R02, R03 | unit | TestRunBenchWithMissingBinaryReturnsForgeBinaryUnavailable | internal/services/bench_runner_service_test.go | E14 relative made absolute; E15; exit 9 |
| T13 | R04, R05 | unit | TestLoadBenchTasksMapsRepositoryErrors | internal/services/bench_runner_service_test.go | table: missing dir → 3; `*apperrors.ErrBenchTaskFileInvalid` → 2 (E11); other → 1 |
| T14 | R06, R07 | unit | TestLoadBenchTasksFiltersByIDOrCategory | internal/services/bench_runner_service_test.go | E07, E08, E09; load order kept |
| T15 | R08 | unit | TestLoadBenchTasksRejectsBadEnumsAndPersonas | internal/services/bench_runner_service_test.go | E12, E13, blank request |
| T16 | R09 | unit | TestRunTasksWithDuplicateIDsReturnsInvalidBenchTask | internal/services/bench_runner_service_test.go | E35; E34 empty list → 3 |
| T17 | R10, R12, R13, R14, R15, R19, R20, R23, R24 | unit | TestRunBenchRunsEveryTaskInItsOwnFolder | internal/services/bench_runner_service_test.go | fake runner sees §4.3 env and argv per task; files of §4.2 exist; workspace holds only the marker; no task.yaml/reference spec anywhere; run.json completed; nil error |
| T18 | R12 | unit | TestRunBenchSavesRunningRunFileBeforeTheFirstTask | internal/services/bench_runner_service_test.go | fake runner reads run.json while called: status running, tasks pending |
| T19 | R17, R18, R24 | unit | TestRunBenchWithInfraFailureReturnsInfraFailedWithTheRun | internal/services/bench_runner_service_test.go | E21, E24, E25, E26 each `error_infra` with reason; status incomplete; exit 9 |
| T20 | R18 | unit | TestRunBenchCountsPolicyRefusalAsCompleted | internal/services/bench_runner_service_test.go | E23 exit 8 → completed |
| T21 | R16, R23, R24 | unit | TestRunBenchCancelledMidRunMarksRemainingTasksCancelled | internal/services/bench_runner_service_test.go | fake runner cancels the context on task 1; E27; exit 10 |
| T22 | R22 | unit | TestRunBenchNeverRunsMoreTasksThanParallelism | internal/services/bench_runner_service_test.go | fake runner counts concurrent calls (atomic in test only); max ≤ 2 with 5 tasks |
| T23 | R21, R25 | unit | TestRunBenchWithFailingStorageReturnsSavingError | internal/services/bench_runner_service_test.go | `testutil.FailingFileStore`: E31 no runner call; a store failing only `persona.yaml` → E30 |
| T24 | R11 | unit | TestRunBenchWithExistingRunIDReturnsBenchRunExists | internal/services/bench_runner_service_test.go | fixed random source; E32 |
| T25 | R20 | unit | TestRunBenchRecordsWallTimeFromTheClock | internal/services/bench_runner_service_test.go | stepping fake clock: wall 250 s; E36 fixed clock → 0 |
| T26 | R26 | command | TestBenchRunCommandPrintsSummaryAndPassesFlags | internal/cli/bench_command_test.go | fake service records options; defaults; §4.8 output |
| T27 | R24, R26 | command | TestBenchRunCommandPrintsSummaryBeforeInfraError | internal/cli/bench_command_test.go | stdout summary, stderr `Error: …`, exit 9; exit 10 for cancelled |
| T28 | R01, R26 | command | TestBenchRunCommandWithBadFlagsExits | internal/cli/bench_command_test.go | `--parallel 0` exit 2; E03 exit 1; E37 exit 2 |
| T29 | R27 | command | TestBenchCommandWithoutSubCommandPrintsHelp | internal/cli/bench_command_test.go | lists `run`, exit 0 |
| T30 | R28 | unit | TestBenchInfraBlockedTasksListsEveryTaskNotCompleted | internal/services/bench_isolation_test.go | error_infra and cancelled listed with reason; all completed → empty non-nil |
| T31 | R14, R19, R23 | e2e (handed to wire-wave-8) | TestBenchRunWithFakeForgeBinaryWritesRunFolder | tests/e2e/wave_08_e2e_test.go | real `forge bench run --binary <t.TempDir()/fake-forge.sh> --filter job-search-agent`; the script prints two JSONL lines and its `FORGE_DIR` and exits 8; run.json `completed`, exit 0, `stdout.jsonl` saved, the printed `FORGE_DIR` is `<run-dir>/job-search-agent/forge` |
| T32 | R17, R24 | e2e (handed to wire-wave-8) | TestBenchRunWithDependencyFailureExitsNine | tests/e2e/wave_08_e2e_test.go | fake script prints one JSONL line and exits 9 at once: task `error_infra`/`dependency_unavailable`, run.json `incomplete`, summary on stdout, exit 9 |

## 8. Out of scope
- Scoring any metric, reading events, intent, gaps or the state oracle (S66); A/B pairs, order and the ship rule (S70);
  `forge exec` itself (S72). A real container (Docker, sandbox-exec) per task.
- Injecting fake credential values into the child (Q07); adding `.forge-bench/` to `.gitignore` (not owned).
- `--json` output (Q05).
- **Wiring for S68 (wire-wave-8):** build `repositories.NewBenchRunRepository(app.ProjectFileStore)`;
  `services.NewBenchRunnerService(BenchRunnerDependencies{ProcessRunner: adapters.NewProcessRunner(), BenchRunRepository,
  EmbeddedTaskRepository: repositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory),
  OpenTaskDirectory: func(directory string) repositories.BenchTaskRepository { return repositories.NewBenchTaskRepository(os.DirFS(directory), ".") },
  Logger, Clock: time.Now, RandomSource: crypto/rand.Reader}, BenchRunnerSettings{ProjectDirectory: abs(FORGE_PROJECT_DIR),
  ForgeDirectory: abs(FORGE_DIR), ForgeBinaryPath: os.Executable(), BaseEnvironment: os.Environ()})`; register
  `newBenchCommand(benchRunnerService)` in `root_command.go` and add S66's `newBenchScoreCommand(...)` to it with `AddCommand`; add T31, T32.
  An `os.Executable` error is a wiring startup error only when `bench` runs (pass "" and let R03 report exit 9).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | What grammar should `--filter` have (globs, `category:` prefixes)? | Comma list; a term equals a task id or a category. |
| Q02 | Should the child get the real `HOME`? It holds the Claude/codex logins but breaks full isolation. | Yes, `HOME` and `CODEX_HOME` pass through; everything that is not on the allowlist is dropped. A container (out of scope) would replace this. |
| Q03 | Is a child exit 1 a Forge failure to score, or infra? Is exit 10 without our cancel a result? | Exit 1 is `error_infra`/`internal_error` (no result to score); exit 10 is `completed` (Forge gave up within its budget, which S66 scores as a failure). |
| Q04 | Defaults for parallelism and timeout? | `--parallel 2` (max 8), `--task-timeout 30m` (1 m–6 h). |
| Q05 | Should `forge bench run` offer `--json`? | No; Owns has no DTO or mapper (D14). `run.json` on disk is the machine-readable result. |
| Q06 | Should `--out` accept absolute folders such as `/tmp/bench`? | No: relative to the project folder only, so the repository can use the project FileStore. |
| Q07 | Should the runner inject fake values (e.g. `SLACK_TOKEN=fake`) for secret refs the generated spec names? | No: `--stop-after simulate` never resolves live secrets; real ones are stripped. Revisit when tasks run deploy. |
| Q08 | Must S72's events carry a final `result` event the runner checks? | No: only "every stdout line is a JSON object" is checked (D09); S66/S72 own event meaning. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/models/... ./internal/repositories/... ./internal/services/... ./internal/cli/...
go test -race ./internal/services/ -run 'TestRunBench|TestRunTasks'
make verify
```

## 11. Research notes
- Explicit `error_infra` status with a reason, never folded into a fail (`.work/S67/research.md` #1).
- Never-nil allowlist environment, set values last; absolute binary path because of `ErrDot` (`.work/S67/research.md` #2).
