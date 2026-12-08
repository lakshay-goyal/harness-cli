# S11 · Wire wave 1

- **Feature:** 002-forge-v1 · **Tier:** light · **Wave:** 2 · **Depends on:** S03, S04, S05, S06, S07, S08, S09, S10
- **Requirements covered:** REQ-X03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Wave 1 builds its services and commands as constructors, but no spec of wave 1 may edit the shared hot spots
(05-architecture.md §3.2 items 2–3). So after wave 1 the real binary still only knows `version`, `init` and
`status` (`internal/cli/root_command.go:20-24`), and the App still builds only the project service
(`internal/app/app.go:35-46`). The commands `forge intent …` and `forge spec …` exist as code but a user cannot
run them, and the phase, event-log, profile and tool-gate services are not built anywhere. This spec wires
wave 1 into `app.go` and `root_command.go` and adds the real-binary tests that the wave 1 specs handed over
(their §7 rows marked `e2e (handed to wire-wave-1)`).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the App is built THE SYSTEM SHALL build each wave 1 repository once on the `.forge` store and each wave 1 service once, in the dependency order of §4.1, and expose `PhaseService`, `IntentService`, `SpecService`, `EventLogService`, `ProfileService` and `ToolGateService` on `App` next to the existing fields. |
| R02 | WHEN the root command is built THE SYSTEM SHALL register `newIntentCommand(application.IntentService)` and `newSpecCommand(application.SpecService)` after `version`, `init` and `status`, so `forge intent show`, `forge intent validate`, `forge spec show`, `forge spec validate` and `forge spec schema` run from the real binary. |
| R03 | WHEN the App is built THE SYSTEM SHALL return `(*App, error)` from both `NewApp` and `NewAppWithDependencies`; IF a part of the App cannot be built THEN it SHALL return `ErrBuildingApplication` (exit 1), and `Execute` SHALL print it once as `Error: <message>` and exit 1 without running a command. |
| R04 | WHEN the tool gate is built THE SYSTEM SHALL pass `ToolGateSettings` whose `ProjectDirectory` is `Config.ProjectDirectory` made absolute and whose `ForgeDirectory` is `Config.ForgeDirectory` made absolute. IF making either absolute fails THEN it SHALL return `ErrBuildingApplication` naming `FORGE_PROJECT_DIR` or `FORGE_DIR`. |
| R05 | WHEN the App is built THE SYSTEM SHALL NOT read `FORGE_CORE` or `FORGE_CORE_SCRIPT`, so a bad core setting never breaks `forge version`, `forge init` or `forge status` (S07 Q03). |
| R06 | WHEN an e2e test of `wave_01_e2e_test.go` runs the binary THE SYSTEM SHALL give it the test's own environment: the parent environment without any inherited `FORGE_*` variable, plus `FORGE_DIR=<working folder>/.forge`, plus the test's extra variables. |
| R07 | WHEN `make test-e2e` runs THE SYSTEM SHALL run one real-binary test for every wave 1 row handed to wire-wave-1: S02 T39, S03 T47, S04 T29 and T30, S05 T28 and T29, and S07 T33 (the part that wave 1 can reach, see D06). |
| R08 | WHEN this spec is merged THE SYSTEM SHALL show wave 1 as wired in the feature README (`docs/features/002-forge-v1/README.md`, section `## Wiring status`) and list feature 002 in the features index with status `in progress`. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Every wave 1 repository is built on the `.forge` store (`forgeFileStore`). The project store from S02 is only kept on `App.ProjectFileStore`; no wave 1 repository uses it. | S02 §4.7; S03/S04/S05/S07 §8 (`NewXxxRepository(fileStore)`); S08 §8 (`NewProfileRepository(forgeFileStore, assets.ProfileFiles)`) |
| D02 | One `projectRepository` is shared by `ProjectService` and `PhaseService`, so both see the same `state.json`. | S03 §8 (`NewPhaseService(projectRepository, …)`); S03 D17 |
| D03 | `EventLogService` gets `phaseService` as its `BuildCostRecorder` and `services.NewPassThroughEventRedactor()` as its redactor. S20 swaps in the S13 redactor. | S07 §8; S07 §4 (`BuildCostRecorder{AddBuildCost}`); S03 §4 (`AddBuildCost(costUSD float64) error`) |
| D04 | The App factory becomes fallible: `NewApp(appConfig) (*App, error)` and `NewAppWithDependencies(…) (*App, error)`. It is needed now for `filepath.Abs` (R04), and later waves add builders that return errors (`adapters.NewScriptedCoreAdapter` S07 §4, `services.NewCostService` S22). Changing it once here keeps one shape for S20 and later. | S07 §4; REFINEMENTS S22; 08-workflow.md D19 (wire specs own `execute.go`, `cli_test.go`) |
| D05 | The factory error is one typed error `apperrors.ErrBuildingApplication{Part, Err}` (exit 1, code `application_build_failed`) in `internal/apperrors/wire_wave_1_errors.go`. Later wire specs reuse it. | 08-workflow.md D16 (a); AGENTS.md §9 (no `fmt.Errorf` for domain failures); `internal/apperrors/project_errors.go:40-55` (shape) |
| D06 | The core and judge adapters are **not** built in wave 1. No wave 1 command uses a core, building it in `NewApp` would break `forge version` on a bad `FORGE_CORE` (S07 Q03), and S17 (wave 2) adds the single factory `NewCoreAdapterFromConfig`, including the scripted core. S20 adds the lazy core builder. So T33 here checks only that a bad core setting breaks nothing; "a command that builds the core exits 2 naming `FORGE_CORE`" is handed to the wire spec that first registers a command that builds a core (S36, which wires S29 intake). | S07 §8 and Q03; REFINEMENTS S17; 08-workflow.md W4 row (S29) |
| D07 | `repositories.NewResearchRepository` is not built here: Go rejects an unused local, and the App exposes services, not repositories. The wire spec that wires its first consumer builds it: S20, for the S12 lint service (S12 §8). | S06 §8 (consumers S30, S31, S37); AGENTS.md §4 (commands take services) |
| D08 | S09 (sidecar client) and S10 (cron) add nothing to `app.go`: S17's factory starts sidecars, and cron has no command or service. | S09 §8; S10 §8 |
| D09 | S09 Q05 (`-race` in `make verify`) is already resolved by S02: `make verify` runs `test-race`. This spec does not edit the `Makefile`. | S02 R21, D20 |
| D10 | `NewAppWithDependencies` first builds every repository once into an unexported `repositorySet`, then calls small `addXxx(application, builtRepositories)` helpers in dependency order. It stays under 40 lines, a repository shared by two services is built once, and each later wire spec adds one field and one helper instead of growing one function. | `.claude/rules/simple-code.md` (≤ 40 lines, one job) |
| D11 | The e2e helper removes inherited `FORGE_*` variables before adding the test's values, so a developer's own `FORGE_CORE` or `FORGE_PROJECT_DIR` cannot change a test result. | `.work/S11/research.md` item 1; `tests/e2e/forge_e2e_test.go:46` (today only `FORGE_DIR` is set on top of `os.Environ()`) |
| D12 | e2e tests read fixtures through `testutil.JobSearchIntentYAML` and `testutil.SpecTestdata`, so the binary sees exactly the bytes the unit tests use. `tests/e2e` is inside module `harness_cli`, so it may import `internal/testutil`. | S04 §4 (`JobSearchIntentYAML`); S05 §4 (`SpecTestdata(t, fileName) []byte`); Go internal-package rule |

