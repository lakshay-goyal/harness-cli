# 08 · Workflow: tasks, waves, tiers

**85 specs in 14 waves (W0–W13).** Waves W12–W13 (S74–S85) were added on 2026-12-09 to cover PRD statements a coverage audit found uncovered (D27, D28). All specs of one wave can be built at the same time, each in its own
worktree (`feature-worktree` → `feature-tdd` → `feature-execute` → `feature-review`), because:

- no spec depends on another spec **in the same wave** (only on earlier waves);
- no two specs in the same wave touch the same file (the **Owns** column is exclusive per wave);
- shared hot spots (`app.go`, `root_command.go`, e2e files, docs index) are edited only by the
  `wire-wave-N` spec, which sits in wave N+1 (05-architecture.md §3).

A spec starts only after **all** specs of earlier waves are merged into `feature/002-forge-v1`.

Tier → models (from `feature-workflow`): light = spec haiku / review sonnet · standard = sonnet / opus · deep = opus / opus.

Every feature spec also owns `docs/features/002-forge-v1/built/Sxx-<slug>.md`, a short "what was built"
note (commands, files, rules, data) that `docs-writing` merges at the end. That file is never listed below.

**Wire-wave specs (D19)** also own, when they need them, the other shared hot spots of 05-architecture §3.2 (`internal/cli/execute.go`, `internal/cli/cli_test.go`, `internal/config/config.go`, `Makefile`, `docs/glossary.md`), because they are the only spec in their wave that touches hot spots.

**Implicit ownership (D16).** Every spec also owns, without listing them: (a) `internal/apperrors/<slug_with_underscores>_errors.go` for typed errors its Owns cell does not already cover (the slug makes the name unique within a wave; never put typed errors in `services`); (b) a `*.test.ts` file next to any TypeScript asset it owns; (c) `internal/assets/<slug_with_underscores>_assets.go` if it owns asset files but no embed file.

## Tasks

`*` in Owns = new files matching the pattern. Paths are from the repo root; `int/` = `internal/`.

