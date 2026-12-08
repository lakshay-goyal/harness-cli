# S61 · Wire wave 7

- **Feature:** 002-forge-v1 · **Tier:** light · **Wave:** 8 · **Depends on:** S53, S54, S55, S56, S57, S58, S59, S60
- **Requirements covered:** REQ-X03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Wave 7 adds the verify ladder (S54), monitors and regression capture (S55), the version store with history and
rollback (S56), the n8n compile target (S57), the Agent SDK compile target (S58), the ForgeBench task files (S59) and
recipe promotion (S60). Wave specs may not edit `app.go` or `root_command.go` (05-architecture.md §3.2, ADR 0006), so
after wave 7 `forge verify`, `forge monitor`, `forge history`, `forge rollback` and `forge recipes promote` do not
exist, `forge compile --target n8n` still exits 2 with `known targets: typescript` (S34 E01), and the L1 trajectory
eval still gets S45's `NewNoTrajectorySource()` (`S45-wire-wave-5.md:165-166`), so agent nodes stay `unknown`.

Waves 5 and 6 seeded the verify phase through `PhaseService` because no command ran it (S53 §8, D07). Several rows
were handed here because they need a real `forge verify`: S21 T24, S47 T20, S48 T22, S40 T29, S41 T17 and the second
half of S18 T25 (S28 D08, S36 §8, S45 §8, S53 §8). This spec wires wave 7 into the S11/S53 shape and adds those rows.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the App is built THE SYSTEM SHALL call `addWaveSevenServices(application, builtRepositories)` right after S53's `addWaveSixServices` and SHALL build, in this order, the verify service, the monitor service, the version service and the recipe promotion service. |
| R02 | WHEN the verify service is built THE SYSTEM SHALL pass every `VerifyDependencies` field from the App (S12 lint, S22 cost, S40–S44 L1–L3 services, S47 traceability, S48 holistic judge, S53's Forge-store report repository) and an HTML writer over S50's `ReportRenderService`. IF `NewVerifyService` returns an error THEN the App SHALL not build and SHALL return `ErrBuildingApplication` with part `verify ladder` (exit 1). |
| R03 | WHEN the verify ladder writes the HTML page of a saved report THE SYSTEM SHALL call `ReportRenderService.RenderReportFile(ReportRenderOptions{})`, which renders the latest report (the one just saved), and SHALL return the page's store-relative `OutputPath`, or the render error unchanged. |
| R04 | WHEN the trajectory eval service is built THE SYSTEM SHALL pass `services.NewEventLogTrajectorySource(<event repository>, App.SpecService)` instead of `services.NewNoTrajectorySource()`. |
| R05 | WHEN the compile service is built THE SYSTEM SHALL give it three targets: TypeScript (S34), `NewN8nTarget(assets.N8nNodeTypesJSON, SpecService.SpecHash)` and `NewAgentSDKTarget(assets.AgentSDKTemplateFiles, SpecService.SpecHash)`. IF a target constructor returns an error THEN the App SHALL not build and SHALL return `ErrBuildingApplication` with part `typescript templates`, `n8n node types` or `agent sdk templates` (exit 1). |
| R06 | WHEN the monitor service is built THE SYSTEM SHALL pass `MonitorSettings{RunTimeout: <FORGE_DEPLOY_RUN_TIMEOUT>, JudgeModel: ""}` and `DefaultMonitorThresholds()`. IF the deploy settings cannot be read THEN it SHALL use the 30-minute default for `RunTimeout`. IF `NewMonitorService` returns an error THEN the App SHALL not build and SHALL return `ErrBuildingApplication` with part `monitors` (exit 1). |
| R07 | WHEN the version service is built THE SYSTEM SHALL pass a `VersionRepository` over both stores, `App.SpecService`, the Forge-store report repository, `App.SpecDiffService` as the `VersionSpecDiffer`, the logger and `time.Now`. |
| R08 | WHEN the recipe promotion service is built THE SYSTEM SHALL pass `App.RecipeService`, a `ProposalRepository` on the Forge store, `NewProjectEvidenceRepository(repositories.OpenLocalFileStore)`, `time.Now`, the logger and `RecipePromotionSettings` with the absolute project and Forge folders. |
| R09 | WHEN the root command is built THE SYSTEM SHALL register `newVerifyCommand(App.VerifyService)`, `newMonitorCommand(App.MonitorService)`, `newHistoryCommand(App.VersionService)`, `newRollbackCommand(App.VersionService)`, and add `newRecipesPromoteCommand(App.RecipePromotionService)` under S14's `recipes` command. |
| R10 | WHEN every service uses a secret scanner THE SYSTEM SHALL pass the App's one `SecretScanner` (S20), not a new `services.NewSecretScanner()`. |
| R11 | WHEN `make test-e2e` runs THE SYSTEM SHALL run one real-binary test for each row handed to wire-wave-7: S54 T27–T28, S55 T21, S56 T34, S57 T18, S58 T37–T38, S60 T38–T39, S47 T20, S48 T22, S21 T24, S40 T29, S41 T17 and the second half of S18 T25. |
| R12 | WHEN `make test-e2e` runs THE SYSTEM SHALL run build → verify → simulate on the real binary with no phase seeded in Go, replacing S53's seeded verify phase in the new rows. |
| R13 | WHEN this spec is merged THE SYSTEM SHALL add the wave 7 row, the new commands and the handed-on items to `## Wiring status` in the feature README and update the features index line. |
| R14 | WHEN the verify service is built THE SYSTEM SHALL build S58's `NewAgentSDKEvalRunner(AgentSDKEvalRunnerDependencies{TemplateFiles: assets.AgentSDKTemplateFiles, HashSpec: App.SpecService.SpecHash, NodeRunner: App.NodeRunner, EventRepository: <event repository>, ProjectFileStore: App.ProjectFileStore, SandboxDirectory: <abs FORGE_DIR>/sandbox/agent-eval, FixturesDirectory: <abs FORGE_PROJECT_DIR>/tests/fixtures, SDKModulesDirectory: <SidecarConfig.Home>/typescript/node_modules})` and pass it as `VerifyDependencies.AgentEvalRunner` (D26). IF `config.LoadSidecarConfig()` fails THEN it SHALL pass a nil `AgentEvalRunner` (S54's nil-runner rule: score recorded runs only, so agent nodes stay `unknown` and verify is not `pass`) and still build the App. IF `NewAgentSDKEvalRunner` returns an error THEN the App SHALL not build and SHALL return `ErrBuildingApplication` with part `agent eval runner` (exit 1). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Only hot spots change: `app.go`, `root_command.go`, `cli_test.go`, the new `wave_07_e2e_test.go` and the two README files. | 08-workflow.md row S61 and D19; WRITER-BRIEF §4 |
| D02 | One `addWaveSevenServices` helper after S53's `addWaveSixServices`, five new `repositorySet` fields, sub-helpers ≤ 40 lines, failures are `ErrBuildingApplication{Part, Err}`. | S11 D10, D05; S53 §4.1 |
| D03 | The HTML writer is a small unexported adapter `reportPageWriter` in `app.go` over S50's `RenderReportFile` with empty options. S54 saves the report and then calls the writer (S54 R19), so the latest report is that report; S50 already redacts, names the page and replaces a same-minute page. | S54 D15, R19 (`S54-verify-ladder.md:40,64`); S50 R16 (`S50-html-report.md:34`), §4 (`:80-98`) |
| D04 | The trajectory source change edits one argument in S45's `addEvalServices`; S41 R20 made the no-source value fail closed until this point. | S54 §8 (`S54-verify-ladder.md:420`); S41 R20; S45 D06 |
| D05 | Compile targets are built in one `newCompileTargets(application)` called from S36's `addCompileService`, in place of the one-element list. `NewCompileService` already rejects duplicates and blank names. | S36 §4.1 (`S36-wire-wave-4.md:158-177`); S57 §8; S58 §8; S34 §4 (`NewCompileService` duplicate check) |
| D06 | `JudgeModel` is `""`, the value S48 sends in `JudgeRequest.Model`, so the drift check asks the same judge model as L4. | S55 §8 ("the value S48 uses"); S48 R11 (`S48-l4-holistic-judge.md:30`) |
| D07 | The monitor's `RunTimeout` comes from `config.LoadDeployConfig().RunTimeout` through a small `monitorRunTimeout()`; S53 keeps no deploy config on `App`. A read error falls back to S51's 30-minute default: S53 D05 turns a bad deploy setting into a stand-in `DeployService` (no start-up failure), so no new deploy or run can happen with that setting and the monitor only reads past runs. | S55 §4 (`MonitorSettings.RunTimeout`); S51 §4.9 (`FORGE_DEPLOY_RUN_TIMEOUT`, `30m`); S53 Q02; S28 D05 (`helperModelName` shape) |
| D08 | S52's `SpecDiffService.Diff(oldSpec, newSpec *models.WorkflowSpec) models.SpecDiff` has the same shape as S56's `VersionSpecDiffer`, so `App.SpecDiffService` is passed as is. This resolves the S56 REVIEW FLAG. | S56 §4 (`S56-version-store-rollback.md:406-408`); S52 §4 (`S52-spec-diff-impact.md:62`) |
| D09 | Every service gets the App's one `SecretScanner`, even where a wave spec wrote `NewSecretScanner()` (S55 §8). One scanner serves logs, events, the error line and every service. | S28 D02; S20 §4.1 |
| D10 | `forge recipes` is built once as a variable and `promote` is added to it, like S36 did for `intent sign`. | S36 D04; S60 §4 (`Use: "promote"`) |
| D11 | The e2e rows reuse S11's helpers and S53's `prepareBuiltXPostingProject` from the same `e2e` package, and run `forge verify` for real. | S11 §4.5; S53 §8 (`S53-wire-wave-6.md:300-302`) |
| D12 | S59 has nothing to wire here; S67 builds its repository (wired by S68). | S59 §8 (`S59-forgebench-tasks-personas.md:404`) |
| D13 | Human decision D26: S58's runner fills S54's `AgentEvalRunner` port. Its settings come from what the App already has: `App.NodeRunner` (S36), `App.SpecService.SpecHash`, S11's `eventRepository`, the absolute folders of this helper, and S09's `SidecarConfig.Home` for the D12-pinned `node_modules` (S58 Q09 suggests S15's installed sidecar folder, which S17 D15 places at `<home>/typescript`). A bad sidecar setting is a degraded mode, not a start-up failure: nil runner is S54's documented fail-closed path (R28). `app.go` holds the compile check `var _ services.AgentEvalRunner = (*services.AgentSDKEvalRunner)(nil)` (S58 §8). | decisions.md D26 (03-answers.json Q05); S54 §4 (`VerifyDependencies.AgentEvalRunner`, R26–R28, D20); S58 §4 (`NewAgentSDKEvalRunner`, `AgentSDKEvalRunnerDependencies`), D20, Q09, §8; S09 §4.7 (`SidecarConfig`); S17 D15; S36 §4.1 (`NodeRunner`) |

## 4. Contracts

### 4.1 `internal/app/app.go` (changes on top of S53 §4.1)
```go
type App struct {
    // … every S11, S20, S28, S36, S45 and S53 field …
    VerifyService          services.VerifyService          // S54, for S62, S63, S64
    MonitorService         services.MonitorService         // S55, for S63
    VersionService         services.VersionService         // S56, for S63
    RecipePromotionService services.RecipePromotionService // S60
}

// repositorySet gains five fields; newRepositorySet fills them.
//     alertRepository             repositories.AlertRepository             // repositories.NewAlertRepository(forgeFileStore)
//     regressionFixtureRepository repositories.RegressionFixtureRepository // repositories.NewRegressionFixtureRepository(forgeFileStore)
//     versionRepository           repositories.VersionRepository           // repositories.NewVersionRepository(forgeFileStore, projectFileStore)
//     proposalRepository          repositories.ProposalRepository          // repositories.NewProposalRepository(forgeFileStore)
//     projectEvidenceRepository   repositories.ProjectEvidenceRepository   // repositories.NewProjectEvidenceRepository(repositories.OpenLocalFileStore)

const (
    verifyLadderPart       = "verify ladder"
    monitorsPart           = "monitors"
    n8nNodeTypesPart       = "n8n node types"
    agentSDKTemplatesPart  = "agent sdk templates"
    agentEvalRunnerPart    = "agent eval runner"
    defaultMonitorRunTimeout = 30 * time.Minute // S51 FORGE_DEPLOY_RUN_TIMEOUT default
)
```
Call added to `NewAppWithDependencies`, right after S53's `addWaveSixServices` call:
```go
    err = addWaveSevenServices(application, builtRepositories)
    if err != nil {
        return nil, err
    }
```
```go
// addWaveSevenServices builds the wave 7 services (S54–S60). Verify needs every wave 5 and 6 service.
func addWaveSevenServices(application *App, builtRepositories repositorySet) error {
    projectDirectory := application.AbsoluteProjectDirectory // S28 D11, set in addUsePolicyService
    forgeDirectory, err := absoluteForgeDirectory(application.Config) // S45
    if err != nil {
        return err
    }
    err = addVerifyService(application, builtRepositories, projectDirectory, forgeDirectory)
    if err != nil {
        return err
    }
    err = addMonitorService(application, builtRepositories)
    if err != nil {
        return err
    }
    application.VersionService = services.NewVersionService(builtRepositories.versionRepository,
        application.SpecService, builtRepositories.forgeReportRepository, application.SpecDiffService,
        application.Logger, time.Now)
    application.RecipePromotionService = services.NewRecipePromotionService(services.RecipePromotionDependencies{
        RecipeService: application.RecipeService, ProposalRepository: builtRepositories.proposalRepository,
        ProjectEvidenceRepository: builtRepositories.projectEvidenceRepository,
        CurrentTime: time.Now, Logger: application.Logger,
    }, services.RecipePromotionSettings{CurrentProjectDirectory: projectDirectory, CurrentForgeDirectory: forgeDirectory})
    return nil
}

// addVerifyService builds the L0–L4 verify ladder (S54) with S58's agent eval runner (D13).
func addVerifyService(application *App, builtRepositories repositorySet, projectDirectory string,
    forgeDirectory string) error {
    agentEvalRunner, err := newAgentEvalRunner(application, builtRepositories, projectDirectory, forgeDirectory)
    if err != nil {
        return err
    }
    verifyService, err := services.NewVerifyService(services.VerifyDependencies{
        PhaseService: application.PhaseService, SpecService: application.SpecService,
        IntentRepository: builtRepositories.intentRepository, LintService: application.SpecLintService,
        CostService: application.CostService, NodeTestService: application.L1RunnerService,
        LLMEvalService: application.LLMEvalService, TrajectoryEvalService: application.TrajectoryEvalService,
        EdgeTestService: application.EdgeTestService, SimulationService: application.SimulationService,
        HolisticJudgeService: application.HolisticJudgeService, TraceabilityService: application.TraceabilityService,
        ReportRepository: builtRepositories.forgeReportRepository,
        HTMLWriter:       reportPageWriter{renderService: application.ReportRenderService},
        AgentEvalRunner:  agentEvalRunner, // nil when the sidecar settings are bad (R14)
        Clock:            time.Now, Logger: application.Logger,
    })
    if err != nil {
        return apperrors.NewErrBuildingApplication(verifyLadderPart, err)
    }
    application.VerifyService = verifyService
    return nil
}

// newAgentEvalRunner builds S58's runner for S54's AgentEvalRunner port, or nil when the sidecar settings are bad (R14).
func newAgentEvalRunner(application *App, builtRepositories repositorySet, projectDirectory string,
    forgeDirectory string) (services.AgentEvalRunner, error) {
    sidecarConfig, err := config.LoadSidecarConfig()
    if err != nil {
        return nil, nil // S54 R28: recorded runs only; agent nodes stay unknown (fail closed)
    }
    agentEvalRunner, err := services.NewAgentSDKEvalRunner(services.AgentSDKEvalRunnerDependencies{
        TemplateFiles: assets.AgentSDKTemplateFiles, HashSpec: application.SpecService.SpecHash,
        NodeRunner: application.NodeRunner, EventRepository: builtRepositories.eventRepository,
        ProjectFileStore:    application.ProjectFileStore,
        SandboxDirectory:    filepath.Join(forgeDirectory, "sandbox", "agent-eval"),
        FixturesDirectory:   filepath.Join(projectDirectory, "tests", "fixtures"),
        SDKModulesDirectory: filepath.Join(sidecarConfig.Home, "typescript", "node_modules"),
    })
    if err != nil {
        return nil, apperrors.NewErrBuildingApplication(agentEvalRunnerPart, err)
    }
    return agentEvalRunner, nil
}

var _ services.AgentEvalRunner = (*services.AgentSDKEvalRunner)(nil) // S58 §8 compile check

// addMonitorService builds the five post-deploy monitors (S55).
func addMonitorService(application *App, builtRepositories repositorySet) error {
    monitorService, err := services.NewMonitorService(services.MonitorDependencies{
        DeploymentRepository: builtRepositories.deploymentRepository, RunRepository: builtRepositories.runRepository,
        IntentRepository: builtRepositories.intentRepository, ReportRepository: builtRepositories.forgeReportRepository,
        AlertRepository: builtRepositories.alertRepository,
        RegressionFixtureRepository: builtRepositories.regressionFixtureRepository,
        JudgeAdapter: application.JudgeAdapter, SecretScanner: application.SecretScanner,
        Clock: time.Now, Logger: application.Logger,
    }, services.MonitorSettings{RunTimeout: monitorRunTimeout(), JudgeModel: ""}, services.DefaultMonitorThresholds())
    if err != nil {
        return apperrors.NewErrBuildingApplication(monitorsPart, err)
    }
    application.MonitorService = monitorService
    return nil
}

// monitorRunTimeout returns FORGE_DEPLOY_RUN_TIMEOUT, or S51's default when the deploy settings are bad (D07).
func monitorRunTimeout() time.Duration {
    deployConfig, err := config.LoadDeployConfig()
    if err != nil {
        return defaultMonitorRunTimeout
    }
    return deployConfig.RunTimeout
}

// reportPageWriter lets the verify ladder write the HTML page through S50 (D03).
type reportPageWriter struct {
    renderService services.ReportRenderService
}

// WriteHTMLReport renders the latest saved report, which S54 has just saved, and returns the page path.
func (writer reportPageWriter) WriteHTMLReport(report *models.VerifyReport) (string, error) {
    renderedPage, err := writer.renderService.RenderReportFile(services.ReportRenderOptions{})
    if err != nil {
        return "", err
    }
    return renderedPage.OutputPath, nil
}
```
Change in S45's `addEvalServices` (one argument, D04):
```go
    application.TrajectoryEvalService = services.NewTrajectoryEvalService(application.SpecService,
        builtRepositories.intentRepository,
        services.NewEventLogTrajectorySource(builtRepositories.eventRepository, application.SpecService),
        application.JudgeAdapter, application.Logger)
```
Change in S36's `addCompileService` (D05): the list `[]services.CompileTarget{typeScriptTarget}` and the
`NewTypeScriptTarget` call are replaced by `compileTargets, err := newCompileTargets(application)`; on error
`addCompileService` returns it unchanged.
```go
// newCompileTargets builds every compile target: TypeScript (S34), n8n (S57) and the Agent SDK (S58).
func newCompileTargets(application *App) ([]services.CompileTarget, error) {
    typeScriptTarget, err := services.NewTypeScriptTarget(assets.TypeScriptTemplateFiles,
        assets.TypeScriptRuntimeFiles, application.SpecService.SpecHash)
    if err != nil {
        return nil, apperrors.NewErrBuildingApplication(typeScriptTemplatesPart, err)
    }
    n8nTarget, err := services.NewN8nTarget(assets.N8nNodeTypesJSON, application.SpecService.SpecHash)
    if err != nil {
        return nil, apperrors.NewErrBuildingApplication(n8nNodeTypesPart, err)
    }
    agentSDKTarget, err := services.NewAgentSDKTarget(assets.AgentSDKTemplateFiles, application.SpecService.SpecHash)
    if err != nil {
        return nil, apperrors.NewErrBuildingApplication(agentSDKTemplatesPart, err)
    }
    return []services.CompileTarget{typeScriptTarget, n8nTarget, agentSDKTarget}, nil
}
```
If a merged constructor's argument list differs from the one written here, follow the merged signature and wrap its
error the same way (S36 §4.1 rule).

### 4.2 `internal/cli/root_command.go`
```go
    recipesCommand := newRecipesCommand(application.RecipeService)                          // S14: list, show
    recipesCommand.AddCommand(newRecipesPromoteCommand(application.RecipePromotionService)) // S60

    rootCommand.AddCommand(
        // … every command up to S53, except S20's inline newRecipesCommand(...) entry …
        recipesCommand,
        newVerifyCommand(application.VerifyService),      // S54 (S68 swaps in the fix-loop command)
        newMonitorCommand(application.MonitorService),    // S55
        newHistoryCommand(application.VersionService),    // S56
        newRollbackCommand(application.VersionService),   // S56
    )
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge verify` | none | `--layer L0..L4`, `--node <id>`, `--k <n>`, `--full`, `--json` | S54 §4 | 0, 1, 2, 3, 5, 6, 7, 9, 10 |
| `forge monitor` | none | S55 §4 | S55 §4 | 0; 6 when a monitor is `tripped`; S55's error codes |
| `forge history` | none | S56 §4 | S56 §4 | 0, 1, 3 |
| `forge rollback` | none | S56 §4 | S56 §4 | 0, 1, 3 (nothing to roll back) |
| `forge recipes promote` | none | `--from <dir>` (repeatable), `--min-runs` (3), `--json`, `--answers` | S60 §4 | 0, 1, 2, 3 |
| `forge compile` | none | `--target typescript\|n8n\|agent-sdk`, `--out` | S34 §4.10; unknown target lists `agent-sdk, n8n, typescript` | 0, 1, 2, 3, 6, 9 |

`execute.go` does not change.

### 4.3 e2e (`tests/e2e/wave_07_e2e_test.go`, `//go:build e2e`)
Reuses S11's helpers, S53's `prepareBuiltXPostingProject` (a compiled x-posting project with the build phase passed
by the real `forge build`) and S53's Node skip rule (`node >= 22.18 not available`). Adds:
```go
// scriptedWaveSevenEnvironment writes scriptJSON to <dir>/core_script.json and returns forgeEnvironment(dir,
// "FORGE_PROJECT_DIR="+dir, "FORGE_CORE=scripted", "FORGE_CORE_SCRIPT="+<file>, "FORGE_JUDGE=scripted") plus extra.
func scriptedWaveSevenEnvironment(t *testing.T, workingDirectory string, scriptJSON string, extra ...string) []string

// seedPromotedVersions writes two complete promoted versions (S56 §4.3 layout, meta.json last) into dir/.forge/versions.
func seedPromotedVersions(t *testing.T, workingDirectory string)
```
The judge script has one holistic verdict entry (S48 rubric substring) and one entry per L1 judge call of the
x-posting `draft` node (S40), all `max_uses` 0.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/app/app.go` | changed | wiring | §4.1 | itself (S53 shape) |
| 2 | `internal/cli/root_command.go` | changed | cli | §4.2 | itself |
| 3 | `internal/cli/cli_test.go` | changed | test | T01–T05, T22 | itself |
| 4 | `tests/e2e/wave_07_e2e_test.go` | new | e2e | §4.3 helpers and T06–T20 | `tests/e2e/wave_06_e2e_test.go` |
| 5 | `docs/features/002-forge-v1/README.md` | changed | docs | `## Wiring status`: wave 7 row, new commands, three compile targets, verify now real (S53 seeding retired) | itself |
| 6 | `docs/features/README.md` (features index) | changed | docs | 002 line lists wave 7 wired | itself |
| 7 | `docs/features/002-forge-v1/built/S61-wire-wave-7.md` | new | docs | what was wired, the HTML adapter, the trajectory source change | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `forge compile --target nope` | exit 2, `unknown compile target "nope"; known targets: agent-sdk, n8n, typescript` |
| E02 | `forge compile --target n8n` with no `node` on `PATH` | exit 0; three files written (S57) |
| E03 | `forge compile --target agent-sdk` on the x-posting spec | exit 2 naming `exactly one agent node`; no files |
| E04 | `FORGE_DEPLOY_RUN_TIMEOUT=abc` | the App builds; monitor gets 30 minutes (D07); `forge deploy` fails with S53's stand-in error naming the variable (S53 D05) |
| E05 | two `forge verify` runs in the same minute | second report is `verify-…-2.json`; the HTML page of that minute is replaced by the latest (S50 E20) |
| E06 | HTML render fails | S54 returns `ErrWritingVerifyHTML` (exit 1), keeps the JSON report and records no gate; the adapter returns the error unchanged |
| E07 | spec with an agent node and no `agent-eval-` events | exit 7; L1 node `unknown`; no L2…L4 in the report |
| E08 | `FORGE_JUDGE=codex` and no `codex` on `PATH` | verify still judges through the fallback; `judge/holistic/<run>.json` has `fell_back: true`; report `judge_fell_back: true` |
| E09 | `FORGE_JUDGE=gpt` | `forge version` exit 0; `forge verify` fails at the first judging step with a message naming `FORGE_JUDGE` (Q03) |
| E10 | `forge rollback` twice | first exit 0, `versions/live.json` names v1.0.0; second exit 3 |
| E11 | `forge recipes promote` with an empty answers file | proposal pending; no `RECIPE.md`; exit 0 |
| E12 | `forge recipes show social/x-posting` after a promotion | still the embedded v1.0.0 |
| E13 | `FORGE_SIDECAR_TIMEOUT=abc` (bad sidecar setting) | the App builds; `forge version` exit 0; the agent eval runner is nil, so an agent node with no recorded run is `unknown` and `forge verify` exits 7 (R14, S54 R28) |
| E14 | agent-node spec with no `evals/<node>/cases.jsonl` | the wired runner runs no case (S54 R26: missing file = no cases); L1 `unknown`, exit 7 (T07) |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02, R06, R07, R08, R10 | command | TestNewAppWithDependenciesBuildsEveryWaveSevenService | `internal/cli/cli_test.go` | no error; `VerifyService`, `MonitorService`, `VersionService`, `RecipePromotionService` non-nil |
| T02 | R06 | command | TestAppBuildsWithABadDeployRunTimeoutForMonitors | `internal/cli/cli_test.go` | `t.Setenv("FORGE_DEPLOY_RUN_TIMEOUT", "abc")`; `NewAppWithDependencies` returns no error and a non-nil `MonitorService` (S53 D05 stand-in means a bad deploy setting never fails start-up); `monitorRunTimeout()` itself is not reachable from `cli` (E04) |
| T03 | R05 | command | TestCompileListsEveryTarget | `internal/cli/cli_test.go` | `RunWithApp(…, "compile", "--target", "nope")` on a seeded project → exit 2, stderr has `known targets: agent-sdk, n8n, typescript` (E01) |
| T04 | R09 | command | TestRootCommandRegistersWaveSevenCommands | `internal/cli/cli_test.go` | `NewRootCommand(app)` finds `verify`, `monitor`, `history`, `rollback`, `recipes promote`; `recipes` still has `list` and `show` |
| T05 | R03 | command | TestVerifyThroughTheAppWritesTheHTMLPage | `internal/cli/cli_test.go` | memory stores seeded with a read-only transform spec (S54 fast path), signed intent and passed build phase; `RunWithApp(…, "verify")` exit 0; the project store holds one `reports/verify-*.html` (E06 happy path) |
| T06 | R02, R11, R12 | e2e | TestVerifyFastPathApprovesTheGateForAReadOnlyWorkflow | `tests/e2e/wave_07_e2e_test.go` | S54 T27: built read-only spec; `forge verify` exit 0; report file exists; `forge status` shows verify passed |
| T07 | R04, R11, R14 | e2e | TestVerifyBlocksWhenAnAgentNodeHasNoRecordedRuns | `tests/e2e/wave_07_e2e_test.go` | S54 T28 and S41 T17: agent-node spec, no `evals/<node>/cases.jsonl` and no `agent-eval-` events, runner wired: exit 7, L1 `unknown`, no L2…L4, no `.forge/sandbox/agent-eval/` folder (E07, E14) |
| T08 | R02, R11 | e2e | TestVerifyWritesAReportThatDecodes | `tests/e2e/wave_07_e2e_test.go` | S21 T24: one `.forge/reports/verify-<UTC minute>.json` decodes as `VerifyReport` with `schema_version` 1; a second run in the same minute adds `-2` (E05) |
| T09 | R02, R11 | e2e | TestVerifyWritesTraceabilityWithL4Criteria | `tests/e2e/wave_07_e2e_test.go` | S47 T20: `.forge/traceability.json` schema_version 1, one entry per criterion; the report's L4 criteria match; an uncovered criterion is `unknown` and the verdict is not `pass` |
| T10 | R02, R11 | e2e | TestVerifyRunsTheHolisticJudgeAndMarksAFallback | `tests/e2e/wave_07_e2e_test.go` | S48 T22 and S18 T25 second half (first part): `FORGE_JUDGE=codex`, no codex on `PATH`: `judge/holistic/<run>.json` `fell_back: true`; report `judge_fell_back: true` (E08) |
| T11 | R11 | e2e | TestVerifyWithAnUnknownJudgeFailsAtTheFirstJudgingStep | `tests/e2e/wave_07_e2e_test.go` | S18 T25 second half (second part): `FORGE_JUDGE=gpt`: `forge version` exit 0; `forge verify` exits non-zero and stderr or the saved report's notes name `FORGE_JUDGE` (E09, Q03) |
| T12 | R02, R11 | e2e | TestVerifyLayerL1EvaluatesTheDraftNodeWithAFixtureLLM | `tests/e2e/wave_07_e2e_test.go` | S40 T29: Node ≥ 22.18, `FORGE_EVAL_LLM_FIXTURE` response file, scripted judge: `forge verify --layer L1` writes `results.json`, `schema_valid` `1.00`, exit 0; skipped without Node with S53's reason |
| T13 | R12 | e2e | TestBuildVerifySimulateRunWithoutSeededPhases | `tests/e2e/wave_07_e2e_test.go` | `prepareBuiltXPostingProject`, then real `forge verify` exit 0 and `forge simulate` exit 0; `state.json` verify and simulate `passed`; no `PhaseService` call in the test |
| T14 | R06, R09, R11 | e2e | TestMonitorTripsAndCapturesARegressionFixtureAfterAFailedRun | `tests/e2e/wave_07_e2e_test.go` | S55 T21: `FORGE_DEPLOYER=fake` deploy, 5 succeeded + 1 auth-failed run written as the fake writes them: `forge monitor` exit 6; `regressions/<id>.json`; `alerts.jsonl` has run_failure and auth lines; second call adds no alert |
| T15 | R07, R09, R11 | e2e | TestHistoryAndRollbackOnRealBinary | `tests/e2e/wave_07_e2e_test.go` | S56 T34: `seedPromotedVersions`; `forge history` lists both; `forge rollback` exit 0 and `versions/live.json` names v1.0.0; second rollback exit 3 (E10) |
| T16 | R05, R11 | e2e | TestCompileToN8nWritesImportableFiles | `tests/e2e/wave_07_e2e_test.go` | S57 T18: `forge compile --target n8n --out n8n-out` exit 0 with `PATH` lacking node; three files; `workflow.json` has `nodes` and `connections` (E02) |
| T17 | R05, R11 | e2e | TestCompileAgentSDKTargetWritesTheAgentProject | `tests/e2e/wave_07_e2e_test.go` | S58 T37: agent-root spec, signed intent: `forge compile --target agent-sdk --out agent` exit 0; `agent/src/agent.ts` and `agent/package.json` exist |
| T18 | R05, R11 | e2e | TestCompileAgentSDKTargetRefusesTheXPostingSpec | `tests/e2e/wave_07_e2e_test.go` | S58 T38 / E03 |
| T19 | R08, R09, R11 | e2e | TestUserCanPromoteARecurringClaimIntoANewRecipeVersion | `tests/e2e/wave_07_e2e_test.go` | S60 T38: three temp projects; `forge recipes promote --from b --from c --answers approve.json` exit 0; `RECIPE.md` v1.1.0 exists; `forge recipes show social/x-posting` still v1.0.0 (E12) |
| T20 | R08, R11 | e2e | TestRecipesPromoteWithoutAnAnswerChangesNoRecipe | `tests/e2e/wave_07_e2e_test.go` | S60 T39 / E11 |
| T21 | R13 | doc check | none (reviewer check) | `docs/features/002-forge-v1/README.md` | `grep -n "wire-wave-7" docs/features/002-forge-v1/README.md` prints the wave 7 row |
| T22 | R14 | command | TestAppBuildsWithABadSidecarSettingAndNoAgentEvalRunner | `internal/cli/cli_test.go` | `t.Setenv("FORGE_SIDECAR_TIMEOUT", "abc")`; `NewAppWithDependencies` returns no error and a non-nil `VerifyService`; `RunWithApp(…, "version")` exit 0 (E13) |

## 8. Out of scope
- Any change to wave-7 source files (S54–S60 own them).
- Recording the first version after the first deploy (S56 §8: "S69 pipeline or the wiring spec calls `RecordVersion` +
  `Promote`"): that is a decision with logic, so it does not belong in `app.go` (Q02).
- Changing how S54 picks eval cases or how S58 runs them (D26 is wired here: S58's runner is S54's `AgentEvalRunner`, R14, D13).
- **For S68 (wire-wave-8):** pass `App.VerifyService` to S62, S63 and S64; `App.MonitorService`, `App.VersionService`,
  `builtRepositories.versionRepository` and `builtRepositories.regressionFixtureRepository` to S63; replace
  `newVerifyCommand(...)` with S62's `newVerifyCommandWithFixLoop(...)`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | The HTML adapter ignores its `report` argument and renders the latest report. Is that safe? | Yes in one process: S54 calls it right after saving (D03). If S50 later offers a render-by-report method, the adapter should use it. |
| Q02 | Who records the first version after the first deploy (S56 §8)? | Not this spec (no logic in wiring). REVIEW FLAG for RW2: S63 or S69 must call `RecordVersion` + `Promote`; until then `forge history` is empty after a plain deploy. |
| Q03 | With `FORGE_JUDGE=gpt`, does `forge verify` exit 2 (the stand-in's error) or 9 (S54 R16 turns a layer error into `error_infra`)? | The test accepts either code but requires `FORGE_JUDGE` in stderr or the report notes, so the rule "only judging commands fail" (S07 Q03, F-S18-1) is proven without guessing S54's mapping. |

## 10. Verification
```bash
gofmt -l . && go build ./... && go vet ./... && go vet -tags e2e ./...
go test ./internal/app/... ./internal/cli/...
go test -tags e2e -run 'TestVerify|TestBuildVerifySimulate|TestMonitorTrips|TestHistoryAndRollback|TestCompileTo|TestCompileAgentSDK|TestUserCanPromote|TestRecipesPromote' -v ./tests/e2e/...
FORGE_JUDGE=gpt ./bin/forge version; echo "exit $?"   # exit 0
./bin/forge compile --target nope; echo "exit $?"     # exit 2, known targets: agent-sdk, n8n, typescript
grep -n "wire-wave-7" docs/features/002-forge-v1/README.md
make verify
```
