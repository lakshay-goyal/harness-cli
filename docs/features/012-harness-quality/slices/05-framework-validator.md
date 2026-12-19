# Slice 5: framework validator and detectors

Ledger: all rows with slice 5 (`awk` on the ledger). Spec: S01 Part A "How the check works", Part B "Step 2", "Errors", "Tests"; S08 event
`framework_check`. Depends on slice 4 (`target`, `FrameworkOf`) and, for the event, slice 2.

## Facts (`I/` = internal/)
- Labels written today: python family `exports/<fw>/forge_workflow.json` (`framework`, `spec_hash`; `compile-target/python/target.go:66-170`) and
  `orchestrator.py` `FRAMEWORK = "…"` (`I/assets/python/project/<fw>/orchestrator.py`), requirements. TypeScript and Agent SDK: `package.json`
  `forge.target`, `forge.spec_hash` (`package.json.tmpl`). n8n: `workflow.json` has NO label or hash; only the compile report has the
  hash (`compile-target/n8n/target.go:83,494`). Catalogue: `I/assets/n8n/node_types.json`.
- `compile-target` may import `intake` and `shared`; `intake` may not import `compile-target`.
- Stage entries and exits: sign `intake_service.go:1181`; research `research_facet_service.go:147`, `gap_service.go:772,1061`; design
  `design_service.go:155,215,250`; build `build_service.go:89`; verify `verify_service.go:75-82,776,792`; simulate
  `simulation_service.go:80-105`; acceptance `acceptance_service.go:281,442`; deploy `deploy_service.go:217`, run `:378,460`; report
  `agent_tools.go:463`. Old check to replace: `guardFrameworkExportExists` `deploy_service_guards.go:131`.

- Since slices 4 and 8 (line numbers above are older; find by name): `intake.CheckFramework`, `CheckSpecTarget` and
  `frameworkCheckedPhaseService` already compare config, contract and spec at a stage start. Extend them; no second check beside them.
  `exports/<fw>` folders and `CheckSpecForFramework` exist. The event types of slice 2a are not merged yet: add only `framework_check`.
- Old deployed products (D61 to D63, D104): no label or hash gives a warning on a run; a different framework stops it.

## Behaviour
1. `I/services/intake/framework_match.go`: `FrameworkEvidence` and the pure `CheckFrameworkMatch(intent, evidence)` with the five rules of
   the spec. It uses no model, clock, network or file.
2. `compile-target/detect_framework.go`: `DetectFramework(store, folder)` with one detector per framework and exactly the conditions of
   the spec's table, plus the spec hash. It returns the framework and every reason when a condition fails. n8n: write the
   label and the spec hash into the product (a `meta` field of `workflow.json`, which n8n keeps on import; or a side file
   `forge_workflow.json` in the folder). Agent SDK: `exports/agent-sdk`. Comments in requirements do not count.
3. One helper `guardFrameworkMatches(stage)`, at the start and the end of each stage with the evidence of the spec's table. It
   collects, calls the pure function and records one `framework_check` event per call: stage, expected, found, source, result.
   A stage that cannot save the result fails. No setting, flag or model can skip it.
4. On a mismatch the phase stops; nothing is repaired or switched; the result is not "done". Error text lists stage, expected, found
   and file for every mismatch. `framework_mismatch` exit 6; `framework_not_proven` exit 6 for no evidence.
5. `framework_steps` and the name printed by the running product: the check and the "0 or missing = not proven" rule are built and
   tested here against a result structure; the runners fill it in slices 17 to 22. Until then, verify and simulate report the
   tested folder as evidence. For an export target they test TypeScript today: the result must say "converted, not tested",
   never "tested", for that framework. If a design has no AI step, CrewAI and Agent SDK are refused during design with the offer
   of plain Python or TypeScript.
6. Report: prints the chain of Part A with one line per stage, from the saved events. A missing stage shows as missing and the report
   is not "done". Status shows `Framework   crewai = crewai, ok`.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | All 36 pairs: each real compiled product of 6 frameworks against each of 6 intents: exactly 6 pass |
| T2 | 100 equal calls, equal answers; empty evidence fails; empty list fails; two mismatches are both named |
| T3 | Each detector: remove or change one condition at a time, it fails and names it. CrewAI without `crewai` in requirements fails |
| T4 | Old export with another spec hash fails |
| T5 | A forced mismatch at every stage, start and end, stops that stage, saves the event, changes no product |
| T6 | No stage finishes without a saved `framework_check`; a failing event store fails the stage |
| T7 | Deploy and each run detect a folder changed after the tests |
| T8 | Report with a missing or failed stage does not say "done" |

## Out of scope
Direct builds (17 to 22), versions (6), proof mode (18).
