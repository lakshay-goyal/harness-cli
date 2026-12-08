# S74 · North-star metric: verified-and-kept rate

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 12 · **Depends on:** S21, S49, S51, S55, S56
- **Requirements covered:** REQ-C15
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
The PRD names one number as the north star: the "verified-and-kept rate", the share of generated workflows that
pass verification, get deployed, and are still running after 14 days with outputs the user accepted (PRD
`00-prd.md:51`, §16 `:840`). Milestone M4 cannot exit until "north-star metric tracked" (`:857`). No spec reads the
facts that make up the number. They already exist as local files: the verify report (S21, `reports/verify-*.json`),
the deployment (S51, `deploy/deployment.json`), the run index (S51, `deploy/runs.jsonl`), the gate records in
`state.json` (S03) and the acceptance labels (S49, `acceptance/labels.jsonl`). One project folder holds one
workflow, so the rate needs a command that reads several folders and combines them. It must never write into those
folders and must never count a fact it could not read as a success (fail closed, like S21's `AggregateVerdict`,
`specs/S21-verification-report-model.md:321`).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the user runs `forge metrics north-star [<project-dir>…] [--json]` THE SYSTEM SHALL measure every given folder in argument order, or the folder in `FORGE_PROJECT_DIR` when none is given, and print the rate, the counts and every workflow with its status and reasons. |
| R02 | IF a project folder argument is blank, or two arguments name the same folder after `filepath.Clean`, THEN THE SYSTEM SHALL exit 2 with `ErrInvalidInput` naming the field `project-dir`, before reading anything. |
| R03 | IF a given folder has no `.forge/state.json` THEN THE SYSTEM SHALL exit 3 with `ErrNorthStarProjectNotFound` naming the folder and print no result. IF the existence check itself fails in storage THEN it SHALL exit 1 with `ErrReadingNorthStarProject`. |
| R04 | THE SYSTEM SHALL never write, create or delete a file in a measured project. The files SHALL be opened through a read-only file store whose every write method of S02's `FileStore` (`WriteFile`, `AppendFile`, `DeleteFile`) returns `ErrNorthStarReadOnly` without touching the inner store. |
| R05 | IF a project has no `deploy/deployment.json` THEN THE SYSTEM SHALL give it the status `not_deployed` with the reason `no deployment`, and leave it out of the rate. |
| R06 | WHEN a deployment exists and `now − deployed_at` is less than 14 days by the injected clock (a `deployed_at` in the future included) THE SYSTEM SHALL give the workflow the status `too_young`, report the day it becomes eligible, and leave it out of the rate. At exactly 14 days it SHALL be eligible. |
| R07 | WHEN a workflow is eligible THE SYSTEM SHALL run five checks, each with its own status (`pass`, `fail`, `unknown`) and its own reason: `verified`, `deployed_spec_matches`, `deployment_live`, `still_running`, `outputs_accepted`. |
| R08 | THE `verified` check SHALL pass when the latest verify report (`FindLatestReport`) has the verdict `pass` or `pass_with_warnings`. It SHALL fail for `fail`, `blocked`, `error`, an unrecognised verdict, or no report at all, and the reason SHALL name the verdict. |
| R09 | THE `deployed_spec_matches` check SHALL pass when the latest report's `spec_hash` equals the deployment's `spec_hash`, and fail otherwise, so the verified workflow is the one that was deployed. |
| R10 | THE `deployment_live` check SHALL pass only when the deployment status is `live`. `canary` and `undeployed` SHALL fail with the status in the reason. |
| R11 | (Default pending Q01: the PRD does not define "still running".) THE `still_running` check SHALL pass only when, among the finished runs since `deployed_at` (last index line per run id; finished means `succeeded` or `failed`), (a) the latest one `succeeded`, (b) at least one `succeeded` run started in the 14 days before now, and (c) S55's `CheckSuccessRate` over the last 20 finished runs with `DefaultMonitorThresholds()` is not `tripped` (S55's `unknown` for fewer than 5 finished runs does not fail part (c); parts (a) and (b) still need real successes). Each failing part SHALL give its own reason. No finished run SHALL fail with `no finished run since deploy`. |
| R12 | (Default pending Q03: the PRD does not say what records "outputs the user accepted".) THE `outputs_accepted` check SHALL pass only when the latest `simulation_accepted` gate record in `state.json` is `approved` and decided by `user`, and the latest session of `acceptance/labels.jsonl` holds at least one label. The reason SHALL include how many labels are thumbs up. A thumbs-down alone SHALL NOT fail the check (S49 D06). A rejected or missing gate record SHALL fail. |
| R13 | IF a file a check needs cannot be read or decoded (storage error, corrupt JSON, unsupported schema version) THEN THE SYSTEM SHALL set that check to `unknown` with the cause in the reason, and SHALL NOT count it as a pass. IF `deployment.json` itself is unreadable the workflow SHALL count as eligible (its age is unknown) and every check that needs the deployment SHALL be `unknown`. |
| R14 | THE SYSTEM SHALL give an eligible workflow the status `kept` only when all five checks are `pass`; otherwise `not_kept` with one reason line per check that is not `pass`. |
| R15 | THE SYSTEM SHALL compute `eligible = kept + not_kept` and `rate = kept ÷ eligible`. IF `eligible` is 0 THEN the rate SHALL be absent (`null` in JSON, `no eligible workflows yet` in text), never 0 or 100. |
| R16 | THE SYSTEM SHALL print the text report of section 4.4 to standard output: the measured time, the rate line, the counts (generated, eligible, kept, too young, not deployed), and per workflow its name, folder, status and reasons. |
| R17 | WHEN `--json` is given THE SYSTEM SHALL print the DTO of section 4.3 as indented JSON instead, with the same facts. |
| R18 | THE SYSTEM SHALL exit 0 whenever the measurement was made, whatever the rate is. The rate is a measure, not a gate. |
| R19 | THE SYSTEM SHALL log one `info` line with the counts, and one `warn` line for every `unknown` check (folder, check name, cause). It SHALL log no file content and no secret. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | One project folder is one workflow. The metric is computed from files only, with the injected clock, and needs no network, no model and no new stored file. | PRD `00-prd.md:51`; GAP-BRIEF S74; 05-architecture.md §8 (local-first) |
| D02 | The 14 days count from the deployment's `deployed_at`, and the same window is used for every workflow. A workflow younger than the window is listed but not counted, so it is not scored as a failure before it could have been kept. | PRD `:51` ("after 14 days"); research.md 1-3 (`.work/S74/research.md`) |
| D03 | `pass_with_warnings` counts as passed verification, as it does for the verify gate. | `specs/S54-verify-ladder.md:43` (R20) |
| D04 | "Deployed" means `deployment.json` has status `live`. A `canary` deployment is not yet live; an `undeployed` one is not deployed. | GAP-BRIEF S74 ("a deployment is live"); `specs/S51-deploy-local-cron.md:98-100` |
| D05 | "Still running" uses the run index S51 writes and S55's success-rate check, so the metric and `forge monitor` agree on what a healthy workflow is. The extra parts (a recent success, the latest run succeeded) make sure a workflow that stopped running is not kept. | default, not a PRD fact (open question Q01); reuses `specs/S55-monitors-regressions.md:21` (R03), `:24` (R07), `:257` |
| D06 | "Outputs the user accepted" is the `simulation_accepted` gate decided by the user plus a non-empty latest label session. The gate, not the thumbs, decides, because S49 lets the user accept after a thumbs-down. | default, not a PRD fact (open question Q03); reuses `specs/S49-acceptance-sample.md:58` (D06), `:60` (D08) |
| D07 | Rollbacks are not read. A rollback moves only `versions/live.json` and does not change what the scheduler runs, which is pinned by the deployed spec hash. | `specs/S56-version-store-rollback.md:78` (D22); `specs/S51-deploy-local-cron.md:85` (D19) |
| D08 | Unknown inputs never count as kept: an unreadable input makes its check `unknown`, and the workflow `not_kept`. | `specs/S21-verification-report-model.md:321` (fail closed); 05-architecture.md §8 |
| D09 | The command only reads. A read-only store wrapper refuses writes, so a bug cannot change a measured project. | PRD §16 (a metric must not change what it measures); simple-code rule "production-ready" |
| D10 | A missing project folder is a user error (exit 3) and stops the command, so a typo cannot lower or raise the rate silently. | `internal/apperrors/project_errors.go:23-30` (`ErrProjectNotFound` shape, exit 3) |
| D11 | The rate is a measurement: exit 0 whatever its value. | `specs/S55-monitors-regressions.md:313` (`forge monitor` exits 6 because it is a gate; this metric is not one) |
| D12 | Only the last 20 finished runs feed the success-rate check, as in S55. Older lines are read but ignored. | `specs/S55-monitors-regressions.md:24` (R07) |
| D13 | The service reads a project through one seam, `NorthStarProjectOpener`, which returns the existing repositories for a folder. The local opener builds `storage.NewLocalFileStore(<dir>/<FORGE_DIR default .forge>)`; tests give an opener built on memory stores. | `internal/storage/local_file_store.go:23`; AGENTS.md §3 (services call repositories) |
| D14 | The project folder's Forge store is always `<folder>/.forge`. `FORGE_DIR` is not used for other folders, because it describes only the current project. | `docs/features/002-forge-v1/06-contracts.md:116` (`FORGE_DIR` default `.forge`) |

