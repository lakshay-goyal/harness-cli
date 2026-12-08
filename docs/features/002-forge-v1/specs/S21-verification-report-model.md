# S21 · Verification report model, fail-closed verdict and report repository

- **Feature:** 002-forge-v1 · **Tier:** deep · **Wave:** 3 · **Depends on:** S02
- **Requirements covered:** REQ-C12, REQ-F08
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Forge has no shape for "what verification found". The only model is `ProjectState`
(`internal/models/project_state.go:27-34`) and there is no report file, model, repository or error
(`find internal -name '*report*'` is empty at d8d6c6d; `.work/S21/findings.md` F16). Yet seven later specs
write into one report (L0–L5 results from S40–S48, the verdict and save from S54) and four read it (S50 HTML,
S56 versions, S62 fix loop, S66 bench) (06-contracts.md §2, §5 S21). The PRD fixes the report's look
(PRD §10.6), says every result is pass, fail or error(infra) and infra errors "never count as a fail or a
pass" (PRD §10.5), that "unknown is never counted as a pass" (PRD §10.4), and that the verify gate needs
"all thresholds met; no unknowns on mandatory checks" (PRD §8 phase 4). This spec adds the report and
traceability models, the pure fail-closed aggregation functions, and the repository that saves
`reports/verify-<UTC>.json` and finds the latest one.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL define the six `models.CheckStatus` values `pass`, `fail`, `warn`, `error_infra`, `unknown`, `skipped`, the five verdicts `pass`, `pass_with_warnings`, `fail`, `blocked`, `error`, the layer ids `L0`…`L5`, and the structs of §4.1 with their json tags. |
| R02 | WHEN the canonical report of §4.2 is decoded with `encoding/json` and encoded again with `json.MarshalIndent(report, "", "  ")` THE SYSTEM SHALL produce exactly the same bytes. |
| R03 | WHEN the PRD §10.6 example text is decoded into `models.VerifyReport` THE SYSTEM SHALL succeed and read workflow `x-scheduled-posts`, spec hash `9f2c…`, verdict `pass_with_warnings`, L0 status `pass` with 14 rules, three L1 nodes with their ids, kinds and statuses, the two L4 criteria with status and note, judge–human agreement 0.88, build cost 1.42 and projected monthly cost 3.1; a layer with no `status` key SHALL read as an empty status. |
| R04 | THE SYSTEM SHALL define `models.TraceabilityMatrix` with `schema_version`, criteria with id, text, covers and status, and cover references with kind `test`, `judge` or `node`, id and status (§4.1), and a matrix SHALL round-trip through `encoding/json` unchanged. |
| R05 | WHEN `NormalizeCheckStatus` is given one of the six statuses THE SYSTEM SHALL return it unchanged, and WHEN it is given any other text (empty, `PASS`, `ok`, ` pass`) THE SYSTEM SHALL return `unknown`. |
| R06 | WHEN `CombineCheckStatuses` is given statuses THE SYSTEM SHALL normalise each, ignore `skipped`, and return the first of `fail`, `error_infra`, `unknown`, `warn`, `pass` that occurs; WHEN nothing is left THE SYSTEM SHALL return `unknown`. |
| R07 | WHEN `EffectiveLayerStatus` is given a layer whose normalised status is `skipped` THE SYSTEM SHALL return `skipped`; otherwise it SHALL return `CombineCheckStatuses` of the layer status together with the status of every node, edge and criterion in the layer, so a layer without a status is `unknown` and a failed child makes the layer `fail`. |
| R08 | WHEN `AggregateCriterionStatus` is given a traced criterion THE SYSTEM SHALL return `CombineCheckStatuses` of its `test` and `judge` covers; IF it has no `test` or `judge` cover THEN THE SYSTEM SHALL return `unknown` (node covers prove a node exists, not that the criterion is met). |
| R09 | IF `AggregateVerdict` is given no mandatory layer (empty list, or only blank names) THEN THE SYSTEM SHALL return `blocked`. |
| R10 | WHEN any layer in the map, mandatory or optional, has effective status `fail` THE SYSTEM SHALL return verdict `fail`. |
| R11 | WHEN no layer failed and a mandatory layer has effective status `error_infra` THE SYSTEM SHALL return verdict `error`, never `fail` and never a pass verdict. |
| R12 | WHEN no layer failed, no mandatory layer is `error_infra`, and a mandatory layer is missing from the map or has effective status `unknown` or `skipped` THE SYSTEM SHALL return verdict `blocked`. |
| R13 | WHEN none of R09–R12 applies and a mandatory layer is `warn`, or an optional layer is `warn`, `unknown` or `error_infra`, THE SYSTEM SHALL return `pass_with_warnings`; otherwise THE SYSTEM SHALL return `pass`. Optional `skipped` layers SHALL not change the verdict. |
| R14 | THE SYSTEM SHALL make every aggregation function pure: the same input gives the same output whatever the map order, and the input map, slices and structs are not changed. |
| R15 | WHEN `SaveReport` is given a report THE SYSTEM SHALL write `json.MarshalIndent(report, "", "  ")` atomically (`FileStore.WriteFile`) to `reports/verify-<CreatedAt in UTC as 2006-01-02T15-04>.json` and return that relative path. |
| R16 | IF that file already exists THEN THE SYSTEM SHALL use the first free name `verify-<stamp>-2.json` … `verify-<stamp>-99.json`; IF all 99 names are taken THEN it SHALL return `fs.ErrExist` and write nothing. |
| R17 | IF `SaveReport` is given a nil report THEN THE SYSTEM SHALL return `fs.ErrInvalid` and write nothing; IF the store fails THEN it SHALL return the store's error unchanged. |
| R18 | WHEN `FindLatestReport` is called THE SYSTEM SHALL list `reports`, keep only names of the form `verify-<valid stamp>.json` or `verify-<valid stamp>-<2..99>.json` (by base name), and load the one with the latest stamp, and for equal stamps the highest number (no number = 1). |
| R19 | IF no such report exists (or `reports` is missing) THEN `FindLatestReport` SHALL return an error matching `fs.ErrNotExist`; IF listing or reading fails THEN it SHALL return the store's error unchanged; IF the latest file cannot be decoded THEN it SHALL return the decode error and SHALL NOT fall back to an older report. |
| R20 | WHEN `FindReport(relativePath)` is called THE SYSTEM SHALL read and decode that file and return the store error (missing file → `fs.ErrNotExist`) or the decode error unchanged. |
| R21 | IF a loaded report has `schema_version` below 1 or above `CurrentVerifyReportSchemaVersion` THEN the repository SHALL return `ErrUnsupportedReportVersion` (exit 1) naming the path, the version found and the version supported. |
| R22 | THE SYSTEM SHALL define the four report errors of §4.5 with their exit codes and error codes; the wrapping ones SHALL return their cause from `Unwrap()`. |
| R23 | THE SYSTEM SHALL provide test fixtures in `internal/testutil/report_fakes.go` (§4.6) that build the canonical report and matrix and hold the canonical and PRD texts, so later specs test against one shared example. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Names and shapes of `CheckStatus`, `VerifyReport`, `LayerResult`, `NodeResult`, `CheckFailure`, `TraceabilityMatrix`, `TracedCriterion`, `AggregateVerdict` and `ReportRepository` are kept exactly; S21 adds fields, the sub-structs the contract names (`ReportCost`, `EdgeResult`, `SimulationResult`, `CriterionResult`, `CoverRef`) and helper functions. | 06-contracts.md §5 S21 |
| D02 | `error_infra` is its own status. It never becomes `fail` and never `pass`. A mandatory `error_infra` layer gives verdict `error` (retry), not `fail` and not `blocked`. | PRD §10.5; 05-architecture.md §8.1; research.md #1 (https://github.com/scaleapi/vero/pull/53) |
| D03 | Any status text Forge does not know is `unknown`, never `pass` and never `fail`. A mandatory `unknown` (or missing, or skipped) layer gives `blocked`. | PRD §10.4 ("Unknown is never counted as a pass"); PRD §8 phase 4 gate; research.md #2 (https://arize.com/glossary/evaluation-harness/) |
| D04 | Precedence when combining: `fail` > `error_infra` > `unknown` > `warn` > `pass`; `skipped` is ignored; nothing left is `unknown`. A real failure outranks an infra error because it was observed. | PRD §10.5; research.md #1, #2 |
| D05 | A layer's effective status also looks at its nodes, edges and criteria, so a layer marked `pass` with a failed node is `fail`, and a layer with no status is `unknown`. | 05-architecture.md §8.1 (fail closed); PRD §10.6 example (layers L1, L3, L4 carry no status) |
| D06 | An optional layer that is `warn`, `unknown` or `error_infra` downgrades `pass` to `pass_with_warnings`; it is never silently clean. A `fail` anywhere fails. | PRD §10.6 example (`pass_with_warnings` with an L4 warn); 05-architecture.md §8.1; §9 Q02 |
| D07 | An empty mandatory list gives `blocked`: no verdict is "pass" when nothing was required. S54 chooses the mandatory set (an L0-only fast path exists for low-risk workflows). | research.md (improvements adopted); PRD §18 risks (L0-only fast path) |
| D08 | A criterion is met only by `test` or `judge` evidence; `node` covers alone give `unknown`. | PRD §10.4 ("maps to the tests and judges covering it"); PRD §10.4 gap re-check ("a node exists, and a test exercises it") |
| D09 | Metrics are kept as a nested `metrics` map of strings (`"0.92"`, `"9/9"`, `"true"`), not flattened into the node as the PRD text shows. Models carry no custom `UnmarshalJSON` logic. | 06-contracts.md §5 S21 (`Metrics map[string]string`); `.claude/rules/go-layers.md` (models: no methods with logic); §9 Q01 |
| D10 | Reports are decoded without `DisallowUnknownFields`, so the verbatim PRD text and reports with extra fields still load; the `schema_version` check catches format changes. | 05-architecture.md §7 ("every stored format has schema_version"); `.claude/skills/migration/SKILL.md` step 3 |
| D11 | File name `reports/verify-<UTC yyyy-mm-ddThh-mm>.json` (Go layout `2006-01-02T15-04`), from `CreatedAt` converted to UTC. Two reports in one minute get `-2` … `-99`; nothing is ever overwritten. | 06-contracts.md §2; PRD §7 (`reports/verify-2026-11-27T10-04.json`) |
| D12 | The repository returns raw store and decode errors (as `project_repository.go:36-57` does) and only one typed error of its own: `ErrUnsupportedReportVersion`. Services (S54, S50) wrap the rest in `ErrReportNotFound`, `ErrSavingReport`, `ErrLoadingReport` and log. | `internal/repositories/project_repository.go:1-5, 44-57`; `.claude/skills/migration/SKILL.md` step 3 |
| D13 | Name matching uses `path.Base` of each listed name, so it works whether `ListFiles` returns `verify-x.json` or `reports/verify-x.json`. | 06-contracts.md §5 S02 (`ListFiles` returns "relative paths"); findings.md F15 |
| D14 | A corrupt newest report is an error, not a reason to show an older one: an older report would claim a state the project is no longer in. | 05-architecture.md §8.1 (fail closed) |
| D15 | `judge_fell_back` on the report is the report-level form of the `fell_back` flag. | decisions.md D03 |
| D16 | The aggregation functions are plain package functions in `services` (no struct, no logging), because they decide nothing that needs a dependency. | 06-contracts.md §5 S21 (`func AggregateVerdict` in services) |

