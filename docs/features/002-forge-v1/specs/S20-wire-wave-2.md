# S20 · Wire wave 2

- **Feature:** 002-forge-v1 · **Tier:** light · **Wave:** 3 · **Depends on:** S11, S12, S13, S14, S15, S16, S17, S18, S19
- **Requirements covered:** REQ-X03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Wave 2 adds the L0 lint engine (S12), secret redaction (S13), the recipe library (S14), the TypeScript and Python
agent hosts (S15, S16), the sidecar core adapter and its factory (S17), the codex judge adapter (S18) and the
terminal prompter (S19). None of them may edit `app.go`, `root_command.go` or `execute.go` (05-architecture.md
§3.2), so after wave 2 the binary still has no `forge lint` or `forge recipes`, logs and the CLI error line are not
redacted, and no core or judge adapter is built. S11 §4.1 left one place to add them: a `repositorySet` plus one
`addXxx` helper per group. This spec wires wave 2 there, makes `Execute` close the core once (S17 §8), redacts the
error line (S13 Q03), and adds the real-binary tests that wave 2 handed to wire-wave-2.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the App is built THE SYSTEM SHALL add `researchRepository` (`.forge` store), `recipeRepository` (embedded files) and `lockRepository` (project store) to `repositorySet`, build `SpecLintService`, `RecipeService`, `SecretScanner`, `ProcessRunner`, `CoreAdapter` and `JudgeAdapter` in the order of §4.1, and expose them on `App`. |
| R02 | WHEN the lint service is built THE SYSTEM SHALL pass the same `.forge` spec repository that `SpecService` uses and the rule list `[NewDAGRule(), NewBindingsRule()]`, built by one function `newLintRules`. |
| R03 | WHEN `NewApp` builds the logger THE SYSTEM SHALL use `logger.NewRedacting(appConfig.LogLevel, services.NewSecretScanner())`, so no log line on stderr holds a literal secret. |
| R04 | WHEN the event log service is built THE SYSTEM SHALL give it a redactor that calls `services.RedactText` with the App's `SecretScanner`, replacing S11's pass-through redactor. |
| R05 | WHEN `Execute` prints an error THE SYSTEM SHALL print `Error: <message>` with every literal secret in the message replaced by `[REDACTED]`. |
| R06 | WHEN the root command is built THE SYSTEM SHALL also register `newLintCommand(application.SpecLintService)` and `newRecipesCommand(application.RecipeService)`, so `forge lint`, `forge recipes list` and `forge recipes show <id>` run from the binary. |
| R07 | WHEN the App builds the core THE SYSTEM SHALL load `config.LoadCoreConfig()` and `config.LoadSidecarConfig()` and call `adapters.NewCoreAdapterFromConfig(coreConfig, sidecarConfig, application.ToolGateService, application.Logger)`. IF any of these fails THEN `App.CoreAdapter` SHALL be an adapter whose `Run` and `Fork` return that error and whose `Close` returns nil, and the App SHALL still build. |
| R08 | WHEN the App builds the judge THE SYSTEM SHALL load `config.LoadJudgeConfig()`, get `ProfileService.GetProfile(models.ProfileJudge)` and call `adapters.NewJudgeAdapterFromConfig(judgeConfig, application.ProcessRunner, application.CoreAdapter, *judgeProfile)`. IF any of these fails THEN `App.JudgeAdapter` SHALL be an adapter whose `Judge` returns that error, and the App SHALL still build. |
| R09 | WHEN `Execute` has run the command THE SYSTEM SHALL call `App.CoreAdapter.Close(context.Background())` exactly once. IF the command succeeded and `Close` fails THEN it SHALL print the close error and exit with its code. IF both fail THEN it SHALL print both messages in one `Error:` block and exit with the command's code. |
| R10 | WHEN `make test-e2e` runs THE SYSTEM SHALL run one real-binary test for each wave 2 row handed to wire-wave-2 that wave 2 can reach: S12 T30–T32, S13 T31, S14 T31, S15 T28, S16 T30, S17 T37 (first part) and S18 T25 (first part). |
| R11 | WHEN a host test needs Node ≥ 22.18 or Python ≥ 3.11 and it is missing THE SYSTEM SHALL skip the test with the message `NOT RUN (node missing)` or `NOT RUN (python missing)`, never pass it. |
| R12 | WHEN this spec is merged THE SYSTEM SHALL add the wave 2 row and the handed-on rows to `## Wiring status` in the feature README. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | `forge lint` reads `spec.yaml` from the `.forge` store through the same `specRepository` as `forge spec validate`. 06-contracts.md §2 lists `spec.yaml` without the *(root)* mark, so it is relative to `FORGE_DIR`, and S05 and S11 T11 already use `.forge/spec.yaml`. S12 D11/R04 now say the same (relative to `FORGE_DIR`), which closes REVIEW FLAG F-S12-1. | 06-contracts.md §2 (`:50`, `:66`); S05 §4; S11 §4.1 |
| D02 | Lint rules are listed in one function `newLintRules(…) []lintrules.Rule` in `app.go`; S28 appends the wave 3 rules there. | 05-architecture.md §3.2 item 7; S12 §8 |
| D03 | Bad core or judge settings do not stop the App from building. They are kept inside a stand-in adapter that returns the error on first use, so only a command that runs an agent or a judge fails, with the setting's own error (exit 2 naming `FORGE_CORE` or `FORGE_JUDGE`). This keeps S07 Q03 and S11 R05 (`FORGE_CORE=nope forge version` exits 0). S18 R19 and T25 now say the same (only a command that judges fails), which closes REVIEW FLAG F-S18-1. | S07 Q03; S11 R05, T13; S17 R24; S18 R19 |
| D04 | The stand-ins are two unexported value types in `app.go`, `unavailableCoreAdapter{reason error}` and `unavailableJudgeAdapter{reason error}`. They hold one error that never changes, so they are safe under the bounded runner without a lock. A lazy builder would need a mutex, which ADR 0005 does not allow here. | ADR 0005 (S01); `.claude/rules/simple-code.md` (no `sync`) |
| D05 | The S13 scanner has `FindLiteralSecrets`, not the `RedactText(text) string` method that S07's `EventRedactor` needs. A small unexported `scannerEventRedactor{scanner}` in `app.go` bridges them by calling `services.RedactText(text, scanner)` (REVIEW FLAG F-S13-2). | S13 §4 (`SecretScanner`, `RedactText`); S07 §4 (`EventRedactor`) |
| D06 | `Execute` closes the core through a new `runAndClose` in `execute.go`, so command tests can check it with a fake adapter. `RunWithApp` keeps its signature and does not close, because cli tests call it many times on one App. | S17 §8 ("call `Close(ctx)` once when `cli.Execute` finishes"); `internal/cli/execute.go:34-45` |
| D07 | `Close` gets `context.Background()`: S09's `Client.Close` is idempotent and leaves no process behind, and the sidecar's `ShutdownGrace` bounds the wait. | S09 §4 (`Close`, `ShutdownGrace`) |
| D08 | A command error and a close error are joined with `errors.Join(commandError, closeError)`; `ExitCodeFor` uses `errors.As`, which finds the command's error first. | `.work/S20/research.md` item 2 |
| D09 | The error line is redacted in `printErrorAndGetExitCode` with `services.RedactText(err.Error(), nil)` (nil means the default scanner). It is the single place errors reach the user. | S13 Q03 and §8; `internal/cli/execute.go:47-50` |
| D10 | The host tests (S15 T28, S16 T30) are Go tests in `tests/e2e` that start the real host through `sidecar.Start` with `adapters.SidecarProcessSpecFor`, with `FORGE_SIDECAR_HOME` set to the repo's `sidecars/` folder. They need no Agent SDK: without it the hosts still answer `hello` (capabilities `[]`). | S15 T28, E10; S16 T30, E10; S09 §4; S17 §4 |
| D11 | Rows that need a command wave 2 does not have are handed on and listed in the README: S17 T37 second part (first command that runs an agent exits 9), S18 T25 second part (a judging command reports `fell_back: true`, and with `FORGE_JUDGE=gpt` the first judging command exits 2 naming `FORGE_JUDGE`; T03 covers the stand-in at command level), and S07 T33 second part (from S11). All go to the wire spec that first registers such a command (S36 or later). S19 T31–T32 are already addressed to S36. | S11 D06; S17 T37; S18 T25; S19 §8 |
| D12 | `ProcessRunner` is built once and kept on `App`, so S34 and S51 reuse it. | S18 §8 |

