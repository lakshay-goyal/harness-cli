# S68 · Wire wave 8

- **Feature:** 002-forge-v1 · **Tier:** light · **Wave:** 9 · **Depends on:** S61, S62, S63, S64, S65, S66, S67
- **Requirements covered:** REQ-X03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Wave 8 adds the fix loop (S62), the update flow (S63), adopting an existing workflow (S64), research re-checks (S65),
the ForgeBench scorecard (S66) and the ForgeBench runner (S67). Wave specs may not edit `app.go` or `root_command.go`
(05-architecture.md §3.2, ADR 0006), so after wave 8 none of these services is built and `forge update`, `forge adopt`,
`forge claims`, `forge bench run` and `forge bench score` do not exist. `forge verify` still uses S54's plain command,
which S61 registered (S61 §4.2), not S62's fix-loop command.

S63 needs one piece of wiring that is new logic, not a list of constructor calls: a `CandidateServicesFactory`
(S63 §4.4, `S63-update-flow.md:303`) that builds the phase, spec, build, verify and simulation services again over one
update workspace (`updates/current/candidate/…` or `…/baseline/…`), so a candidate change is built and verified away from
the live folders (PRD §8.2). S65 also asks the wiring to wrap S51's deploy service with a claim re-check
(`S65-research-staleness.md:45`, R23).