## 4. Contracts

### 4.1 Models (`internal/models/north_star.go`)
```go
// NorthStarKeepDays is the number of days a deployed workflow must still run to count as kept (PRD §1).
const NorthStarKeepDays = 14

// Workflow statuses.
const (
	NorthStarStatusKept        = "kept"
	NorthStarStatusNotKept     = "not_kept"
	NorthStarStatusTooYoung    = "too_young"
	NorthStarStatusNotDeployed = "not_deployed"
)

// Check statuses.
const (
	NorthStarCheckPass    = "pass"
	NorthStarCheckFail    = "fail"
	NorthStarCheckUnknown = "unknown"
)

// Check names, in the order they are reported.
const (
	NorthStarCheckVerified            = "verified"
	NorthStarCheckDeployedSpecMatches = "deployed_spec_matches"
	NorthStarCheckDeploymentLive      = "deployment_live"
	NorthStarCheckStillRunning        = "still_running"
	NorthStarCheckOutputsAccepted     = "outputs_accepted"
)

// NorthStarCheck is the result of one condition.
type NorthStarCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// NorthStarWorkflow is the result for one project folder.
type NorthStarWorkflow struct {
	Directory  string           `json:"directory"`
	Name       string           `json:"name"`
	Status     string           `json:"status"`
	DeployedAt *time.Time       `json:"deployed_at,omitempty"`
	AgeDays    int              `json:"age_days"`
	EligibleAt *time.Time       `json:"eligible_at,omitempty"` // set for too_young
	Checks     []NorthStarCheck `json:"checks,omitempty"`      // five checks when eligible, none otherwise
	Reasons    []string         `json:"reasons"`               // one line per check that is not pass, or the reason for too_young / not_deployed
}

// NorthStarResult is one measurement.
type NorthStarResult struct {
	MeasuredAt  time.Time           `json:"measured_at"`
	KeepDays    int                 `json:"keep_days"`
	Generated   int                 `json:"generated"` // every measured folder
	Eligible    int                 `json:"eligible"`  // kept + not_kept
	Kept        int                 `json:"kept"`
	TooYoung    int                 `json:"too_young"`
	NotDeployed int                 `json:"not_deployed"`
	Rate        *float64            `json:"rate"`      // nil when Eligible is 0
	Workflows   []NorthStarWorkflow `json:"workflows"` // argument order
}
```
The model has no methods. `AgeDays` is `int(now.Sub(deployedAt) / 24h)` (0 when there is no deployment).

