# S85 · Wire wave 12

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 13 · **Depends on:** S74, S75, S76, S77, S78, S79, S80, S81, S82, S83, S84
- **Requirements covered:** REQ-X03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Wave 12 (S74–S84) closed eleven PRD statements the coverage audit found uncovered (decisions.md D27, D28). Wave specs
may not edit `app.go` or `root_command.go` (05-architecture.md §3.2, ADR 0006), so after wave 12 none of the new
services is built and none of the new commands exists. Each spec handed its wiring to this one in its §8, and each
handed its real-binary rows to `tests/e2e/wave_12_e2e_test.go`.

This wave is harder to wire than the earlier ones for three reasons, so the order of the calls in `newApplication`
matters and is fixed here:
- Five wave 12 specs **decorate or replace** a service that an earlier wave already built and handed to other
  services: the lint service (S84, used by design and verify), the design service (S80, used by the pipeline and `forge diff`),
  the report renderer (S78, used by the verify ladder) and the deploy service (S75's ablation guard, S81, S77). A decorator built after its
  consumers would never be used, so it must be built before them (§4.1).
- S77 R31 makes `LiveProbeService` an **optional** field of S63's `UpdateDependencies`, and S68 already builds that service
  in wave 8. The probe service must therefore exist before wave 8, and because a missing wire no longer fails start-up
  (an update that must probe a read node then fails with exit 9 at run time), a wiring test must prove the field is set (T14a).
- Four commands are **replaced**, not added: `design`, `deploy`, `runs` and `monitor`. Registering both versions makes
  Cobra keep two commands with one name.

Like S73, S85 owns `app.go`, `root_command.go`, `cli_test.go`, the e2e file, the feature README and the features index.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the App is built THE SYSTEM SHALL call the wave 12 helpers at the places listed in §4.1, in that order, and SHALL build every wave 12 service once. |
| R02 | WHEN the lint service is built THE SYSTEM SHALL use `services.NewTestIndexedSpecLintService` with the same rule list as before, `App.PhaseService`, `App.ProjectFileStore`, the eval repository and `services.NewEventLogTrajectorySource(<event repository>, App.SpecService)`, in the place where S20's `addLintService` builds it today, so design, verify and `forge lint` all use it. |
| R03 | WHEN the design service is built THE SYSTEM SHALL wrap it with `services.NewDisclosingDesignService` right after wave 5, store the decorator in `App.DisclosingDesignService`, and replace `App.DesignService` with it, so `forge diff`, the S69 pipeline and `forge exec` all get the same disclosure and guard. |
| R04 | WHEN the report renderer is built THE SYSTEM SHALL use `services.NewReportRenderServiceWithDiagram` with `App.SpecService` and `App.SpecDiagramService` instead of `services.NewReportRenderService`, so `forge report` and the verify ladder page get the diagram section. |
| R05 | WHEN the App is built THE SYSTEM SHALL build `App.LiveProbeService` before wave 8, set `UpdateDependencies.LiveProbeService` to it in `newUpdateDependencies` (the one place `addUpdateService` gets its struct from), and register `newProbeCommand`. |
| R06 | WHEN the deploy service is decorated THE SYSTEM SHALL chain, from inner to outer, S51's service, S75's `NewAblationGuardedDeployService(<S51>, App.PhaseService)`, S65's claim check (both built where S68 builds the claim check), S81's monitors and S77's probe, and SHALL store the outermost value in both `App.DeployService` and `App.ProbeDeployService`, so `deploy`, `undeploy`, `runs`, `approve` and `reject` all get it. |
| R07 | WHEN the root command is built THE SYSTEM SHALL register the new constructors **instead of** the old ones for `design`, `deploy`, `runs` and `monitor`, and SHALL register `probe`, `diagram`, `metrics`, `eval` and `bench contribute`. |
| R08 | WHEN the notification services are built THE SYSTEM SHALL build `NewNotificationRepository`, `NewFailureNotificationService` and `NewFailureNotificationQueryService`, and give the query service to the `runs` and `monitor` commands and the decorated deploy service to `runs`, `undeploy`, `approve` and `reject`. |
| R09 | WHEN the north star service is built THE SYSTEM SHALL use `services.NewLocalNorthStarProjectOpener()` and `App.CurrentTime`, and register `newMetricsCommand` with `App.AbsoluteProjectDirectory` as the default folder. |
| R10 | WHEN the label service is built THE SYSTEM SHALL use the S49 acceptance repository, a new `SimulationNodeInputReader` and the S40 eval repository, and register `newEvalCommand`. |
| R11 | WHEN the contribution service is built THE SYSTEM SHALL use the S51 run repository, the S55 regression fixture repository, a task repository over `<absolute FORGE_DIR>/contributions/bench`, and `os.UserHomeDir()` (blank when unknown), and add `newBenchContributeCommand` to the `bench` command. |
| R12 | WHEN the App is built THE SYSTEM SHALL perform S75's §8 wiring steps 1–8 (§4.4): the no-research lint, traceability, verify, fix loop, design (wrapped by S80's `NewDisclosingDesignService` with the shared data-handling summary service) and gap services, the ablated pipelines, `ExecDependencies.AblatedPipelineServices` and `ProjectDirectory`, and the ablated bench runner in `BenchABDependencies`; step 9 is R06. The no-research lint service is S84's `NewTestIndexedSpecLintService` and differs from the live one in the L0-06 rule only. |
| R13 | IF any wave 12 constructor returns an error THEN THE SYSTEM SHALL return `apperrors.NewErrBuildingApplication(<part name>, err)` (exit 1) from app building, and SHALL never ignore it. |
| R14 | WHEN the root command is built THE SYSTEM SHALL contain each command name once at every level, so no replaced command exists twice. |
| R15 | WHEN S63 builds a candidate App (S68 D03) THE SYSTEM SHALL build the wave 12 services for it too, from the candidate's own absolute folders and clock, and nothing SHALL call them. |
| R16 | WHEN `make test-e2e` runs THE SYSTEM SHALL run every e2e row the wave 12 specs handed over (28 rows, §7) in `tests/e2e/wave_12_e2e_test.go`, plus one help test for the new commands. |
| R17 | IF a handed-over row needs Node ≥ 22.18 and Node is missing THEN THE SYSTEM SHALL skip it with `node >= 22.18 not available`, and the README SHALL list it as NOT RUN, never as passed. |
| R18 | WHEN this spec is merged THE SYSTEM SHALL add the wave 12 row, every new command and the open review items of §9 to the feature README, and update the features index. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Only owned files change: `app.go`, `root_command.go`, `cli_test.go`, `wave_12_e2e_test.go`, the feature README, the features index, and the built note. `execute.go`, `config.go`, the Makefile and the glossary do not change: no new env var, no new exit code, no new target. | 08-workflow.md row S85 and D19; WRITER-BRIEF §4 |
| D02 | Deploy chain, inner to outer: S51 → S75 ablation guard → S65 claim check → S81 monitors → S77 probe. Reasons: the S75 guard sits directly on S51 so every outer layer sees its refusal (S75 R37, §8 step 9); S65 and S81 return a plain `DeployService`, which would hide `DeployWithProbe`, so the probe is outermost; S81 only acts after `StartRun` and `DecideRun`, which S75, S65 and S77 pass through, so only the places of the guard and the probe matter; the probe is read-only and fails before the claim re-check spends tokens. Every command that takes a deploy service (`deploy` through `ProbeDeployService`; `undeploy`, `runs`, `approve`, `reject` through `DeployService`) gets the outermost value. | S75 R37 and §8 step 9; S77 D12; S81 D03; S65 §4 (`S65-research-staleness.md:252`); CROSS-SPEC.md R-W12a, "S77 → S85" |
| D03 | S68 builds S65's wrapper at the end of `addWaveEightServices`; S85 changes that one statement so S65 wraps `NewAblationGuardedDeployService(<S51>, application.PhaseService)` instead of S51 directly, and wraps the two newer decorators in `addWaveTwelveServices`, after wave 10. S63's update service keeps the unwrapped S51 deploy service (S68 Q02), as before, because it is built before that statement. | S68 §4.1 (`S68-wire-wave-8.md:123-148`); S75 §8 step 9 |
| D04 | The lint swap changes the body of S20's `addLintService`, not a later reassignment, because design (wave 5) and verify (wave 7) copy `App.SpecLintService` when they are built. Every part it needs (phase service, spec service, event and eval repositories) is built before it. `NewEventLogTrajectorySource` is a plain constructor, so calling it again beside S61's call is safe. | S20 (`S20-wire-wave-2.md:104-109`); S45 (`S45-wire-wave-5.md:130`); S61 R04, `S61-wire-wave-7.md:124`; S84 §8 |
| D05 | The design decorator is built right after `addWaveFiveServices`, and `App.DesignService` is replaced by it, so every later consumer (S69 pipeline in wave 9, `forge diff`, S72 exec) gets it with no extra argument. | S80 §8 ("pass `disclosingDesignService` … to `newDiffCommand` and to the S69 pipeline") |
| D06 | The diagram service is built before wave 6, because `addAcceptanceAndReport` builds the report renderer and needs it. That helper changes one call: `NewReportRenderService` → `NewReportRenderServiceWithDiagram` with the same six arguments plus the two new ones. | S78 §8; S53 (`S53-wire-wave-6.md:127`) |
| D07 | The probe service is built before `addWaveEightServices`. S68's inline `UpdateDependencies` literal in `addUpdateService` moves unchanged into `newUpdateDependencies(application, builtRepositories, forgeFileStore) services.UpdateDependencies`, which adds `LiveProbeService: application.LiveProbeService`; `addUpdateService` builds its struct only through it (same pattern as D08). Because S77 R31 made the field optional, `NewUpdateService` no longer catches a missing wire, so T14a tests the function. S77's wiring text says `CurrentTime: time.Now`; S85 passes `application.CurrentTime`, as every service does (S68 D04), so a candidate App has one clock. | S77 §8 and R31; S68 D04, §4.1 row `addUpdateService`; CROSS-SPEC.md R-W12b |
| D08 | S75's steps need the dependency structs of existing builders. S85 extracts each struct into one function (`newGapDependencies`, `newDesignDependencies`, `newVerifyDependencies`, `newFixLoopDependencies`, `newPipelineDependencies`, `newBenchRunnerDependencies`) that the original helper also calls. This is a pure refactor with no value change; the ablated copy differs only in the swapped field. | S75 §8 (steps 1–8); simple-code rule (one job per function) |
| D09 | The no-research lint service uses S84's `NewTestIndexedSpecLintService` with the swapped rule list and the same other arguments as the live one, so an ablation differs from the normal arm only in what it ablates. | S75 §8 step 1 (as revised); S84 §8; CROSS-SPEC.md R-W12a; PRD :705 |
| D10 | The no-research design service is wrapped with `NewDisclosingDesignService` around the **same** `DataHandlingSummaryService` the live decorator uses (kept in the unexported `App.dataHandlingSummaryService`), so an ablated run keeps the data-handling guard (a safety check is never ablated). | S75 §8 step 5 (as revised) and last bullet; S80 R14; CROSS-SPEC.md R-W12a |
| D11 | S75's eight steps are split: the services that only need wave 8 (lint, traceability, verify, fix loop, design, gap, ablated bench runner) are built in `addAblationServices` before wave 9, because `BenchABDependencies` is built in wave 9; the ablated pipelines are built in `addWaveNineServices` right after `addPipelineService`, because they need its dependencies; `addWaveTenServices` passes the map and the project folder to exec. | S75 §8 steps 6–8; S71 (`S71-wire-wave-9.md:63-90`); S73 §4.1 |
| D12 | The no-research fix loop uses the same bad-budget stand-in as S68 (`unavailableFixLoopService`) when `FORGE_FIX_MAX_TRIES` is bad, so an ablated run fails the same way. | S68 D08; S71 R06 |
| D13 | `newMetricsCommand` gets `App.AbsoluteProjectDirectory`, not S74's `config.ProjectDirectory`, so a relative `FORGE_PROJECT_DIR` is absolute like every other service. | S74 §4.4 and §8; S28 D11 |
| D14 | S76's `OpenContributionTasks` is a method value of one small struct (`contributionTaskOpener{forgeDirectory}.Open`), not a closure. | S76 §4 (`OpenContributionTasks func() BenchTaskRepository`); simple-code rule (no nested closures) |
| D15 | Each handed-over e2e row keeps its owner's test name and gets one S85 test id; the owner's id is in the last column. S84's row has a sentence instead of a name, so S85 names it `TestLintAfterBuildCatchesADeletedGeneratedTest`. | S74–S84 §7 e2e rows |
| D16 | Items S85 cannot decide (§9 Q08, Q09) go to the feature README as open review items for the RFC and branch review. S79 Q07 (held-out inputs visible to the builder) is closed inside S79: recorded inputs live in `.forge/judge/sim-inputs/<sim-run>/<fire>/inputs.jsonl`, which S08 denies to the builder, so S85 changes no profile and carries no item for it. | S79 D18, Q07; CROSS-SPEC.md "S79 Q07 RESOLVED" |