## 4. Contracts

### 4.1 App (`internal/app/app.go`)
```go
// App holds everything a command may need.
type App struct {
    Config           config.Config
    Logger           *slog.Logger
    ProjectFileStore storage.FileStore // root = Config.ProjectDirectory (S02)
    ProjectService   services.ProjectService
    PhaseService     services.PhaseService    // S03
    IntentService    services.IntentService   // S04
    SpecService      services.SpecService     // S05
    EventLogService  services.EventLogService // S07
    ProfileService   services.ProfileService  // S08
    ToolGateService  services.ToolGateService // S08
}

// NewApp builds the real application that stores files on disk.
func NewApp(appConfig config.Config) (*App, error) {
    forgeFileStore := storage.NewLocalFileStore(appConfig.ForgeDirectory)
    projectFileStore := storage.NewLocalFileStore(appConfig.ProjectDirectory)
    appLogger := logger.New(appConfig.LogLevel)
    return NewAppWithDependencies(appConfig, forgeFileStore, projectFileStore, appLogger)
}

// NewAppWithDependencies builds the application from the given parts, in dependency order.
// Tests use it to pass in-memory stores and a silent logger.
func NewAppWithDependencies(appConfig config.Config, forgeFileStore storage.FileStore,
    projectFileStore storage.FileStore, appLogger *slog.Logger) (*App, error) {
    application := &App{Config: appConfig, Logger: appLogger, ProjectFileStore: projectFileStore}
    builtRepositories := newRepositorySet(forgeFileStore, projectFileStore)
    addProjectServices(application, builtRepositories)
    addContractServices(application, builtRepositories)
    addEventLogService(application, builtRepositories)
    err := addAgentServices(application, builtRepositories)
    if err != nil {
        return nil, err
    }
    return application, nil
}

// repositorySet holds every repository, built once and shared by every service that needs it.
// Later wire specs add one field per new repository.
type repositorySet struct {
    projectRepository repositories.ProjectRepository
    auditRepository   repositories.AuditRepository
    intentRepository  repositories.IntentRepository
    specRepository    repositories.SpecRepository
    eventRepository   repositories.EventRepository
    sessionRepository repositories.SessionRepository
    profileRepository repositories.ProfileRepository
}

// newRepositorySet builds every repository. All wave 1 repositories use the .forge store (D01).
func newRepositorySet(forgeFileStore storage.FileStore, projectFileStore storage.FileStore) repositorySet {
    return repositorySet{
        projectRepository: repositories.NewProjectRepository(forgeFileStore),
        auditRepository:   repositories.NewAuditRepository(forgeFileStore),
        intentRepository:  repositories.NewIntentRepository(forgeFileStore),
        specRepository:    repositories.NewSpecRepository(forgeFileStore),
        eventRepository:   repositories.NewEventRepository(forgeFileStore),
        sessionRepository: repositories.NewSessionRepository(forgeFileStore),
        profileRepository: repositories.NewProfileRepository(forgeFileStore, assets.ProfileFiles),
    }
}
// projectFileStore is unused in wave 1 (Go allows unused parameters); S20 uses it for forge.lock (S14).

// addProjectServices builds the project and phase services on the one shared project repository (D02).
func addProjectServices(application *App, builtRepositories repositorySet) {
    application.ProjectService = services.NewProjectService(builtRepositories.projectRepository, application.Logger, time.Now)
    application.PhaseService = services.NewPhaseService(builtRepositories.projectRepository,
        builtRepositories.auditRepository, application.Logger, time.Now)
}

// addContractServices builds the intent and spec services.
func addContractServices(application *App, builtRepositories repositorySet) {
    application.IntentService = services.NewIntentService(builtRepositories.intentRepository, application.Logger)
    application.SpecService = services.NewSpecService(builtRepositories.specRepository, application.Logger)
}

// addEventLogService builds the event log. It needs PhaseService, so it runs after addProjectServices.
func addEventLogService(application *App, builtRepositories repositorySet) {
    application.EventLogService = services.NewEventLogService(builtRepositories.eventRepository,
        builtRepositories.sessionRepository, application.PhaseService, services.NewPassThroughEventRedactor(),
        application.Logger, time.Now)
}

// addAgentServices builds the profile service and the tool-call gate.
func addAgentServices(application *App, builtRepositories repositorySet) error {
    toolGateSettings, err := newToolGateSettings(application.Config)
    if err != nil {
        return err
    }
    application.ProfileService = services.NewProfileService(builtRepositories.profileRepository, application.Logger)
    application.ToolGateService = services.NewToolGateService(application.ProfileService, toolGateSettings,
        services.ResolveExistingPath, application.Logger)
    return nil
}

// newToolGateSettings makes both folders absolute, because the gate denies every call otherwise (S08 R19).
func newToolGateSettings(appConfig config.Config) (services.ToolGateSettings, error)
// FORGE_PROJECT_DIR first, then FORGE_DIR; each failure → apperrors.NewErrBuildingApplication("<ENV NAME>", err).
// It uses config.ProjectDirectoryEnvName and config.ForgeDirectoryEnvName for the part names.
```
Build order and what each step needs:

