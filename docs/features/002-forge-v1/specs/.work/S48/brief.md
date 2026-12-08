# S48 brief · l4-holistic-judge
Task row (08-workflow.md:71): S48 | l4-holistic-judge | REQ-F08, REQ-C05 | depends S04, S06, S18, S21, S35 | wave 6 | deep |
Owns `int/services/{holistic_judge_service,judge_materials}*`, `int/assets/rubrics/holistic.md`, `int/assets/schemas/holistic_verdict.schema.json`, `int/assets/holistic_judge_assets.go`.
REQ-F08: judge via JudgeAdapter; judge-isolation tests. REQ-C05 (02-requirements.md:61): different family, can't read builder session; fell_back flag.
SPEC-NOTES S48: materials = intent, adopted gaps, ledger (+ transcript excerpts), never builder session; strict per-criterion verdict + unstated expectation risks; JudgeAdapter (fallback flagged); infra retried bounded then error_infra; judge-human agreement from labels.
PRD §10.4 (00-prd.md:636-639), §10.5 (:642-650) isolation, error(infra) retry, full trace stored, judge-human agreement; §10.6 L4 example with judge_human_agreement 0.88.
Contracts: 06-contracts §2 `judge/` owner S48 judges only; sim/<run-id>/ledger|transcript|summary readers S48; acceptance/labels.jsonl readers S48 (S49 writes, same wave -> port). §5: `HolisticJudgeService` S48 `JudgeWorkflow(ctx, simulationRunID) (models.LayerResult, error)`; JudgeAdapter/JudgeRequest/JudgeResult (06-contracts.md:224-226). §8 run id format.
Decisions: D03 codex + fallback fell_back; 05-arch §5 judges, §8.2 data blocks, §8.5 isolation.
Deps: S04 IntentService.GetIntent; S06 ResearchRepository.FindGaps, GapDecisionAdopted; S18 errors ErrJudge*, ErrNoJudgeAvailable, ErrPreparingJudge, ModelFamily*; S21 LayerResult, CriterionResult, CheckStatus*, CombineCheckStatuses; S35 summary.json §4.6, transcript §4.5, S27 ledger entry.
Ownership gaps: no repository (sim files, judge record), no apperrors -> request Owns extension.