## 4. Contracts

### 4.1 `internal/app/app.go` (changes on top of S73 §4.1)
New parts and fields:
```go
const (
    liveProbePart       = "live probe"
    postRunMonitorsPart = "post-run monitors"
    ablationsPart       = "ablations"
)

type App struct {
    // … every field up to S73 …
    NorthStarService                services.NorthStarService                // S74
    NoResearchSpecLintService       services.SpecLintService                 // S75, the live lint rules with L0-06 swapped
    AblatedBenchRunnerService       services.AblatedBenchRunnerService       // S75
    AblatedPipelineServices         map[string]services.PipelineService      // S75, one per name in models.Ablations
    BenchContributionService        services.BenchContributionService        // S76
    LiveProbeService                services.LiveProbeService                // S77
    ProbeDeployService              services.ProbeDeployService              // S77, the outermost deploy decorator
    SpecDiagramService              services.SpecDiagramService              // S78
    LabelEvalCaseService            services.LabelEvalCaseService            // S79
    DisclosingDesignService         services.DisclosingDesignService         // S80
    FailureNotificationQueryService services.FailureNotificationQueryService // S81
    FailureNotificationService      services.FailureNotificationService      // S81
    dataHandlingSummaryService      services.DataHandlingSummaryService      // S80, shared by the live and the no-research design decorators (D10)
    noResearchServices              services.NoResearchServices              // S75 steps 4-6, read by addWaveNineServices (§4.4)
}

// repositorySet gains four fields; newRepositorySet fills them.
//     notificationRepository      repositories.NotificationRepository      // NewNotificationRepository(forgeFileStore)
//     liveProbeRepository         repositories.LiveProbeRepository         // NewLiveProbeRepository(forgeFileStore)
//     dataHandlingRepository      repositories.DataHandlingRepository      // NewDataHandlingRepository(forgeFileStore)
//     benchContributionRepository repositories.BenchContributionRepository // NewBenchContributionRepository(forgeFileStore)
```
Order of the calls in `newApplication`. Bold lines are new calls; the others exist already. A change inside an existing helper is named in the right column.

