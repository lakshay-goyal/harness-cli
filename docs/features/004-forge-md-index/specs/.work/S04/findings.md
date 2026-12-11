# S04 findings (codebase-explorer + lead re-checks, 2026-12-11)

## Project service today
- `ProjectService{InitProject(request) (*ProjectState, error); GetProjectStatus()}` — internal/services/shared/project_service.go:15-20
- struct `projectRepository`, `logger`, `currentTime` — project_service.go:22-26; `NewProjectService(projectRepository, logger, currentTime)` :30-40
- `InitProject` :43-57: guard :44 → `ToNewProjectState(request, currentTime())` :48 → `SaveProjectState` :50 → on error log Error "saving project state failed" :51 + `NewErrSavingProject(err)` :52 → log Info "project initialized" :55
- the service does not call `request.Validate()`; the command does (init_command.go:29) and pipeline does (pipeline_service.go:280)
- `guardProjectDoesNotExist` project_service_guards.go:6-16 (load error → `NewErrLoadingProject` :9-10; exists → `NewErrProjectAlreadyInitialized` :13, exit 4)

## Command
- `NewInitCommand(projectService shared.ProjectService)` init_command.go:17; request :26; Validate :29; `InitProject(request)` :34 (no ctx); `ToProjectStatusDTO(state)` :40; `Fprintf(command.OutOrStdout(), "Created forge project %q (phase: %s)\n", …)` :41; `--goal` :46
- no `init_command_test.go` today
- cobra sets `context.Background()` when no context was given (cobra command.go:1085-1086), so `command.Context()` is never nil under `clitest.RunCommand` (internal/cli/clitest/command_runner.go:29-48, uses `command.Execute()`)
- `ExecuteContext(ctx)` in the binary — internal/cli/execute.go:75

## Mapper / DTO
- project_mapper.go: `ToNewProjectState` :19, `ToProjectStatusDTO` :39, private helpers :54-107
- `ProjectStatusDTO` internal/dtos/shareddtos/project_status_dto.go:4-13; no init DTO

## Pipeline (forge new)
- `createProjectWhenMissing` pipeline_service.go:272-285; `_, err := service.dependencies.ProjectService.InitProject(request)` :283, outcome discarded; ctx available (:276 `stopWhenCancelled`)

## app.go
- `newApplication` :188-…; App built at :190-191 with `ProjectFileStore`; `newRepositorySet(forgeFileStore, projectFileStore)` :192; `addProjectServices(application, builtRepositories)` :193 (no error returned), `useLiveLogin` returns err :194-197
- `addProjectServices` :367-374: ProjectService :368, LoginService, PhaseService
- ProcessRunner: `addAgentAdapters` :491-498 (shared runner for candidate :493, else `processadapters.NewProcessRunner()` :498) — after addProjectServices
- `NewProcessRunner()` returns a stateless `&osProcessRunner{}` — internal/adapters/processadapters/process_runner.go:49-51
- `AbsoluteProjectDirectory` set in `addUsePolicyService` :578-584 via `filepath.Abs(Config.ProjectDirectory)`, error → `NewErrBuildingApplication(config.ProjectDirectoryEnvName, err)`
- `absoluteForgeDirectory(appConfig)` :730-736 (error → `NewErrBuildingApplication(config.ForgeDirectoryEnvName, err)`)
- `NewAppWithDependencies(appConfig, forgeFileStore, projectFileStore, logger)` :172; no hook to inject a ProcessRunner or GitRunner
- S63 candidate: `newApplication(…, &factory.sharedAdapters, …)` :1341-1342, project dir inside the forge dir :1338-1339; used for phase/spec/build/verify/simulate, never for init
- Config defaults `.forge` / `.` — internal/config/config.go:18,21; `config.Config{}` leaves both empty, `filepath.Abs("")` = cwd

## Logging
- default log level warn — internal/config/config.go:19; logger writes to stderr — internal/logger (New / parseLogLevel)

