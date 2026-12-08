# S40 brief · llm-node-evals
Task row (08-workflow.md:63): S40 | llm-node-evals | REQ-F07, REQ-F08 | deps S05, S06, S07, S18, S21, S34 | wave 5 | deep
Owns: int/services/{llm_eval_service,eval_set_generator,eval_deterministic_checks}*, int/models/eval_case.go,
int/repositories/eval_repository*, int/assets/typescript/project/src/eval_runner.ts.tmpl, int/assets/rubrics/llm_node.md,
int/assets/schemas/eval_verdict.schema.json, int/assets/llm_eval_assets.go
REQ-F07 (02-requirements.md:21): L1 per node kind; LLM/agent evals. REQ-F08 (:22): L4 judges via JudgeAdapter; labels extend eval set.
PRD §10.2 llm (00-prd.md:606-620): eval set golden (research + user examples) + adversarial (empty, oversized, off-topic,
injection in inputs, multilingual, boundary lengths); deterministic checks first (schema 100%, length, required fields,
banned terms, link resolution); rubric judge binary/3-level, no 1–10; k samples (default 5) pass rate; downstream fit (PROTEA).
PRD §10.5: builder never sees judge prompts or held-out cases; infra → error(infra), retried, never pass/fail.
PRD §9 build (00-prd.md:374): eval set generated per llm node at compile.
SPEC-NOTES S40: golden via CoreAdapter; cases in evals/<node>/cases.jsonl; held-out in .forge/judge/; run node k times via
NodeRunner + eval_runner.ts.tmpl; link stub; infra → error_infra.
Contracts used: 06-contracts §2 rows evals/<node-id>/results.json (S40/S41 → S54), judge/ (S48 dir; judges only), evals/ root (S40),
acceptance/labels.jsonl (S49 → S40 reader later); §5 LLMEvalService.EvaluateNode(ctx, nodeID, k) (models.NodeResult, error);
§5 S34 NodeRunner{Run, CheckVersion}, NodeRunRequest{Directory, Arguments, Environment, Timeout}, NodeRunResult;
§7 `src/main.ts --eval-node <id> --case <file>`; §8 node ids. S21 NodeResult/CheckStatus/CombineCheckStatuses;
S18 JudgeAdapter + ErrJudge* (exit 9); S07 CoreAdapter, ErrCoreUpstream; S06 Claim.AppliesTo = node ids; S08 builder
read_denylist has evals/** and .forge/judge/**; S05 SpecService.GetSpec, NodeVerify{Evals(eval_set), Rubric, Thresholds, K}.
Owns has no apperrors file → errors in services/llm_eval_service_errors.go (S22 D15 precedent).