## 4. Contracts

### 4.1 App (`internal/app/app.go`, changes on top of S11 §4.1)
```go
type App struct {
    // … every S11 field …
    SecretScanner   services.SecretScanner      // S13
    SpecLintService services.SpecLintService    // S12
    RecipeService   services.RecipeService      // S14
    ProcessRunner   adapters.ProcessRunner      // S18
    CoreAdapter     adapters.ClosableCoreAdapter // S17; never nil
    JudgeAdapter    adapters.JudgeAdapter       // S18; never nil
}

func NewApp(appConfig config.Config) (*App, error) {
    forgeFileStore := storage.NewLocalFileStore(appConfig.ForgeDirectory)
    projectFileStore := storage.NewLocalFileStore(appConfig.ProjectDirectory)
    appLogger := logger.NewRedacting(appConfig.LogLevel, services.NewSecretScanner())
    return NewAppWithDependencies(appConfig, forgeFileStore, projectFileStore, appLogger)
}

func NewAppWithDependencies(appConfig config.Config, forgeFileStore storage.FileStore,
    projectFileStore storage.FileStore, appLogger *slog.Logger) (*App, error) {
    application := &App{Config: appConfig, Logger: appLogger, ProjectFileStore: projectFileStore,
        SecretScanner: services.NewSecretScanner()}
    builtRepositories := newRepositorySet(forgeFileStore, projectFileStore)
    addProjectServices(application, builtRepositories)
    addContractServices(application, builtRepositories)
    addEventLogService(application, builtRepositories) // now uses scannerEventRedactor
    err := addAgentServices(application, builtRepositories)
    if err != nil {
        return nil, err
    }
    addLintService(application, builtRepositories)
    addRecipeService(application, builtRepositories)
    addAgentAdapters(application)
    return application, nil
}

// repositorySet gains three fields; newRepositorySet fills them.
//     researchRepository repositories.ResearchRepository // repositories.NewResearchRepository(forgeFileStore)
//     recipeRepository   repositories.RecipeRepository   // repositories.NewRecipeRepository(assets.RecipeFiles, assets.RecipeLibraryDirectory)
//     lockRepository     repositories.LockRepository     // repositories.NewLockRepository(projectFileStore)

// addEventLogService (S11) changes only its redactor argument:
//     scannerEventRedactor{scanner: application.SecretScanner} instead of services.NewPassThroughEventRedactor()

// scannerEventRedactor lets the S07 event log redact with the S13 scanner (D05).
type scannerEventRedactor struct {
    scanner services.SecretScanner
}

// RedactText replaces every literal secret in text with the redaction marker.
func (redactor scannerEventRedactor) RedactText(text string) string {
    return services.RedactText(text, redactor.scanner)
}

// addLintService builds the L0 lint service on the same spec repository as SpecService (D01).
func addLintService(application *App, builtRepositories repositorySet) {
    application.SpecLintService = services.NewSpecLintService(builtRepositories.specRepository,
        builtRepositories.intentRepository, builtRepositories.researchRepository,
        newLintRules(), time.Now, application.Logger)
}

// newLintRules lists every L0 rule, in report order. Each wire spec appends its wave's rules here.
func newLintRules() []lintrules.Rule {
    return []lintrules.Rule{
        lintrules.NewDAGRule(),
        lintrules.NewBindingsRule(),
    }
}

// addRecipeService builds the recipe library service.
func addRecipeService(application *App, builtRepositories repositorySet) {
    application.RecipeService = services.NewRecipeService(builtRepositories.recipeRepository,
        builtRepositories.lockRepository, application.Logger)
}

// addAgentAdapters builds the process runner, the core and the judge. It needs ToolGateService and
// ProfileService, so it runs after addAgentServices. A bad setting becomes a stand-in adapter (D03).
func addAgentAdapters(application *App) {
    application.ProcessRunner = adapters.NewProcessRunner()
    coreAdapter, err := newCoreAdapter(application)
    if err != nil {
        coreAdapter = unavailableCoreAdapter{reason: err}
    }
    application.CoreAdapter = coreAdapter
    judgeAdapter, err := newJudgeAdapter(application)
    if err != nil {
        judgeAdapter = unavailableJudgeAdapter{reason: err}
    }
    application.JudgeAdapter = judgeAdapter
}

// newCoreAdapter reads the core settings and builds the core named by FORGE_CORE (S17 R24).
func newCoreAdapter(application *App) (adapters.ClosableCoreAdapter, error) {
    coreConfig, err := config.LoadCoreConfig()
    if err != nil {
        return nil, err
    }
    sidecarConfig, err := config.LoadSidecarConfig()
    if err != nil {
        return nil, err
    }
    return adapters.NewCoreAdapterFromConfig(coreConfig, sidecarConfig, application.ToolGateService, application.Logger)
}

// newJudgeAdapter reads the judge settings and builds the judge named by FORGE_JUDGE (S18).
func newJudgeAdapter(application *App) (adapters.JudgeAdapter, error) {
    judgeConfig, err := config.LoadJudgeConfig()
    if err != nil {
        return nil, err
    }
    judgeProfile, err := application.ProfileService.GetProfile(models.ProfileJudge)
    if err != nil {
        return nil, err
    }
    return adapters.NewJudgeAdapterFromConfig(judgeConfig, application.ProcessRunner, application.CoreAdapter, *judgeProfile)
}

// unavailableCoreAdapter stands in for a core whose settings are wrong; every call returns that error.
type unavailableCoreAdapter struct {
    reason error
}

func (adapter unavailableCoreAdapter) Run(ctx context.Context, request adapters.AgentRunRequest,
    sink adapters.EventSink) (adapters.AgentRunResult, error) {
    return adapters.AgentRunResult{}, adapter.reason
}
func (adapter unavailableCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
    return "", adapter.reason
}
func (adapter unavailableCoreAdapter) Close(ctx context.Context) error { return nil }

// unavailableJudgeAdapter stands in for a judge whose settings are wrong; every call returns that error.
type unavailableJudgeAdapter struct {
    reason error
}

func (adapter unavailableJudgeAdapter) Judge(ctx context.Context, request adapters.JudgeRequest) (adapters.JudgeResult, error) {
    return adapters.JudgeResult{}, adapter.reason
}
```
Build order (S11 steps 0–4, then):

