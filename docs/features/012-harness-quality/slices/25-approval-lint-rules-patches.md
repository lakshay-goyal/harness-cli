# Slice 25: approval rule, remaining lint rules, patches

Ledger: S05-004, 007, 008, 009, 011, 012, 029 to 041, 050, 051, 059, 060, 065 to 068, 095, 098, 099, 106 to 108, 128 to 130, 141, 143, 144.
Spec: S05 Part B steps 2, 3, 5 (approval rule, new lint rules, repair small things by patch). Depends on slices 8 (L0-17), 12 (design prompt/signed level), 13 (quote checks), 16 (blocks catalogue for L0-11/L0-16), 14a (bindings `?`).

## Facts
- Model/schema: `internal/models/designmodels/workflow_spec.go:113-117` HumanGate only When/Channel/Timeout; SpecNode `:83-105`; schema `internal/assets/schemas/workflow-spec.schema.json:82-89,133-194`; target `workflow_spec.go:60`/schema `:13`; diff fields `internal/services/design/spec_diff_service.go:219-246` (human when/channel/timeout `:233-235`).
- Approval: signed autonomy `internal/models/intakemodels/intent_contract.go:17-20,69-70`; design copies signed Target into proposals `design_service.go:567-571` (place to set missing Policy/Shows); adopt sets L0/channel-only `adopt_service.go:261-270`, `n8n_importer_mapping.go:474-475`; compile mapping `compile-target/definitions/definitions.go:150-152,273`. L0-04 `internal/services/lintrules/autonomy_gate_rule.go:12,35-56,81-98` shares checkGatedWrites L1/L2, no Policy check; L0/L3 `:63-77,111-123`.
- Rules registry: `internal/app/app.go:701-715` (L0-01..09, L0-17; add L0-10..16 in id order); contract `internal/types/lintrules.go:13-36`; finding model `internal/models/designmodels/lint.go:4-24`; helper `rule.go:22-29`; pattern e.g. `external_write_rule.go:12-81`; existing rules dir 12 files.
- CheckSpec interface `internal/types/compile_target.go:30-32,46-48`; targets TS `compile-target/typescript/target.go:42-43`, Python `:103-105`, n8n `:100-101`, agent-sdk `:59-60`; compile `compile-target/compile_service.go:180-245`; L0-17 `can_be_built_rule.go:40-75`; SpecBuildChecker `internal/types/services_intake.go:95-97`.
- Validation/lint: `internal/services/design/spec_service.go:137-155` CheckSpec; guards `spec_service_guards.go:373-393,423-466` (human channel `:460-463`, timeout `:548`); fix texts `spec_problem_fixes.go:18-56`; lint service `spec_lint_service.go:54-124,186-206` (LintInput `:116-123` lacks cost/test index); design repair prompt `design_service.go:617-627`; CLI lint print `internal/cli/designcommands/lint_command.go:63-75`; warning lines `shared/lint_warning_line.go:5-13`.
- Patch/diff: no patch service yet; `spec_diff_service.go:69-92` Diff, `:467-492` Impact, `:694-722` PlanReverify, `:1049-1069` NextVersion; guards `spec_diff_service_guards.go:85,125-146`; models `designmodels/spec_diff.go`; summary limit `design_service.go:40-43,816-817`; schema names `schema_names.go:20-50`; errors `internal/apperrors/designerrors/{spec_errors.go:27-155,lint_errors.go:12-107,design_errors.go,spec_review_errors.go:9-28}`.
- Tests: lintrules `tests/internal/services/lintrules/*` helpers `rule_test.go:18-64`; design `tests/internal/services/design/*`; e2e L0-04 fixture `wave_03_e2e_test.go:62,75`; fixtures `internal/testutil/testdata/specs/`; no demo fixture yet.
- Decisions: D04 (block stops after one repair/review unless override), D20 (`repair_spec` design-only with checks/diff/yes), D59 (new refusals errors only with target, warnings older), D64, D99, D122 moves S05-007 here.

## Behaviour
1. Step 2 approval rule: add `HumanGate.Policy` (`every_run`|`first_runs`) and `Shows []string` (what person sees). Go sets missing `Policy` from signed autonomy level (L1 -> every_run, L2 -> first_runs; L0/L3 as appropriate). Lint L0-04 split: L1 requires every_run on every path to external write; L2 accepts either; old specs with only When give warning at L2 and error at L1 naming fix. L1 + "first 3 runs" gate fails; L2 passes. Show required approval payload non-empty (L0-12).
2. Remaining lint rules one file each under `internal/services/lintrules/`, pure, no I/O, fix in every message, registered in app.go order:
   - L0-10 concrete_source: read step with no address/query/resource in settings.
   - L0-11 target_supported: block no version for chosen framework, or target differs intent (uses block catalogue slice16).
   - L0-12 approval_payload: approval shows nothing or write sends something not shown.
   - L0-13 failure_route: failure route can never run; failure step also on success path.
   - L0-14 test_data: check without good/bad examples or path nobody creates.
   - L0-15 trigger_output: trigger promises fields runtime does not give (published trigger_output schema).
   - L0-16 truthful_effects: step with effects none whose block writes or logs (uses block catalogue).
   - L0-17 can_be_built: exists; every CheckSpec accepted compiles per target and all example designs (no second list).
   - L0-02 strengthened: reading optional field is error without default; binding `send.out.error?` allowed and runtime passes null.
3. Step 5 patches: small design repair as JSON patch operations (set/remove/add_node/remove_node/add_edge/remove_edge), apply all-or-none to a copy, run all checks (with L0-17) before saving; 700-char summary shortened by code without second model call; schema name normalization already; block determinism; patch that breaks spec leaves old spec unchanged; three wrong parts give three problems at once; on_fail free text fails lint not build; finding with invented evidence dropped.
4. Tests: demo spec regression fixture fails L0-10,12,13,14,15 and passes when fixed; demo intent valid in all six frameworks same blocks; every spec CheckSpec accepts compiles per target with example designs; L0-11 not-yet CrewAI refused/n8n accepted; on_fail tell owner fails lint; 700 char summary no second model call; each rule one failing + one passing example; warnings old specs; D122 S05-007.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | HumanGate Policy/Shows fields/schema/diff; missing policy copied from signed level; L0-04 L1 vs L2 tests, old-spec warning/error, first-3 under L1 refused |
| T2 | Each new L0-10..16 rule failing/passing example + fix text; registry order; L0-16/L0-11 use block catalogue; optional binding `?` accepted/rejected |
| T3 | CheckSpec accepted compiles for all six targets/all example designs; lint/build agreement; demo regression fixture fails specific rules |
| T4 | Patch operations apply all-or-none, broken patch keeps old spec, checks before save, typed errors; summary shortened no model call; schema names; three problems at once |
| T5 | JSON patch/repair_spec tests; invented evidence dropped; docs/glossary updated |

## Out of scope
repair_spec chat tool + one instruction everywhere + smaller prompt (slice 26), blocks/templates (16/23), rest of S07/S09/S10/S08.
