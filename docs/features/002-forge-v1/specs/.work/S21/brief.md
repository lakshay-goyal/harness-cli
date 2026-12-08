# S21 brief · verification-report-model

## Task row (08-workflow.md)
| S21 | verification-report-model | REQ-C12, REQ-F08 | S02 | 3 | deep | `int/models/{verify_report,traceability}.go`, `int/services/verdict_aggregation*`, `int/repositories/report_repository*`, `int/apperrors/report_errors.go`, `int/testutil/report_fakes.go` |

Plus `docs/features/002-forge-v1/built/S21-verification-report-model.md`.

## Requirement cards (02-requirements.md)
- REQ-C12 · PRD §10.6, §10.5 · One verification report model, fail closed: pass / fail / warn / error(infra) / unknown · Report + traceability models and verdict aggregation · S21
- REQ-F08 · PRD §10.4 · L4: traceability matrix, holistic judge, user acceptance sample · Matrix (unknown ≠ pass) · fail-closed matrix tests · S21, S47, S48, S49, S54

## Task notes from the orchestrator
VerifyReport, LayerResult, NodeResult, CheckStatus (pass|fail|warn|error_infra|unknown|skipped), TraceabilityMatrix models (the PRD §10.6
example must round-trip), AggregateVerdict that is fail-closed (unknown or error_infra on a mandatory layer is never pass; error_infra never
counts as fail either — it means retry/blocked), ReportRepository writing reports/verify-<UTC>.json and finding the latest.

## Contracts I own or depend on (06-contracts.md)
- §2: `reports/verify-<UTC yyyy-mm-ddThh-mm>.json` · JSON `VerifyReport` · owner S21 (repo), S54 · readers S50, S56, S62.
  `reports/verify-<…>.html` (S50) and `reports/blocked-<…>.json` (S62) share the folder. `traceability.json` · S47 writes · S48, S54 read.
- §3: exit codes 1 internal, 3 not found (added by S02).
- §5 S21:
  ```go
  type CheckStatus string // pass fail warn error_infra unknown skipped
  type VerifyReport struct { SchemaVersion int; Workflow, SpecHash, Verdict /*pass|pass_with_warnings|fail|blocked|error*/ string
      Layers map[string]LayerResult /*"L0".."L5"*/; Cost ReportCost; CreatedAt time.Time; JudgeFellBack bool }
  type LayerResult struct { Status CheckStatus; Rules int; Nodes []NodeResult; Edges []EdgeResult; Simulation *SimulationResult; Criteria []CriterionResult; Notes []string; JudgeHumanAgreement *float64 }
  type NodeResult struct { ID, Kind string; Status CheckStatus; Metrics map[string]string; Failures []CheckFailure }
  type CheckFailure struct { Assertion, Message, NodeID string }
  type TraceabilityMatrix struct { Criteria []TracedCriterion }  // TracedCriterion{ ID, Text string; Covers []CoverRef; Status CheckStatus }
  func AggregateVerdict(layers map[string]models.LayerResult, mandatoryLayers []string) string // services
  type ReportRepository interface { SaveReport(*models.VerifyReport) (path string, err error); FindLatestReport() (*models.VerifyReport, error) }
  ```
- §5 S02: FileStore gains `ListFiles(relativeDirectory) ([]string, error)` (sorted relative paths, files only, non-recursive; missing dir → empty).
- Users of S21 (later waves): S40/S41 (`NodeResult`), S42/S43/S44/S48 (`LayerResult`), S47 (matrix), S50 (render), S54 (verdict, save), S56 (link report), S62, S66.

## Decisions and answers that touch this spec
- decisions.md D03: judge fallback is recorded as `fell_back=true` in every result and report → `VerifyReport.JudgeFellBack`.
- 05-architecture.md §7: every stored format has `schema_version`; JSON writes are atomic `WriteFile`.
- 05-architecture.md §8.1: fail closed; unknown ≠ pass; an infra error is `error_infra`, never pass or fail.
- 03-answers.json: Q01–Q03 do not touch reports beyond D03.