| order | call | wave 12 change |
|---|---|---|
| 1 | `addLintService` (S20, position unchanged) | **R02**: builds `NewTestIndexedSpecLintService` (§4.2) |
| 2 | `addWaveFiveServices` | none |
| 3 | **`addDisclosingDesignService(application, builtRepositories)`** | **R03**, D05 |
| 4 | **`addSpecDiagramService(application, builtRepositories)`** | **R04**, D06 |
| 5 | `addWaveSixServices` | `addAcceptanceAndReport` calls `NewReportRenderServiceWithDiagram` |
| 6 | `addWaveSevenServices` | none |
| 7 | **`addLiveProbeService(application, builtRepositories, forgeFileStore) error`** | **R05**, D07 |
| 8 | `addWaveEightServices` | `addUpdateService` builds its struct with `newUpdateDependencies`, which sets `LiveProbeService` (**R05**, D07); the last statement becomes `NewClaimCheckedDeployService(NewAblationGuardedDeployService(application.DeployService, application.PhaseService), application.ClaimRecheckService)` (**R06**, D03) |
| 9 | **`addAblationServices(application, builtRepositories, forgeFileStore) error`** | **R12**, D11 |
| 10 | `addWaveNineServices` | builds the ablated pipelines and gives `BenchABDependencies.AblatedBenchRunner` |
| 11 | `addWaveTenServices` | `ExecDependencies` gains `AblatedPipelineServices` and `ProjectDirectory` |
| 12 | **`addWaveTwelveServices(application, builtRepositories, forgeFileStore) error`** | north star, labels, contributions, notifications, deploy chain |

The helpers, each with one job and at most 40 lines:
```go
// addDisclosingDesignService wraps the S38 design service with S80's data-handling disclosure (R03).
func addDisclosingDesignService(application *App, builtRepositories repositorySet) {
    dataHandlingSummaryService := services.NewDataHandlingSummaryService(services.DataHandlingSummaryServiceDependencies{
        SpecRepository: builtRepositories.specRepository, SpecService: application.SpecService,
        VariantRepository:      builtRepositories.variantRepository,
        DataHandlingRepository: builtRepositories.dataHandlingRepository,
        Logger: application.Logger, Clock: application.CurrentTime,
    })
    application.dataHandlingSummaryService = dataHandlingSummaryService // D10: the no-research design reuses it
    application.DisclosingDesignService = services.NewDisclosingDesignService(services.DisclosingDesignServiceDependencies{
        Inner: application.DesignService, DataHandling: dataHandlingSummaryService, Logger: application.Logger,
    })
    application.DesignService = application.DisclosingDesignService
}

// addSpecDiagramService builds the Mermaid diagram service (S78) before the report renderer needs it (R04).
func addSpecDiagramService(application *App, builtRepositories repositorySet) {
    application.SpecDiagramService = services.NewSpecDiagramService(application.SpecService,
        builtRepositories.variantRepository, application.ProjectFileStore, application.SecretScanner, application.Logger)
}

// addLiveProbeService builds the live read probe (S77) before the update service needs it (R05).
func addLiveProbeService(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) error {
    forgeDirectory, err := absoluteForgeDirectory(application.Config) // S45
    if err != nil {
        return err
    }
    liveProbeService, err := services.NewLiveProbeService(services.LiveProbeDependencies{
        SpecService: application.SpecService, LiveProbeRepository: builtRepositories.liveProbeRepository,
        NodeRunner: application.NodeRunner, ProjectFileStore: application.ProjectFileStore,
        ForgeFileStore: forgeFileStore, SecretScanner: application.SecretScanner,
        LookupEnvironment: os.LookupEnv, Logger: application.Logger,
        CurrentTime: application.CurrentTime, RandomSource: rand.Reader,
    }, services.LiveProbeSettings{
        ForgeDirectory: forgeDirectory, ProjectDirectory: application.AbsoluteProjectDirectory,
        Timeout: services.LiveProbeTimeout,
    })
    if err != nil {
        return apperrors.NewErrBuildingApplication(liveProbePart, err)
    }
    application.LiveProbeService = liveProbeService
    return nil
}
```
`application.CurrentTime` is set before the first of these helpers runs (S68 D04, `newApplication` takes the clock), as in S68.
```go
// newUpdateDependencies returns S68's UpdateDependencies for the S63 update service, plus S77's optional probe (R05, D07).
// addUpdateService builds its struct only through this function, so T14a can prove the probe is wired.
func newUpdateDependencies(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) services.UpdateDependencies
```
Its body is S68's literal (`S68-wire-wave-8.md:195`) unchanged, plus `LiveProbeService: application.LiveProbeService`.