### 4.2 Service, request, opener (`internal/services`, `internal/requests`)
```go
// internal/requests/north_star_request.go
type NorthStarRequest struct {
	ProjectDirectories []string // already defaulted by the command
	JSON               bool
}
func (request NorthStarRequest) Validate() error // R02; field "project-dir"

// internal/services/north_star_service.go
type NorthStarService interface {
	// MeasureNorthStar reads every folder and returns the measurement. The request must be validated.
	MeasureNorthStar(request requests.NorthStarRequest) (*models.NorthStarResult, error)
}
func NewNorthStarService(opener NorthStarProjectOpener, logger *slog.Logger, currentTime func() time.Time) NorthStarService

// NorthStarProject holds the existing read repositories of one project folder.
type NorthStarProject struct {
	ProjectRepository    repositories.ProjectRepository    // S03: FindProjectState, ProjectStateExists
	ReportRepository     repositories.ReportRepository     // S21: FindLatestReport
	DeploymentRepository repositories.DeploymentRepository // S51: FindDeployment
	RunRepository        repositories.RunRepository        // S51: ListRunIndexEntries
	AcceptanceRepository repositories.AcceptanceRepository // S49: FindAcceptanceLabels
}

// NorthStarProjectOpener builds the read-only repositories of one project folder.
type NorthStarProjectOpener interface {
	OpenNorthStarProject(projectDirectory string) NorthStarProject
}

// NewLocalNorthStarProjectOpener opens <folder>/.forge on disk through a read-only store (R04).
func NewLocalNorthStarProjectOpener() NorthStarProjectOpener

// NewReadOnlyFileStore wraps a store; ReadFile, FileExists, ListFiles and RootDirectory pass through,
// WriteFile, AppendFile and DeleteFile return apperrors.NewErrNorthStarReadOnly(path) and never call the inner store.
// It implements every method of S02's FileStore (specs/S02-foundation-code-seams.md:94-107); a method added to
// FileStore later must be added here as refused unless it only reads.
func NewReadOnlyFileStore(inner storage.FileStore) storage.FileStore
```
The service calls only the `Find…`, `List…` and `…Exists` methods. Pure helpers in `north_star_service_runs.go`:
```go
// LatestRunPerID keeps the last index line of each run id and drops runs that started before deployedAt.
func latestRunPerID(entries []models.RunIndexEntry, deployedAt time.Time) []models.RunIndexEntry
// finishedRunsInOrder returns succeeded/failed runs ordered by StartedAt, then run id.
func finishedRunsInOrder(runs []models.RunIndexEntry) []models.RunIndexEntry
```