| step | builds | needs |
|---|---|---|
| 0 | `repositorySet` + `researchRepository`, `recipeRepository`, `lockRepository` | `.forge` store, `assets.RecipeFiles`, project store |
| 3 | `EventLogService` with `scannerEventRedactor` | `SecretScanner` (set when `App` is created) |
| 5 | `SpecLintService` | `specRepository`, `intentRepository`, `researchRepository`, `newLintRules()` |
| 6 | `RecipeService` | `recipeRepository`, `lockRepository` |
| 7 | `ProcessRunner`, `CoreAdapter`, `JudgeAdapter` | step 4 `ToolGateService` and `ProfileService`; env `FORGE_CORE`, `FORGE_CORE_SCRIPT`, `FORGE_SIDECAR_HOME`, `FORGE_SIDECAR_TIMEOUT`, `FORGE_JUDGE`, `FORGE_CODEX_COMMAND`, `FORGE_JUDGE_FALLBACK_MODEL` |

### 4.2 Root command (`internal/cli/root_command.go`)
```go
rootCommand.AddCommand(
    newVersionCommand(),
    newInitCommand(application.ProjectService),
    newStatusCommand(application.ProjectService),
    newIntentCommand(application.IntentService),
    newSpecCommand(application.SpecService),
    newLintCommand(application.SpecLintService),   // S12
    newRecipesCommand(application.RecipeService),  // S14: adds list, show
)
```