### 4.2 The lint service (R02)
```go
// addLintService builds the L0 lint service with the post-build test index (S84). Before the build it lints like S12.
func addLintService(application *App, builtRepositories repositorySet) {
    application.SpecLintService = newTestIndexedLintService(application, builtRepositories,
        newLintRules(application.CostService, application.SecretScanner))
}

// newTestIndexedLintService is the one place that calls S84's constructor, for the live and the no-research rule lists.
func newTestIndexedLintService(application *App, builtRepositories repositorySet, lintRules []lintrules.Rule) services.SpecLintService {
    trajectorySource := services.NewEventLogTrajectorySource(builtRepositories.eventRepository, application.SpecService)
    return services.NewTestIndexedSpecLintService(builtRepositories.specRepository, builtRepositories.intentRepository,
        builtRepositories.researchRepository, lintRules, application.CurrentTime, application.Logger,
        application.PhaseService, application.ProjectFileStore, builtRepositories.evalRepository, trajectorySource)
}
```

### 4.3 Notifications and the deploy chain (R06, R08)
```go
// addWaveTwelveServices builds the wave 12 services that need nothing after wave 10 (S74, S76, S79, S81, S77 chain).
func addWaveTwelveServices(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) error {
    addNorthStarService(application)
    addLabelEvalCaseService(application, builtRepositories, forgeFileStore)
    err := addBenchContributionService(application, builtRepositories)
    if err != nil {
        return err
    }
    err = addNotificationServices(application, builtRepositories)
    if err != nil {
        return err
    }
    return addDeployDecorators(application)
}

// addNotificationServices builds the failure policy and its query side (S81).
func addNotificationServices(application *App, builtRepositories repositorySet) error {
    failureNotificationService, err := services.NewFailureNotificationService(services.FailureNotificationDependencies{
        IntentRepository: builtRepositories.intentRepository, RunRepository: builtRepositories.runRepository,
        NotificationRepository: builtRepositories.notificationRepository,
        Clock: application.CurrentTime, Logger: application.Logger,
    })
    if err != nil {
        return apperrors.NewErrBuildingApplication(postRunMonitorsPart, err)
    }
    queryService, err := services.NewFailureNotificationQueryService(builtRepositories.notificationRepository, application.Logger)
    if err != nil {
        return apperrors.NewErrBuildingApplication(postRunMonitorsPart, err)
    }
    application.FailureNotificationService = failureNotificationService
    application.FailureNotificationQueryService = queryService
    return nil
}

// addDeployDecorators chains S81 and S77 around the deploy service that wave 8 already wrapped
// with S75's ablation guard and S65's claim check (D02, D03).
func addDeployDecorators(application *App) error {
    monitoredDeployService, err := services.NewMonitoredDeployService(application.DeployService,
        application.MonitorService, application.FailureNotificationService, application.Logger)
    if err != nil {
        return apperrors.NewErrBuildingApplication(postRunMonitorsPart, err)
    }
    probeDeployService := services.NewProbeCheckedDeployService(monitoredDeployService, application.LiveProbeService)
    application.ProbeDeployService = probeDeployService
    application.DeployService = probeDeployService
    return nil
}
```
```go
// addNorthStarService builds the read-only metric service (S74). The opener is the local one.
func addNorthStarService(application *App) {
    application.NorthStarService = services.NewNorthStarService(services.NewLocalNorthStarProjectOpener(),
        application.Logger, application.CurrentTime)
}

// addLabelEvalCaseService builds the service that turns acceptance labels into eval cases (S79).
func addLabelEvalCaseService(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) {
    application.LabelEvalCaseService = services.NewLabelEvalCaseService(application.SpecService,
        builtRepositories.acceptanceRepository, repositories.NewSimulationNodeInputReader(forgeFileStore),
        builtRepositories.evalRepository, application.SecretScanner, application.Logger)
}

// contributionTaskOpener opens the S59 task repository over <FORGE_DIR>/contributions/bench (D14).
type contributionTaskOpener struct{ forgeDirectory string }

// Open returns a fresh task repository on the contributions folder.
func (opener contributionTaskOpener) Open() repositories.BenchTaskRepository {
    return repositories.NewBenchTaskRepository(os.DirFS(filepath.Join(opener.forgeDirectory,
        repositories.BenchContributionsDirectory)), ".")
}
```
`addBenchContributionService` builds `services.NewBenchContributionService(services.BenchContributionDependencies{RunRepository:
builtRepositories.runRepository, RegressionFixtureRepository: builtRepositories.regressionFixtureRepository,
IntentRepository: builtRepositories.intentRepository, SpecService: application.SpecService, SpecRepository:
builtRepositories.specRepository, BenchContributionRepository: builtRepositories.benchContributionRepository,
OpenContributionTasks: contributionTaskOpener{forgeDirectory: forgeDirectory}.Open, SecretScanner:
application.SecretScanner, Logger: application.Logger, CurrentTime: application.CurrentTime},
services.BenchContributionSettings{HomeDirectory: homeDirectoryOrBlank()})`. `homeDirectoryOrBlank()` returns
`os.UserHomeDir()` or `""` when it fails (E06). `forgeDirectory` comes from `absoluteForgeDirectory`. It returns nothing
to handle (no constructor error), apart from the `absoluteForgeDirectory` error, which it returns wrapped by `NewErrBuildingApplication`.