### 4.3 DTO and mapper
```go
// internal/dtos/north_star_dto.go
type NorthStarDTO struct {
	MeasuredAt  string                 `json:"measured_at"` // RFC 3339 UTC
	KeepDays    int                    `json:"keep_days"`
	Generated   int                    `json:"generated"`
	Eligible    int                    `json:"eligible"`
	Kept        int                    `json:"kept"`
	TooYoung    int                    `json:"too_young"`
	NotDeployed int                    `json:"not_deployed"`
	Rate        *float64               `json:"rate"`
	RateText    string                 `json:"rate_text"` // "67% (2 of 3 eligible)" or "no eligible workflows yet"
	Workflows   []NorthStarWorkflowDTO `json:"workflows"`
}
type NorthStarWorkflowDTO struct {
	Directory  string            `json:"directory"`
	Name       string            `json:"name"`
	Status     string            `json:"status"`
	DeployedAt string            `json:"deployed_at,omitempty"`
	AgeDays    int               `json:"age_days"`
	EligibleAt string            `json:"eligible_at,omitempty"`
	Checks     []NorthStarCheckDTO `json:"checks,omitempty"`
	Reasons    []string          `json:"reasons"`
}
type NorthStarCheckDTO struct{ Name, Status, Reason string } // json: name, status, reason

// internal/mappers/north_star_mapper.go
func ToNorthStarDTO(result *models.NorthStarResult) dtos.NorthStarDTO
func FormatNorthStarRate(result *models.NorthStarResult) string // percent rounded to a whole number; "no eligible workflows yet" when Rate is nil
```
JSON example (`--json`, shortened):
```json
{
  "measured_at": "2026-11-28T09:00:00Z", "keep_days": 14,
  "generated": 4, "eligible": 2, "kept": 1, "too_young": 1, "not_deployed": 1,
  "rate": 0.5, "rate_text": "50% (1 of 2 eligible)",
  "workflows": [
    {"directory": "/work/x-poster", "name": "x-poster", "status": "kept", "deployed_at": "2026-10-01T08:00:00Z", "age_days": 58,
     "checks": [{"name": "verified", "status": "pass", "reason": "verdict pass_with_warnings (reports/verify-2026-09-30T10-04.json)"}],
     "reasons": []},
    {"directory": "/work/lead-gen", "name": "lead-gen", "status": "not_kept", "deployed_at": "2026-10-20T08:00:00Z", "age_days": 39,
     "reasons": ["still_running: the latest finished run run-0042 failed", "outputs_accepted: gate simulation_accepted was rejected"]}
  ]
}
```
(The real output lists all five checks for every eligible workflow.)

