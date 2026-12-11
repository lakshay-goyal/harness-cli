# 06 · Context: what exists today (checked 2026-12-11 on branch feature/004-forge-md-index, after df747fc)

Facts only, each `path:line`. Later stages read this file instead of re-exploring; writers re-check any
line they depend on.

## Today

### forge init and forge new
- `NewInitCommand(projectService shared.ProjectService)` — `internal/cli/sharedcommands/init_command.go:17`; calls `projectService.InitProject(request)` with no context (:34); maps with `ToProjectStatusDTO` (:40); prints `Created forge project %q (phase: %s)\n` to `command.OutOrStdout()` (:41); `--goal` flag (:46).
- `ProjectService` interface — `internal/services/shared/project_service.go:15-20`; `NewProjectService(projectRepository, logger, currentTime)` (:30-40); `InitProject` = guard → map → save → log (:43-57); guard `guardProjectDoesNotExist` — `project_service_guards.go:6-16` (exit 4 when state.json exists).
- `InitProjectRequest`: `maxProjectNameLength = 60`, `maxProjectGoalLength = 500` — `internal/requests/init_project_request.go:11-12`; the goal is only length-checked (:33), so it may hold line breaks or be empty.
- Goal saved as `ProjectState.Goal` — struct `internal/models/sharedmodels/project_state.go:81`, field `:84`; copied by `ToNewProjectState` — `internal/mappers/sharedmappers/project_mapper.go:28`.
- `forge new` creates a missing project through the same method: `createProjectWhenMissing` — `internal/services/pipeline/pipeline_service.go:279-284` (validates, then `InitProject(request)`, outcome discarded; it already has `ctx`). `forge new` prints progress through its own printer — `internal/cli/pipelinecommands/new_command.go:90`; it never prints the init line.
- Command contexts: `Execute` uses a signal context — `internal/cli/execute.go:41-44`; `RunWithApp` uses `context.Background()` (:50); the root runs `ExecuteContext(ctx)` (:75), so `command.Context()` is set in the binary and in `runForge` tests.

### Stores and configuration
- Two stores: forge store (`FORGE_DIR`, default `.forge`) and project store (`FORGE_PROJECT_DIR`, default `.`) — `internal/config/config.go:15-30`; built in `internal/app/app.go:162-168`; `App.ProjectFileStore` field :65-67.
- `FileStore` interface — `internal/storage/file_store.go:16` (ReadFile, WriteFile, FileExists, AppendFile, ListFiles, DeleteFile, RootDirectory); a missing file is an error matching `fs.ErrNotExist` (:11-14).
- `ProjectRepository` — `internal/repositories/sharedrepositories/project_repository.go:16` (Save, Find, Exists, StorageLocation); constructor :27; `state.json` const :13.
- `.forge/.gitignore` writer that keeps user lines — `internal/repositories/sharedrepositories/credentials_repository.go:76` (`ignoreCredentialsInGit`).

### Running programs
- `ProcessRunner{Run, LookPath}` — `internal/adapters/processadapters/process_runner.go:38-43`; `ProcessRequest.WorkingDirectory` "" = Forge's own folder (:22); a non-zero exit is data, not an error (:143-155).
- `NodeRunner` over `ProcessRunner`, holding the program's command line, a named timeout and no business rules — `internal/adapters/processadapters/node_runner.go:13-55`; returns a typed apperror for a failed `--version`.
- No code runs git or looks for `.git` today (searched `git`, `.git`, `GitRunner`: no production hit).