## cli_test.go
- `newTestApp` :63-71: `NewAppWithDependencies(config.Config{}, memory, memory, DiscardLogger)`
- T32 :118-136 uses `newTestProjectService(fileStore)`, expects exactly `Created forge project "demo" (phase: intake)\n` :128
- T33 :138-155 `InitProject(requests.InitProjectRequest{…})` :141
- T34 :168-193 builds its own App with `config.Config{}` :172, runs init :177, expects project store empty :189-192
- other `NewProjectService` / `InitProject`: :1044/:1045, :1266/:1267
- init through the App: :77 (newTestApp), :92 (bad name, exit 2 before the service), :177 (T34), :511 (newTestApp, FORGE_CORE=nope, exit 0 only), :1616 (newTestApp), :2155 (own App, temp project dir with LocalFileStore, :2145-2150)
- `internal/cli/sharedcommands_helpers_copied_test.go:13-15` `newTestProjectService(fileStore)` (package cli)

## Other call sites (tests)
- sharedcommands/command_test_helpers_test.go:52-55 helper; T29 :58-76 expects exactly `Created forge project "demo" (phase: intake)\n` (:67) and empty stderr (:64)
- sharedcommands/status_command_test.go:30 `InitProject`
- shared/project_service_test.go helper :18-20; `InitProject` :26,:41,:43,:54,:78,:95
- shared/phase_service_test.go:43
- pipeline/pipeline_service_fakes_test.go:109 `NewProjectService`, :177 `InitProject`, :344-350 recording wrapper implementing `InitProject(request)`
- bench/pipeline_helpers_copied_test.go:95, :267-273 same wrapper
- copied helpers, one store for everything: intake/shared_helpers_copied_test.go:36,:77-79; research :40,:146-148; bench :31,:86-88; deploy :29,:64-66
- event_log_service_test.go `assertNothingWritten` :138-157 (ListFiles("") empty) is never called after an InitProject

## Errors
- exit codes: exit_codes.go (0,1,2,3,4,…,9 DependencyUnavailable :16,10); `ExitCodeFor` :22
- `ErrProjectAlreadyInitialized` project_errors.go:6 (exit 4); `ErrSavingProject` :40-56 (exit 1, `project_save_failed`)

## e2e
- wave_01_e2e_test.go:133-157 T07 `TestInitWithProjectDirectoryOutsideStillWritesStateIntoForgeDir`: `FORGE_PROJECT_DIR=<tmp>/missing`; asserts exit 0, stdout contains line 1, `.forge/state.json`, and `<tmp>/missing` NOT created (:152-154). Origin: 002 S02 T39 / E31 "the folder is not created until something writes there" (docs/features/002-forge-v1/specs/S02-foundation-code-seams.md:308,353)
- `LocalFileStore.WriteFile` creates missing parent folders (internal/storage/local_file_store.go:44-49), so writing FORGE.md creates `<tmp>/missing`
- wave_01_e2e_test.go:322-344 T13: `FORGE_CORE=nope init demo` in a temp folder asserts exit 0 AND empty stderr (:340); a git-skip warn log (default level warn) would break it when git is missing
- other init runs check only the exit code (forge_e2e_test.go:67-85, wave_02:230, wave_04:121, …)

## Docs that show init
- docs/architecture/overview.md:63-81 (init flow, :68 `InitProject(request)`, :81 `NewProjectService(projectRepository, appLogger, time.Now)`); docs/architecture/design-patterns.md:14; docs/features/001-project-init/README.md:9; docs/forge-explained.html:332,338,507,1144

## Reusable
- `processadapters.GitRunner`, `testutil.FakeGitRunner` (S01 §4); `shared.ForgeIndexService`, `NewForgeIndexService`, `ForgeFolderPathFromProjectRoot` (S03 §4); `sharedrepositories.NewForgeIndexRepository` (S02 §4); `sharedmodels.ForgeIndexWriteResult`, `ForgeIndexWritten/Kept` (S02 §4)
- `testutil.FailingFileStore`, `testutil.ErrDiskFull`, `FixedClock`, `DiscardLogger`, `storage.NewMemoryFileStore`
- `clitest.RunCommand`; `designmodels.DesignOutcome` (design_variant.go:77) as the outcome shape