### 4.4 Command and text output
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge metrics north-star` | zero or more `<project-dir>` | `--json` | text below, or the DTO as indented JSON | 0 measured · 1 storage failure · 2 blank or duplicate folder · 3 folder without a project |

`forge metrics` alone prints the help of its sub-commands (exit 0). Constructor (wired by S85, not here):
`func newMetricsCommand(northStarService services.NorthStarService, defaultProjectDirectory string) *cobra.Command`.
```text
North star: verified-and-kept rate (kept after 14 days) · measured 2026-11-28T09:00:00Z
Rate: 50% (1 of 2 eligible)
Generated 4 · eligible 2 · kept 1 · too young 1 · not deployed 1

x-poster (/work/x-poster): kept
  deployed 2026-10-01T08:00:00Z, 58 days ago
lead-gen (/work/lead-gen): not kept
  deployed 2026-10-20T08:00:00Z, 39 days ago
  - still_running: the latest finished run run-0042 failed
  - outputs_accepted: gate simulation_accepted was rejected
fresh (/work/fresh): too young, eligible from 2026-12-10T08:00:00Z
draft (/work/draft): not deployed (no deployment)
```

### 4.5 Reason texts (exact, so tests can compare)
| check | pass | fail | unknown |
|---|---|---|---|
| verified | `verdict <v>` | `verdict <v>` · `no verify report` | `could not read the verify report: <err>` |
| deployed_spec_matches | `spec hash <first 12 chars>` | `report spec <12> differs from deployed spec <12>` | `could not compare: <err>` |
| deployment_live | `status live` | `status <canary\|undeployed>, not live` | `could not read the deployment: <err>` |
| still_running | `latest run <id> succeeded; <n> succeeded in the last 14 days; success rate <value>` | `no finished run since deploy` · `the latest finished run <id> failed` · `no succeeded run in the last 14 days` · `success rate <value> is below the minimum` | `could not read the run index: <err>` |
| outputs_accepted | `gate simulation_accepted approved by user; <up> of <total> labels thumbs up (session <n>)` | `no simulation_accepted gate decision` · `gate simulation_accepted was rejected` · `gate simulation_accepted was decided by <who>, not by the user` · `no acceptance labels` | `could not read the project state: <err>` · `could not read the acceptance labels: <err>` |

### 4.6 Typed errors (`internal/apperrors/north_star_errors.go`)
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrNorthStarProjectNotFound` | `Directory string` | 3 | `north_star_project_not_found` | `no forge project found in <dir> (expected <dir>/.forge/state.json)` |
| `ErrReadingNorthStarProject` | `Directory string; Err error` (with `Unwrap`) | 1 | `north_star_read_failed` | `could not read the forge project in <dir>: <err>` |
| `ErrNorthStarReadOnly` | `Path string` | 1 | `north_star_read_only` | `refusing to write <path>: the north-star metric only reads projects` |