### Phases (where index points come from)
- `PhaseService` — `internal/services/shared/phase_service.go:19-36`; methods run one at a time (:17-18); `CompletePhase` (:135-160) is the only place a phase becomes `passed` (:156).
- `CompletePhase` callers: intake `intake_service.go:1130`; research `gap_service.go:1096`, `gap_service_ablation.go:154`; design `design_service.go:312`; build `build_service.go:175`; verify `verify_service.go:835`, `bench/ablation_plan.go:216`; simulate `verify/acceptance_service.go:449`, `monitor/update_service.go:1280`; deploy `deploy/deploy_service.go:1201`. Monitor never calls it.
- Phase files (forge store unless noted): `intent.yaml` (`intakerepositories/intent_repository.go:19`); `research/claims.jsonl`, `reference.json`, `gaps.json`, `brief.md` (`researchrepositories/research_repository.go:19-22`); `spec.yaml` (`design/design_service.go:49`), `traceability.json` (`designrepositories/traceability_repository.go:16`), `data_handling.json` (`designrepositories/data_handling_repository.go:16`); project store: `src/nodes/<id>/body.ts` (`build/node_body_writer.go:27,55`), `prompts/` (`build/typescript_target_definitions.go:72`), compile output in the project store by default (`build/build_service.go:33`); `reports/verify-<time>.json` (`verifyrepositories/report_repository.go:19`); `sim/<run-id>/` (`models/verifymodels/simulation.go:15-20`); `deploy/deployment.json` (`deployrepositories/deployment_repository.go:13`), `versions/live.json` (`deployrepositories/version_repository.go:19`).