This spec wires wave 8 into the S11/S53 shape, builds the factory, and adds the real-binary tests that wave 8 handed to
wire-wave-8. S69 (`forge new`, `resume`, `research`) is in wave 9, the same wave as this spec, so it is wired by S71
(`S69-pipeline-orchestrator.md:380`), not here (Q01).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the App is built THE SYSTEM SHALL call `addWaveEightServices(application, builtRepositories, forgeFileStore)` right after S61's `addWaveSevenServices` and SHALL build, in this order, the fix loop, the claim re-check, adopt, the two bench services, the update service, and last the claim-checked deploy wrapper. |
| R02 | WHEN the fix loop is built THE SYSTEM SHALL read `config.LoadFixConfig()` and pass `FixLoopSettings{Budget: FixBudget{MaxTries, TokenBudget}, ProjectDirectory: <absolute FORGE_PROJECT_DIR>}` to `services.NewFixLoopService`. IF `NewFixLoopService` returns an error THEN the App SHALL not build and SHALL return `ErrBuildingApplication` with part `fix loop` (exit 1). |
| R03 | IF `config.LoadFixConfig()` returns an error THEN THE SYSTEM SHALL still build the App with a stand-in `FixLoopService` whose `RunFixLoop` and `VerifyUntilGreen` return that error unchanged, so `forge verify` exits 2 naming the variable (S62 §2, fix config rule) and every other command keeps working. |
| R04 | WHEN the claim re-check is built THE SYSTEM SHALL pass `ClaimRecheckSettings{WorkingDirectory: <absolute FORGE_PROJECT_DIR>}` and the eight S65 dependencies, with `App.SpecDiffService` (S53) as `SpecDiffService` (S65 §4 has no report repository). |
| R05 | WHEN adopt is built THE SYSTEM SHALL pass the S64 dependencies with both file stores and `assets.N8nNodeTypesJSON`. IF `NewAdoptService` returns an error THEN the App SHALL not build and SHALL return `ErrBuildingApplication` with part `adopt` (exit 1). |
| R06 | WHEN the bench runner is built THE SYSTEM SHALL pass `ForgeBinaryPath` from `os.Executable()`; IF `os.Executable()` fails THEN it SHALL pass `""` and still build the App, so only `forge bench run` reports it (S67 §2, exit 9). |
| R07 | WHEN the bench scorecard is built THE SYSTEM SHALL pass `OpenBenchTasks` that opens the embedded tasks for `""` and `os.DirFS(dir)` otherwise, and `OpenTaskArtifacts` that opens the seven S66 repositories over `storage.NewLocalFileStore(forgeDirectory)`. |
| R08 | WHEN `CandidateServicesFactory.OpenWorkspace(workspace, currentTime)` is called THE SYSTEM SHALL open two disk stores rooted at `<absolute FORGE_DIR>/<workspace.ForgeDirectory>` (S63: `updates/current/<name>/project/.forge`) and `<absolute FORGE_DIR>/<workspace.ProjectDirectory>` (`updates/current/<name>/project`), build a candidate App over them with the same helpers as the live App and `currentTime` as the clock of every service, and return its phase, spec, build, verify and simulation services plus spec, simulation and lock repositories on the workspace stores. |
| R09 | IF `workspace.ForgeDirectory` or `workspace.ProjectDirectory` is blank, absolute, or leaves its root (`filepath.IsLocal` false) THEN `OpenWorkspace` SHALL return `ErrInvalidInput` with field `workspace` (exit 2) and open no store. |
| R10 | WHEN a candidate App is built THE SYSTEM SHALL give it the live App's `ProcessRunner`, `CoreAdapter` and `JudgeAdapter` instead of building new ones, so one sidecar serves the whole command and `runAndClose` closes it once. IF the candidate App cannot be built THEN `OpenWorkspace` SHALL return that error unchanged. |
| R11 | WHEN the update service is built THE SYSTEM SHALL pass the S63 dependencies with the live S51 deploy service before it is wrapped (Q02) and `repositories.NewUpdateWorkspaceRepository(forgeFileStore, App.ProjectFileStore)` as `WorkspaceRepository`, and IF `NewUpdateService` returns an error THEN the App SHALL not build and SHALL return `ErrBuildingApplication` with part `update flow` (exit 1). |
| R12 | WHEN wave 8 is built THE SYSTEM SHALL replace `App.DeployService` with `services.NewClaimCheckedDeployService(<S51 deploy service>, App.ClaimRecheckService)`, so `forge deploy` re-checks claims and `undeploy`, `runs`, `approve` and `reject` pass straight through (S65 §2, deploy wrapper rule). |
| R13 | WHEN the root command is built THE SYSTEM SHALL register `forge verify` with `newVerifyCommandWithFixLoop(App.VerifyService, App.FixLoopService)` in place of S61's `newVerifyCommand`, and register `update`, `adopt`, `claims` and `bench` (with `run` from S67 and `score` from S66). |
| R14 | WHEN `make test-e2e` runs THE SYSTEM SHALL run one real-binary test for each row handed to wire-wave-8: S62 T35–T36, S63 T33, S64 T25, S65 T22–T23, S66 T21, S67 T31–T32 and S59 T23. |
| R15 | WHEN this spec is merged THE SYSTEM SHALL add the wave 8 row, the new commands and the handed-on items to `## Wiring status` in the feature README and update the features index line. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Only hot spots change: `app.go`, `root_command.go`, `cli_test.go`, the new `wave_08_e2e_test.go` and the two README files. No wave-8 file is edited. | 08-workflow.md row S68 and D19; WRITER-BRIEF §4 |
| D02 | Construction follows S11 D10 and S53: two new `repositorySet` fields, one `addWaveEightServices` call after S61's `addWaveSevenServices`, each helper ≤ 40 lines, failures are `ErrBuildingApplication{Part, Err}`. | S11 §4.1, D05; S53 §4.1; S61 §4.1 |
| D03 | The candidate graph is the live graph again, not a hand-picked copy: `OpenWorkspace` calls the same unexported `newApplication` that `NewAppWithDependencies` calls, with a config whose two folders point at the workspace. Only the three adapters are shared. This keeps "the same constructors as the app" true for every later wave without a second list to maintain. | S63 §8 wiring (`S63-update-flow.md:582`, "runs the same constructors as the app"); `.work/S68/research.md` #1 (child scope copies shared singletons) |
| D04 | `NewAppWithDependencies` keeps its signature and becomes `return newApplication(appConfig, forgeFileStore, projectFileStore, appLogger, nil, time.Now)`. `newApplication` holds today's body with two mechanical changes: `addAgentAdapters(application)` becomes `addAgentAdapters(application, shared)`, which copies the shared adapters when `shared` is not nil and otherwise runs S20's code; and the new field `App.CurrentTime` is set first, and every `time.Now` that an earlier helper in `app.go` passes as a service clock becomes `application.CurrentTime`, so a candidate App runs on the clock S63 gives `OpenWorkspace`. | S11 R03 (signature); S20 §4.1 `addAgentAdapters` (`S20-wire-wave-2.md:127`); CROSS-SPEC "extend repositorySet + addXxx helpers" |
| D05 | Sharing the core adapter matters because a sidecar core starts on first use and must be closed; a candidate App never reaches `runAndClose`. With shared adapters there is one process, closed once. | S17 R01 (`S17-sidecar-core-adapter.md:22`); S20 (runAndClose closes once) |
| D06 | `OpenWorkspace` rejects folders that are blank, absolute or escape `FORGE_DIR` before opening anything. The workspace comes from `updates/current/update.json` on disk, which is data, so the check fails closed. | 05-architecture.md §8 (fail closed, untrusted text is data); S63 §4.1 (folders are FORGE_DIR-relative) |
| D07 | `CandidateServices.SpecRepository`, `SimulationRepository` and `LockRepository` are new repository values over the workspace stores (`NewSpecRepository(candidateForgeStore)`, `NewSimulationRepository(candidateForgeStore, candidateProjectStore)`, `NewLockRepository(candidateProjectStore)`). Repositories hold no state but their store, so these equal the candidate App's own. | S05 §4; S44 (`NewSimulationRepository(forge, project)`, S45 §4.1); S14 (`NewLockRepository(projectFileStore)`, S20 §4.1) |
| D08 | A bad fix budget uses a stand-in service, like the core and judge stand-ins, so `forge version` still runs and `forge verify` reports S62's own `ErrInvalidInput` (exit 2) instead of a start-up failure (exit 1). | S20 D03; S62 R24 (`S62-fix-loop.md:43`); S11 R05 |
| D09 | The deploy wrapper is applied last and replaces `App.DeployService`, so S53's deploy, undeploy, runs, approve and reject commands use it without a root change; only `Deploy` is gated. | S65 R23, §8 (`S65-research-staleness.md:365`); S53 §4.2 |
| D10 | `forge bench` is built once as a variable: `benchCommand := newBenchCommand(App.BenchRunnerService)` then `benchCommand.AddCommand(newBenchScoreCommand(App.BenchScorecardService))`. S71 adds `ab` to the same variable. | S67 §4 (`S67-bench-runner.md:408`); S66 §8; S70 §8 |
| D11 | Working directories handed to services are absolute (`application.AbsoluteProjectDirectory` from S28 D11, `absoluteForgeDirectory` from S45). | S62 §4 (`FixLoopSettings.ProjectDirectory` absolute); CROSS-SPEC S28 item (absolute project directory); S28 D11; S45 §4.1 |
| D12 | The e2e rows reuse S11's helpers (`forgeEnvironment`, `runForgeWithEnvironment`, `writeForgeFile`, `readForgeFile`) and S53's `prepareBuiltXPostingProject` from the same `e2e` package; S61's real `forge verify` replaces any verify seeding. | S11 §4.5; S53 §8; S61 §4.4 |