Constructors `NewErrNorthStarProjectNotFound`, `NewErrReadingNorthStarProject`, `NewErrNorthStarReadOnly`. Blank or duplicate folders use the existing `apperrors.NewErrInvalidInput("project-dir", reason)` (`internal/apperrors/validation_errors.go:12`).

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/models/north_star.go` | new | model | constants and structs of 4.1 | `internal/models/project_state.go` |
| 2 | `internal/apperrors/north_star_errors.go` | new | errors | three errors of 4.6 | `internal/apperrors/project_errors.go` |
| 3 | `internal/requests/north_star_request.go` | new | request | `Validate()` (R02) | `internal/requests/init_project_request.go` |
| 4 | `internal/services/north_star_service_opener.go` | new | service seam | `NorthStarProject`, `NorthStarProjectOpener`, local opener, `NewReadOnlyFileStore` | `internal/repositories/project_repository.go` (constructor shape) |
| 5 | `internal/services/north_star_service_runs.go` | new | service | pure run-index helpers (4.2) | S55 R03 (`specs/S55-monitors-regressions.md:21`) |
| 6 | `internal/services/north_star_service_checks.go` | new | service | the five check functions, one each | `internal/services/project_service_guards.go` |
| 7 | `internal/services/north_star_service_guards.go` | new | service | `guardProjectExists` (R03) | `internal/services/project_service_guards.go` |
| 8 | `internal/services/north_star_service.go` | new | service | `MeasureNorthStar`, per-project measure, totals, logging | `internal/services/project_service.go` |
| 9 | `internal/dtos/north_star_dto.go` | new | dto | structs of 4.3 | `internal/dtos/project_status_dto.go` |
| 10 | `internal/mappers/north_star_mapper.go` | new | mapper | `ToNorthStarDTO`, `FormatNorthStarRate` | `internal/mappers/project_mapper.go` |
| 11 | `internal/cli/metrics_command.go` | new | cli | `forge metrics` parent and `north-star` sub-command, text and `--json` printing | `internal/cli/status_command.go` |
| 12 | `docs/features/002-forge-v1/built/S74-north-star-metric.md` | new | docs | what was built | other `built/` notes |

Build rules: `MeasureNorthStar` stays under 40 lines by calling `measureProject` (load deployment, decide status), `evaluateChecks` (five calls) and `summarise` (totals). Each check function takes the already loaded input and returns one `models.NorthStarCheck`; none reads a file twice. Nothing in `app.go`, `root_command.go` or `cli_test.go` changes (S85).

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | no arguments | measures `defaultProjectDirectory` only |
| E02 | an argument is `""` or `"  "` | exit 2, field `project-dir`, nothing read |
| E03 | `a` and `./a/` both given | exit 2, field `project-dir`, reason names the folder |
| E04 | second folder has no `.forge/state.json` | exit 3 naming it; no output at all (even though the first folder was fine) |
| E05 | `ProjectStateExists` fails in storage | exit 1 `ErrReadingNorthStarProject`, cause kept |
| E06 | project exists, no `deployment.json` | `not_deployed`, reason `no deployment`, not in the rate |
| E07 | deployed 13 days 23 hours ago | `too_young`, `eligible_at` = `deployed_at + 14 days` |
| E08 | deployed exactly 14 days ago | eligible, checks run |
| E09 | `deployed_at` in the future | `too_young`, age 0 |
| E10 | `deployment.json` is corrupt JSON | eligible, `not_kept`; `deployment_live`, `deployed_spec_matches`, `still_running` are `unknown` with the cause; `verified` and `outputs_accepted` still evaluated; one `warn` log per unknown |
| E11 | no verify report | `verified` fail `no verify report`; workflow `not_kept` |
| E12 | latest report verdict `blocked` | `verified` fail `verdict blocked` |
| E13 | latest report is corrupt | `verified` unknown (never pass) |
| E14 | report hash differs from deployed hash (an update was deployed but not re-verified) | `deployed_spec_matches` fail with both 12-char prefixes |
| E15 | deployment `canary` after 20 days | eligible, `deployment_live` fail `status canary, not live` |
| E16 | deployment `undeployed` after 30 days | eligible, `not_kept` (counts against the rate) |
| E17 | no run index file | `still_running` fail `no finished run since deploy` |
| E18 | 30 runs, last 20 have 18 succeeded | success rate 0.90 is `tripped` → fail with its reason |
| E19 | 2 finished runs, both succeeded, latest 3 days ago | rate check is `unknown` (fewer than 5): not a failure; passes |
| E20 | latest finished run failed, older ones succeeded | fail `the latest finished run <id> failed` |
| E21 | only succeeded run is 15 days old | fail `no succeeded run in the last 14 days` |
| E22 | run lines that started before `deployed_at`, `refused`, `skipped`, `running`, `waiting_approval` | ignored for finished-run decisions |
| E23 | gate `simulation_accepted` rejected, then approved later | the latest record wins: pass |
| E24 | gate approved, then rejected later | fail |
| E25 | gate approved with `decided_by: verifier` | fail `decided by verifier, not by the user` |
| E26 | gate approved, labels file missing | fail `no acceptance labels` |
| E27 | gate approved, 1 thumbs-down of 5 | pass, reason `4 of 5 labels thumbs up` |
| E28 | labels file has a bad line | `outputs_accepted` unknown, never pass |
| E29 | zero eligible workflows (all too young) | `Rate: no eligible workflows yet`, JSON `"rate": null`, exit 0 |
| E30 | project `state.json` is corrupt but exists | gate lookup `unknown`; `name` falls back to the folder's base name; other checks still run |
| E31 | the same inputs measured twice with the same clock | identical result (pure, no randomness) |
| E32 | try to write, append or delete through the opened store | `ErrNorthStarReadOnly`; inner store not called; file bytes and file list unchanged |
| E33 | folder name with spaces or non-ASCII letters | printed as is; `--json` escapes as JSON requires |
| E34 | run index has 100000 lines | all lines read once, only the last 20 finished runs judged |

## 7. Test plan (TDD order)
Fixtures: `storage.NewMemoryFileStore()` per fake project, written through the real repositories or as raw JSON for corrupt cases; `testutil.FixedClock()` (`FixedTime` 2026-11-28 09:00 UTC); `testutil.DiscardLogger()`; a test-file fake `fakeNorthStarOpener` mapping a folder to a `NorthStarProject`; a counting store in the test file to prove no write. Table-driven where there are three or more cases.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R02 | unit | TestNorthStarRequestRejectsBlankAndDuplicateFolders | internal/requests/north_star_request_test.go | E02, E03 each name `project-dir` |
| T02 | R04 | unit | TestReadOnlyFileStoreRefusesWriteAppendAndDelete | internal/services/north_star_service_opener_test.go | E32: table over `WriteFile`, `AppendFile`, `DeleteFile` on an existing file, each typed error and zero calls to a counting inner store; reads pass through |
| T03 | R04, R03 | unit | TestLocalOpenerReadsTheForgeFolderOfAProjectWithoutChangingIt | internal/services/north_star_service_opener_test.go | `t.TempDir()` project: bytes and file list unchanged after a read |
| T04 | R03 | unit | TestMeasureNorthStarWithMissingProjectReturnsNotFound | internal/services/north_star_service_test.go | E04 exit 3, no result |
| T05 | R03 | unit | TestMeasureNorthStarWithStorageFailureReturnsReadingError | internal/services/north_star_service_test.go | E05 exit 1, cause kept |
| T06 | R05 | unit | TestMeasureNorthStarWithoutDeploymentIsNotDeployedAndNotCounted | internal/services/north_star_service_test.go | E06 |
| T07 | R06 | unit | TestMeasureNorthStarAgeWindowIsFourteenDaysByTheClock | internal/services/north_star_service_test.go | table: 13d23h, exactly 14d, future (E07-E09) |
| T08 | R08 | unit | TestVerifiedCheckByVerdict | internal/services/north_star_service_checks_test.go | table: pass, pass_with_warnings, fail, blocked, error, unknown text, missing (E11, E12) |
| T09 | R13 | unit | TestVerifiedCheckWithCorruptReportIsUnknown | internal/services/north_star_service_checks_test.go | E13 |
| T10 | R09 | unit | TestDeployedSpecMatchesComparesReportAndDeploymentHashes | internal/services/north_star_service_checks_test.go | E14 |
| T11 | R10 | unit | TestDeploymentLiveOnlyForLiveStatus | internal/services/north_star_service_checks_test.go | E15, E16 |
| T12 | R11 | unit | TestStillRunningRequiresRecentSuccessLatestSuccessAndHealthyRate | internal/services/north_star_service_checks_test.go | E17-E22 table, including reasons |
| T13 | R11 | unit | TestRunIndexHelpersKeepLastLinePerRunAndOrderFinishedRuns | internal/services/north_star_service_runs_test.go | last line wins, drops pre-deploy runs, order by start then id; E34 |
| T14 | R12 | unit | TestOutputsAcceptedUsesLatestUserGateAndLatestLabelSession | internal/services/north_star_service_checks_test.go | E23-E27 |
| T15 | R13 | unit | TestOutputsAcceptedWithCorruptLabelsOrStateIsUnknown | internal/services/north_star_service_checks_test.go | E28, E30 |
| T16 | R13 | unit | TestMeasureNorthStarWithCorruptDeploymentIsEligibleAndNotKept | internal/services/north_star_service_test.go | E10: unknown checks, warn logged |
| T17 | R07, R14 | unit | TestWorkflowIsKeptOnlyWhenAllFiveChecksPass | internal/services/north_star_service_test.go | one failing check at a time (five cases) → `not_kept` with that reason only |
| T18 | R15 | unit | TestMeasureNorthStarRateIsKeptOverEligible | internal/services/north_star_service_test.go | 1 of 2, 3 of 3, 0 of 2 |
| T19 | R15 | unit | TestMeasureNorthStarWithNoEligibleWorkflowHasNoRate | internal/services/north_star_service_test.go | E29 `Rate` nil |
| T20 | R01, R18 | unit | TestMeasureNorthStarKeepsArgumentOrderAndIsRepeatable | internal/services/north_star_service_test.go | E31 |
| T21 | R04 | unit | TestMeasureNorthStarNeverWritesToAnyProjectStore | internal/services/north_star_service_test.go | counting store: zero write, append and delete calls over a mixed fixture |
| T22 | R19 | unit | TestMeasureNorthStarLogsCountsAndUnknownChecks | internal/services/north_star_service_test.go | info + warn lines, no file content |
| T23 | R16, R17 | unit | TestToNorthStarDTOFormatsRateAndTimes | internal/mappers/north_star_mapper_test.go | `50% (1 of 2 eligible)`, RFC 3339 UTC, nil rate text |
| T24 | R01, R16 | command | TestMetricsNorthStarPrintsTextReport | internal/cli/metrics_command_test.go | golden text of 4.4 via `runCommandForTest` with a fake service |
| T25 | R17 | command | TestMetricsNorthStarJsonPrintsTheDTO | internal/cli/metrics_command_test.go | `--json` decodes to the DTO; `"rate": null` case |
| T26 | R01 | command | TestMetricsNorthStarUsesDefaultFolderWhenNoArgument | internal/cli/metrics_command_test.go | E01: fake service sees the default |
| T27 | R02, R03, R18 | command | TestMetricsNorthStarMapsErrorsToExitCodes | internal/cli/metrics_command_test.go | 2, 3, 1 from typed errors; 0 with a rate of 0% |
| T28 | R01, R04, R14 | e2e (handed to wire-wave-12) | TestNorthStarMetricOverThreeProjectFolders | tests/e2e/wave_12_e2e_test.go (owned by wire-wave-12) | real binary, three fixture folders (kept, not kept because the last run failed, deployed 3 days ago): `forge metrics north-star a b c` exits 0, rate `50% (1 of 2 eligible)`, `--json` agrees, and the folders' file bytes are unchanged |
| T29 | R03 | e2e (handed to wire-wave-12) | TestNorthStarMetricWithMissingFolderExitsThree | tests/e2e/wave_12_e2e_test.go (owned by wire-wave-12) | `forge metrics north-star /nope` exits 3 with the folder in the message |

## 8. Out of scope
- Wiring (S85, wave 13). It must build `services.NewNorthStarService(services.NewLocalNorthStarProjectOpener(), application.Logger, clock)`, add `NorthStarService` to `app.App`, and register `newMetricsCommand(application.NorthStarService, config.ProjectDirectory)` in `root_command.go`. It adds no decorator for this spec.
- Storing a history of measurements, charts, or sending the number anywhere (nothing leaves the machine).
- Judging production outputs after deploy (no file records user acceptance of production outputs; see Q03).
- Counting never-deployed workflows as failures (Q02).
- Reading `versions/` (D07).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | The PRD does not define "still running". Is the rule of R11 (latest run succeeded, a success in the last 14 days, S55 success rate not tripped) right? | R11 as written; it is stricter than "the scheduler entry exists" and reuses S55's thresholds |
| Q02 | Should a workflow that was generated but never deployed count as not kept once it is old? | No. It is listed as `not_deployed` and shown in the counts, but not in the denominator, so a draft in progress is not a failure |
| Q03 | Is there a record of the user accepting outputs of the deployed workflow (production outputs)? None exists today. | The simulation acceptance (gate plus labels, R12) stands for "outputs the user accepted" |
| Q04 | Should a `canary` deployment older than 14 days count as deployed? | No (R10): the canary gate has not passed, so it is not kept |
| Q05 | Must the verified report be of the deployed spec? | Yes (R09): a report for another spec hash fails, so an unverified update is not kept |
| Q06 | After `forge update` redeploys, does the 14-day clock restart? | Yes, by whatever `deployed_at` S51 saves in the new `deployment.json`; S74 does not interpret it |
| Q07 | Does "north-star metric tracked" (PRD `:857`) need a stored history of measurements? | No: measured on demand from local files, nothing stored (§8) |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/requests/... ./internal/services/... ./internal/mappers/... ./internal/cli/...
go test -run 'NorthStar|ReadOnlyFileStore|MetricsNorthStar|Verified|StillRunning|OutputsAccepted' ./internal/...
make verify
```
The e2e rows T28 and T29 run in S85 with `make test-e2e`. No TypeScript or Python is touched, so `make test-sidecars` and `make test-runtime` are not needed.

## 11. Research notes
- A fixed window for every unit, and only complete periods counted, so young workflows are listed but excluded (`.work/S74/research.md` items 1 and 2).
- An empty denominator is a special case: no rate is printed, never 0 or 100 (item 2).
- Not-yet-observable members are not scored as failures (item 3); survival-style estimation was rejected as too complex for a local CLI.