### 4.4 The ablation services (R12)
```go
// addAblationServices builds the no-research services and the ablated bench runner (S75 steps 1-6 and 8).
func addAblationServices(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) error

// newNoResearchLintRules returns newLintRules(...) with the rule whose ID() is "L0-06" replaced by
// lintrules.NewAblatedRateLimitClaimRule(models.AblationNoResearch). Every other rule is the same value.
func newNoResearchLintRules(costService services.CostService, secretScanner services.SecretScanner) []lintrules.Rule
```
Steps, in order (each error is wrapped with `ablationsPart` and returned):
| step | call | result |
|---|---|---|
| 1 | `newTestIndexedLintService(application, builtRepositories, newNoResearchLintRules(...))` (D09) | `App.NoResearchSpecLintService` |
| 2 | `services.NewAblatedTraceabilityService(intentService, specService, researchRepository, traceabilityRepository, logger, models.AblationNoResearch)` | local value |
| 3 | `services.NewVerifyService(newVerifyDependencies(...))` with `LintService` and `TraceabilityService` replaced by steps 1 and 2 | local value |
| 4 | the fix loop built from `newFixLoopDependencies(...)` with `VerifyService` = step 3, or the S68 stand-in (D12) | local value |
| 5 | `services.NewDesignService(newDesignDependencies(...))` with `SpecLintService` = step 1, wrapped by `NewDisclosingDesignService(services.DisclosingDesignServiceDependencies{Inner: <that>, DataHandling: application.dataHandlingSummaryService, Logger: application.Logger})` (D10) | local value |
| 6 | `services.NewAblatedGapService(newGapDependencies(...), models.AblationNoResearch, logger, application.CurrentTime)` | local value |
| 7 | `services.NewAblatedBenchRunnerService(newBenchRunnerDependencies(...), <S68 BenchRunnerSettings>)` | `App.AblatedBenchRunnerService` |
Steps 4 to 6 are stored together as `services.NoResearchServices{GapService, DesignService, FixLoopService}` in the unexported `App` field
`noResearchServices` (§4.1), read by `addWaveNineServices`. S75 §8 step 9 (the deploy guard) is not built here; it is the wave 8 edit of §4.1 row 8:
```go
// addAblatedPipelines builds one pipeline per ablation name from the same dependencies as the live pipeline (S75 step 7).
func addAblatedPipelines(application *App, builtRepositories repositorySet) error {
    ablatedPipelines, err := services.NewAblatedPipelineServices(newPipelineDependencies(application, builtRepositories),
        services.PipelineSettings{ProjectDirectory: application.AbsoluteProjectDirectory}, application.noResearchServices)
    if err != nil {
        return apperrors.NewErrBuildingApplication(ablationsPart, err)
    }
    application.AblatedPipelineServices = ablatedPipelines
    return nil
}
```
Edits to existing helpers: `addWaveNineServices` calls `addAblatedPipelines` after `addPipelineService` and gives
`AblatedBenchRunner: application.AblatedBenchRunnerService` to `BenchABDependencies`; `addWaveTenServices` adds
`AblatedPipelineServices: application.AblatedPipelineServices` and `ProjectDirectory: application.AbsoluteProjectDirectory`
to `ExecDependencies`.

### 4.5 `internal/cli/root_command.go`
```go
    benchCommand.AddCommand(newBenchContributeCommand(application.BenchContributionService)) // S76

    rootCommand.AddCommand(
        // … every command up to S73 with its line unchanged, except the four replaced below. The S45/S53 lines
        // newDiffCommand(application.DesignService), newUndeployCommand(application.DeployService),
        // newApproveCommand(application.DeployService) and newRejectCommand(application.DeployService) stay
        // exactly once and now receive the disclosing decorator and the outermost deploy chain (D02, D05) …
        newDeployCommandWithProbe(application.ProbeDeployService), // S77, replaces newDeployCommand
        newRunsCommandWithNotifications(application.RunQueryService, application.DeployService,
            application.FailureNotificationQueryService), // S81, replaces newRunsCommand
        newMonitorCommandWithNotifications(application.MonitorService,
            application.FailureNotificationQueryService), // S81, replaces newMonitorCommand
        newDisclosedDesignCommand(application.DisclosingDesignService), // S80, replaces newDesignCommand
        newProbeCommand(application.LiveProbeService),                  // S77
        newDiagramCommand(application.SpecDiagramService),              // S78
        newMetricsCommand(application.NorthStarService, application.AbsoluteProjectDirectory), // S74
        newEvalCommand(application.LabelEvalCaseService),               // S79
    )
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge probe` | none | `--node` (repeatable), `--json` | S77 §4.10 | 0, 1, 2, 3, 6, 9, 10 |
| `forge deploy` | none | `--target`, `--json`, `--probe` | S77 §4.9 | S51's, plus 6, 10 |
| `forge diagram` | none | `--variant a\|b\|c`, `--out file.mmd` | S78 §4 | S78's |
| `forge metrics north-star` | `[<project-dir>…]` | `--json` | S74 §4.4 | 0, 1, 2, 3 |
| `forge eval labels` | none | none | S79 §4 | S79's |
| `forge bench contribute` | `<run-id>` | `--consent`, `--category`, `--difficulty`, `--feasibility`, `--redact` | S76 §4 | S76's |
| `forge design data-handling` | none | none | S80 §4 | 0, 3, 4 |
| `forge runs`, `forge monitor` | as before | as before | S51 / S55 output plus S81's `Notifications (n new):` block when something is unseen | as before |
| `forge exec`, `forge bench ab` | as before | plus `--ablation <name>` | S75 §4 | S75's (2 for an unknown name, 6 for an ablated candidate) |

`execute.go`, `config.go` and the Makefile do not change (D01).

