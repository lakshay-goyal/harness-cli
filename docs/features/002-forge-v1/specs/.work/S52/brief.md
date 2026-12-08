# S52 brief
Row (08-workflow.md:75): S52 spec-diff-impact · REQ-C07 · depends S05 · wave 6 · deep · Owns int/services/{spec_diff_service,impact_analysis,reverify_planner}*, int/models/spec_diff.go.
REQ-C07 (02-requirements.md:63): one immutable live version; spec diff, impact analysis, scoped re-verify, shadow, canary, promote, rollback, history (S52 = diff + impact + plan; S56 versions; S63 update).
SPEC-NOTES S52: structural diff (nodes, fields, edges, prompt versions, model, connectors), impact = changed + downstream, §8.2 classification → re-verify plan (L0/L3/L4 always full), semver bump, re-accept flag.
06-contracts §5: SpecDiffService Diff(old, new) models.SpecDiff; Impact(diff, spec) models.ImpactAnalysis; PlanReverify(diff, impact) models.ReverifyPlan. §8 versions vMAJOR.MINOR.PATCH.
PRD §8.2 (00-prd.md:487-539) table of change kinds → re-runs, bump, re-accept; line 516 "Only these get L1/L2 re-runs. L0, L3 and L4 always run in full"; §8.3 line 555 semver meaning (major = new external effect or autonomy change; minor = logic, prompt, model; patch = config tuning).
Consumers (later waves): S54 scoped re-verify, S56 version store/semver, S63 update flow, S65 stale claims. S38 uses its own VariantDiff (S38 D07), so SpecDiff is free to shape.
S05 fixtures: x_posting_valid.yaml, x_posting_v2_linkedin.yaml ("S52 input"), testutil.NewMemoryStoreWithSpec, NewSpecRepository.
No apperrors file, no command, no config.