| step | builds | needs |
|---|---|---|
| 0 | `repositorySet` (7 repositories) | `forgeFileStore`, `assets.ProfileFiles` |
| 1 | `ProjectService`, `PhaseService` | `projectRepository`, `auditRepository`, logger, `time.Now` |
| 2 | `IntentService`, `SpecService` | `intentRepository`, `specRepository`, logger |
| 3 | `EventLogService` | `eventRepository`, `sessionRepository`, step 1 `PhaseService` (as `BuildCostRecorder`) |
| 4 | `ToolGateSettings`, `ProfileService`, `ToolGateService` | `Config` dirs, `profileRepository`, `services.ResolveExistingPath` |

### 4.2 Root command (`internal/cli/root_command.go`)
```go
rootCommand.AddCommand(
    newVersionCommand(),
    newInitCommand(application.ProjectService),
    newStatusCommand(application.ProjectService),
    newIntentCommand(application.IntentService), // S04: adds show, validate
    newSpecCommand(application.SpecService),     // S05: adds show, validate, schema
)
```
`NewRootCommand(application *app.App) *cobra.Command` keeps its signature. Later sub-commands of a parent are added
by the wire spec of their wave on the value the parent constructor returns, for example S36 does
`intentCommand := newIntentCommand(application.IntentService)` then `intentCommand.AddCommand(newIntentSignCommand(…))`.