### 4.3 Execute (`internal/cli/execute.go`)
```go
func Execute(arguments []string) int {
    // config.Load and app.NewApp exactly as S11 §4.3, then:
    return runAndClose(application, arguments, os.Stdout, os.Stderr)
}

// RunWithApp runs the CLI against an already-built App and prints any error. It does not close the core.
func RunWithApp(application *app.App, arguments []string, standardOutput io.Writer, errorOutput io.Writer) int {
    err := executeRootCommand(application, arguments, standardOutput, errorOutput)
    if err != nil {
        return printErrorAndGetExitCode(errorOutput, err)
    }
    return apperrors.ExitCodeSuccess
}

// runAndClose runs one command, then closes the core once so no sidecar process is left behind (S17).
func runAndClose(application *app.App, arguments []string, standardOutput io.Writer, errorOutput io.Writer) int {
    commandError := executeRootCommand(application, arguments, standardOutput, errorOutput)
    closeError := application.CoreAdapter.Close(context.Background())
    err := errors.Join(commandError, closeError)
    if err != nil {
        return printErrorAndGetExitCode(errorOutput, err)
    }
    return apperrors.ExitCodeSuccess
}

// executeRootCommand builds the root command, wires the streams and runs it.
func executeRootCommand(application *app.App, arguments []string, standardOutput io.Writer, errorOutput io.Writer) error

// printErrorAndGetExitCode is the single place where errors reach the user. Secrets are redacted (S13).
func printErrorAndGetExitCode(errorOutput io.Writer, err error) int {
    fmt.Fprintf(errorOutput, "Error: %s\n", services.RedactText(err.Error(), nil))
    return apperrors.ExitCodeFor(err)
}
```