### Agent prompts
- `ProfileService.GetSystemPrompt` — `internal/services/shared/profile_service.go:33` (interface), :115-132 (reads the profile's prompt file; blank is an error). Built at `internal/app/app.go:410`.
- Its only callers (all builder-side): `intake/intake_service.go:662`, `research/research_facet_service_guards.go:118`, `research/gap_service.go:438`, `design/design_service.go:420`, `build/build_service.go:192`, `verify/fix_loop_service.go:293`, `monitor/update_service.go:819`, `monitor/claim_recheck_service.go:253`, `adopt/script_inference.go:111`.
- Prompts NOT from it: core judge fixed prompt — `adapters/judgeadapters/core_judge_adapter.go:70`; use-policy classifier, run as profile name `interviewer` — `services/shared/use_policy_service.go:25,426`; golden-case generator, profile name `verifier` — `services/verify/eval_set_generator.go:42,197`; spec reviewer only calls `GetProfile` — `services/design/spec_review_service.go:76`.
- Profile names — `internal/models/sharedmodels/agent_profile.go:8-14` (interviewer, researcher, architect, builder, verifier, judge, spec_reviewer).
- Builder read denylist: `.forge/judge/**`, `.forge/acceptance/**`, `.forge/sessions/**`, `evals/**` — `internal/assets/profiles/builder.yaml`; the interviewer has no tools (`interviewer.yaml`, `allowed_tools: []`).
- Agents run with the project folder as working directory — `internal/adapters/coreadapters/core_adapter.go:47`, set from `internal/app/app.go:636`.

### Wiring order in app.go
- `newApplication` (:189) order: `addProjectServices` (:194) → … → `addAgentServices` (:201, ProfileService :410) → … → `addAgentAdapters` (:211, `ProcessRunner` :498, or shared :493) → `addUsePolicyService` (:216, `AbsoluteProjectDirectory` :584).
- `addProjectServices` (:367-374) builds ProjectService (:368), LoginService, PhaseService (:371); returns no error today.
- `absoluteForgeDirectory(appConfig)` — `app.go:730-736`.
- The S63 candidate App calls `newApplication` again over workspace stores — `app.go:1330-1345`; its project folder is inside the forge folder (:1339). The update service is built on the live App (:1293), so it uses the live ProfileService.
- Update workspaces copy fixed lists that do not include FORGE.md — `internal/repositories/monitorrepositories/update_workspace_repository.go:27-31`.

## Reference examples

| New file | Copy |
|---|---|
| `processadapters/git_runner.go` (+test) | `processadapters/node_runner.go`, test fake `nodeRunnerFakeProcessRunner` in `node_runner_test.go:17` |
| `sharedrepositories/forge_index_repository.go` | `sharedrepositories/project_repository.go`; keep-user-lines logic from `credentials_repository.go:76` |
| `shared/forge_index_service.go` | `shared/project_service.go` + guards |
| `shared/forge_index_phase_service.go`, `forge_index_profile_service.go` | `deploy/versioned_deploy_service.go:24-55` |
| `sharederrors/forge_index_errors.go`, `git_errors.go` | `sharederrors/project_errors.go:41-56` (`ErrSavingProject`) |
| `sharedmodels/project_init_outcome.go` | `designmodels/design_variant.go:77` (`DesignOutcome`) |
| `shareddtos/project_init_dto.go`, mapper additions | `shareddtos/project_status_dto.go`, `sharedmappers/project_mapper.go` |
| `assets/forge_index_assets.go` | `assets/profile_assets.go:1-8` |
| `testutil/git_fakes.go` | `testutil/core_fakes.go` (exported recording fakes) |
| `tests/e2e/forge_md_e2e_test.go` | `tests/e2e/forge_e2e_test.go:64-80`, helpers `runForgeBinary` (:42-62), `forgeEnvironment` (`wave_01_e2e_test.go:27-37`) |

## Reusable code
- `ProcessRunner.Run` / `LookPath` — `process_runner.go:38-43`: the git runner's only dependency.
- `neutraliseGoalTags` — `services/shared/use_policy_service.go:458`: copy for `<project_index>` neutralising (same package, so a shared helper is possible).
- `clitest.RunCommand(t, command, stdin, args...)` — `internal/cli/clitest/command_runner.go:29`.
- `testutil.FixedClock`, `DiscardLogger`, `FailingFileStore` (used at `cli_test.go:285`), `storage.NewMemoryFileStore`.
- Per-package `newTestProjectService` helpers: `services/shared/project_service_test.go:18`, `cli/sharedcommands/command_test_helpers_test.go:52-55`, `cli/sharedcommands_helpers_copied_test.go:15`, and `shared_helpers_copied_test.go` in intake (:79), research (:148), bench (:88), deploy (:66).

## Traps
- **Test call sites change.** `NewProjectService`: `app.go:368` and test sites `cli_test.go:1044,1266`, `services/pipeline/pipeline_service_fakes_test.go:109`, `services/bench/pipeline_helpers_copied_test.go:95` plus the helpers above. `InitProject`: `cli_test.go:141,1045,1267`, `sharedcommands/status_command_test.go:30`, `shared/project_service_test.go:26,41,43,54,78,95`, `shared/phase_service_test.go:43`, `pipeline_service_fakes_test.go:177,350`, `bench/pipeline_helpers_copied_test.go:273`, `shared_helpers_copied_test.go` in intake :36, research :40, bench :31, deploy :29.
- **`*_helpers_copied_test.go` are hand copies**, not generated (`docs/architecture/overview.md:60-61`); each copy is edited by hand.
- **Exact-output tests**: T32 `cli_test.go:118-136` expects exactly `Created forge project "demo" (phase: intake)\n`; T34 `cli_test.go:168-192` expects an empty project store (:189-192). Both change on purpose (R10, R04).
- **Shared memory store in tests**: helpers that pass one store as both forge and project store will see FORGE.md at the root; `assertNothingWritten` in `services/shared/event_log_service_test.go:138-156` fails on any root file.
- **Real git from the App in tests**: `newTestApp` uses `config.Config{}` (`cli_test.go:64-71`), so the project folder is Forge's own working folder. Tests that run `init` through the App: `cli_test.go:77,92,177,511,1616,2155` (D26).
- **e2e**: 20 `init` call sites in 10 files run in `t.TempDir()` (not a git repo), e.g. `forge_e2e_test.go:67`; with git present they now get a real `.git`. None asserts an empty stderr straight after init; stderr-empty checks exist at `wave_01_e2e_test.go:313,340`, `wave_03_e2e_test.go:45,56`, `wave_08_e2e_test.go:594`, so re-check them.
- **Prompt equality tests are safe**: design, gap and facet tests compare `SystemPrompt` to the constant their own fake ProfileService returns (`design_service_test.go:324`, `gap_service_test.go:115`, `research_facet_service_test.go:375`); the decorator wraps only the real service.
- **No shared fakes**: there is no fake `ProcessRunner`, `ProfileService` or `PhaseService` in `internal/testutil`; each package has private ones (e.g. `design_service_fakes_test.go:276,361`).
- **Wiring order**: ProjectService is built before `ProcessRunner` and `AbsoluteProjectDirectory` (see above).
- **`services/shared` imports no adapter package today**; depguard allows `harness_cli/...` (`.golangci.yml:136-145`) and the phase rule denies only later service phases, so importing `processadapters` is allowed.

## Open
- Whether `git` is on PATH in CI (not checked). e2e assertions on the `Git: initialized` line must skip, with a message, when `exec.LookPath("git")` fails.
- Whether `validators.RequireMaxLength` counts bytes or runes (not read); does not change the design (the goal stays one line).
