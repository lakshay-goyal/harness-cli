# Slice 17: direct build for Node and Python; one product program

Ledger: S01-001, 013, 014, 080 to 089, 109 to 111, 114, 118, 135, 141, 147; S05-100, 101, 110, 111.
Spec: S01 Part B steps 4 and 6 ("Build directly, with three runtimes", "Later stages use the same product"), ADRs. Depends on slice 6 (pinned versions/local env), slice 8 (lint/build check), slice 14a (runtime). Frameworks finished here: TypeScript (Node) and plain Python; CrewAI/LangGraph/n8n/Agent SDK keep today's path labelled "converted, not tested" until slices 19-22 (S01-087).

## Facts
- Build phases: `internal/services/build/build_service.go:89-140` (compile default TS `:109`, node tests `:117`, build nodes `:124`, compile+export `:128`, secrets/gate `:132`); defaults `:28-29` (`""` = typescript); guard `:142-147`.
- Export today: `internal/services/build/framework_export_service.go:70-105` ExportFramework, `:126-131` compileExport, `:145-165` portEveryBody, `:200-225` portOneBody, `:109-123` CheckFrameworkCanExport; type `internal/types/services_build.go:108-115`.
- Compile: `compile-target/compile_service.go:27-35` CompileTarget, `:97-145` Compile, `:288-302` default target, `:305-316` output store `exports/<fw>`, `:135-137` load check, `:167-180` CheckTargetCanCompile; targets registered `internal/app/app.go:903-927`, build wiring `:885-895,1069-1085`; `compile-target/python/target.go:82-110,222`; `compile-target/typescript/target.go:25-38`.
- Framework rules: `compile-target/framework.go:4-16` (`exports/<framework>`, TS skips export); `internal/services/intake/framework_choice.go:84-88` IsPythonFamilyFramework, `:38-48` FrameworkOf (blank defaults typescript); `FrameworkOptions` `internal/models/intakemodels/intent_contract.go:46-58`.
- Assets/layout: `internal/assets/typescript_template_assets.go:6-16`; `internal/assets/python_assets.go:5-24`; `internal/assets/typescript/project/src/main.ts`, `package.json.tmpl`; `internal/assets/python/project/common/main.py` (only `--check`/`--run-once`), `{python,crewai,langgraph}/{orchestrator.py,requirements.txt}`, `internal/assets/agentsdk_assets.go:10`.
- Fixed program paths: `internal/models/verifymodels/simulation.go:22` CompiledEntryFile="src/main.ts"; simulate `internal/services/simulate/simulation_service.go:367-386`, guard `simulation_service_guards.go:31-39`; verify `llm_eval_service.go:54,572-578`, `agent_sdk_eval_runner.go:243`; deploy `deploy_service.go:116-123,698-739,1162-1184`, guards `deploy_service_guards.go:116-142`, RunnableProject `internal/types/services_deploy.go:206-211`.
- Docs/ADRs: `docs/features/005-framework-export/decisions.md:3,5` (D1671/D1673 replaced); install ADR exists `docs/decisions/0010-install-packages-in-the-project.md`.
- Tests/goldens: `tests/internal/services/build/{compile_service_test,compile_service_python_test,python_target_test,typescript_target_test,typescript_target_golden_test,framework_export_service_test,build_service_test,build_service_export_test}.go`; goldens `tests/internal/services/build/testdata/golden/{typescript,n8n,...}`; CLI `tests/internal/cli/buildcommands/*`; e2e `tests/e2e/framework_fixed*.go`, `journey_e2e_test.go`.

## Behaviour
1. Add `BuildStrategy` (`Framework()` string; `Build(ctx, *BuildRun) (buildmodels.BuildResult, error)`). Three runtime families: Node (typescript, agent-sdk), Python (python, crewai, langgraph), n8n. Six strategies registered in `internal/app/app.go`; missing strategy is typed `framework_has_no_strategy` internal error, never a fallback to TypeScript.
2. Every strategy follows the same order: check framework, compile blocks, run whole workflow with sample data, builder writes remaining parts, test each part, run whole workflow again, check framework. Each strategy builds the demo design without calling another strategy.
3. TypeScript: move today's build into the Node strategy with unchanged output (goldens byte-identical). Python: write Python directly with the builder (`framework_export_service` translation `portEveryBody` removed); add a test runner and `--proof` test mode to `main.py` next to `--check`/`--run-once`; shared case JSON files read by Node and Python runners (same cases). Builder prompt names only its family's language.
4. Until CrewAI/LangGraph/n8n/Agent SDK strategies are finished (slices 19-22) they keep today's path and their results say "converted, not tested", never "tested"/"done"; verify/simulate report the tested folder as evidence. New `CheckTarget`/verify/simulate/build tests cover this distinction.
5. One `productProgram(target)` used by verify, simulate and deploy replaces fixed `src/main.ts`: typescript/agent-sdk test `node src/main.ts --proof <case>`, regular scheduler; python/crewai/langgraph test `<environment>/python main.py --proof <case>`, regular scheduler. New framework needs name in FrameworkOptions, strategy, detector, block writers, framework page, pinned version, product program, one bench request.
6. Write ADR `docs/decisions/0011-build-directly-for-each-framework.md` (replaces D1671/D1673, three runtimes, shared cases, no translation) and ensure ADR 0010 covers npm ci/Agent SDK.
7. Demo intent designs and `CheckSpec` accepted specs compile for TypeScript and Python (S05-110/111, S05-100/101) with shared cases giving same expected results.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | BuildStrategy interface/families; all six registered; missing gives framework_has_no_strategy; no TS fallback |
| T2 | TS strategy output equals old goldens; builds without calling another strategy |
| T3 | Python direct build (no portEveryBody; no TypeScript intermediate), main.py test mode reads shared case files; builder language per family |
| T4 | Shared case files same results Node/Python runner; unfinished frameworks labelled converted, not tested |
| T5 | productProgram used by verify/simulate/deploy for each target; wrong framework/missing strategy refused |
| T6 | ADR 0011 exists and docs updated; demo design + CheckSpec accepted examples compile in TS and Python |
| T7 | Framework addition checklist reflected in tests (one request per framework etc.) |

## Out of scope
CrewAI/LangGraph/n8n/Agent SDK direct engines (19-22), proof sheet (18), blocks content (16), templates/SETUP (23).