| id | slug | requirements | depends on | wave | tier | Owns (exclusive within its wave) |
|---|---|---|---|---|---|---|
| S01 | foundation-docs-adrs | REQ-X01 | — | 0 | standard | `docs/decisions/000[3-7]-*.md`, `docs/decisions/README.md`, `AGENTS.md`, `.claude/rules/go-layers.md`, `.claude/rules/testing.md`, `docs/glossary.md`, `docs/architecture/{overview,errors-and-validation,naming}.md`, `docs/architecture/polyglot-sidecars.md`, `docs/testing/testing-strategy.md` |
| S02 | foundation-code-seams | REQ-X02 | — | 0 | deep | `int/apperrors/exit_codes{,_test}.go`, `int/storage/*.go`, `int/testutil/testutil.go`, `int/cli/{init,status,root}_command.go`, `int/cli/cli_test.go`, `int/cli/command_test_helpers_test.go`, `int/config/config{,_test}.go`, `int/app/app.go`, `int/services/parallel_runner{,_test}.go`, `int/repositories/yaml_codec{,_test}.go`, `int/assets/assets.go`, `go.mod`, `go.sum`, `Makefile`, `scripts/run_or_not_run.sh`, `.gitignore` |
| S03 | phase-state-machine | REQ-C01, REQ-NF01, REQ-F03 | S02 | 1 | deep | `int/models/{project_state,audit_entry}.go`, `int/repositories/{project_repository,project_state_migrations,audit_repository}*.go`, `int/services/{phase_service*,project_service}.go`, `int/services/project_service_test.go`, `int/apperrors/phase_errors.go`, `int/mappers/project_mapper*.go`, `int/dtos/project_status_dto.go`, `int/cli/status_command{,_test}.go` |
| S04 | intent-contract | REQ-F01, REQ-SAFE07 | S02 | 1 | deep | `int/models/{intent_contract,validation_problem}.go`, `int/repositories/intent_repository*`, `int/services/intent_*`, `int/apperrors/intent_errors.go`, `int/assets/schemas/intent.schema.json`, `int/assets/intent_schema_assets.go`, `int/dtos/intent_dto.go`, `int/mappers/intent_mapper*`, `int/cli/intent_command*`, `int/testutil/intent_fakes.go` |
| S05 | workflow-spec | REQ-F04 | S02 | 1 | deep | `int/models/{workflow_spec,spec_validation_problem}.go`, `int/repositories/spec_repository*`, `int/services/spec_service*`, `int/apperrors/spec_errors.go`, `int/assets/schemas/workflow-spec.schema.json`, `int/assets/workflow_spec_schema_assets.go`, `int/dtos/spec_dto.go`, `int/mappers/spec_mapper*`, `int/cli/spec_command*`, `int/testutil/spec_fakes.go`, `int/testutil/testdata/specs/*` |
| S06 | research-artifacts | REQ-F02, REQ-F03 | S02 | 1 | standard | `int/models/{claim,gap,reference_workflow}.go`, `int/repositories/research_repository*`, `int/apperrors/research_errors.go`, `int/testutil/research_fakes.go` |
| S07 | core-adapter-contract | REQ-C02, REQ-NF03 | S02 | 1 | deep | `int/adapters/{core_adapter,judge_adapter,events}.go`, `int/adapters/scripted_*`, `int/config/core_config*`, `int/services/event_log_service*`, `int/repositories/{event,session}_repository*`, `int/apperrors/core_errors.go`, `int/testutil/core_fakes.go`, `int/testutil/testdata/scripts/*` |
| S08 | agent-profiles-tool-gate | REQ-C04, REQ-SAFE03, REQ-SAFE04 | S02 | 1 | deep | `int/models/{agent_profile,tool_call}.go`, `int/assets/profiles/*`, `int/assets/profile_assets.go`, `int/repositories/profile_repository*`, `int/services/{tool_gate_service,profile_service}*`, `int/apperrors/profile_errors.go`, `int/testutil/profile_fakes.go` |
| S09 | sidecar-protocol-go-client | REQ-C03 | S02 | 1 | deep | `sidecars/protocol/**`, `int/sidecar/**`, `int/config/sidecar_config*`, `int/apperrors/sidecar_errors.go` |
| S10 | cron-schedule | REQ-C11 | S02 | 1 | standard | `int/cron/**`, `int/assets/conformance/cron_cases.json`, `int/assets/conformance_assets.go` |
| S11 | wire-wave-1 | REQ-X03 | S03–S10 | 2 | light | `int/app/app.go`, `int/cli/root_command.go`, `tests/e2e/wave_01_e2e_test.go`, `docs/features/002-forge-v1/README.md`, `docs/features/README.md` |
| S12 | lint-engine-graph-rules | REQ-F05 | S04, S05, S06 | 2 | deep | `int/models/lint.go`, `int/services/lintrules/{rule,dag_rule,bindings_rule}*`, `int/services/spec_lint_service*`, `int/apperrors/lint_errors.go`, `int/dtos/lint_dto.go`, `int/mappers/lint_mapper*`, `int/cli/lint_command*`, `int/testutil/lint_fakes.go` |
| S13 | secrets-redaction | REQ-SAFE05 | S02 | 2 | standard | `int/models/secret.go`, `int/validators/secret_validators*`, `int/services/secret_scanner*`, `int/logger/redacting_handler*` |
| S14 | recipe-library | REQ-C06 | S04 | 2 | standard | `int/models/{recipe,forge_lock}.go`, `int/assets/recipes/**`, `int/assets/recipe_assets.go`, `int/repositories/{recipe,lock}_repository*`, `int/services/recipe_service*`, `int/apperrors/recipe_errors.go`, `int/dtos/recipe_dto.go`, `int/mappers/recipe_mapper*`, `int/cli/recipes_command*` |
| S15 | agent-sidecar-typescript | REQ-C03 | S07, S09 | 2 | deep | `sidecars/typescript/**` |
| S16 | agent-sidecar-python | REQ-C03 | S07, S09 | 2 | deep | `sidecars/python/**` |
| S17 | sidecar-core-adapter | REQ-C02, REQ-C03, REQ-SAFE03 | S07, S08, S09 | 2 | deep | `int/adapters/{sidecar_core_adapter,core_adapter_factory}*` |
| S18 | codex-judge-adapter | REQ-C05 | S07, S08 | 2 | standard | `int/adapters/{codex_judge_adapter,core_judge_adapter,judge_adapter_factory,process_runner}*`, `int/config/judge_config*`, `int/apperrors/judge_errors.go` |
| S19 | terminal-prompter | REQ-C14, REQ-F01 | S02 | 2 | standard | `int/models/question.go`, `int/services/prompter.go`, `int/cli/terminal_prompter*`, `int/adapters/answer_file_prompter*`, `int/apperrors/prompter_errors.go` |
| S20 | wire-wave-2 | REQ-X03 | S11–S19 | 3 | light | `int/app/app.go`, `int/cli/root_command.go`, `tests/e2e/wave_02_e2e_test.go`, feature README, features index |
| S21 | verification-report-model | REQ-C12, REQ-F08 | S02 | 3 | deep | `int/models/{verify_report,traceability}.go`, `int/services/verdict_aggregation*`, `int/repositories/report_repository*`, `int/apperrors/report_errors.go`, `int/testutil/report_fakes.go` |
| S22 | cost-projection-pricing | REQ-NF03, REQ-F05 | S04, S05, S07, S10, S12 | 3 | standard | `int/models/cost.go`, `int/assets/pricing/*`, `int/assets/pricing_assets.go`, `int/services/cost_service*`, `int/apperrors/cost_errors.go`, `int/services/lintrules/cost_budget_rule*` |
| S23 | lint-policy-rules | REQ-F05, REQ-SAFE05, REQ-SAFE07 | S04, S06, S12, S13 | 3 | deep | `int/services/lintrules/{external_write,autonomy_gate,secrets,rate_limit_claim,traceability,data_egress}_rule*`, `int/testutil/lint_policy_fakes.go` |
| S24 | use-policy-classifier | REQ-SAFE01, REQ-SAFE02 | S04, S07 | 3 | deep | `int/models/policy.go`, `int/assets/policy/*`, `int/assets/policy_assets.go`, `int/services/use_policy_*`, `int/apperrors/policy_errors.go` |
| S25 | intake-slot-engine | REQ-F01 | S04, S14, S19 | 3 | standard | `int/models/slot_state.go`, `int/services/slot_engine*`, `int/assets/intent_slots.yaml`, `int/assets/intent_slot_assets.go` |
| S26 | ts-runtime-core | REQ-F06, REQ-C11 | S10 | 3 | standard | `int/assets/typescript/runtime/{clock,cron,retry,errors,llm_client}*.ts`, `int/assets/typescript_runtime_assets.go` |
| S27 | ts-runtime-effects | REQ-F06, REQ-SAFE04 | S02 | 3 | deep | `int/assets/typescript/runtime/{idempotency_store,effect_gate,ledger,tracing,connector_client,approvals}*.ts` (takes `now: () => Date`; never imports S26 modules) |
| S28 | wire-wave-3 | REQ-X03 | S20–S27 | 4 | light | `int/app/app.go`, `int/cli/root_command.go`, `tests/e2e/wave_03_e2e_test.go`, feature README, features index |
| S29 | intake-interviewer | REQ-F01, REQ-SAFE01 | S03, S04, S07, S08, S14, S19, S24, S25 | 4 | deep | `int/services/intake_*`, `int/requests/intake_request*`, `int/assets/schemas/{intake_questions,criterion_rewrite}.schema.json`, `int/assets/intake_schema_assets.go`, `int/apperrors/intake_errors.go`, `int/dtos/intake_dto.go`, `int/mappers/intake_mapper*`, `int/cli/{intake,intent_sign}_command*` |
| S30 | research-facets | REQ-F02, REQ-NF01, REQ-SAFE06 | S03, S04, S06, S07, S08 | 4 | deep | `int/services/research_facet_*`, `int/models/facet_progress.go`, `int/repositories/facet_progress_repository*`, `int/assets/schemas/facet_claims.schema.json`, `int/assets/research_schema_assets.go`, `int/apperrors/research_run_errors.go` |
| S31 | quote-verifier | REQ-F02, REQ-SAFE06 | S06, S09, S16, S18 | 4 | deep | `int/adapters/{web_fetcher,text_extractor}*`, `int/services/{quote_verifier_service,claim_corroboration,claim_recency}*`, `int/repositories/page_cache_repository*`, `int/assets/rubrics/quote_support.md`, `int/assets/quote_support_rubric_assets.go`, `int/apperrors/quote_verifier_errors.go`, `sidecars/python/forge_sidecar/text_extract*.py`, `sidecars/python/forge_sidecar/capabilities.py`, `sidecars/python/tests/test_text_extract.py`, the one S16 capability-list test expectation |
| S32 | spec-reviewer-subagent | REQ-F11 | S05, S07, S08, S18 | 4 | standard | `int/models/spec_review.go`, `int/services/spec_review_service*`, `int/assets/rubrics/spec_review.md`, `int/assets/schemas/spec_review.schema.json`, `int/assets/spec_review_assets.go` |
| S33 | design-scoring | REQ-F11 | S04, S05, S06, S22 | 4 | standard | `int/models/design_score.go`, `int/services/design_scoring_service*` |
| S34 | ts-compiler-scaffold | REQ-F06, REQ-NF02 | S05, S18, S26, S27 | 4 | deep | `int/services/{compile_service,typescript_target,template_renderer}*`, `int/assets/typescript/{project,nodes}/**`, `int/assets/typescript_template_assets.go`, `int/adapters/node_runner*`, `int/config/node_config*`, `int/models/compile.go`, `int/apperrors/compile_errors.go`, `int/cli/compile_command*`, `int/services/testdata/golden/typescript/**` |
| S35 | ts-simulation-harness | REQ-F07 | S26, S27 | 4 | deep | `int/assets/typescript/runtime/sim/**` |
| S36 | wire-wave-4 | REQ-X03 | S28–S35 | 5 | light | `int/app/app.go`, `int/cli/root_command.go`, `tests/e2e/wave_04_e2e_test.go`, feature README, features index |
| S37 | gap-analysis | REQ-F03 | S03, S06, S07, S19 | 5 | deep | `int/services/{gap_service,brief_renderer}*`, `int/assets/schemas/reference_and_gaps.schema.json`, `int/assets/gap_schema_assets.go`, `int/apperrors/gap_errors.go`, `int/dtos/gap_dto.go`, `int/mappers/gap_mapper*`, `int/cli/gaps_command*` |
| S38 | design-variants | REQ-F11, REQ-NF03 | S03, S05, S07, S12, S19, S22, S32, S33 | 5 | deep | `int/models/design_variant.go`, `int/services/design_service*`, `int/repositories/variant_repository*`, `int/assets/schemas/variant_proposal.schema.json`, `int/assets/design_schema_assets.go`, `int/apperrors/design_errors.go`, `int/dtos/design_dto.go`, `int/mappers/design_mapper*`, `int/cli/{design,diff}_command*` |
| S39 | node-test-generation | REQ-F07 | S05, S34 | 5 | deep | `int/services/{test_generation_service,*_test_generator}*`, `int/assets/typescript/tests/nodes/**`, `int/assets/test_template_assets.go` |
| S40 | llm-node-evals | REQ-F07, REQ-F08 | S05, S06, S07, S18, S21, S34 | 5 | deep | `int/services/{llm_eval_service,eval_set_generator,eval_deterministic_checks}*`, `int/models/eval_case.go`, `int/repositories/eval_repository*`, `int/assets/typescript/project/src/eval_runner.ts.tmpl`, `int/assets/rubrics/llm_node.md`, `int/assets/schemas/eval_verdict.schema.json`, `int/assets/llm_eval_assets.go` |
| S41 | agent-node-trajectory-evals | REQ-F07 | S05, S07, S18, S21 | 5 | standard | `int/services/{trajectory_eval_service,trajectory_checks}*`, `int/assets/rubrics/subgoal_attribution.md`, `int/assets/schemas/trajectory_verdict.schema.json`, `int/assets/trajectory_assets.go` |
| S42 | l1-test-runner | REQ-F07 | S21, S34 | 5 | standard | `int/services/{l1_runner_service,node_test_report_parser}*` |
| S43 | l2-edge-tests | REQ-F07 | S05, S21, S34 | 5 | standard | `int/services/{edge_test_service,schema_compatibility}*`, `int/assets/typescript/tests/edges/**`, `int/assets/edge_template_assets.go` |
| S44 | l3-simulation-service | REQ-F07 | S04, S10, S21, S34, S35 | 5 | deep | `int/services/{simulation_service,ledger_assertions,fault_plan}*`, `int/models/simulation.go`, `int/repositories/simulation_repository*`, `int/requests/simulate_request*`, `int/apperrors/simulation_errors.go`, `int/dtos/simulation_dto.go`, `int/mappers/simulation_mapper*`, `int/cli/simulate_command*` |
| S45 | wire-wave-5 | REQ-X03 | S36–S44 | 6 | light | `int/app/app.go`, `int/cli/root_command.go`, `tests/e2e/wave_05_e2e_test.go`, feature README, features index |
| S46 | build-orchestrator | REQ-F06, REQ-NF02 | S03, S07, S08, S34, S39, S42 | 6 | deep | `int/services/{build_service,node_body_writer}*`, `int/models/build_result.go`, `int/assets/schemas/node_body.schema.json`, `int/assets/build_schema_assets.go`, `int/apperrors/build_errors.go`, `int/dtos/build_dto.go`, `int/mappers/build_mapper*`, `int/cli/build_command*` |
| S47 | l4-traceability | REQ-F08 | S04, S05, S06, S21 | 6 | deep | `int/services/traceability_service*`, `int/repositories/traceability_repository*` |
| S48 | l4-holistic-judge | REQ-F08, REQ-C05 | S04, S06, S18, S21, S35 | 6 | deep | `int/services/{holistic_judge_service,judge_materials}*`, `int/repositories/holistic_judge_repository*`, `int/assets/rubrics/holistic.md`, `int/assets/schemas/holistic_verdict.schema.json`, `int/assets/holistic_judge_assets.go` |
| S49 | acceptance-sample | REQ-F08 | S19, S21, S35, S40 | 6 | standard | `int/services/{acceptance_service,acceptance_sample_selector}*`, `int/models/acceptance.go`, `int/repositories/acceptance_repository*`, `int/cli/accept_command*`, `int/apperrors/acceptance_errors.go` |
| S50 | html-report | REQ-F10 | S21 | 6 | standard | `int/services/report_render_service*`, `int/assets/report/**`, `int/assets/report_assets.go`, `int/cli/report_command*` |
| S51 | deploy-local-cron | REQ-F12, REQ-SAFE07 | S03, S04, S10, S18, S34 | 6 | deep | `int/adapters/{deployer,crontab_deployer,launchd_deployer,fake_deployer}*`, `int/services/{deploy_service,approval_service,run_query_service}*`, `int/models/{deployment,run_record,approval}.go`, `int/repositories/{deployment,run,approval}_repository*`, `int/config/deploy_config*`, `int/apperrors/deploy_errors.go`, `int/dtos/deploy_dto.go`, `int/mappers/deploy_mapper*`, `int/cli/{deploy,runs,logs,approvals}_command*` |
| S52 | spec-diff-impact | REQ-C07 | S05 | 6 | deep | `int/services/{spec_diff_service,impact_analysis,reverify_planner}*`, `int/models/spec_diff.go` |
| S53 | wire-wave-6 | REQ-X03 | S45–S52 | 7 | light | `int/app/app.go`, `int/cli/root_command.go`, `tests/e2e/wave_06_e2e_test.go`, `int/services/acceptance_human_label_source*`, feature README, features index |
| S54 | verify-ladder | REQ-C13, REQ-F07, REQ-F08 | S12, S21, S22, S23, S40–S44, S47, S48, S50, S52 | 7 | deep | `int/services/{verify_service,verify_ladder,verify_thresholds}*`, `int/requests/verify_request*`, `int/apperrors/verify_errors.go`, `int/dtos/verify_dto.go`, `int/mappers/verify_mapper*`, `int/cli/verify_command*` |
| S55 | monitors-regressions | REQ-F12 | S21, S22, S48, S51 | 7 | deep | `int/services/{monitor_service,monitor_checks,regression_capture}*`, `int/models/{monitor,alert}.go`, `int/repositories/{alert,regression_fixture}_repository*`, `int/dtos/monitor_dto.go`, `int/mappers/monitor_mapper*`, `int/cli/monitor_command*`, `int/apperrors/monitor_errors.go` |
| S56 | version-store-rollback | REQ-C07 | S05, S14, S21, S52 | 7 | deep | `int/services/{version_service,promotion_rule}*`, `int/models/workflow_version.go`, `int/repositories/version_repository*`, `int/apperrors/version_errors.go`, `int/cli/{history,rollback}_command*` |
| S57 | n8n-target | REQ-F14 | S05, S34 | 7 | standard | `int/services/{n8n_target,n8n_node_mapping}*`, `int/models/n8n_workflow.go`, `int/assets/n8n/**`, `int/assets/n8n_assets.go`, `int/services/testdata/golden/n8n/**` |
| S58 | agent-sdk-target | REQ-F14 | S05, S34 | 7 | standard | `int/services/agent_sdk_target*`, `int/assets/agentsdk/**`, `int/assets/agentsdk_assets.go`, `int/services/testdata/golden/agentsdk/**` |
| S59 | forgebench-tasks-personas | REQ-F13 | S04, S05, S07, S19 | 7 | deep | `int/models/{bench_task,persona}.go`, `int/assets/bench/**`, `int/assets/bench_assets.go`, `int/repositories/bench_task_repository*`, `int/adapters/persona_prompter*` |
| S60 | recipe-promotion | REQ-F16 | S06, S14 | 7 | standard | `int/services/recipe_promotion_service*`, `int/models/recipe_proposal.go`, `int/repositories/proposal_repository*`, `int/dtos/recipe_promotion_dto.go`, `int/mappers/recipe_promotion_mapper*`, `int/cli/recipes_promote_command*` |
| S61 | wire-wave-7 | REQ-X03 | S53–S60 | 8 | light | `int/app/app.go`, `int/cli/root_command.go`, `tests/e2e/wave_07_e2e_test.go`, feature README, features index |
| S62 | fix-loop | REQ-F09 | S07, S08, S46, S54 | 8 | deep | `int/services/{fix_loop_service,fix_budget,blocked_report}*`, `int/models/blocked_report.go`, `int/repositories/blocked_report_repository*`, `int/config/fix_config*`, `int/apperrors/fix_errors.go`, `int/cli/verify_command.go` (adds `--fix-budget`; only spec in W8 to touch it) |
| S63 | update-flow | REQ-C07 | S07, S51, S52, S54, S55, S56 | 8 | deep | `int/services/{update_service,shadow_run}*`, `int/repositories/update_workspace_repository*`, `int/models/update_result.go`, `int/cli/update_command*`, `int/apperrors/update_errors.go` |
| S64 | adopt-existing | REQ-F15 | S05, S07, S54, S57 | 8 | standard | `int/services/{adopt_service,n8n_importer,script_inference}*`, `int/models/adopt.go`, `int/cli/adopt_command*`, `int/apperrors/adopt_errors.go`, `int/services/testdata/adopt/**` |
| S65 | research-staleness | REQ-C08 | S06, S30, S31, S52 | 8 | standard | `int/services/claim_recheck_service*`, `int/cli/claims_command*` |
| S66 | bench-scorecard | REQ-F13, REQ-NF04 | S21, S59 | 8 | standard | `int/services/{bench_scorecard_service,scorecard_metrics}*`, `int/models/scorecard.go`, `int/dtos/scorecard_dto.go`, `int/mappers/scorecard_mapper*`, `int/cli/bench_score_command*` |
| S67 | bench-runner | REQ-F13 | S18, S59 | 8 | deep | `int/services/{bench_runner_service,bench_isolation}*`, `int/models/bench_run.go`, `int/repositories/bench_run_repository*`, `int/cli/bench_command*`, `int/apperrors/bench_errors.go` |
| S68 | wire-wave-8 | REQ-X03 | S61–S67 | 9 | light | `int/app/app.go`, `int/cli/root_command.go`, `tests/e2e/wave_08_e2e_test.go`, feature README, features index |
| S69 | pipeline-orchestrator | REQ-C09, REQ-NF01 | S03, S29, S30, S31, S37, S38, S44, S46, S49, S51, S54, S62 | 9 | deep | `int/services/{pipeline_service,pipeline_steps}*`, `int/models/pipeline.go`, `int/apperrors/pipeline_errors.go`, `int/cli/{new,resume,research}_command*` |
| S70 | ab-paired-runner | REQ-F13 | S66, S67 | 9 | deep | `int/services/{bench_ab_service,ship_rule,counterbalance}*`, `int/models/ab_result.go`, `int/requests/bench_ab_request*`, `int/repositories/ab_result_repository*`, `int/dtos/ab_result_dto.go`, `int/mappers/ab_result_mapper*`, `int/cli/bench_ab_command*` |
| S71 | wire-wave-9 | REQ-X03 | S68–S70 | 10 | light | `int/app/app.go`, `int/cli/root_command.go`, `tests/e2e/wave_09_e2e_test.go`, feature README, features index |
| S72 | headless-exec | REQ-C10 | S07, S19, S59, S69 | 10 | deep | `int/services/exec_service*`, `int/requests/exec_request*`, `int/adapters/jsonl_event_sink*`, `int/cli/exec_command*`, `int/apperrors/exec_errors.go` |
| S73 | wire-wave-10-closeout | REQ-X03 | S71, S72 | 11 | standard | `int/app/app.go`, `int/cli/root_command.go`, `tests/e2e/wave_10_e2e_test.go`, `tests/e2e/journey_e2e_test.go`, feature README, features index |
| S74 | north-star-metric | REQ-C15 | S21, S49, S51, S55, S56 | 12 | standard | `int/services/north_star_service*`, `int/models/north_star.go`, `int/requests/north_star_request*`, `int/dtos/north_star_dto.go`, `int/mappers/north_star_mapper*`, `int/cli/metrics_command*` |
| S75 | bench-ablations | REQ-C16 | S54, S67, S69, S70, S72 | 12 | deep | `int/models/ablation.go`, `int/services/{ablation_plan,pipeline_steps,exec_service,bench_ab_service,bench_runner_service}*`, `int/requests/{exec_request,bench_ab_request}*`, `int/cli/{exec_command,bench_ab_command}*`, D30 extension: `int/services/{gap_service,design_service_inputs,verify_thresholds,verify_ladder,bench_scorecard_service,scorecard_metrics,traceability_service}*`, `int/services/lintrules/rate_limit_claim_rule*`, `int/models/{scorecard,ab_result}.go`, `int/dtos/ab_result_dto.go`, `int/mappers/ab_result_mapper*`, `int/adapters/events.go`, `int/adapters/core_adapter_imports_test.go` (D35) |
| S76 | bench-production-contribution | REQ-C17, REQ-SAFE09 | S13, S51, S55, S59 | 12 | deep | `int/services/{bench_contribution_service,anonymizer}*`, `int/models/bench_contribution.go`, `int/repositories/bench_contribution_repository*`, `int/requests/bench_contribute_request*`, `int/dtos/bench_contribution_dto.go`, `int/mappers/bench_contribution_mapper*`, `int/cli/bench_contribute_command*` |
| S77 | live-read-probe | REQ-C18 | S27, S34, S51, S52, S63, S65 | 12 | deep | `int/assets/typescript/runtime/{probe,effect_gate}*`, `int/assets/typescript/project/src/probe*`, `int/services/{live_probe_service,probe_checked_deploy,update_service}*`, `int/models/live_probe.go`, `int/repositories/live_probe_repository*`, `int/requests/probe_request*`, `int/dtos/live_probe_dto.go`, `int/mappers/live_probe_mapper*`, `int/cli/{probe_command,deploy_command}*`, `int/services/testdata/golden/typescript/**` (regenerated with `-update`, never hand-edited; D29) |
| S78 | spec-diagram | REQ-C19 | S05, S38, S50 | 12 | standard | `int/services/{spec_diagram_service,mermaid_renderer,report_render_service}*`, `int/assets/report/**`, `int/cli/diagram_command*` |
| S79 | acceptance-labels-eval-cases | REQ-C20 | S27, S35, S40, S44, S49, S53 | 12 | deep | `int/services/label_eval_case_service*`, `int/models/{eval_case,simulation}.go`, `int/repositories/{eval_repository,simulation_repository}*`, `int/assets/typescript/runtime/tracing*`, `int/assets/typescript/runtime/sim/**`, `int/cli/eval_labels_command*` |
| S80 | data-handling-disclosure | REQ-SAFE08 | S05, S23, S38, S51 | 12 | standard | `int/services/{data_handling_summary,design_service_pick}*`, `int/models/data_handling.go`, `int/repositories/data_handling_repository*` (D31), `int/dtos/design_dto.go`, `int/mappers/design_mapper*`, `int/cli/design_command*` |
| S81 | post-run-monitors | REQ-C21 | S04, S51, S55 | 12 | standard | `int/services/{monitored_deploy_service,failure_notification}*`, `int/models/notification.go`, `int/repositories/notification_repository*`, D32 extension: `int/cli/{runs_command,monitor_command}*`, `int/dtos/{deploy_dto,monitor_dto}.go`, `int/mappers/{deploy_mapper,monitor_mapper}*` |
| S82 | recipe-library-expansion | REQ-C22 | S14, S25 | 12 | standard | `int/assets/recipes/**`, `int/assets/recipe_assets*`, `int/repositories/recipe_repository_test.go`, `int/services/recipe_service_test.go`, `int/cli/recipes_command_test.go` (D33) |
| S83 | forgebench-seed-expansion | REQ-C23 | S59, S66 | 12 | standard | `int/assets/bench/**`, `int/assets/bench_assets*`, `int/repositories/bench_task_repository_test.go`, `int/repositories/bench_task_repository_seed_test.go` (D34) |
| S84 | lint-test-index | REQ-F05 | S12, S23, S39, S40, S41, S43, S46, S47 | 12 | standard | `int/services/{spec_lint_service_inputs,lint_test_index}*` |
| S85 | wire-wave-12 | REQ-X03 | S74–S84 | 13 | standard | `int/app/app.go`, `int/cli/root_command.go`, `tests/e2e/wave_12_e2e_test.go`, `int/app/app_wave_twelve_test.go` (D37), feature README, features index |

