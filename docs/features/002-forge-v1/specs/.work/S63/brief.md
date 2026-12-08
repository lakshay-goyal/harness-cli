# S63 brief
Row (08-workflow.md:88): S63 · update-flow · REQ-C07 · depends S07, S51, S52, S54, S55, S56 · wave 8 · deep ·
Owns `int/services/{update_service,shadow_run}*`, `int/models/update_result.go`, `int/cli/update_command*`, `int/apperrors/update_errors.go` (implicit D16).
REQ-C07 (02-requirements.md:63): one immutable live version; diff, impact, scoped re-verify, shadow, canary, promote, rollback, history.
SPEC-NOTES S63: architect edits a copy of live spec → S52 diff/impact/plan → scoped verify (S54) → shadow run → canary (S51) → promote (S56) or auto rollback on monitor trip (S55); live serves throughout; three triggers share the path.
PRD §8.1–8.3 (00-prd.md:465-556). Contracts: §1 `forge update "<change>"` S63; §2 readers S63 of audit.jsonl, deploy/deployment.json, alerts.jsonl, versions/*; §5 UpdateService.Update(ctx, change string, prompter) (models.UpdateResult, error).
Dependencies read: S51 spec (§4 Deployment, DeployService, R07, R20, R24, R25), S54 spec (§4.1 VerifyRequest.ScopedNodeIDs, §4.2, §4.5), S56 spec (§4.1 layout, §4.7 VersionService, §8 "S63 connects S51 to live.json", PromotionEvidence), S44 spec (Simulate, SimulationRepository.FindOutputs, LedgerEntry), S46 BuildService.Build, S08 ProfileService, S19 Prompter, S03 PhaseService. S52 and S55 not written: .work notes only.
