# S41 review (fresh context, stage 6)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §3 D11, §4.5, §5 row 1, §9 Q03 | Typed errors were placed in `internal/services/trajectory_eval_service_errors.go`; D16 says typed errors live only in `internal/apperrors`. | Moved to `internal/apperrors/trajectory_eval_errors.go` (D16 implicit file). The trajectory types stay in `services` with a reason: they are in-memory port values, never saved to disk (AGENTS.md §3 models = stored data), and S54 already uses them from package `services`. |
| F02 | major | §2 R16 vs §6 E21, T10 | R16 made every `n/a` rate `unknown`; when all trajectories are infra every rate is `n/a`, so `CombineCheckStatuses` (fail > error_infra > unknown) would give `unknown`, while E21 says `error_infra`. | R16 now says an `n/a` rate is `error_infra` when infra items exist, else `unknown`. T10 now covers R16 and asserts the E21 statuses. |
| F03 | major | §2 R05, §4.1 | `AgentTrajectory.FinalText` was never filled (S07 `RunFinishedData` has no text), and R05 did not say that `Outcome` stays empty for the source to fill. A producer (S54) could not know what to supply. | R05 now says: `FinalText` comes from the last `assistant_text`, `InfraReason` from the first `error` event's `message`, `Outcome` is left zero (`Checked` false) for the source, and other types (S54's `outcome_check`) are ignored. T01 checks these. |
| F04 | minor | §9 Q01, §8 | Q01 named S44 as the possible source; S54 adds `NewEventLogTrajectorySource`. | Q01 updated to name S54 and say that no spec writes `agent-eval-*` runs yet, so agent nodes stay `unknown`. |
| F05 | minor | §9 Q02 | 06-contracts §2 lists S41 as a writer of `evals/<node-id>/results.json`; S41 owns no repository and writes nothing. | Left as the existing open question. The orchestrator should drop S41 from that 06-contracts row. |
| F06 | info | §4.1 port | Checked the exact port against S54 §4.4: `CollectTrajectories(ctx context.Context, spec *models.WorkflowSpec, node models.SpecNode) ([]AgentTrajectory, error)` and `TrajectoryFromEvents(runID, caseID string, events []adapters.Event) (AgentTrajectory, error)` match S54 R22/R23. The S07 names (`EventType*`, `Event`, payload structs, stop reasons), the S05 `SpecNode.Tools/StepCap/Covers/Verify.Thresholds`, and S07 `JudgeAdapter` all match. | — |

Cross-spec:
- cross-spec: S54 must state what an agent-eval producer writes to `events.jsonl` for S41 to score it. Run id `AgentEvalRunID(specHash, nodeID, caseID)`. Per run, in order: `tool_call` (`ToolCallData`), `tool_result` (`ToolResultData`) and `assistant_text` events, one `run_finished` (`RunFinishedData.StopReason`), an `error` event (`ErrorData.Message`) only on infra, and then one `outcome_check` event (`OutcomeCheckEventData`) per final-state check. No outcome events means outcome `unknown`.
- cross-spec: S54 must also say that no spec writes `agent-eval-*` runs today, so agent nodes stay `unknown`. Either it names the producer (S58 or S35) or it records an open question.
- cross-spec: S54 must reconcile `outcome_check` with S07. S07 says no event type outside `EventTypes` is valid, so S54 must make S07's event validation accept `outcome_check`, or record it as a cross-spec item for S07.

No CROSS-SPEC.md lines are aimed at S41.

## Late cross-spec fixes
| item | section | change |
|---|---|---|
| agent-run producer (R10 cross-spec, updated for decisions.md D26) | D01, §8, §9 Q01 | D01 and §8 no longer say S35/S44 supply agent runs. They now say S54 §4.4 defines what a producer of `agent-eval-*` runs must write, and S58 produces them through S54's `AgentEvalRunner` port, wired by S61 (D26, 03-answers.json Q05). Q01 updated the same way. No "no spec writes them" open question is kept. Rule kept: with a nil runner, agent nodes stay `unknown` (verify blocks, exit 7). No behaviour change in S41, so no new test row. |

VERDICT: pass
