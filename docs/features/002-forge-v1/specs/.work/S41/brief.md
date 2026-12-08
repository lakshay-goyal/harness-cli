# S41 brief · agent-node-trajectory-evals
Task row (08-workflow.md:64): S41 | agent-node-trajectory-evals | REQ-F07 | deps S05, S07, S18, S21 | wave 5 | standard
Owns: int/services/{trajectory_eval_service,trajectory_checks}*, int/assets/rubrics/subgoal_attribution.md,
int/assets/schemas/trajectory_verdict.schema.json, int/assets/trajectory_assets.go   (no model, repository or apperrors file)
REQ-F07 (02-requirements.md:21). PRD node kinds (00-prd.md:217): agent = bounded sub-agent with tool allowlist and step cap;
trajectory eval: tool-use correctness, step budget, no out-of-allowlist calls. PRD §10.2 agent (00-prd.md:620-623): allowlist only,
step cap respected, no repeated identical calls; subgoal attribution judge (OSWorld-Pro), waste = steps serving no subgoal;
outcome = state-based check on final state, not the agent's claim; long traces judged in segments (arXiv 2605.14865).
PRD §10.5: infra never pass/fail; judge different family. SPEC-NOTES S41 (same list).
Contracts: 06-contracts §5 TrajectoryEvalService.EvaluateAgentNode(ctx, nodeID) (models.NodeResult, error); §2 evals/<node-id>/results.json
(S40/S41 → S54) — S41 owns no repository, so it cannot write it (Q). S07 §4.3 Event + ToolCallData/ToolResultData/AssistantTextData/RunFinishedData;
S05 SpecNode{Tools, StepCap, Covers, Out, Verify.Thresholds}; S18 JudgeAdapter + ErrJudge*; S21 NodeResult, CombineCheckStatuses.
Not a dependency: S34/S35/S44 (where agent runs are recorded) and S40 (same wave). So trajectories come through a port.