### 4.6 e2e (`tests/e2e/wave_12_e2e_test.go`, `//go:build e2e`)
Reuses S11's helpers, S68's `scriptedWaveEightEnvironment`, S71's `waveNinePipelineScript`, `writeAllGatesApprovedAnswers` and `buildForgeBinary`,
and S73's `requireNodeForJourney`, `writeJourneyPersona` and `prepareBenchChildLayout`. Adds one helper:
```go
// requireNodeForWaveTwelve skips the test with "node >= 22.18 not available" when Node is missing or older (R17).
// It calls requireNodeForJourney, so the reason text is the same in every wave.
func requireNodeForWaveTwelve(t *testing.T)
```
Each handed row is one test function named in §7. The owner's row says what to set up; S85 does not change the scenario.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/app/app.go` | changed | wiring | §4.1–§4.4: parts, fields, four repository fields, the new helpers, the extracted dependency functions (D08) and `newUpdateDependencies` (D07), the edits to `addLintService`, `addAcceptanceAndReport`, `addUpdateService`, the last statement of `addWaveEightServices` (S75 guard, D03), `addWaveNineServices`, `addWaveTenServices` and the call order of §4.1 | itself (S73 shape) |
| 2 | `internal/cli/root_command.go` | changed | cli | §4.5: swap four constructors, add the rest | itself |
| 3 | `internal/cli/cli_test.go` | changed | test | T01–T13, T03a | itself |
| 3b | `internal/app/app_wave_twelve_test.go` | new | test | T14, T14a (D37) | `internal/cli/cli_test.go` |
| 4 | `tests/e2e/wave_12_e2e_test.go` | new | e2e | §4.6 and T15–T43 | `tests/e2e/wave_10_e2e_test.go` |
| 5 | `docs/features/002-forge-v1/README.md` | changed | docs | `## Wiring status`: wave 12 row, the new commands, the replaced commands, NOT RUN rows, open review items (§9) | itself |
| 6 | `docs/features/README.md` (features index) | changed | docs | 002 line lists wave 12 wired | itself |
| 7 | `docs/features/002-forge-v1/built/S85-wire-wave-12.md` | new | docs | what was wired, the call order, what did not run | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `forge deploy` without `--probe` | S51's behaviour; no `connectors.json` needed; the probe service is never called |
| E02 | a replaced command is registered twice | `NewRootCommand` must not contain it: T07 fails on any repeated name at any level |
| E03 | `forge undeploy`, `runs start`, `approve`, `reject` | all get `App.DeployService`, the same outermost chain, so monitors run after approve and reject (S81 T34) |
| E04 | a candidate App (S63) | builds the same services from its own folders; the probe settings are absolute and not the live folders; nothing calls them |
| E05 | bad `FORGE_FIX_MAX_TRIES` | the live and the no-research fix loop are both the stand-in; an ablated `forge exec` fails with the same exit 2 as an unablated one |
| E06 | `os.UserHomeDir()` fails | `HomeDirectory` is blank; `forge bench contribute` still works (S76 handles blank) |
| E07 | Node missing | rows marked "node" skip with `node >= 22.18 not available`; the others run; the README lists the skipped ones as NOT RUN |
| E08 | `NewLiveProbeService` rejects its settings | S85 passes absolute folders and the fixed timeout, so only a wiring bug can fail it; the error becomes exit 1 naming `live probe` |
| E09 | any wave 12 constructor fails | app building returns `ErrBuildingApplication` naming the part (exit 1); no partial App is used (T14) |
| E10 | `forge lint` before a build | identical output to before wave 12 (S84 keeps design-time behaviour) |
| E11 | `forge exec --ablation bogus` | exit 2 before any run (S75); the ablated map has exactly the names in `models.Ablations` |
| E12 | an old wave 9 or wave 10 e2e row runs through `forge new` | the design step now prints S80's data-handling block and refuses a variant with an undeclared LLM node; the scripted spec declares egress, so those rows still pass (§9 Q03) |
| E13 | `forge deploy` (with or without `--probe`) when the latest `verify_thresholds` or `gaps_acknowledged` record is an ablated approval | S75's guard, directly on S51, refuses with exit 5 naming the gate; no `deploy/deployment.json`; `undeploy`, `runs`, `approve`, `reject` pass through (S75 R37) |
| E14 | `LiveProbeService` missing from `UpdateDependencies` | start-up no longer fails (S77 R31); only T14a catches it, so the field is set in exactly one function (D07) |

