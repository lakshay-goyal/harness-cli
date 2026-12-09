# S54 built: Verify ladder

`forge verify` runs the verification ladder bottom-up (L0 lint → L1 node tests and evals → L2 edge tests →
L3 simulation → L4 holistic judge and traceability), saves one report, writes its HTML page, and on a passing
full run approves the `verify_thresholds` gate. It also adds the production `AgentTrajectorySource` that reads
recorded agent eval runs from `events.jsonl`, and the `AgentEvalRunner` port that S58's runner fills.

## What was built
- Command `forge verify [--layer L0..L4] [--node <id>] [--k <n>] [--full] [--json]`. Not registered yet:
  wire-wave-7 (S61) builds the service and registers `newVerifyCommand(verifyService)`.
- `VerifyService` with `RunVerification` (the feature function) and `Verify` (returns only the report).
  `NewVerifyService(VerifyDependencies)` returns `ErrVerifyMisconfigured` naming the first nil dependency;
  only `HTMLWriter` and `AgentEvalRunner` may be nil.
- Pure ladder rules: `DecideFastPath`, `HasDataEdges`, `MandatoryVerifyLayers`, `LadderMayContinue`,
  `ParseVerifyMetricValue`, `CheckNodeThresholds`, `MergeNodeResults`, `LayerResultFromError`, `VerdictError`,
  plus the `VerifyNote*` and `VerifyAssertion*` constants.
- `NewEventLogTrajectorySource(eventRepository, specService)`, `AgentEvalRunID`, `AgentEvalRunner`,
  `OutcomeCheckEventType`, `OutcomeCheckEventData`.
- Seven typed errors: `ErrVerificationFailed` (6), `ErrVerificationBlocked` (7), `ErrVerificationInfrastructure` (9),
  `ErrVerificationCancelled` (10), `ErrVerifyInputMissing` (3), `ErrVerifyMisconfigured` (1), `ErrWritingVerifyHTML` (1).

## Files by layer
| layer | file | what |
|---|---|---|
| errors | `internal/apperrors/verify_errors.go` | the seven errors of §4.5 |
| request | `internal/requests/verify_request.go` | `VerifyRequest`, `Validate`, `EffectiveTopLayer`, `IsFullRun`, `MaxVerifySamples` |
| service | `internal/services/verify_service.go` | interface, outcome, HTML port, dependencies, constructor, `RunVerification` and below it one step per layer (`runLintLayer` … `runIntentLayer`), scoped carry-over, agent eval runs, report build, save and gate |
| service | `internal/services/verify_service_guards.go` | dependency check, node-exists check, "may this layer run / does it stop the ladder" checks |
| service | `internal/services/verify_thresholds.go` | the pure ladder rules listed above (shared with later specs, e.g. S62, S75) |
| service | `internal/services/verify_ladder_trajectory_source.go` | event-log trajectory source and the `AgentEvalRunner` port |
| dto | `internal/dtos/verify_dto.go` | `VerifyReportDTO`, `VerifyLayerDTO`, `VerifyProblemDTO` |
| mapper | `internal/mappers/verify_mapper.go` | `ToVerifyReportDTO` |
| command | `internal/cli/verify_command.go` | flags, request, one service call, text or JSON output |
| model (outside Owns) | `internal/models/verify_report.go` | one additive field `LayerResult.Failures` (`omitempty`); S50's HTML page does not show it yet (follow-up for S50/S61) |

Spec §5 also lists `verify_ladder.go`. D39 puts a feature's service code in one service file plus its guards
file, so the per-layer steps live below `RunVerification` in `verify_service.go`. Every §4 name and signature
is unchanged.

## Rules
- **Run kinds.** A full run is no `--node` and top layer L4 (scoped runs count as full). Only a full run calls
  `StartPhase(verify)`, takes the fast path, reads the build cost and moves the phase. A partial run saves a
  report (verdict over the layers it ran) with the note `partial run: up to <layer>` or `partial run: node <id>`.