### 4.3 Execute (`internal/cli/execute.go`)
```go
func Execute(arguments []string) int {
    appConfig, err := config.Load()
    if err != nil {
        return printErrorAndGetExitCode(os.Stderr, err)
    }
    application, err := app.NewApp(appConfig)
    if err != nil {
        return printErrorAndGetExitCode(os.Stderr, err)
    }
    return RunWithApp(application, arguments, os.Stdout, os.Stderr)
}
```
`RunWithApp` and `printErrorAndGetExitCode` are unchanged.

### 4.4 Error (`internal/apperrors/wire_wave_1_errors.go`)
| error | constructor | exit | code | message |
|---|---|---|---|---|
| `ErrBuildingApplication{Part string, Err error}` | `NewErrBuildingApplication(part string, err error) error` | 1 | `application_build_failed` | `could not start forge: <part>: <err>` |

It has `Error()`, `Unwrap()`, `ExitCode()` and `ErrorCode()`, copying `ErrSavingProject` (`internal/apperrors/project_errors.go:40-55`).

### 4.5 Commands now reachable from the binary
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge intent` | — | — | Cobra help listing `show`, `validate` | 0 |
| `forge intent show` | none | `--json` | S04 §4 text block or `dtos.IntentDTO` JSON | 0, 1, 2, 3 |
| `forge intent validate` | none | — | `Intent contract is valid (content hash <hash>).` or `<path>: <message>` lines | 0, 1, 2, 3 |
| `forge spec` | — | — | Cobra help listing `show`, `validate`, `schema` | 0 |
| `forge spec show` | none | `--file`, `--json` | S05 §4.7 text block or `dtos.SpecDTO` JSON | 0, 1, 2, 3 |
| `forge spec validate` | none | `--file` | `Spec is valid: <path> (content hash <hash>).` or `<path>: <message>` lines | 0, 1, 2, 3 |
| `forge spec schema` | none | — | the embedded JSON Schema | 0, 2 |
| any command | — | — | `Error: could not start forge: FORGE_DIR: <cause>` on stderr when the App cannot be built | 1 |

### 4.6 e2e helpers (`tests/e2e/wave_01_e2e_test.go`, package `e2e`, build tag `e2e`)
S20 and later wave files reuse these helpers; they live here because this is the first wave file.
```go
// forgeEnvironment returns the parent environment without inherited FORGE_* variables,
// plus FORGE_DIR=<workingDirectory>/.forge, plus extraVariables ("NAME=value").
func forgeEnvironment(workingDirectory string, extraVariables ...string) []string