## 4. Contracts

### 4.1 `internal/app/app.go` (changes on top of S61 §4.1)
```go
type App struct {
    // … every field of S02, S11, S20, S28, S36, S45, S53 and S61 …
    FixLoopService           services.FixLoopService           // S62 (or the stand-in, R03)
    ClaimRecheckService      services.ClaimRecheckService      // S65
    AdoptService             services.AdoptService             // S64
    BenchRunnerService       services.BenchRunnerService       // S67, for S70 via S71
    BenchScorecardService    services.BenchScorecardService    // S66, for S70 via S71
    CandidateServicesFactory services.CandidateServicesFactory // S63 port, built here
    UpdateService            services.UpdateService            // S63
    CurrentTime              func() time.Time                  // clock of every service: time.Now, or S63's for a candidate (D04)
    // DeployService (S53) now holds the claim-checked wrapper (R12).
}

// repositorySet gains two fields; newRepositorySet fills them.
//     blockedReportRepository repositories.BlockedReportRepository // repositories.NewBlockedReportRepository(forgeFileStore)
//     benchRunRepository      repositories.BenchRunRepository      // repositories.NewBenchRunRepository(projectFileStore)

// agentAdapters are the adapters a candidate App shares with the live App (D03, D05).
type agentAdapters struct {
    ProcessRunner adapters.ProcessRunner
    CoreAdapter   adapters.ClosableCoreAdapter
    JudgeAdapter  adapters.JudgeAdapter
}

const (
    fixLoopPart    = "fix loop"
    adoptPart      = "adopt"
    updateFlowPart = "update flow"
)
```
`NewAppWithDependencies` (D04):
```go
func NewAppWithDependencies(appConfig config.Config, forgeFileStore storage.FileStore,
    projectFileStore storage.FileStore, appLogger *slog.Logger) (*App, error) {
    return newApplication(appConfig, forgeFileStore, projectFileStore, appLogger, nil, time.Now)
}

// newApplication builds every service in dependency order. shared is nil for the live App and holds the
// live adapters for a candidate App (S63 update workspaces).
func newApplication(appConfig config.Config, forgeFileStore storage.FileStore, projectFileStore storage.FileStore,
    appLogger *slog.Logger, shared *agentAdapters, currentTime func() time.Time) (*App, error)
    // body = the old NewAppWithDependencies body; application.CurrentTime = currentTime is set first;
    // every helper's time.Now clock argument → application.CurrentTime (D04);
    // addAgentAdapters(application) → addAgentAdapters(application, shared);
    // after S61's addWaveSevenServices call:
    //     err = addWaveEightServices(application, builtRepositories, forgeFileStore)
    //     if err != nil { return nil, err }

// addAgentAdapters copies the shared adapters when given, else builds them as S20 does.
func addAgentAdapters(application *App, shared *agentAdapters) {
    if shared != nil {
        application.ProcessRunner = shared.ProcessRunner
        application.CoreAdapter = shared.CoreAdapter
        application.JudgeAdapter = shared.JudgeAdapter
        return
    }
    // … S20 body unchanged …
}
```
Wave helper (each sub-helper ≤ 40 lines, errors returned unchanged):
```go
// addWaveEightServices builds the wave 8 services (S62–S67). Update needs S61's verify, monitor and version
// services; the deploy wrapper comes last so update keeps the unwrapped deploy service (Q02).
func addWaveEightServices(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) error {
    projectDirectory := application.AbsoluteProjectDirectory // S28 D11, set in addUsePolicyService
    forgeDirectory, err := absoluteForgeDirectory(application.Config) // S45
    if err != nil {
        return err
    }
    err = addFixLoopService(application, builtRepositories, projectDirectory)
    if err != nil {
        return err
    }
    addClaimRecheckService(application, builtRepositories, projectDirectory)
    err = addAdoptService(application, builtRepositories, forgeFileStore)
    if err != nil {
        return err
    }
    addBenchServices(application, builtRepositories, projectDirectory, forgeDirectory)
    err = addUpdateService(application, builtRepositories, forgeFileStore, forgeDirectory)
    if err != nil {
        return err
    }
    application.DeployService = services.NewClaimCheckedDeployService(application.DeployService,
        application.ClaimRecheckService)
    return nil
}

// addFixLoopService builds the S62 fix loop, or a stand-in that reports a bad fix budget on first use (D08).
func addFixLoopService(application *App, builtRepositories repositorySet, projectDirectory string) error {
    fixConfig, err := config.LoadFixConfig()
    if err != nil {
        application.FixLoopService = unavailableFixLoopService{reason: err}
        return nil
    }
    fixLoopService, err := services.NewFixLoopService(services.FixLoopDependencies{
        VerifyService: application.VerifyService, PhaseService: application.PhaseService,
        SpecService: application.SpecService, IntentService: application.IntentService,
        ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
        EventSink: application.EventLogService, ProjectFileStore: application.ProjectFileStore,
        BlockedReportRepository: builtRepositories.blockedReportRepository,
        Clock: application.CurrentTime, RandomSource: rand.Reader, Logger: application.Logger,
    }, services.FixLoopSettings{
        Budget:           services.FixBudget{MaxTries: fixConfig.MaxTries, TokenBudget: fixConfig.TokenBudget},
        ProjectDirectory: projectDirectory,
    })
    if err != nil {
        return apperrors.NewErrBuildingApplication(fixLoopPart, err)
    }
    application.FixLoopService = fixLoopService
    return nil
}

// unavailableFixLoopService stands in when the fix budget settings are bad (R03).
type unavailableFixLoopService struct{ reason error }

func (service unavailableFixLoopService) VerifyUntilGreen(ctx context.Context,
    request requests.VerifyRequest) (*models.VerifyReport, *models.BlockedReport, error) {
    return nil, nil, service.reason
}

func (service unavailableFixLoopService) RunFixLoop(ctx context.Context,
    request services.FixLoopRequest) (services.FixLoopOutcome, error) {
    return services.FixLoopOutcome{}, service.reason
}
```
The other helpers, with exact arguments:

