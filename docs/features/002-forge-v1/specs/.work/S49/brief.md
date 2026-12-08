# S49 brief · acceptance-sample

## Task row (08-workflow.md:72)
| S49 | acceptance-sample | REQ-F08 | depends on S19, S21, S35, S40 | wave 6 | standard | Owns: `int/services/{acceptance_service,acceptance_sample_selector}*`, `int/models/acceptance.go`, `int/repositories/acceptance_repository*`, `int/cli/accept_command*`, `int/apperrors/acceptance_errors.go` (+ `docs/features/002-forge-v1/built/S49-acceptance-sample.md`) |

## Requirement card
- REQ-F08 · PRD §10.4 · L4: traceability matrix, holistic judge, user acceptance sample · "acceptance prompt → labels" · label persistence tests.
- PRD §10.4 (00-prd.md:638-639): show 5–10 representative outputs and 2 edge cases from the simulation; thumbs-up/down with a reason becomes labeled data that calibrates the judge and extends the eval set.
- PRD §8 phase 5 (00-prd.md:409-444): "On Tue 13:00 it would post: …"; gate "User accepts the sample"; ✖ ("off-voice") becomes a labeled example.

## Contracts (06-contracts.md)
- §1 :19 `forge accept [--answers file]` · S49 · gate `simulation_accepted`.
- §2 :73 `sim/<run-id>/ledger.jsonl · transcript.jsonl · summary.json` (S35 writes) readers S48, S49. :74 `acceptance/labels.jsonl` JSONL `AcceptanceLabel` · S49 · readers S40, S48.
- §2 reports/verify-*.json (S21 repo) — read for the default run id (L3 Simulation.RunID).
- §5 S03: PhaseSimulate, GateSimulationAccepted, PhaseService{CurrentState, StartPhase, RecordGate, CompletePhase, BlockPhase, AppendAudit}.
- §5 S19: Question/Answer/Prompter; cli.NewTerminalPrompter, adapters.NewAnswerFilePrompter.
- §5 S21: VerifyReport, LayerResult.Simulation *SimulationResult{RunID…}, ReportRepository.FindLatestReport.
- §5 S13: RedactText(text, scanner), NewSecretScanner.
- §5 later: `AcceptanceService · CollectAcceptance(ctx, simulationRunID, prompter) (models.AcceptanceResult, error)`.
- §8 run ids `run-<UTC yyyymmddThhmmss>-<6 hex>`.
- S35 §4.5 transcript, §4.6 summary; S27 §4.1 LedgerEntry (run_id = fire run id).
- S40: EvalCase (source enum closed: claim|intent|user_example|adversarial; unknown source rejected R07); S40 §8 says acceptance labels → eval set is not S40's.

## Architecture / safety
- 05 §3 parallel safety (no app.go/root_command.go); command constructor takes service interfaces; wiring next wave.
- 05 §8.1 fail closed; §8.2 untrusted text is data; §8.3 secrets redacted; JSONL appended (05:117).
- 03-answers / decisions.md: nothing specific to acceptance (grep found none) → open questions.