// runForgeWithEnvironment runs the built binary in workingDirectory with exactly the given environment.
// It returns stdout, stderr and the exit code, like runForgeBinary (forge_e2e_test.go:41-61).
func runForgeWithEnvironment(t *testing.T, workingDirectory string, environment []string, arguments ...string) (string, string, int)

// writeForgeFile writes content to <workingDirectory>/.forge/<fileName>, creating the folder.
func writeForgeFile(t *testing.T, workingDirectory string, fileName string, content []byte)

// readForgeFile returns the bytes of <workingDirectory>/.forge/<fileName>; it fails the test if the file is missing.
func readForgeFile(t *testing.T, workingDirectory string, fileName string) []byte
```
Fixtures written by the tests:
```json
{"schema_version": 1, "name": "demo", "goal": "post to X", "phase": "research",
 "created_at": "2026-11-28T09:00:00Z", "updated_at": "2026-11-28T09:00:00Z"}
```
(`stateVersionOneJSON`, a v1 `state.json` with phase `research`) and `{"schema_version": 99, "name": "demo"}`
(`stateVersionNinetyNineJSON`). The L3 intent is `testutil.JobSearchIntentYAML` with the first `autonomy: L1`
replaced by `autonomy: L3` and `financial: false` replaced by `financial: true`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/apperrors/wire_wave_1_errors.go` | new | errors | `ErrBuildingApplication` (§4.4) | `internal/apperrors/project_errors.go` |
| 2 | `internal/apperrors/wire_wave_1_errors_test.go` | new | test | T01 | `internal/apperrors/exit_codes_test.go` |
| 3 | `internal/app/app.go` | changed | wiring | §4.1: new fields, fallible factory, four `addXxx` helpers, `newToolGateSettings` | itself |
| 4 | `internal/cli/execute.go` | changed | cli | §4.3: handle the `NewApp` error | itself |
| 5 | `internal/cli/root_command.go` | changed | cli | §4.2: register `intent` and `spec` | itself |
| 6 | `internal/cli/cli_test.go` | changed | test | `newTestApp(t *testing.T) *app.App` calls `NewAppWithDependencies(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())` and fails the test on error; callers pass `t`; T02–T05 | itself |
| 7 | `tests/e2e/wave_01_e2e_test.go` | new | e2e | §4.6 helpers and T06–T13 | `tests/e2e/forge_e2e_test.go` |
| 8 | `docs/features/002-forge-v1/README.md` | changed | docs | add `## Wiring status` table (`wave | wired by | commands added | services added`) with the wave 1 row; keep the summary marker comment that docs-writing owns | itself |
| 9 | `docs/features/README.md` | changed | docs | add row `002 | Forge v1 | in progress | [002-forge-v1](002-forge-v1/)` if missing | itself |
| 10 | `docs/features/002-forge-v1/built/S11-wire-wave-1.md` | new | docs | what was wired, the new App fields, the e2e helpers | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `FORGE_CORE=nope` and `forge version` / `forge init demo --goal x` / `forge status` | each exits 0 with its normal output; nothing mentions `FORGE_CORE` (R05) |
| E02 | `FORGE_CORE=scripted` with no `FORGE_CORE_SCRIPT` and `forge version` | exit 0 (R05) |
| E03 | the developer's shell exports `FORGE_CORE=nope` or `FORGE_PROJECT_DIR=/elsewhere` | the e2e helper drops them; results are the same as in a clean shell (R06) |
| E04 | `FORGE_PROJECT_DIR=<tmp>/missing` and `forge init demo --goal "post to X"` | exit 0, `.forge/state.json` exists, `<tmp>/missing` is not created (S02 E31) |
| E05 | a hand-written v1 `state.json` (phase `research`) and `forge status` | exit 0; row `intake passed`, row `research pending`; file bytes unchanged |
| E06 | `state.json` with `schema_version: 99` and `forge status` | exit 1; stderr `Error: ` line contains `schema_version 99` and `install a newer forge`; file bytes unchanged |
| E07 | no `.forge/intent.yaml` and `forge intent validate` | exit 3 |
| E08 | L3 intent with a financial irreversible action and `forge intent validate` | exit 2; stdout has the line `autonomy: L3 is not allowed for irreversible financial actions ("submit an application"); use L1 or L2`; it may also hold the V36 line (the signature no longer matches), which the test allows |
| E09 | no `.forge/spec.yaml` and `forge spec validate` | exit 3 |
| E10 | `forge spec validate --file broken_version.yaml` | exit 2; stdout has `version: unsupported spec version 2 (this Forge reads version 1)` |
| E11 | `filepath.Abs` fails (the working folder cannot be read) | `Error: could not start forge: FORGE_PROJECT_DIR: <cause>` on stderr, exit 1, no command runs; not forced in tests (Q01) |
| E12 | command tests build the App with `config.Config{}` | `filepath.Abs("")` is the working folder, so the App builds; no file is touched |
| E13 | `forge intent` or `forge spec` with no sub-command | Cobra help, exit 0 |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R03 | unit | TestErrBuildingApplicationNamesThePartAndKeepsTheCause | `internal/apperrors/wire_wave_1_errors_test.go` | message `could not start forge: FORGE_DIR: boom`, `errors.Is` finds the cause, exit 1, code `application_build_failed` |
| T02 | R01, R03, R04 | command | TestNewAppWithDependenciesBuildsEveryWaveOneService | `internal/cli/cli_test.go` | returns no error; `PhaseService`, `IntentService`, `SpecService`, `EventLogService`, `ProfileService`, `ToolGateService` are all non-nil (E12) |
| T03 | R02 | command | TestRootCommandRegistersIntentAndSpecSubCommands | `internal/cli/cli_test.go` | table: `rootCommand.Find` resolves `intent show`, `intent validate`, `spec show`, `spec validate`, `spec schema` to commands with those names |
| T04 | R01, R02 | command | TestIntentValidateRunsThroughTheApp | `internal/cli/cli_test.go` | memory `.forge` store holding `testutil.JobSearchIntentYAML` as `intent.yaml`; `RunWithApp(…, "intent", "validate")` exits 0 and prints `Intent contract is valid` |
| T05 | R01, R02 | command | TestSpecValidateRunsThroughTheApp | `internal/cli/cli_test.go` | memory store holding `testutil.SpecTestdata(t, "x_posting_valid.yaml")` as `spec.yaml`; `spec validate` exits 0; with no spec exits 3 |
| T06 | R06 | e2e | TestForgeEnvironmentDropsInheritedForgeVariables | `tests/e2e/wave_01_e2e_test.go` | with `t.Setenv("FORGE_CORE", "nope")` the helper's list has no `FORGE_CORE=`, has `FORGE_DIR=<dir>/.forge` once, and keeps the extra variables (E03) |
| T07 | R04, R07 | e2e | TestInitWithProjectDirectoryOutsideStillWritesStateIntoForgeDir | `tests/e2e/wave_01_e2e_test.go` | S02 T39 / E04: `FORGE_PROJECT_DIR=<tmp>/missing forge init demo --goal "post to X"` exit 0, stdout `Created forge project "demo" (phase: intake)`, `.forge/state.json` exists, `<tmp>/missing` does not |
| T08 | R07 | e2e | TestStatusShowsPhaseTableAndUpgradesOldStateFile | `tests/e2e/wave_01_e2e_test.go` | S03 T47: `init demo --goal x` then `status --json` exit 0, empty stderr, JSON `phases` has 8 entries; v1 file (E05) → `status` exit 0, a stdout line whose fields start `intake passed` and one starting `research pending`, bytes unchanged; v99 file (E06) → exit 1 with the message, bytes unchanged |
| T09 | R02, R07 | e2e | TestUserCanShowAndValidateAHandWrittenIntent | `tests/e2e/wave_01_e2e_test.go` | S04 T29: fixture in `.forge/intent.yaml`; `intent show` exit 0 with `Autonomy: L1`; `intent validate` exit 0 starting `Intent contract is valid (content hash `; bytes unchanged |
| T10 | R07 | e2e | TestIntentValidateExitCodesWithTheRealBinary | `tests/e2e/wave_01_e2e_test.go` | S04 T30: E07 → exit 3; E08 → exit 2 with the V14 line |
| T11 | R02, R07 | e2e | TestUserCanShowAndValidateTheXPostingSpec | `tests/e2e/wave_01_e2e_test.go` | S05 T28: `x_posting_valid.yaml` as `.forge/spec.yaml`; `spec show` exit 0 with `Nodes:    6`; `spec validate` exit 0 starting `Spec is valid: spec.yaml (content hash `; bytes unchanged |
| T12 | R07 | e2e | TestSpecSchemaAndValidateExitCodesWithTheRealBinary | `tests/e2e/wave_01_e2e_test.go` | S05 T29: `spec schema` exit 0 and `json.Valid(stdout)`; E10 → exit 2 with the W01 line; E09 → exit 3 |
| T13 | R05, R07 | e2e | TestInvalidCoreSettingDoesNotBreakVersion | `tests/e2e/wave_01_e2e_test.go` | S07 T33 (wave 1 part): table over E01 and E02, each exit 0 and stderr empty |
| T14 | R08 | e2e (doc check) | none (reviewer check) | `docs/features/002-forge-v1/README.md`, `docs/features/README.md` | `grep -n "wire-wave-1" docs/features/002-forge-v1/README.md` and `grep -n "002-forge-v1" docs/features/README.md` both print a line |