- **Order and stop.** L0, L1, L2, L3, L4, up to the top layer. When a mandatory layer is not `pass`/`warn`, no
  higher layer runs and it gets the note `not run: <layer> is <status>`.
- **L0.** `LintSpec("spec.yaml")`: fail on `ErrLintFailed` (one failure per error finding, at most 20, note
  `20 of N lint errors shown`), warn with warnings only, else pass.
- **Fast path.** Full run, no `--full`, L0 passed or warned, and F1–F4 hold (no write/external_write effect,
  no llm/agent node, no irreversible action, no regulated domain): L1–L4 are `skipped` with the note
  `fast path: <reasons>`, mandatory is `[L0]`.
- **L1.** One `RunNodeTests` call with the re-run nodes whose kind has S39 test files; `EvaluateNode(id, K)` per
  llm node; `EvaluateAgentNode(id)` per agent node, after recording its missing eval runs; branch nodes are
  provisional `skipped`. Results are merged (eval metric wins, runner failures first), a node without any
  result is `unknown`/`no_result`, and `CheckNodeThresholds` makes an unmeasured threshold `unknown` and a value
  below it `fail`.
- **Agent eval runs.** With a runner: load at most 50 cases of `verify.eval_set` (else
  `evals/<node>/cases.jsonl`), list the events once per verify run (kept for the next agent node, with each new
  run id added), and run every case whose run id
  `agent-eval-<12 hex>-<node>-<case>` has no event yet, passing only the case id and input. A runner error stops
  that node (`error_infra`, `agent_eval_infra`); a bad case line is `unknown` (`agent_eval_cases`). Without a
  runner, only recorded runs are scored.
- **L2.** Runs only with a data edge (then mandatory); else `skipped` with `no data edges` and optional. Branch
  nodes then take the combined status of the edges around them (none → `unknown`), and L1 is re-checked.
- **L3/L4.** `Simulate(7d, faults, seed 1)`, then `JudgeSimulation(runID)`, then `ScoreMatrix` with L1, L3 and the
  judge layer. L4 is the matrix layer with the judge's agreement copied; `JudgeFellBack` comes from the judge or
  an L1 metric `judge_fell_back: "true"`.
- **Errors.** A layer error becomes its status: exit 9 → `error_infra`; L3 exit 5 → `error_infra`; anything else
  → `unknown`; failure `<layer>_not_run`. Cancellation (context or exit 10) returns `ErrVerificationCancelled`
  with no report and no phase change.
- **Cost.** A full run reads the build cost from the project state; when that read fails the cost stays 0, L0
  gets the note `build cost unavailable: <error>` and a warning is logged. The verdict never changes.
- **Output.** The text and JSON output list each note once, so the fast path note shared by L1–L4 prints once;
  the saved report keeps every layer's own notes.
- **Save and gate.** Save the JSON report, then the HTML page. A passing full run records
  `verify_thresholds` approved by `verifier` (note = report path) and completes verify; any other full-run verdict
  blocks verify with `<verdict>: see <path>`. The verdict becomes exit 6 / 7 / 9.

## Data on disk
- Writes `reports/verify-<UTC minute>[-n].json` (S21 format; layers may now carry `failures`).
- The HTML page is written by the configured `VerifyHTMLWriter` (S50) next to it.
- Reads `spec.yaml`, `intent.yaml`, `events.jsonl`, the latest report (scoped runs) and the eval case files.

## How to try it
```bash
go test ./internal/requests/... ./internal/services/... ./internal/mappers/... ./internal/cli/... \
  -run 'Verify|FastPath|Threshold|Trajectory|LayerResult|VerifyMetricValue|MergeNode|AgentEval|HasDataEdges|EventLog' -v
```
The command is reachable from the binary once S61 wires it; the e2e rows T27 and T28 are handed to S61.
