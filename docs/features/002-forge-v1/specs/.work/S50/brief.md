# S50 brief · html-report

## Task row (08-workflow.md)
| S50 | html-report | REQ-F10 | depends on S21 | wave 6 | standard | Owns: `int/services/report_render_service*`, `int/assets/report/**`, `int/assets/report_assets.go`, `int/cli/report_command*` (+ `docs/features/002-forge-v1/built/S50-html-report.md`) |

## Requirement card
- REQ-F10 · PRD §10.6 · Readable HTML verification report · Self-contained HTML from report JSON · Golden HTML test; escaping test.

## Contracts I own or depend on (06-contracts.md)
- §1 `forge report [--file report.json] [--out file.html]` · owner S50 · no gate.
- §2 `reports/verify-<UTC yyyy-mm-ddThh-mm>.json` JSON VerifyReport (S21 repo, S54 writes; S50 reads). `reports/verify-<…>.html` HTML, owner S50.
- §3 exit codes 0,1,2,3 used.
- §5 S21: `VerifyReport{SchemaVersion, Workflow, SpecHash, Verdict(pass|pass_with_warnings|fail|blocked|error), Layers map[string]LayerResult ("L0".."L5"), Cost ReportCost, CreatedAt, JudgeFellBack}`;
  `LayerResult{Status, Rules, Nodes, Edges, Simulation *SimulationResult, Criteria []CriterionResult, Notes, JudgeHumanAgreement *float64}`;
  `NodeResult{ID, Kind, Status, Metrics map[string]string, Failures []CheckFailure}`; `CheckFailure{Assertion, Message, NodeID}`;
  `CheckStatus` pass fail warn error_infra unknown skipped; `ReportRepository{SaveReport, FindLatestReport}`.
- §5 later services: `ReportRenderService · RenderHTML(report) ([]byte, error)`.
- §5 S13: `RedactText(text string, scanner SecretScanner) string` (redaction of reports).
- §5 S02: FileStore gains AppendFile/ListFiles/DeleteFile; App gains ProjectFileStore (root FORGE_PROJECT_DIR); `runCommandForTest`.

## Architecture rows
- 05 §1: HTML report is an interface of the Forge layer (S50).
- 05 §3: no edits to app.go/root_command.go/cli_test.go/e2e; command constructor takes service interfaces; wiring next wave (S53).
- 05 §5: judge fallback → `fell_back: true`, which the report shows.
- 05 §7: Forge output lives in `.forge/`; project files in second store rooted at FORGE_PROJECT_DIR.
- 05 §8.1 fail closed (unknown ≠ pass); §8.3 secrets redacted from reports.

## Answers / decisions
- Q03 / D03: fell_back=true recorded in every result and report.
- D04/D05: parallel safety and command constructors.