## Waves

```
W0  (2)  S01 S02                                                foundations
W1  (8)  S03 S04 S05 S06 S07 S08 S09 S10                        M0 models, state machine, core contract, sidecar protocol, cron
W2  (9)  S11 S12 S13 S14 S15 S16 S17 S18 S19                    wire W1 · L0 engine · secrets · recipes · TS+Py sidecars · adapters · prompter
W3  (8)  S20 S21 S22 S23 S24 S25 S26 S27                        wire W2 · reports · cost · L0 policy rules · use policy · slots · TS runtime
W4  (8)  S28 S29 S30 S31 S32 S33 S34 S35                        wire W3 · intake · research · quote check · reviewer · scoring · compiler · sim harness
W5  (9)  S36 S37 S38 S39 S40 S41 S42 S43 S44                    wire W4 · gaps · design · test gen · evals · L1 · L2 · L3
W6  (8)  S45 S46 S47 S48 S49 S50 S51 S52                        wire W5 · build · L4 trace/judge/acceptance · HTML · deploy · diff
W7  (8)  S53 S54 S55 S56 S57 S58 S59 S60                        wire W6 · verify ladder · monitors · versions · n8n · agent-sdk · bench tasks · promotion
W8  (7)  S61 S62 S63 S64 S65 S66 S67                            wire W7 · fix loop · update · adopt · staleness · scorecard · bench runner
W9  (3)  S68 S69 S70                                            wire W8 · pipeline (forge new / resume) · A/B
W10 (2)  S71 S72                                                wire W9 · forge exec
W11 (1)  S73                                                    wire W10 + full-journey e2e + closeout
W12 (11) S74 S75 S76 S77 S78 S79 S80 S81 S82 S83 S84            coverage follow-ups: north star · ablations · production tasks · live probe · diagram · labels→evals · data handling · post-run monitors · recipes · bench seeds · L0-07 test index
W13 (1)  S85                                                    wire W12
```