| helper | builds | arguments |
|---|---|---|
| `addClaimRecheckService(application, builtRepositories, projectDirectory)` | `App.ClaimRecheckService` | `services.NewClaimRecheckService(services.ClaimRecheckDependencies{PhaseService, ProfileService, CoreAdapter, EventSink: EventLogService, QuoteVerifierService (S36), ResearchRepository: builtRepositories.researchRepository, SpecService, SpecDiffService: application.SpecDiffService (S53)}, services.ClaimRecheckSettings{WorkingDirectory: projectDirectory}, application.Logger, application.CurrentTime)` |
| `addAdoptService(application, builtRepositories, forgeFileStore) error` | `App.AdoptService` | `services.NewAdoptService(services.AdoptDependencies{PhaseService, SpecService, SpecRepository: builtRepositories.specRepository, IntentService, IntentRepository: builtRepositories.intentRepository, VerifyService (S61), ProfileService, CoreAdapter, EventSink: EventLogService, SecretScanner: application.SecretScanner, ProjectFileStore: application.ProjectFileStore, ForgeFileStore: forgeFileStore, N8nNodeTypesJSON: assets.N8nNodeTypesJSON, Logger})`; error → part `adopt` |
| `addBenchServices(application, builtRepositories, projectDirectory, forgeDirectory)` | `App.BenchRunnerService`, `App.BenchScorecardService` | runner: `services.NewBenchRunnerService(services.BenchRunnerDependencies{ProcessRunner: application.ProcessRunner, BenchRunRepository: builtRepositories.benchRunRepository, EmbeddedTaskRepository: openBenchTaskRepository(""), OpenTaskDirectory: openBenchTaskRepository, Logger, Clock: application.CurrentTime, RandomSource: rand.Reader}, services.BenchRunnerSettings{ProjectDirectory: projectDirectory, ForgeDirectory: forgeDirectory, ForgeBinaryPath: forgeExecutablePath(), BaseEnvironment: os.Environ()})`; scorecard: `services.NewBenchScorecardService(services.BenchScorecardDependencies{OpenBenchTasks: openBenchTaskRepository, OpenTaskArtifacts: openScorecardTaskArtifacts, QuoteVerifierService: application.QuoteVerifierService}, application.Logger, application.CurrentTime)` |
| `addUpdateService(application, builtRepositories, forgeFileStore, forgeDirectory) error` | `App.CandidateServicesFactory`, `App.UpdateService` | factory: `candidateServicesFactory{liveConfig: application.Config, forgeDirectory: forgeDirectory, logger: application.Logger, shared: agentAdapters{application.ProcessRunner, application.CoreAdapter, application.JudgeAdapter}}`; service: `services.NewUpdateService(services.UpdateDependencies{PhaseService, SpecService, DeploymentRepository: builtRepositories.deploymentRepository, DeployService: application.DeployService (unwrapped), VersionService (S61), VersionRepository: builtRepositories.versionRepository (S61), SpecDiffService, MonitorService (S61), RegressionFixtureRepository: builtRepositories.regressionFixtureRepository (S61), LockRepository: builtRepositories.lockRepository (S20), ProfileService, CoreAdapter, EventSink: EventLogService, WorkspaceRepository: repositories.NewUpdateWorkspaceRepository(forgeFileStore, application.ProjectFileStore) (S63 D21), CandidateFactory: application.CandidateServicesFactory, ShadowRunService: services.NewShadowRunService(application.Logger), Logger, CurrentTime: application.CurrentTime, RandomSource: rand.Reader})`; error → part `update flow`. `--reinstall` (`ReinstallLiveVersion`) needs only `VersionRepository.FindVersionMeta` and the deploy service already passed; `--claims` is a request field (`UpdateRequest.ChangedClaims`), so neither flag needs more wiring |

