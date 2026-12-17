# Second review of slice 4 (26a4c25..29fece1f): 2 blockers, 2 majors, 4 minors

Probes: `/private/tmp/claude-501/s/280198371554/scratchpad/review-04-2/zz/`. F02 to F07 and F09 are closed. 110 of 124 upgrade cases are right; the 14 wrong ones all have a blank framework in config.json.

| Id | Severity | Place | Problem | Fix |
|---|---|---|---|---|
| R01 | blocker | `framework_fixed_paths_e2e_test.go:278` | `TestApproveStopsAndRejectFinishes...` is red since d3d3db49: its contract has no target, so D62 lets `approve` go on | The test gives its contract a target first |
| R02 | blocker | `config_service.go:63-67` | A blank framework is filled in memory, so the check sees agreement and never writes it back or says so (breaks D38). After a new `intake` the old copy (python) can be signed silently | D75 |
| R03 | major | `framework_choice.go:96-104`, `config_service.go:69-73` | With a broken or unsigned contract, `LoadConfig` saves the old copy; `runs start` then stops after the repair. A target edited by hand is signed without a question when config is blank | D75 |
| R04 | major | `app.go:485` | No test notices the wrong login constructor | App test for `FixedFramework()`: signed typescript, no config, old credentials python |
| R05 | minor | `config_service.go:58-73`, `login_service.go:205-222` | The rule "config, contract, old copy" exists twice; unused short constructors are easy to wire by mistake | One place, one constructor each |
| R06 | minor | `intake_service.go` SignIntent, `framework_change_service.go` signForFramework | "Sign, save, pass the gate" is written twice | One helper |
| R07 | minor | `deploy_service.go:300`, `framework_change_service.go` | Outdated comments about the unchecked service | Correct |
| R08 | minor | `research_facet_service_guards.go:171` | `sendNotice` repeats `emitLine` of intake | One helper |

## Re-check of 5db92bf1: 0 blockers, 3 majors, 3 minors

R01 to R04 and R06 to R08 are closed. All 124 upgrade cells are right (14 were wrong before). The new findings sit where that matrix does not look: login, signing, and a project without a contract.

| Id | Severity | Place | Problem | Fix |
|---|---|---|---|---|
| M1 | major | `intake_service.go:1252,1263` | Forge itself writes the target into the unsigned draft, then refuses to sign it as "edited by hand" when the user changed the framework in config.json. In chat this comes after the user said yes | D89 |
| M2 | major | `login_service.go:166` | Blank config and an edited or broken contract: login asks with default typescript, and Enter stops the live n8n workflow | D89 |
| M3 | major | `intake_service.go:1279`, `config_answers.go:43`, `intake_service_guards.go:58`, `config_service.go:52` | Intake does not use the finder. Saving any other answer deletes the old copy while the framework is still blank | Intake asks the finder; remove copies only when the framework is set |
| M4 | minor | `app.go:483` | No test notices a finder without the credentials copy | App test: no contract, a credentials copy |
| M5 | minor | `contractSignatureFits`, `signatureStillMatches` | Nearly the same function twice | Keep one |
| M6 | minor | `config_service.go:107` | `RememberAnswer` also writes the framework, during the interview | Through the same check as login and signing |