## 7. Test plan (TDD order)
Rows T01–T13 and T03a are command tests on an App built with `NewAppWithDependencies` on memory stores, T14 and T14a are unit tests of unexported helpers; T15–T43 are e2e rows.
`node` in the last column means the row needs Node ≥ 22.18 (R17).

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R13 | command | TestNewAppWithDependenciesBuildsEveryWaveTwelveService | `internal/cli/cli_test.go` | no error; every new `App` field of §4.1 non-nil, and `AblatedPipelineServices` has one entry per name in `models.Ablations` |
| T02 | R02, R12 | command | TestLintBeforeBuildIsUnchangedAndNoResearchLintWarnsOnlyOnRuleL006 | `internal/cli/cli_test.go` | spec seeded with an unsourced `rate_limit`: `SpecLintService.LintSpec` fails with an L0-06 error, `NoResearchSpecLintService.LintSpec` gives an L0-06 `warning` starting `ablated (no-research):` and the same other findings; `forge lint` before any build prints what S12 printed (E10) |
| T03 | R03, R06 | command | TestDesignServiceIsTheDisclosingDecoratorAndDeployServiceIsTheProbeChain | `internal/cli/cli_test.go` | `application.DesignService == application.DisclosingDesignService`; `application.DeployService == application.ProbeDeployService`, both non-nil |
| T03a | R06 | command | TestDeployThroughTheAppRefusesAnAblatedVerifyApproval | `internal/cli/cli_test.go` | fake-deployer App on a memory store with no research claims to re-check, whose latest `verify_thresholds` record has note `ablated (l1-only): …`: `RunWithApp(…, "deploy")` exits 5 naming `verify_thresholds` and writes no `deploy/deployment.json`; the same state with a newer plain approval reaches the fake deployer, so the S75 guard is inside the App's chain (E13) |
| T04 | R04 | command | TestReportPageHasTheDiagramThroughTheApp | `internal/cli/cli_test.go` | memory store with a spec and a report holding its `spec_hash`: `RunWithApp(…, "report")` exit 0, the page file holds `Workflow diagram` |
| T05 | R05, R15 | command | TestLiveProbeServiceIsBuiltAndCandidateAppsBuildToo | `internal/cli/cli_test.go` | `NewAppWithDependencies` returns no error; `UpdateService` and `LiveProbeService` non-nil; a candidate App from `CandidateServicesFactory.OpenWorkspace` has its own non-nil `LiveProbeService` (E04). The update wire itself is T14a, because S77 R31 no longer fails start-up without it |
| T06 | R07, R14 | command | TestRootCommandRegistersWaveTwelveCommands | `internal/cli/cli_test.go` | `NewRootCommand(app)` finds `probe`, `diagram`, `metrics` with `north-star`, `eval` with `labels`, `bench` with `contribute`, `design` with `pick` and `data-handling`, and `deploy` with flag `probe`; `exec` and `bench ab` have flag `ablation` |
| T07 | R14 | command | TestNoCommandNameIsRegisteredTwice | `internal/cli/cli_test.go` | walks every command level; each name appears once (E02) |
| T08 | R08 | command | TestRunsAndMonitorShowAnUnseenNotificationOnce | `internal/cli/cli_test.go` | a line written to `notifications.jsonl` in the memory store: `runs` prints `Notifications (1 new):`, a second `runs` and `monitor` print no block |
| T09 | R06, R08 | command | TestApproveAndRejectUseTheDecoratedChain | `internal/cli/cli_test.go` | with a fake-deployer App and a failed run waiting for approval, `reject` ends it and the notification repository gains the line the S81 policy asks for (E03) |
| T10 | R09 | command | TestMetricsNorthStarDefaultsToTheProjectFolder | `internal/cli/cli_test.go` | `RunWithApp(…, "metrics", "north-star")` on a memory project exits 0 and prints `North star:`; `metrics north-star /nope` exits 3 |
| T11 | R10 | command | TestEvalLabelsIsRegisteredAndRejectsUnknownFlags | `internal/cli/cli_test.go` | `eval labels --nope` exits 2; `eval --help` lists `labels` |
| T12 | R11 | command | TestBenchHelpListsContribute | `internal/cli/cli_test.go` | `bench` lists `run`, `score`, `ab`, `contribute`; `bench contribute <id>` without `--consent` exits 5 and writes nothing |
| T13 | R12 | command | TestExecWithAnUnknownAblationExitsTwoAndABadFixBudgetFailsTheSameWay | `internal/cli/cli_test.go` | `exec --json --ablation bogus -- "goal"` exits 2; with `FORGE_FIX_MAX_TRIES=99` the no-research stand-in reports the same error as the live one (E05, E11) |
| T14 | R13 | unit | TestAddDeployDecoratorsWithoutAMonitorServiceReturnsABuildingError | `internal/app/app_wave_twelve_test.go` | `addDeployDecorators(&App{…})` with a nil `MonitorService`: S81's misconfigured error comes back wrapped as `ErrBuildingApplication` naming `post-run monitors`, exit 1; `App.DeployService` is unchanged (E09) |
| T14a | R05 | unit | TestNewUpdateDependenciesCarriesTheLiveProbeService | `internal/app/app_wave_twelve_test.go` | on an App built by `newApplication` on memory stores, `newUpdateDependencies(application, builtRepositories, forgeFileStore).LiveProbeService` is non-nil and is `application.LiveProbeService`; with `application.LiveProbeService` set to a recording fake the field is that fake (E14) |
| T15 | R16 | e2e | TestNorthStarMetricOverThreeProjectFolders | `tests/e2e/wave_12_e2e_test.go` | S74 T28 as written there |
| T16 | R16 | e2e | TestNorthStarMetricWithMissingFolderExitsThree | `tests/e2e/wave_12_e2e_test.go` | S74 T29 |
| T17 | R12, R16, R17 | e2e | TestExecNoResearchRunsToSimulate | `tests/e2e/wave_12_e2e_test.go` | S75 T40 (node) |
| T18 | R12, R16, R17 | e2e | TestExecL1OnlyRunsToSimulate | `tests/e2e/wave_12_e2e_test.go` | S75 T41 (node) |
| T19 | R12, R16, R17 | e2e | TestBenchABWithAblationIsNeverShipped | `tests/e2e/wave_12_e2e_test.go` | S75 T42 (node; needs `buildForgeBinary` twice) |
| T20 | R11, R16 | e2e | TestBenchContributeWithoutConsentWritesNothing | `tests/e2e/wave_12_e2e_test.go` | S76 T31 |
| T21 | R08, R11, R16, R17 | e2e | TestBenchContributeWritesADraftThatBenchRunAccepts | `tests/e2e/wave_12_e2e_test.go` | S76 T32 (node; also proves `forge monitor` captures the fixture through S81's constructor) |
| T22 | R05, R16 | e2e | TestProbeWithoutConnectorsFileExitsNotFound | `tests/e2e/wave_12_e2e_test.go` | S77 T32 |
| T23 | R05, R16 | e2e | TestProbeOfWriteNodeExitsInvalidInput | `tests/e2e/wave_12_e2e_test.go` | S77 T33 |
| T24 | R06, R16, R17 | e2e | TestDeployWithProbeRefusesWhenProbeFails | `tests/e2e/wave_12_e2e_test.go` | S77 T34 (node); with the chain of D02 the exit is 6 and no `deploy/deployment.json`, so the probe ran before the claim re-check |
| T25 | R05, R16, R17 | e2e | TestProbeWithMissingSecretExitsDependencyUnavailable | `tests/e2e/wave_12_e2e_test.go` | S77 T35 (node) |
| T26 | R04, R16 | e2e | TestDiagramPrintsMermaidForThePickedSpec | `tests/e2e/wave_12_e2e_test.go` | S78 T36 |
| T27 | R04, R16 | e2e | TestDiagramOfAVariantCanBeWrittenToAFile | `tests/e2e/wave_12_e2e_test.go` | S78 T37 |
| T28 | R04, R16 | e2e | TestReportPageContainsTheWorkflowDiagram | `tests/e2e/wave_12_e2e_test.go` | S78 T38 |
| T29 | R10, R16, R17 | e2e | TestEvalLabelsAfterAcceptAddsTheRejectedOutputToTheEvalSet | `tests/e2e/wave_12_e2e_test.go` | S79 T38 (node) |
| T30 | R10, R16, R17 | e2e | TestEvalLabelsTwiceIsIdempotent | `tests/e2e/wave_12_e2e_test.go` | S79 T39 (node) |
| T31 | R03, R16 | e2e | TestDesignShowsDataHandlingAndRecordsThePickedVariant | `tests/e2e/wave_12_e2e_test.go` | S80 T37 |
| T32 | R03, R16 | e2e | TestDesignDataHandlingCommandShowsTheRecordAndDetectsAChangedSpec | `tests/e2e/wave_12_e2e_test.go` | S80 T38 |
| T33 | R03, R16 | e2e | TestDesignPickRefusesAVariantWhoseLlmNodeDeclaresNoEgress | `tests/e2e/wave_12_e2e_test.go` | S80 T39 |
| T34 | R06, R08, R16, R17 | e2e | TestScheduledRunFailureWritesNotificationAndKeepsExitCode | `tests/e2e/wave_12_e2e_test.go` | S81 T31 (node) |
| T35 | R08, R16, R17 | e2e | TestThreeFailedRunsNotifyOnceAndRepeatDoesNot | `tests/e2e/wave_12_e2e_test.go` | S81 T32 (node) |
| T36 | R08, R16, R17 | e2e | TestUnsupportedFailurePolicyEventWritesNothing | `tests/e2e/wave_12_e2e_test.go` | S81 T33 (node) |
| T37 | R06, R08, R16, R17 | e2e | TestRejectingAnApprovalFailureNotifiesAfterTheRunEnds | `tests/e2e/wave_12_e2e_test.go` | S81 T34 (node); proves `reject` runs through the decorated chain (E03) |
| T38 | R08, R16, R17 | e2e | TestForgeRunsAndMonitorShowEachNotificationOnce | `tests/e2e/wave_12_e2e_test.go` | S81 T35 (node) |
| T39 | R16 | e2e | TestUserCanListAndShowTheTenRecipes | `tests/e2e/wave_12_e2e_test.go` | S82 T15 |
| T40 | R16, R17 | e2e | TestBenchRunFilterRunsTheSupportTriageTasks | `tests/e2e/wave_12_e2e_test.go` | S83 T14 (node, scripted core) |
| T41 | R16, R17 | e2e | TestBenchRunFilterRunsEveryNewCategory | `tests/e2e/wave_12_e2e_test.go` | S83 T15 (node, scripted core) |
| T42 | R02, R16, R17 | e2e | TestLintAfterBuildCatchesADeletedGeneratedTest | `tests/e2e/wave_12_e2e_test.go` | S84 T18 (node): build the x-posting fixture, `forge lint` passes, delete `tests/nodes/guard.test.ts`, `forge lint` exits 6 with `has no test in the test index`; before the build `forge lint` is unchanged |
| T43 | R07, R16 | e2e | TestHelpListsEveryWaveTwelveCommand | `tests/e2e/wave_12_e2e_test.go` | `forge --help` lists `probe`, `diagram`, `metrics`, `eval`; `forge bench --help` lists `contribute`; `forge design --help` lists `data-handling`; `forge deploy --help` shows `--probe`; no command is listed twice |
| T44 | R18 | doc check | none (reviewer check) | `docs/features/002-forge-v1/README.md`, `docs/features/README.md` | `grep -n "wire-wave-12" docs/features/002-forge-v1/README.md` prints the wave 12 row; `grep -n "NOT RUN" …` lists every skipped row with its reason; the index row lists wave 12 |

## 8. Out of scope
- Any change to a wave 12 spec's files (S74–S84), to `execute.go`, `config.go`, the Makefile or the glossary (D01).
- Any builder-profile change: S79 writes recorded inputs to the judge-only `.forge/judge/sim-inputs/<sim-run>/<fire>/inputs.jsonl` (S79 D18, Q07 closed).
- Sending a notification or a contribution anywhere, `forge bench run --ablation`, and `forge new --ablation` (S75 Q06, S81 Q02, S76 D03).
- Extending S73's journey test: the new commands have their own rows.
- `progress.md` and `decisions.md` lines: the orchestrator writes them.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Closed: which lint constructor the no-research arm uses. | S75 §8 step 1 (as revised) now names S84's `NewTestIndexedSpecLintService` and S71's pipeline dependencies (CROSS-SPEC.md R-W12a); D08, D09 follow it. |
| Q02 | Closed: S79 Q07 (held-out inputs readable by the builder). | Resolved inside S79: inputs go to `.forge/judge/sim-inputs/<sim-run>/<fire>/inputs.jsonl`, judge-only per S08 (S79 D18, T33a). Not a README open item. |
| Q03 | Could S80's guard make an older e2e row (wave 9 or 10 `forge new`) fail because a scripted variant has an LLM node without `data_egress`? | No: L0-09 already requires the declaration (S23 `S23-lint-policy-rules.md:10,55`), so the scripted spec has it. If a row fails, the scripted spec is fixed, never the guard. |
| Q04 | S77 §8 passes `time.Now` as the probe clock; S85 passes `application.CurrentTime`. | `application.CurrentTime` (D07); it equals `time.Now` outside a candidate App. |
| Q05 | S74 §8 passes `config.ProjectDirectory`; S85 passes `application.AbsoluteProjectDirectory`. | The absolute one (D13). |
| Q06 | Closed: is the ablated pipeline's design service wrapped by the disclosing decorator? | Yes: S75 §8 step 5 (as revised) says so (D10). |
| Q07 | Closed: a test file for the `app` package. | decisions.md D37 adds `internal/app/app_wave_twelve_test.go` to S85's Owns (T14, T14a). |
| Q08 | S83 Q07: two seed tasks have no `by HH:MM` oracle check (S44 approval timing undefined). | Not S85's: noted in the README open review items. |
| Q09 | S75 Q13: `--ablation` is refused outside a bench workspace; S75 Q02/Q03: scorecard fields not printed, L2–L4 not listed in the verify report. | Not S85's: noted in the README open review items. |

## 10. Verification
```bash
gofmt -l . && go build ./... && go vet ./... && go vet -tags e2e ./...
go test ./internal/app/... ./internal/cli/...
go test -tags e2e -run 'TestNorthStar|TestExec|TestBench|TestProbe|TestDeploy|TestDiagram|TestReportPage|TestEval|TestDesign|TestScheduledRun|TestThreeFailedRuns|TestUnsupported|TestRejecting|TestForgeRuns|TestUserCanList|TestLintAfterBuild|TestHelpLists' -v ./tests/e2e/...
PATH="$(dirname "$(command -v go)"):/usr/bin:/bin" go test -tags e2e -run 'TestExecNoResearch|TestEvalLabels' -v ./tests/e2e/...   # SKIP: node >= 22.18 not available (when node is in neither folder)
grep -n "wire-wave-12" docs/features/002-forge-v1/README.md
grep -n "NOT RUN" docs/features/002-forge-v1/README.md
make verify
```