`addBenchServices` uses `application.ProcessRunner` (S20's one runner) for the runner's `ProcessRunner`; S67 §8 wrote
`adapters.NewProcessRunner()`, which builds the same stateless type, and one shared value keeps the App simple.

Small functions (plain, no closures):
```go
// openBenchTaskRepository opens the embedded ForgeBench tasks for "" and a task folder otherwise (S59, S66, S67).
func openBenchTaskRepository(directory string) repositories.BenchTaskRepository {
    if directory == "" {
        return repositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory)
    }
    return repositories.NewBenchTaskRepository(os.DirFS(directory), ".")
}

// openScorecardTaskArtifacts opens the seven repositories S66 reads in one task's Forge folder.
func openScorecardTaskArtifacts(forgeDirectory string) services.ScorecardTaskArtifacts {
    taskStore := storage.NewLocalFileStore(forgeDirectory)
    return services.ScorecardTaskArtifacts{
        ProjectRepository:    repositories.NewProjectRepository(taskStore),
        IntentRepository:     repositories.NewIntentRepository(taskStore),
        ResearchRepository:   repositories.NewResearchRepository(taskStore),
        EventRepository:      repositories.NewEventRepository(taskStore),
        VariantRepository:    repositories.NewVariantRepository(taskStore),
        ReportRepository:     repositories.NewReportRepository(taskStore),
        SimulationRepository: repositories.NewSimulationRepository(taskStore, taskStore), // Q04
    }
}

// forgeExecutablePath returns this binary's path, or "" so `forge bench run` reports it (S67 R03).
func forgeExecutablePath() string {
    executablePath, err := os.Executable()
    if err != nil {
        return ""
    }
    return executablePath
}
```
If a merged repository constructor has a different argument list (for example `NewEventRepository`), follow the merged
code and keep the store; do not change the repository.

### 4.2 Candidate services factory (`internal/app/app.go`)
```go
// candidateServicesFactory builds the services of one update workspace (S63 CandidateServicesFactory).
type candidateServicesFactory struct {
    liveConfig     config.Config
    forgeDirectory string // absolute FORGE_DIR of the live App
    logger         *slog.Logger
    shared         agentAdapters
}

// OpenWorkspace builds a candidate App over the workspace folders and returns the services S63 uses.
func (factory candidateServicesFactory) OpenWorkspace(workspace models.UpdateWorkspace,
    currentTime func() time.Time) (services.CandidateServices, error) {
    err := checkWorkspaceFolders(workspace)
    if err != nil {
        return services.CandidateServices{}, err
    }
    candidateConfig := factory.liveConfig
    candidateConfig.ForgeDirectory = filepath.Join(factory.forgeDirectory, workspace.ForgeDirectory)
    candidateConfig.ProjectDirectory = filepath.Join(factory.forgeDirectory, workspace.ProjectDirectory)
    candidateForgeStore := storage.NewLocalFileStore(candidateConfig.ForgeDirectory)
    candidateProjectStore := storage.NewLocalFileStore(candidateConfig.ProjectDirectory)
    candidateApplication, err := newApplication(candidateConfig, candidateForgeStore, candidateProjectStore,
        factory.logger, &factory.shared, currentTime)
    if err != nil {
        return services.CandidateServices{}, err
    }
    return services.CandidateServices{
        PhaseService:         candidateApplication.PhaseService,
        SpecService:          candidateApplication.SpecService,
        SpecRepository:       repositories.NewSpecRepository(candidateForgeStore),
        BuildService:         candidateApplication.BuildService,
        VerifyService:        candidateApplication.VerifyService,
        SimulationService:    candidateApplication.SimulationService,
        SimulationRepository: repositories.NewSimulationRepository(candidateForgeStore, candidateProjectStore),
        LockRepository:       repositories.NewLockRepository(candidateProjectStore),
    }, nil
}

// checkWorkspaceFolders refuses workspace folders that are blank, absolute or leave FORGE_DIR (D06).
func checkWorkspaceFolders(workspace models.UpdateWorkspace) error {
    if !filepath.IsLocal(workspace.ForgeDirectory) || !filepath.IsLocal(workspace.ProjectDirectory) {
        return apperrors.NewErrInvalidInput(workspaceField, workspaceOutsideForgeMessage)
    }
    return nil
}

const (
    workspaceField               = "workspace"
    workspaceOutsideForgeMessage = "update workspace folders must be relative paths inside the Forge folder"
)
```
`filepath.IsLocal` (Go ≥ 1.20, standard library) is false for `""`, absolute paths and paths that climb out with `..`.
`config.Config.ProjectDirectory` and `ForgeDirectory` are the S02 fields; the candidate config keeps every other field
of the live config (log level, and so on). The candidate App also builds its own wave-8 services, including an update
service with its own factory; nothing calls them, and building them does no I/O.

### 4.3 `internal/cli/root_command.go`
```go
    recipesCommand := newRecipesCommand(application.RecipeService)                            // S61, unchanged
    recipesCommand.AddCommand(newRecipesPromoteCommand(application.RecipePromotionService))   // S61, unchanged
    benchCommand := newBenchCommand(application.BenchRunnerService)                           // S67: has "run"
    benchCommand.AddCommand(newBenchScoreCommand(application.BenchScorecardService))          // S66

    rootCommand.AddCommand(
        // … every command up to S61, except S61's newVerifyCommand(application.VerifyService) entry …
        newVerifyCommandWithFixLoop(application.VerifyService, application.FixLoopService), // S62
        newUpdateCommand(application.UpdateService),                                       // S63
        newAdoptCommand(application.AdoptService),                                         // S64
        newClaimsCommand(application.ClaimRecheckService),                                 // S65: adds "recheck"
        benchCommand,
    )
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge verify` | none | S54 flags + `--fix-budget <n>` (0–10) | S62 §4 | S54's codes, plus 7 for `ErrFixBudgetExhausted`; 2 with a bad `FORGE_FIX_*` (R03) |
| `forge update` | `"<change>"` (0 or 1) | `--trigger user_request\|monitor_alert\|research_expiry`, `--reinstall`, `--claims <C7,C12>`, `--detail`, `--check`, `--abort`, `--json` (S63 §4; the command owns the flags, wiring passes only `UpdateService`) | S63 §4 | 0, 1, 2, 3, 4, 5, 6, 7, 9, 10 |
| `forge adopt` | `<path>` | `--kind auto\|n8n\|script`, `--name`, `--json` | S64 §4 | 0, 1, 2, 3, 4, 6, 7, 9, 10 |
| `forge claims recheck` | none | `--all` | S65 §4.7 | 0, 1, 2, 3, 7, 9, 10 |
| `forge bench run` | none | `--tasks`, `--filter`, `--out`, `--parallel`, `--task-timeout`, `--binary`, `--label` | S67 §4 | 0, 1, 2, 3, 4, 9, 10 |
| `forge bench score` | `<run-dir>` | `--tasks`, `--task` (repeatable), `--skip-citation-check` | S66 §4.6 | 0, 1, 2, 3, 7, 9, 10 |
| `forge deploy` | — | S51 flags | S51 §4.8; now `ErrClaimsBlockDeploy` first when claims changed or are unconfirmed | S51's codes, plus 7 (S65) |

`execute.go` does not change: `runAndClose` still closes `App.CoreAdapter` once, and candidate Apps share it.

### 4.4 e2e (`tests/e2e/wave_08_e2e_test.go`, `//go:build e2e`)
Reuses S11's helpers, S53's `prepareBuiltXPostingProject` and S61's real `forge verify` path (D12). Adds:
```go
// scriptedWaveEightEnvironment writes scriptJSON to <dir>/core_script.json and returns forgeEnvironment(dir,
// "FORGE_PROJECT_DIR="+dir, "FORGE_CORE=scripted", "FORGE_CORE_SCRIPT="+<file>, "FORGE_JUDGE=scripted",
// "FORGE_DEPLOYER=fake") plus extra.
func scriptedWaveEightEnvironment(t *testing.T, workingDirectory string, scriptJSON string, extra ...string) []string

// writeFakeForgeBinary writes an executable shell script to <dir>/fake-forge.sh that prints lines to stdout,
// prints "FORGE_DIR=$FORGE_DIR" as its last line and exits with exitCode; it returns the path.
func writeFakeForgeBinary(t *testing.T, directory string, lines []string, exitCode int) string
```
The core scripts follow S07 §4.5 (the format S36 and S53 use). The scripted builder entry for T06 returns the fixed
`draft` body once; for T07 it returns a still-failing new body on every call (`max_uses` 0). Shell scripts are skipped
with `t.Skip` on Windows (`runtime.GOOS == "windows"`), like S53's fake binaries.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/app/app.go` | changed | wiring | §4.1, §4.2 | itself (S53 shape) |
| 2 | `internal/cli/root_command.go` | changed | cli | §4.3 | itself |
| 3 | `internal/cli/cli_test.go` | changed | test | T01–T05 | itself |
| 4 | `tests/e2e/wave_08_e2e_test.go` | new | e2e | §4.4 helpers and T06–T16 | `tests/e2e/wave_06_e2e_test.go` |
| 5 | `docs/features/002-forge-v1/README.md` | changed | docs | `## Wiring status`: wave 8 row, new commands, S69 → S71, `ab` → S71 | itself |
| 6 | `docs/features/README.md` (features index) | changed | docs | 002 line lists wave 8 wired | itself |
| 7 | `docs/features/002-forge-v1/built/S68-wire-wave-8.md` | new | docs | what was wired, the factory, the deploy wrapper | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `FORGE_FIX_MAX_TRIES=99` | App builds; `forge version` exit 0; `forge verify` exit 2, `Error:` names `FORGE_FIX_MAX_TRIES` and `must be between 0 and 10` |
| E02 | workspace `{ForgeDirectory: "../outside", ProjectDirectory: "updates/current/candidate/project"}` (valid pair: `updates/current/candidate/project/.forge` + `updates/current/candidate/project`) | `OpenWorkspace` returns `ErrInvalidInput` field `workspace`, exit 2; no folder created |
| E03 | workspace with an absolute folder or `""` | same as E02 |
| E04 | valid candidate workspace with its own `spec.yaml` | candidate `SpecRepository.FindSpec()` returns the workspace spec; the live store is not read or written |
| E05 | candidate build fails (for example a candidate folder that cannot be made absolute) | `OpenWorkspace` returns the `ErrBuildingApplication` unchanged; S63 R09 fails the update with it |
| E06 | `FORGE_CORE=sidecar-ts` during `forge update` | the candidate and baseline Apps use the live core adapter; one sidecar starts; closed once at exit |
| E07 | claim C7 changed since the last verify report, `forge deploy --target local-cron` | exit 7 naming C7; fake scheduler state unchanged; `forge undeploy`, `forge runs`, `forge approve`, `forge reject` behave as S51 |
| E08 | `forge update` installs a candidate while a claim is unconfirmed | install uses the unwrapped deploy service (Q02), so the workflow is not left undeployed half-way |
| E09 | `os.Executable()` fails | App builds; `forge bench run` exit 9 (S67 R03) |
| E10 | `forge bench --help` | lists `run` and `score` (`ab` arrives with S71) |
| E11 | `forge verify --fix-budget 11` | exit 2 field `fix-budget`, before any verify work (S62 R25) |
| E12 | ctrl-C during `forge update` | exit 10 from S63; no wiring code swallows the cancel |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02, R04, R05, R06, R07, R11 | command | TestNewAppWithDependenciesBuildsEveryWaveEightService | `internal/cli/cli_test.go` | no error; `FixLoopService`, `ClaimRecheckService`, `AdoptService`, `BenchRunnerService`, `BenchScorecardService`, `CandidateServicesFactory`, `UpdateService`, `DeployService` non-nil |
| T02 | R03 | command | TestAppBuildsWithABadFixBudgetAndVerifyReportsIt | `internal/cli/cli_test.go` | `t.Setenv("FORGE_FIX_MAX_TRIES", "99")`; app builds; `RunWithApp(…, "verify", "--fix-budget", "1")` reaches the stand-in and returns exit 2 with stderr naming `FORGE_FIX_MAX_TRIES` (E01) |
| T03 | R08, R10 | command | TestCandidateFactoryOpensServicesOnTheWorkspaceFolders | `internal/cli/cli_test.go` | `FORGE_DIR` = `t.TempDir()/.forge`; the test writes the S05 x-posting `spec.yaml` under `updates/current/candidate/project/.forge/` with `storage.NewLocalFileStore`; `OpenWorkspace({Name: "candidate", ForgeDirectory: "updates/current/candidate/project/.forge", ProjectDirectory: "updates/current/candidate/project"}, testutil fixed clock)` returns no error; candidate `SpecRepository.FindSpec()` returns it; live `FindSpec` returns `fs.ErrNotExist`; a phase started through the candidate `PhaseService` records the fixed clock's time in the candidate `state.json` (E04) |
| T04 | R09 | command | TestCandidateFactoryRefusesWorkspaceFoldersOutsideForgeDirectory | `internal/cli/cli_test.go` | table: `../outside`, `/tmp/x`, `""` in either field → `*apperrors.ErrInvalidInput` field `workspace`, `ExitCode() == 2`; no folder created (E02, E03) |
| T05 | R13 | command | TestRootCommandRegistersWaveEightCommands | `internal/cli/cli_test.go` | `NewRootCommand(app)` finds `update`, `adopt`, `claims recheck`, `bench run`, `bench score`; `verify` has the `--fix-budget` flag (E10) |
| T06 | R13, R14 | e2e | TestVerifyRepairsAFailingNodeWithTheScriptedBuilder | `tests/e2e/wave_08_e2e_test.go` | S62 T35: built project with a failing `draft` body; scripted builder returns the fixed body; `forge verify --layer L1` exit 0; stdout has `fix loop: 1 of 3 tries used` |
| T07 | R13, R14 | e2e | TestVerifyWritesABlockedReportWhenTheFixBudgetRunsOut | `tests/e2e/wave_08_e2e_test.go` | S62 T36: builder always returns a still-failing new body; `--fix-budget 2`; exit 7; `reports/blocked-*.json` names node, assertion and 2 attempts |
| T08 | R08, R10, R11, R13, R14 | e2e | TestUpdateFlowOnRealBinary | `tests/e2e/wave_08_e2e_test.go` | S63 T33: deployed project (build → verify → simulate → accept → deploy with `FORGE_DEPLOYER=fake`); `forge update "also post to LinkedIn"` exit 0 and `updates/current/update.json` status `canary`; candidate files exist under `updates/current/candidate/`; `forge update --check` prints the canary progress; `forge update --abort` exit 0 and the live `spec.yaml` hash equals the original (E06) |
| T09 | R05, R13, R14 | e2e | TestAdoptN8nWorkflowOnRealBinary | `tests/e2e/wave_08_e2e_test.go` | S64 T25: `forge init`, copy `internal/services/testdata/adopt/lead_reply.n8n.json`, `forge adopt lead_reply.n8n.json` writes `intent.yaml` with `assumed: true` and `spec.yaml`, prints `L0:`, exits 0 or 6 with a report file; second `forge adopt` exit 4 |
| T10 | R04, R13, R14 | e2e | TestClaimsRecheckConfirmsAStaleClaimWithScriptedCore | `tests/e2e/wave_08_e2e_test.go` | S65 T22: scripted researcher returns the same claim, scripted judge, page text seeded in `research/pages/<sha256>.txt`: exit 0, `C7  confirmed`, `stale` false in `claims.jsonl` |
| T11 | R12, R14 | e2e | TestDeployStopsWhenABoundClaimChanged | `tests/e2e/wave_08_e2e_test.go` | S65 T23: scripted researcher returns a new limit for C7 bound by `publish`; `forge claims recheck`, then `forge deploy --target local-cron` exit 7 naming C7; fake scheduler state unchanged; `forge runs` still exit 0 (E07) |
| T12 | R07, R13, R14 | e2e | TestBenchScoreReadsASeededRunDirectory | `tests/e2e/wave_08_e2e_test.go` | S66 T21: fixture run dir with one complete task (`<task-id>/workspace/.forge/`) and one missing its `workspace/.forge/` folder (S66 R04, E05) → blocked row, withheld line, exit 7; `--task <complete> --skip-citation-check` → exit 0 and headline lines |
| T13 | R06, R13, R14 | e2e | TestBenchRunWithFakeForgeBinaryWritesRunFolder | `tests/e2e/wave_08_e2e_test.go` | S67 T31: `writeFakeForgeBinary` (two JSONL lines, exit 8); `forge bench run --binary <script> --filter job-search-agent` exit 0; `run.json` `completed`; `stdout.jsonl` saved; printed `FORGE_DIR` is `<run-dir>/job-search-agent/workspace/.forge` (S67 D02/D18) |
| T14 | R14 | e2e | TestBenchRunWithDependencyFailureExitsNine | `tests/e2e/wave_08_e2e_test.go` | S67 T32: script prints one line and exits 9: task `error_infra`/`dependency_unavailable`, `run.json` `incomplete`, exit 9 |
| T15 | R14 | e2e | TestBenchRunRefusesABrokenTaskFolder | `tests/e2e/wave_08_e2e_test.go` | S59 T23: `forge bench run --tasks <dir>` with a task of `schema_version: 2` → non-zero exit, stderr names the file |
| T16 | R03 | e2e | TestForgeVersionWorksWithABadFixBudget | `tests/e2e/wave_08_e2e_test.go` | `FORGE_FIX_MAX_TRIES=abc forge version` exit 0, stderr empty (E01) |
| T17 | R15 | doc check | none (reviewer check) | `docs/features/002-forge-v1/README.md` | `grep -n "wire-wave-8" docs/features/002-forge-v1/README.md` prints the wave 8 row with S69 → S71 |

## 8. Out of scope
- Any change to wave-8 source files (S62–S67 own them), including `verify_command.go`.
- **S69 `forge new`, `resume`, `research`** and S70 `forge bench ab`: wave 9, wired by S71 (Q01). S71 gets
  `App.FixLoopService` for S69's verify step and `benchCommand` for `ab`.
- Review items, not wiring: S63 workspace store placement (D21), S62 re-entrant `RunVerification`, S62's use of S46's
  unexported `buildNodePrompt`, S65's "any verify clears" gate, S67 isolation by folder and env only.
- **For S71 (wire-wave-9):** pass `App.FixLoopService`, `App.BenchRunnerService` and `App.BenchScorecardService`; add
  `newBenchABCommand` to the `benchCommand` variable; add `addWaveNineServices` after `addWaveEightServices`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | The caller's brief asked S68 to wire S69 (`new`, `resume`, `research`). S69 is in wave 9 with S68. | Not here: a spec may not rely on a same-wave spec (WRITER-BRIEF §4) and S69 §8 names S71. REVIEW FLAG for the orchestrator. |
| Q02 | Should `forge update` install through the claim-checked deploy service? | No: S63 undeploys before it deploys the candidate, so a claim block there would leave the workflow undeployed. Update gets the S51 service; `forge deploy` gets the wrapper. REVIEW FLAG for RW2. |
| Q03 | Should a bad fix budget stop start-up? | No: stand-in (D08), so only `forge verify` fails, with S62's exit 2. |
| Q04 | Which store is the "project" store of the scorecard's simulation repository? | The task's Forge folder for both, because S66 passes only that folder and reads only Forge-side files. |

## 10. Verification
```bash
gofmt -l . && go build ./... && go vet ./... && go vet -tags e2e ./...
go test ./internal/app/... ./internal/cli/...
go test -tags e2e -run 'TestVerifyRepairs|TestVerifyWritesABlocked|TestUpdateFlowOnRealBinary|TestAdoptN8n|TestClaimsRecheck|TestDeployStops|TestBenchScore|TestBenchRun|TestForgeVersionWorksWithABadFixBudget' -v ./tests/e2e/...
FORGE_FIX_MAX_TRIES=abc ./bin/forge version; echo "exit $?"   # exit 0
./bin/forge bench --help                                       # lists run and score
grep -n "wire-wave-8" docs/features/002-forge-v1/README.md
make verify
```

## 11. Research notes
- Candidate graph = child scope that copies the live adapters and rebuilds the rest (D03, D05): `.work/S68/research.md` #1.