Rows handed on: S07 T33 second half ("a command that builds the core exits 2 naming `FORGE_CORE`") → the wire spec
that first registers a core-building command (S36, D06).

## 8. Out of scope
- Building the core and judge adapters, `config.LoadCoreConfig`, `config.LoadSidecarConfig` (S20 wires S17/S18; D06).
- `repositories.NewResearchRepository` (built by S20 for its first consumer, the S12 lint service; D07).
- The redacting logger and redactor of S13 (S20), and redaction of the `execute.go` error line (S20).
- Any wave 2 command or service (S20), and `forge intent sign` (S36).
- `Makefile`, `config.go` and `docs/glossary.md`: no change needed (D09).
- REVIEW FLAGS not about wiring: S04/S05 vs S14 hash format, S01 ADR 0005 mutex list, S02 config reader duplicates (left to the review pass).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | How do we test the `filepath.Abs` failure path (E11)? | Not tested: on darwin/go1.26.5 `Abs` still succeeds inside a removed folder (`.work/S11/research.md` item 2), so no portable test can force it. The error is returned, never ignored, and T01 covers the error itself. |
| Q02 | Should `App` expose repositories such as `ResearchRepository` now? | No: expose services only, and build each repository when its first service is wired (D07). |
| Q03 | Who checks "a command that builds the core exits 2 naming `FORGE_CORE`"? | The wire spec that first registers a core-building command (S36) adds it to its wave file (D06). |

## 10. Verification
```bash
gofmt -l . && go build ./... && go vet ./... && go vet -tags e2e ./...
go test ./internal/apperrors/... ./internal/app/... ./internal/cli/...
go test -tags e2e -run 'TestForgeEnvironment|TestInitWithProjectDirectory|TestStatusShowsPhaseTable|TestUserCanShowAndValidate|TestIntentValidateExitCodes|TestSpecSchemaAndValidate|TestInvalidCoreSetting' ./tests/e2e/...
FORGE_CORE=nope ./bin/forge version; echo "exit $?"   # exit 0
grep -n "wire-wave-1" docs/features/002-forge-v1/README.md && grep -n "002-forge-v1" docs/features/README.md
make verify
```

## 11. Research notes
- Child environment is rebuilt without inherited `FORGE_*` (adopted, `.work/S11/research.md` item 1).
- Build the binary once in `TestMain` (already done in `forge_e2e_test.go`; reused, item 1).
- testscript rejected: new dependency (item 1).