## 4. Contracts

### 4.1 Models (`internal/models/verify_report.go`, `internal/models/traceability.go`)
```go
package models

// CurrentVerifyReportSchemaVersion is the report format this code writes and reads.
const CurrentVerifyReportSchemaVersion = 1

// CheckStatus is the result of one check, node, edge, criterion or layer.
type CheckStatus string

const (
	CheckStatusPass       CheckStatus = "pass"
	CheckStatusFail       CheckStatus = "fail"
	CheckStatusWarn       CheckStatus = "warn"
	CheckStatusErrorInfra CheckStatus = "error_infra" // the check could not run (infra); never pass, never fail
	CheckStatusUnknown    CheckStatus = "unknown"     // no evidence; never pass
	CheckStatusSkipped    CheckStatus = "skipped"     // not run on purpose
)

// Report verdicts.
const (
	VerdictPass             = "pass"
	VerdictPassWithWarnings = "pass_with_warnings"
	VerdictFail             = "fail"
	VerdictBlocked          = "blocked" // a mandatory layer is unknown, missing or skipped
	VerdictError            = "error"   // a mandatory layer hit an infra error; retry
)

// Verification ladder layer ids (PRD §10).
const (
	LayerL0 = "L0"
	LayerL1 = "L1"
	LayerL2 = "L2"
	LayerL3 = "L3"
	LayerL4 = "L4"
	LayerL5 = "L5"
)

// VerifyReport is one saved run of `forge verify` (PRD §10.6).
type VerifyReport struct {
	SchemaVersion   int                    `json:"schema_version"`
	Workflow        string                 `json:"workflow"`
	SpecHash        string                 `json:"spec_hash"`
	Verdict         string                 `json:"verdict"`
	MandatoryLayers []string               `json:"mandatory_layers,omitempty"`
	Layers          map[string]LayerResult `json:"layers"`
	Cost            ReportCost             `json:"cost"`
	CreatedAt       time.Time              `json:"created_at"`
	JudgeFellBack   bool                   `json:"judge_fell_back"`
}

// ReportCost is what the build cost and what one month of runs is expected to cost, in US dollars.
type ReportCost struct {
	BuildUSD             float64 `json:"build_usd"`
	ProjectedRunUSDMonth float64 `json:"projected_run_usd_month"`
}

// LayerResult is the result of one ladder layer. Only the fields the layer uses are set.
type LayerResult struct {
	Status              CheckStatus       `json:"status"`
	Rules               int               `json:"rules,omitempty"`      // L0: lint rules run
	Nodes               []NodeResult      `json:"nodes,omitempty"`      // L1
	Edges               []EdgeResult      `json:"edges,omitempty"`      // L2
	Simulation          *SimulationResult `json:"simulation,omitempty"` // L3
	Criteria            []CriterionResult `json:"criteria,omitempty"`   // L4
	Notes               []string          `json:"notes,omitempty"`
	JudgeHumanAgreement *float64          `json:"judge_human_agreement,omitempty"` // L4
}

// NodeResult is the L1 result of one workflow node. Metric values are text ("0.92", "9/9", "true").
type NodeResult struct {
	ID       string            `json:"id"`
	Kind     string            `json:"kind"`
	Status   CheckStatus       `json:"status"`
	Metrics  map[string]string `json:"metrics,omitempty"`
	Failures []CheckFailure    `json:"failures,omitempty"`
}

// EdgeResult is the L2 result of one edge between two nodes.
type EdgeResult struct {
	From     string         `json:"from"`
	To       string         `json:"to"`
	Status   CheckStatus    `json:"status"`
	Failures []CheckFailure `json:"failures,omitempty"`
}

// SimulationResult is the L3 summary of one simulation run. Ledger values are text.
type SimulationResult struct {
	RunID    string            `json:"run_id,omitempty"`
	Window   string            `json:"sim_window"`
	Ledger   map[string]string `json:"ledger,omitempty"`
	Failures []CheckFailure    `json:"failures,omitempty"`
}

// CriterionResult is the L4 status of one success criterion (SC1…).
type CriterionResult struct {
	ID     string      `json:"id"`
	Status CheckStatus `json:"status"`
	Note   string      `json:"note,omitempty"`
}

// CheckFailure is one failed assertion, with the node it belongs to when there is one.
type CheckFailure struct {
	Assertion string `json:"assertion"`
	Message   string `json:"message"`
	NodeID    string `json:"node_id,omitempty"`
}
```
```go
// internal/models/traceability.go
package models

// CurrentTraceabilitySchemaVersion is the traceability.json format this code writes and reads.
const CurrentTraceabilitySchemaVersion = 1

// Kinds of evidence a criterion can point at.
const (
	CoverKindTest  = "test"
	CoverKindJudge = "judge"
	CoverKindNode  = "node" // the node exists; not evidence that the criterion is met
)

// TraceabilityMatrix maps every success criterion to the tests and judges covering it (PRD §10.4).
type TraceabilityMatrix struct {
	SchemaVersion int               `json:"schema_version"`
	Criteria      []TracedCriterion `json:"criteria"`
}

// TracedCriterion is one success criterion with its evidence and its status.
type TracedCriterion struct {
	ID     string      `json:"id"`
	Text   string      `json:"text"`
	Covers []CoverRef  `json:"covers"`
	Status CheckStatus `json:"status"`
}

// CoverRef points at one test, judge or node that covers a criterion.
type CoverRef struct {
	Kind   string      `json:"kind"`
	ID     string      `json:"id"`
	Status CheckStatus `json:"status"`
}
```