Milestone mapping: M0 ≈ W0–W3 (exit: x-posting spec passes/fails L0 correctly, S23 T-rows) · M1 ≈ W4–W5 (intake, research, gaps, design) ·
M2 ≈ W4–W8 (compiler, runtime, L1–L3, fix loop, HTML) · M3 ≈ W6–W9 (L4, ForgeBench, A/B) · M4 ≈ W6–W8 (deploy, monitors, recipes, n8n).

## Longest chain

S02 → S10 → S26 → S34 → S39 → S46 → S62 → S69 → S72 → S75 → S85 (11 specs; with wiring this sets the 14-wave depth).

## Coverage

| requirement | spec(s) |
|---|---|
| REQ-F01 | S04, S19, S25, S29 |
| REQ-F02 | S06, S30, S31 |
| REQ-F03 | S03, S06, S37 |
| REQ-F04 | S05 |
| REQ-F05 | S12, S22, S23, S84 |
| REQ-F06 | S26, S27, S34, S46 |
| REQ-F07 | S35, S39, S40, S41, S42, S43, S44, S54 |
| REQ-F08 | S21, S40, S47, S48, S49, S54 |
| REQ-F09 | S62 |
| REQ-F10 | S50 |
| REQ-F11 | S32, S33, S38 |
| REQ-F12 | S51, S55 |
| REQ-F13 | S59, S66, S67, S70 |
| REQ-F14 | S57, S58 |
| REQ-F15 | S64 |
| REQ-F16 | S60 |
| REQ-NF01 | S03, S30, S69 |
| REQ-NF02 | S34, S46 |
| REQ-NF03 | S07, S22, S38 |
| REQ-NF04 | S66 |
| REQ-SAFE01 | S24, S29 |
| REQ-SAFE02 | S24 |
| REQ-SAFE03 | S08, S17 |
| REQ-SAFE04 | S08, S27 |
| REQ-SAFE05 | S13, S23 |
| REQ-SAFE06 | S30, S31 |
| REQ-SAFE07 | S04, S23, S51 |
| REQ-SAFE08 | S80 |
| REQ-SAFE09 | S76 |
| REQ-C01 | S03 |
| REQ-C02 | S07, S17 |
| REQ-C03 | S09, S15, S16, S17 |
| REQ-C04 | S08 |
| REQ-C05 | S18, S48 |
| REQ-C06 | S14 |
| REQ-C07 | S52, S56, S63 |
| REQ-C08 | S65 |
| REQ-C09 | S69 |
| REQ-C10 | S72 |
| REQ-C11 | S10, S26 |
| REQ-C12 | S21 |
| REQ-C13 | S54 |
| REQ-C14 | S19 |
| REQ-C15 | S74 |
| REQ-C16 | S75 |
| REQ-C17 | S76 |
| REQ-C18 | S77 |
| REQ-C19 | S78 |
| REQ-C20 | S79 |
| REQ-C21 | S81 |
| REQ-C22 | S82 |
| REQ-C23 | S83 |
| REQ-X01 | S01 |
| REQ-X02 | S02 |
| REQ-X03 | S11, S20, S28, S36, S45, S53, S61, S68, S71, S73, S85 |