### 4.4 Commands now reachable from the binary
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge lint` | none | `--file string` (default `spec.yaml`, relative to `FORGE_DIR`), `--json` | `Lint spec.yaml: PASS · …` / `FAIL · …` report, or the JSON report | 0, 1, 2, 3, 6 |
| `forge recipes` | — | — | Cobra help listing `list`, `show` | 0 |
| `forge recipes list` | none | `--json` | one line per recipe, ids sorted | 0, 1 |
| `forge recipes show` | `<id>` | `--json` | the S14 §4 detail block | 0, 1, 2, 3 |

### 4.5 e2e (`tests/e2e/wave_02_e2e_test.go`)
Reuses S11's `forgeEnvironment`, `runForgeWithEnvironment`, `writeForgeFile`, `readForgeFile`. Adds:
```go
// repositorySidecarsDirectory returns the absolute path of <repo>/sidecars, found from this test file's folder (../../sidecars).
func repositorySidecarsDirectory(t *testing.T) string

// requireNode skips the test with "NOT RUN (node missing)" unless `node --version` reports 22.18 or newer.
func requireNode(t *testing.T)

// requirePython skips the test with "NOT RUN (python missing)" unless `python3` is 3.11 or newer.
func requirePython(t *testing.T)

// startHostAndCheckHello starts the host for core ("sidecar-ts" or "sidecar-py") with FORGE_SIDECAR_HOME set by t.Setenv,
// checks hello (ProtocolVersion == sidecar.ProtocolVersion, Language), then closes it twice (idempotent).
func startHostAndCheckHello(t *testing.T, core string, wantLanguage string)
```
The synthetic secret used by the redaction tests is `sk-ant-a1B2a1B2a1B2a1B2a1B2a1B2` (S13 §4 example; it matches rule
`anthropic_api_key`, `\bsk-ant-[A-Za-z0-9_-]{20,}`). It is not a real key.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/app/app.go` | changed | wiring | §4.1 | itself (S11 shape) |
| 2 | `internal/cli/execute.go` | changed | cli | §4.3: `executeRootCommand`, `runAndClose`, redacted error line | itself |
| 3 | `internal/cli/root_command.go` | changed | cli | §4.2 | itself |
| 4 | `internal/cli/cli_test.go` | changed | test | T01–T08 and the fake `recordingCoreAdapter{closeCalls int; closeError error}` (Run/Fork return zero values) | itself |
| 5 | `tests/e2e/wave_02_e2e_test.go` | new | e2e | §4.5 helpers and T09–T17 | `tests/e2e/wave_01_e2e_test.go` |
| 6 | `docs/features/002-forge-v1/README.md` | changed | docs | `## Wiring status`: wave 2 row; a `Handed-on rows` list with D11's rows | itself |
| 7 | `docs/features/002-forge-v1/built/S20-wire-wave-2.md` | new | docs | what was wired, stand-in adapters, close rule | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `FORGE_CORE=nope` | App builds; `forge version`, `init`, `status`, `lint`, `recipes list` behave normally; `App.CoreAdapter.Run` returns `ErrInvalidInput` naming `FORGE_CORE` (exit 2) |
| E02 | `FORGE_JUDGE=gpt` | App builds; `forge version` exits 0; `App.JudgeAdapter.Judge` returns `ErrInvalidInput` naming `FORGE_JUDGE` (exit 2) |
| E03 | `FORGE_CORE=sidecar-ts`, `FORGE_SIDECAR_HOME=<tmp>/no-sidecars` | `forge init` then `forge status` exit 0; no process is started (lazy start) |
| E04 | corrupt `.forge/profiles/judge.yaml` | App builds; the judge stand-in returns the S08 profile error on first `Judge` |
| E05 | command succeeds, `Close` fails | `Error: <close message>`, exit = the close error's code |
| E06 | command fails (exit 3), `Close` fails | one `Error:` block with both messages, exit 3 |
| E07 | command fails, `Close` succeeds | unchanged output, the command's exit code |
| E08 | an error message holds `sk-ant-a1B2a1B2a1B2a1B2a1B2a1B2` | stderr shows `[REDACTED]`, never the key |
| E09 | `forge lint` with no `.forge/spec.yaml` | exit 3, stdout empty, `Error: no workflow spec at spec.yaml` |
| E10 | `forge lint --file lint_l0_01_cycle.yaml --json` | exit 6, stdout parses as JSON, stderr has exactly one line, starting `Error:` |
| E11 | `forge recipes show nope/nope` | exit 3 |
| E12 | Node or Python missing or too old | host test skipped with `NOT RUN (…)` (R11) |
| E13 | the developer's shell exports `FORGE_JUDGE` or `FORGE_SIDECAR_HOME` | S11's `forgeEnvironment` drops them for binary runs; the host tests set `FORGE_SIDECAR_HOME` with `t.Setenv` |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02, R06 | command | TestNewAppWithDependenciesBuildsEveryWaveTwoService | `internal/cli/cli_test.go` | no error; `SecretScanner`, `SpecLintService`, `RecipeService`, `ProcessRunner`, `CoreAdapter`, `JudgeAdapter` non-nil; `rootCommand.Find` resolves `lint`, `recipes list`, `recipes show` |
| T02 | R07 | command | TestBadCoreSettingGivesACoreThatFailsOnFirstUse | `internal/cli/cli_test.go` | `t.Setenv("FORGE_CORE", "nope")`; App builds; `CoreAdapter.Run` and `Fork` return an error with exit 2 naming `FORGE_CORE`; `Close` returns nil (E01) |
| T03 | R08 | command | TestBadJudgeSettingGivesAJudgeThatFailsOnFirstUse | `internal/cli/cli_test.go` | `t.Setenv("FORGE_JUDGE", "gpt")`; App builds; `JudgeAdapter.Judge` returns exit 2 naming `FORGE_JUDGE` (E02) |
| T04 | R09 | command | TestRunAndCloseClosesTheCoreOnce | `internal/cli/cli_test.go` | fake core on `App.CoreAdapter`; `runAndClose(app, ["version"], …)` exits 0, `closeCalls == 1`; `RunWithApp` leaves `closeCalls` at 0 |
| T05 | R09 | command | TestRunAndCloseReportsACloseFailure | `internal/cli/cli_test.go` | fake `Close` returns `apperrors.NewErrBuildingApplication("core", errors.New("stuck"))`; `version` → exit 1, stderr `Error: could not start forge: core: stuck` (E05) |
| T06 | R09 | command | TestRunAndCloseKeepsTheCommandExitCodeWhenCloseAlsoFails | `internal/cli/cli_test.go` | `status` on an empty store plus failing close → exit 3, stderr holds both messages after one `Error:` (E06); with a working close, output equals `RunWithApp`'s (E07) |
| T07 | R05 | command | TestErrorLineRedactsLiteralSecrets | `internal/cli/cli_test.go` | `spec validate --file sk-ant-a1B2a1B2a1B2a1B2a1B2a1B2.yaml` on a memory store → exit 3, stderr has `[REDACTED]`, not the key (E08) |
| T08 | R04 | command | TestEventLogThroughTheAppRedactsSecrets | `internal/cli/cli_test.go` | `App.EventLogService.Emit` of a valid S07 `assistant_text` event whose text holds the synthetic key; `ListEvents(runID)` data holds `[REDACTED]` and not the key |
| T09 | R02, R06, R10 | e2e | TestUserCanLintTheXPostingSpec | `tests/e2e/wave_02_e2e_test.go` | S12 T30: `x_posting_valid.yaml` as `.forge/spec.yaml`; `forge lint` exit 0, stdout has `PASS` |
| T10 | R10 | e2e | TestLintOfACyclicSpecExitsWithCheckFailed | `tests/e2e/wave_02_e2e_test.go` | S12 T31 / E10 |
| T11 | R10 | e2e | TestLintWithoutASpecExitsNotFound | `tests/e2e/wave_02_e2e_test.go` | S12 T32 / E09 |
| T12 | R03, R05, R10 | e2e | TestLogsNeverContainLiteralSecrets | `tests/e2e/wave_02_e2e_test.go` | S13 T31, with a command that really logs the value: `FORGE_LOG_LEVEL=debug`; (a) log line: `writeForgeFile` puts `testutil.SpecTestdata(t, "x_posting_valid.yaml")` at `.forge/sk-ant-a1B2a1B2a1B2a1B2a1B2a1B2.yaml`, then `forge spec validate --file sk-ant-a1B2a1B2a1B2a1B2a1B2a1B2.yaml` exits 0 and stderr has the S05 info line `spec validated` whose `path` holds `[REDACTED]`, and stderr never holds the key; (b) error line: `forge lint --file` the same name with no such file → exit 3, stderr `Error:` line has `[REDACTED]`, never the key. stdout is command output (the user's own path) and is not checked |
| T13 | R06, R10 | e2e | TestUserCanListAndShowRecipes | `tests/e2e/wave_02_e2e_test.go` | S14 T31: `recipes list` exit 0 with `email/lead-follow-up`, `jobs/job-search`, `social/x-posting`; `recipes show jobs/job-search` exit 0 with `draft and approve`; `recipes show nope/nope` exit 3 (E11) |
| T14 | R10, R11 | e2e | TestGoClientAndTypeScriptHostAgreeOnHelloAndShutdown | `tests/e2e/wave_02_e2e_test.go` | S15 T28: `requireNode`; `startHostAndCheckHello(t, "sidecar-ts", "typescript")` |
| T15 | R10, R11 | e2e | TestGoClientAndPythonHostAgreeOnHelloAndShutdown | `tests/e2e/wave_02_e2e_test.go` | S16 T30: `requirePython`; `startHostAndCheckHello(t, "sidecar-py", "python")` |
| T16 | R07, R10 | e2e | TestStatusWithAMissingSidecarHomeStillWorks | `tests/e2e/wave_02_e2e_test.go` | S17 T37 first part / E03: `FORGE_CORE=sidecar-ts FORGE_SIDECAR_HOME=<tmp>/no-sidecars`; `init demo --goal x` and `status` exit 0 |
| T17 | R08, R10 | e2e | TestBadJudgeSettingDoesNotBreakCommandsThatDoNotJudge | `tests/e2e/wave_02_e2e_test.go` | S18 T25 first part / E02: `FORGE_JUDGE=gpt` and, separately, `FORGE_CODEX_COMMAND=/nonexistent/codex`; `version` and `recipes list` exit 0 |
| T18 | R12 | doc check | none (reviewer check) | `docs/features/002-forge-v1/README.md` | `grep -n "wire-wave-2" docs/features/002-forge-v1/README.md` prints the wave 2 row and the handed-on rows |

## 8. Out of scope
- Any wave 3 rule, service or command (S28). S19's prompter (no command until S29; rows go to S36).
- Ctrl-C and crash clean-up of a running sidecar (process groups, signals): S09/S17 own the process code (Q02).
- Moving the S13 scanner to a leaf package (REVIEW FLAG F-S13-1, logger imports services); this spec only keeps
  `services` from importing `internal/logger`.
- S09 `error.data` for partial usage, ADR 0005 mutex lists, S15 json-tag mapping: not wiring (review pass).

REVIEW FLAGS this spec resolves or raises:
- S17 "Close once at CLI end": resolved by R09 / §4.3.
- S13 Q03 "redact the `execute.go` error line": resolved by R05 / D09.
- S12 "wire newLintCommand + 2 rules": resolved by R02, R06.
- F-S12-1 (resolved): S12 D11/R04 now put the lint path under `FORGE_DIR`, like 06-contracts.md §2 and D01.
- F-S13-2 (raised): S13 gives no `EventRedactor`; bridged in `app.go` (D05).
- F-S18-1 (resolved): S18 R19/T25 now fail only judging commands, matching S07 Q03 and D03.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should a bad `FORGE_JUDGE` fail every command or only judging ones? | Closed: only judging ones (S18 R19, D03). |
| Q02 | Who stops a running sidecar on Ctrl-C? | Not this spec. S09's client and the sidecar's own stdin-EOF exit cover a closed parent; a signal handler is left to a later spec (`.work/S20/research.md` item 1). |
| Q03 | Should the logger and the App share one scanner value? | Two `NewSecretScanner()` calls: the scanner holds no state, and `NewAppWithDependencies` keeps its S02 signature. |

## 10. Verification
```bash
gofmt -l . && go build ./... && go vet ./... && go vet -tags e2e ./...
go test ./internal/app/... ./internal/cli/...
go test -tags e2e -run 'TestUserCanLint|TestLintOf|TestLintWithout|TestLogsNever|TestUserCanListAndShowRecipes|TestGoClientAnd|TestStatusWithAMissingSidecarHome|TestBadJudgeSetting' -v ./tests/e2e/... | grep -E '^(=== RUN|--- (PASS|FAIL|SKIP)|.*NOT RUN)'
FORGE_CORE=nope FORGE_JUDGE=gpt ./bin/forge version; echo "exit $?"   # exit 0
make test-sidecars
make verify
```
A host test that printed `NOT RUN (…)` is reported as NOT RUN, never as passed (AGENTS.md §8.5).

## 11. Research notes
- Close the core explicitly once on the normal exit path (`.work/S20/research.md` item 1).
- `errors.Join` keeps the command's exit code first (item 2).