### 4.2 Canonical report (`testutil.CanonicalVerifyReportJSON`)
The PRD §10.6 example in the stored shape: `schema_version`, statuses on every layer, nested `metrics`,
L3 under `simulation`, and `3.10` written as `3.1` (Go's float encoding). These are the exact bytes of
`json.MarshalIndent(testutil.NewTestVerifyReport(), "", "  ")`, and the file the repository writes for it
is `reports/verify-2026-11-28T09-00.json` (`CreatedAt` = `testutil.FixedTime`).
```json
{
  "schema_version": 1,
  "workflow": "x-scheduled-posts",
  "spec_hash": "9f2c",
  "verdict": "pass_with_warnings",
  "mandatory_layers": [
    "L0",
    "L1",
    "L3",
    "L4"
  ],
  "layers": {
    "L0": {
      "status": "pass",
      "rules": 14
    },
    "L1": {
      "status": "pass",
      "nodes": [
        {
          "id": "draft",
          "kind": "llm",
          "status": "pass",
          "metrics": {
            "consistency_k5": "0.86",
            "rubric_pass": "0.92",
            "schema_valid": "1.0"
          }
        },
        {
          "id": "guard",
          "kind": "check",
          "status": "pass",
          "metrics": {
            "mutants_killed": "9/9"
          }
        },
        {
          "id": "publish",
          "kind": "action",
          "status": "pass",
          "metrics": {
            "error_paths": "6/6",
            "idempotent": "true"
          }
        }
      ]
    },
    "L3": {
      "status": "pass",
      "simulation": {
        "sim_window": "7d",
        "ledger": {
          "duplicates": "0",
          "failures_notified": "2/2",
          "posts": "15"
        }
      }
    },
    "L4": {
      "status": "warn",
      "criteria": [
        {
          "id": "SC1",
          "status": "pass"
        },
        {
          "id": "SC3",
          "status": "warn",
          "note": "2/12 drafts below voice rubric"
        }
      ],
      "judge_human_agreement": 0.88
    }
  },
  "cost": {
    "build_usd": 1.42,
    "projected_run_usd_month": 3.1
  },
  "created_at": "2026-11-28T09:00:00Z",
  "judge_fell_back": false
}
```
`spec_hash` is bare lowercase hex, never with a `sha256:` prefix: S54 stores S05's `SpecHash` (64 hex characters, S05 R16);
the fixture keeps the PRD's short `9f2c` so the example stays readable.
`AggregateVerdict(report.Layers, report.MandatoryLayers)` on this report returns `pass_with_warnings`
(L4 is `warn`), which is the stored verdict.

`testutil.PRDVerifyReportExampleJSON` is the PRD §10.6 text exactly as printed (flattened metrics, no
`schema_version`, `"9f2c…"`, `3.10`). It decodes as R03 says; the repository would refuse it with
`ErrUnsupportedReportVersion` because its version is 0 (E11).

### 4.3 Aggregation (`internal/services/verdict_aggregation.go`)
```go
package services

// NormalizeCheckStatus returns the status when Forge knows it, else unknown.
func NormalizeCheckStatus(status models.CheckStatus) models.CheckStatus
// CombineCheckStatuses returns the strongest status: fail > error_infra > unknown > warn > pass; skipped is ignored.
func CombineCheckStatuses(statuses []models.CheckStatus) models.CheckStatus
// EffectiveLayerStatus combines a layer's own status with its nodes, edges and criteria.
func EffectiveLayerStatus(layer models.LayerResult) models.CheckStatus
// AggregateCriterionStatus is the status of one criterion from its test and judge covers.
func AggregateCriterionStatus(criterion models.TracedCriterion) models.CheckStatus
// AggregateVerdict turns layer results into the report verdict, failing closed.
func AggregateVerdict(layers map[string]models.LayerResult, mandatoryLayers []string) string
```

Decision table for `AggregateVerdict` (first matching row wins; "mandatory" = names in `mandatoryLayers`,
trimmed, blanks dropped, repeats counted once; "optional" = every other key in `layers`; a mandatory name
not in `layers` counts as `unknown`):

| # | condition | verdict |
|---|---|---|
| 1 | no mandatory name | `blocked` |
| 2 | any layer (mandatory or optional) has effective status `fail` | `fail` |
| 3 | any mandatory layer is `error_infra` | `error` |
| 4 | any mandatory layer is `unknown` or `skipped` (or missing) | `blocked` |
| 5 | any mandatory layer is `warn`, or any optional layer is `warn`, `unknown` or `error_infra` | `pass_with_warnings` |
| 6 | otherwise (every mandatory layer `pass`, optional layers `pass` or `skipped`) | `pass` |

### 4.4 Repository (`internal/repositories/report_repository.go`)
```go
package repositories

const (
	reportsDirectory      = "reports"
	reportFilePrefix      = "verify-"
	reportFileExtension   = ".json"
	reportTimestampLayout = "2006-01-02T15-04" // UTC, minute precision (06-contracts.md §2)
	maxReportsPerMinute   = 99
)

// ReportRepository saves verification reports and finds them again.
type ReportRepository interface {
	SaveReport(report *models.VerifyReport) (path string, err error)
	FindLatestReport() (*models.VerifyReport, error)
	FindReport(relativePath string) (*models.VerifyReport, error)
}

// NewReportRepository creates a ReportRepository on the FORGE_DIR file store.
func NewReportRepository(fileStore storage.FileStore) ReportRepository
```
Paths are relative to the FileStore root (`FORGE_DIR`, 06-contracts.md §2). Names the repository
recognises, and how they sort:

| file in `reports/` | recognised | sort key |
|---|---|---|
| `verify-2026-11-28T09-00.json` | yes | (2026-11-28 09:00, 1) |
| `verify-2026-11-28T09-00-2.json` | yes | (2026-11-28 09:00, 2) |
| `verify-2026-11-28T09-00-1.json`, `…-0.json`, `…-100.json`, `…-x.json` | no | — |
| `verify-2026-13-40T09-00.json` (bad stamp) | no | — |
| `verify-2026-11-28T09-00.html`, `blocked-2026-11-28T09-00.json`, `.verify-….tmp` | no | — |

### 4.5 Errors (`internal/apperrors/report_errors.go`)
| error | fields | exit | error code | message |
|---|---|---|---|---|
| `ErrReportNotFound` | `Directory string` | 3 | `report_not_found` | `no verification report found in %s (run forge verify first)` |
| `ErrSavingReport` | `Err error` (Unwrap) | 1 | `report_save_failed` | `could not save the verification report: %v` |
| `ErrLoadingReport` | `Path string; Err error` (Unwrap) | 1 | `report_load_failed` | `could not load the verification report %s: %v` |
| `ErrUnsupportedReportVersion` | `Path string; Found, Supported int` | 1 | `report_version_unsupported` | `verification report %s has schema_version %d; this forge reads version %d` |

Each has `NewErrXxx(…) error` with the fields in table order; shape copies `internal/apperrors/project_errors.go`.

### 4.6 Test fixtures (`internal/testutil/report_fakes.go`)
```go
package testutil

// CanonicalVerifyReportJSON is the exact stored form of NewTestVerifyReport (§4.2).
const CanonicalVerifyReportJSON = canonicalVerifyReportText // a raw string literal holding the 82 lines of §4.2
// PRDVerifyReportExampleJSON is the PRD §10.6 example text as printed.
const PRDVerifyReportExampleJSON = prdVerifyReportText // a raw string literal holding PRD §10.6 lines 652-665 as printed
// NewTestVerifyReport returns the canonical x-scheduled-posts report, created at FixedTime.
func NewTestVerifyReport() *models.VerifyReport
// NewTestLayers returns one layer per entry with only Status set, for verdict tests.
func NewTestLayers(statuses map[string]models.CheckStatus) map[string]models.LayerResult
// NewTestTraceabilityMatrix returns SC1 (test pass + judge pass), SC2 (node only), SC3 (judge warn).
func NewTestTraceabilityMatrix() *models.TraceabilityMatrix
```

### 4.7 Commands
None. `forge verify` (S54) and `forge report` (S50) use these pieces.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/verify_report.go | new | model | statuses, verdicts, layer ids, report structs (§4.1) | internal/models/project_state.go |
| 2 | internal/models/traceability.go | new | model | matrix, criterion, cover (§4.1) | internal/models/project_state.go |
| 3 | internal/apperrors/report_errors.go | new | errors | four errors (§4.5) | internal/apperrors/project_errors.go |
| 4 | internal/testutil/report_fakes.go | new | test helper | fixtures (§4.6) | internal/testutil/testutil.go |
| 5 | internal/services/verdict_aggregation.go | new | service | five pure functions (§4.3) | internal/services/project_service_guards.go (small early-return functions) |
| 6 | internal/repositories/report_repository.go | new | repository | save with free name, list + pick latest, find, version check (§4.4) | internal/repositories/project_repository.go |
| 7 | internal/services/verdict_aggregation_test.go, internal/repositories/report_repository_test.go | new | tests | §7 | internal/services/project_service_test.go, internal/repositories/project_repository_test.go |
| 8 | docs/features/002-forge-v1/built/S21-verification-report-model.md | new | docs | what was built, tests, checks run | docs/features/001-project-init/ |

Helper split so each function is ≤ 40 lines and ≤ 2 nesting levels: `reportFileName(stamp, number)`,
`parseReportFileName(base) (stamp time.Time, number int, ok bool)`, `findFreeReportPath(stamp)`,
`decodeReport(path, data)`; `collectLayerStatuses(layers, mandatory)` and `hasStatus(statuses, wanted…)`
in the aggregation file.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | Layer status `""`, `PASS`, `ok`, ` pass` | normalised to `unknown`; mandatory → `blocked` |
| E02 | Mandatory `L2` absent from the map (PRD example has no L2) | counts as `unknown` → `blocked` |
| E03 | Mandatory list empty, `[" "]`, `["L0","L0"]`, `["L9"]` | `blocked`, `blocked`, L0 counted once, `L9` missing → `blocked` |
| E04 | One layer `fail` and one mandatory `error_infra` | `fail` (row 2 before row 3) |
| E05 | Every layer `skipped` | mandatory skipped → `blocked` |
| E06 | Optional layer `error_infra`, mandatory all `pass` | `pass_with_warnings` |
| E07 | Optional layer `skipped`, mandatory all `pass` | `pass` |
| E08 | Layer `pass` with a node `fail` | effective `fail` → verdict `fail` |
| E09 | Layer `pass` with a criterion `warn` | effective `warn` |
| E10 | Criterion with only `node` covers, or no covers | `unknown` |
| E11 | Report with `schema_version` 0 (PRD text) or 2 (newer Forge) | `ErrUnsupportedReportVersion`, exit 1 |
| E12 | Two saves in the same minute | second path `reports/verify-2026-11-28T09-00-2.json`; first file unchanged |
| E13 | 99 files already in that minute | `fs.ErrExist`, nothing written |
| E14 | `CreatedAt` in `Europe/Berlin` 10:00 | file name uses UTC `09-00` |
| E15 | Zero `CreatedAt` | saved as `verify-0001-01-01T00-00.json` (§9 Q03) |
| E16 | `reports/` holds `.html`, `blocked-*.json`, bad stamps | ignored by `FindLatestReport` |
| E17 | `ListFiles` returns `reports/verify-…` paths instead of base names | same result (D13) |
| E18 | Newest report corrupt, older ones fine | decode error; no fallback (D14) |
| E19 | `reports/` missing | `FindLatestReport` → `fs.ErrNotExist` |
| E20 | Disk full on save (`testutil.FailingFileStore`) | `testutil.ErrDiskFull` returned unchanged |
| E21 | nil report | `fs.ErrInvalid`, nothing written |
| E22 | Float `3.10` | stored as `3.1` |
| E23 | Input map changed by the caller after the call / map order differs | result is the same; aggregation never writes to its input |

## 7. Test plan (TDD order)
Repository tests use `storage.NewMemoryFileStore()` and `testutil.FixedTime`; verdict tests are table-driven.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02 | unit | TestCanonicalVerifyReportRoundTripsByteForByte | internal/repositories/report_repository_test.go | decode + `MarshalIndent` of `CanonicalVerifyReportJSON` gives the same bytes; equals `NewTestVerifyReport()` encoded |
| T02 | R03 | unit | TestPRDVerifyReportExampleDecodes | internal/repositories/report_repository_test.go | every value listed in R03; L1/L3 status empty |
| T03 | R04 | unit | TestTraceabilityMatrixRoundTrips | internal/repositories/report_repository_test.go | `NewTestTraceabilityMatrix()` encode/decode equal; tags `schema_version`, `covers`, `kind` |
| T04 | R05 | unit | TestNormalizeCheckStatusTurnsUnknownTextIntoUnknown | internal/services/verdict_aggregation_test.go | six known kept; E01 texts → `unknown` |
| T05 | R06 | unit | TestCombineCheckStatusesPicksTheStrongestStatus | internal/services/verdict_aggregation_test.go | each precedence pair; skipped ignored; empty and all-skipped → `unknown` |
| T06 | R07 | unit | TestEffectiveLayerStatusIncludesNodesEdgesAndCriteria | internal/services/verdict_aggregation_test.go | E08, E09; no status → `unknown`; skipped stays skipped |
| T07 | R08 | unit | TestAggregateCriterionStatusNeedsTestOrJudgeEvidence | internal/services/verdict_aggregation_test.go | E10; test pass + judge warn → `warn`; judge `error_infra` → `error_infra` |
| T08 | R09 | unit | TestAggregateVerdictWithoutMandatoryLayersIsBlocked | internal/services/verdict_aggregation_test.go | E03 empty and blank list |
| T09 | R10 | unit | TestAggregateVerdictFailsWhenAnyLayerFails | internal/services/verdict_aggregation_test.go | mandatory fail, optional fail, E04 |
| T10 | R11 | unit | TestAggregateVerdictWithMandatoryInfraErrorIsError | internal/services/verdict_aggregation_test.go | `error`, never `fail` or a pass verdict |
| T11 | R12 | unit | TestAggregateVerdictWithMandatoryUnknownIsBlocked | internal/services/verdict_aggregation_test.go | unknown, missing (E02), skipped (E05), unrecognised text, `L9` |
| T12 | R13 | unit | TestAggregateVerdictPassesOnlyWhenEveryMandatoryLayerPasses | internal/services/verdict_aggregation_test.go | rows 5–6 of §4.3; E06, E07; canonical report → `pass_with_warnings` |
| T13 | R14 | unit | TestAggregateVerdictIsPureAndOrderIndependent | internal/services/verdict_aggregation_test.go | E23: same verdict over 20 runs and reversed mandatory order; deep copy of input unchanged |
| T14 | R15 | unit | TestSaveReportWritesTheCanonicalFileUnderAUTCName | internal/repositories/report_repository_test.go | path, bytes = `CanonicalVerifyReportJSON`; E14 |
| T15 | R16 | unit | TestSaveReportInTheSameMinuteUsesTheNextFreeName | internal/repositories/report_repository_test.go | E12, E13 |
| T16 | R17 | unit | TestSaveReportRejectsNilAndReturnsStoreErrors | internal/repositories/report_repository_test.go | E21 `fs.ErrInvalid`; E20 `errors.Is(err, testutil.ErrDiskFull)` |
| T17 | R18 | unit | TestFindLatestReportPicksTheNewestReportName | internal/repositories/report_repository_test.go | stamps across days, `-2` beats none, E16 ignored names, E17 via a tiny `prefixedListFileStore` fake in the test file |
| T18 | R19 | unit | TestFindLatestReportWithoutReportsReturnsNotExist | internal/repositories/report_repository_test.go | E19 and only-ignored names → `errors.Is(err, fs.ErrNotExist)`; `testutil.FailingFileStore` → `errors.Is(err, testutil.ErrDiskFull)` |
| T19 | R19 | unit | TestFindLatestReportWithCorruptNewestReportReturnsDecodeError | internal/repositories/report_repository_test.go | E18; no fallback |
| T20 | R20 | unit | TestFindReportReadsOneReportByPath | internal/repositories/report_repository_test.go | found; missing → `fs.ErrNotExist`; bad JSON → decode error |
| T21 | R21 | unit | TestLoadingAReportWithUnsupportedSchemaVersionFails | internal/repositories/report_repository_test.go | E11 for 0 and 2; fields of the error |
| T22 | R22 | unit | TestReportErrorsReportTheirExitAndErrorCodes | internal/repositories/report_repository_test.go | table: `apperrors.ExitCodeFor`, `ErrorCode()`, message, `errors.Unwrap` |
| T23 | R23 | unit | TestReportFixturesMatchTheCanonicalText | internal/repositories/report_repository_test.go | `NewTestVerifyReport` encodes to `CanonicalVerifyReportJSON`; `NewTestLayers` sets only Status |
| T24 | R15, R18 | e2e (handed to wire-wave-7) | TestVerifyWritesAReportThatDecodes | tests/e2e/wave_07_e2e_test.go | the first command that saves a report is `forge verify` (S54, wave 7, wired by S61): the real binary leaves exactly one `.forge/reports/verify-<UTC yyyy-mm-ddThh-mm>.json` that decodes as `VerifyReport` with `schema_version` 1 and a verdict from §4.3; a second run in the same minute adds `-2` |

## 8. Out of scope
- Running any layer, choosing the mandatory set, thresholds, and setting `Verdict`/`SchemaVersion` before saving: S54.
- Building the traceability matrix and `traceability.json` load/save: S47 (`traceability_repository`).
- Rendering HTML: S50. Blocked reports `reports/blocked-*.json`: S62. Linking a report to a version: S56.
- Service-level wrapping and logging (`ErrReportNotFound`, `ErrSavingReport`, `ErrLoadingReport`): the calling service (S54, S50).
- Deleting or rotating old reports.
- Wiring: nothing to register; wire-wave-3 (S28) adds nothing for S21. The wiring spec that wires S54 (wire-wave-7, S61) builds `repositories.NewReportRepository(<FORGE_DIR FileStore>)` and adds T24.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | On disk, should metrics be flattened into the node as in the PRD §10.6 text, or nested? | Nested `metrics` map of strings (D09); the PRD text still decodes (R03) but loses flattened metrics. |
| Q02 | Should an optional layer that is `unknown` or `error_infra` downgrade a pass? | Yes, to `pass_with_warnings`, never a clean `pass` (D06). |
| Q03 | What if `CreatedAt` is zero? | Saved under the zero stamp (E15); S54 always sets it from its clock. The repository makes no decisions. |
| Q04 | Should `SaveReport` refuse a report whose `schema_version` is not current? | No; repositories do not validate (`project_repository.go:1-5`). S54 sets `CurrentVerifyReportSchemaVersion`; a wrong one is caught on load (R21). |
| Q05 | Is `blocked` right for an empty mandatory list, or should it be `error`? | `blocked` (D07): a human must choose what to verify. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/models/... ./internal/services/... ./internal/repositories/... ./internal/testutil/...
go test -run 'Verdict|CheckStatus|Criterion|Layer|Report|Traceability' ./internal/services/... ./internal/repositories/...
make verify
```
No TypeScript or Python work, so `make test-sidecars` / `make test-runtime` are not needed for this spec.

## 11. Research notes
- `error_infra` is a separate class that blocks a verdict rather than lowering a score: `.work/S21/research.md` #1.
- Unrecognised statuses become `unknown`; a mandatory unknown blocks: `.work/S21/research.md` #2.
- An infra-blocked mandatory part means no pass headline: `.work/S21/research.md` #3.
