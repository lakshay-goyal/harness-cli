# S53 · Wire wave 6 (build, accept, report, deploy and runs, plus the L4 and diff services)

- **Feature:** 002-forge-v1 · **Tier:** light · **Wave:** 7 · **Depends on:** S11, S20, S28, S36, S45, S46, S47, S48, S49, S50, S51, S52
- **Requirements covered:** REQ-X03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Wave 6 built `forge build` (S46), `forge accept` (S49), `forge report` (S50) and the deploy and run commands
`forge deploy`, `undeploy`, `runs` (with `runs start`), `logs`, `approvals`, `approve`, `reject` (S51), plus three
services with no command yet: traceability (S47), the holistic judge (S48) and spec diff (S52). Only wire specs may edit
`app.go` and `root_command.go` (05-architecture.md §3.2, ADR 0006), so none of this is reachable. S48 needs a
`HumanLabelSource` that reads S49's labels, and S48 and S49 say the wire spec builds that adapter (S48 §8, S49 §8 D15).

Rows handed here: S46 T26–T28, S49 T36–T37, S50 T27–T28, S51 T48–T49, and from S45 §8 the simulation success rows
S44 T32–T33, S27 T50 and S35 T39–T40, which need built node bodies. S46 also flagged that this spec needs
scripted-core builder entries (REFINEMENTS S46).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `NewAppWithDependencies` runs THE SYSTEM SHALL build, once each, `BuildService`, `TraceabilityService`, `HolisticJudgeService`, `AcceptanceService`, `ReportRenderService`, `ApprovalService`, `RunQueryService`, `DeployService` and `SpecDiffService` with the dependencies of §4.1 and keep each on `App` under that name. |
| R02 | WHEN `FindHumanLabels(runID)` is called on the acceptance label source THE SYSTEM SHALL read every label with `AcceptanceRepository.FindAcceptanceLabels`, keep only labels whose `SimulationRunID` equals `runID` and whose `Session` is the highest session of that run, and return them in file order as `HumanLabel{OutputID, Accepted}`; with no label for the run it SHALL return an empty, non-nil slice. |
| R03 | IF `FindAcceptanceLabels` fails THEN `FindHumanLabels` SHALL return that error unchanged and no labels. |
| R04 | WHEN `NewRootCommand` runs THE SYSTEM SHALL register `newBuildCommand`, `newAcceptCommand`, `newReportCommand`, `newDeployCommand`, `newUndeployCommand`, `newRunsCommand` (which adds `start`), `newLogsCommand`, `newApprovalsCommand`, `newApproveCommand` and `newRejectCommand` with the services of §4.2. |
| R05 | WHEN `FORGE_DEPLOYER` resolves to `crontab`, `launchd` or `fake` THE SYSTEM SHALL build `NewCrontabDeployer` (backup path `<FORGE_DIR abs>/deploy/crontab.backup`), `NewLaunchdDeployer` or `NewFakeDeployer` with the §4.1 arguments. IF `config.LoadDeployConfig` fails THEN `NewAppWithDependencies` SHALL still succeed, `App.DeployService` SHALL be a stand-in that returns that error unchanged on every call (exit 2 naming the variable), and `ApprovalService` and `RunQueryService` SHALL be the real services. IF making `FORGE_DIR` absolute fails THEN it SHALL return S45's `apperrors.ErrBuildingApplication` (exit 1). |
| R06 | WHEN `forge build` runs after design passed, with Node ≥ 22.18 and the scripted builder of §4.3 THE SYSTEM SHALL exit 0, every `body.ts` it wrote SHALL start with S46's marker line, and `forge status --json` SHALL list gate `build_compiled` approved. |
| R07 | WHEN `forge build` runs a second time on the same spec THE SYSTEM SHALL exit 0 without calling the builder again (every builder entry has `max_uses` 1, so a second call would exit 9). |
| R08 | IF `.forge/profiles/builder.yaml` narrows the builder's write allowlist so it lacks `prompts/**` THEN `forge build` SHALL exit 2 and write no file under `src/` or `prompts/`. |
| R09 | WHEN `forge simulate --window 7d --seed 42` runs on the built x-posting project with verify passed THE SYSTEM SHALL exit 0, write `transcript.jsonl`, `summary.json`, `ledger.jsonl` and `result.json` under `.forge/sim/<run-id>/`, print 15 `it would call` timeline lines and `0 on weekends`, and the ledger SHALL hold 15 entries with mode `simulate`. |
| R10 | WHEN `forge simulate --faults --seed 42` runs on the same project THE SYSTEM SHALL exit 0, write `.forge/sim/fault-plans/<run-id>.json`, print `no_duplicate_effects` as passed and the `failures_notified` assertion, and `transcript.jsonl` SHALL hold a `process_killed` event. |
| R11 | WHEN `forge accept --run <run-id> --answers <file>` answers every sample `pass` and `acceptance.decision` `yes` THE SYSTEM SHALL exit 0, append one line per sample to `.forge/acceptance/labels.jsonl`, and `forge status --json` SHALL list gate `simulation_accepted` approved. |
| R12 | WHEN the answers give `acceptance.decision` `no` THE SYSTEM SHALL exit 7, save the labels, and `forge status --json` SHALL show phase `simulate` as `blocked`. |
| R13 | WHEN `.forge/reports/verify-2026-11-28T09-00.json` exists THEN `forge report` SHALL exit 0 and write `.forge/reports/verify-2026-11-28T09-00.html` starting with `<!DOCTYPE html>`; IF no report exists THEN it SHALL exit 3 with a message naming `reports`. |
| R14 | WHEN the project has verify and simulate passed, `FORGE_DEPLOYER=crontab` and `FORGE_CRONTAB_COMMAND` is a script that stores its stdin THEN `forge deploy` SHALL exit 0 and the stored crontab SHALL hold one Forge block; after `forge undeploy` and a second `forge deploy` it SHALL still hold exactly one Forge block. |
| R15 | WHEN `FORGE_DEPLOYER=fake` and the deployed x-posting project has a human node THEN `forge runs start` SHALL print a run `waiting_approval`, `forge approvals` SHALL list it, `forge approve <run-id>` SHALL exit 0 with `run succeeded`, and `forge runs` and `forge logs <run-id>` SHALL show the run as `succeeded`. |
| R16 | WHEN Node ≥ 22.18 is missing THE SYSTEM SHALL skip the rows that run generated TypeScript (R06, R07, R09–R12, R14, R15) with the reason `node >= 22.18 not available`. |
| R17 | WHEN wave 6 is wired THE SYSTEM SHALL record in `docs/features/002-forge-v1/README.md` and `docs/features/README.md` that `forge build`, `accept`, `report`, `deploy`, `undeploy`, `runs`, `logs`, `approvals`, `approve` and `reject` are available. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Hot spots only, plus one new adapter file pair `internal/services/acceptance_human_label_source{,_test}.go`. S48 §8 and S49 §8 assign the adapter to this wiring spec; it holds a filter rule, and `internal/app` must not hold logic (AGENTS.md §3), so it lives in `services`. No wave-7 spec owns that name. | S48 §8; S49 §8 (D15); AGENTS.md §3; 08-workflow.md D19 note |
| D02 | Construction follows S11 D10: new repositories in `repositorySet`, one `addWaveSixServices` call after S45's `addWaveFiveServices`, helpers ≤ 40 lines, failures wrapped in `ErrBuildingApplication`. | S11 §4.1, D05, D10; S36 §4.1; S45 §4.1 |
| D03 | Every secret scanner argument is S20's single `application.SecretScanner`, not a new `services.NewSecretScanner()`. | S28 §8 ("the App's one scanner is used", D02) |
| D04 | Two report repositories: the Forge-store one (S21) and a project-store one (S50). | S50 §8; S21 §8 |
| D05 | A bad `FORGE_DEPLOYER` (or another deploy setting) does not stop start-up: `forge version` and every non-deploy command keep working (S20 D03 pattern). Because `DeploySettings` needs the resolved values (executable, run timeout) for every run command, the stand-in replaces the whole `DeployService`, not only the `Deployer`: `unavailableDeployService{reason error}` in `app.go` returns `reason` (S51's `ErrInvalidInput` naming the variable, exit 2) from all four methods, so `deploy`, `undeploy`, `runs start`, `approve` and `reject` fail closed before any scheduler or node call. `approvals`, `runs` and `logs` need no deploy setting and stay real. | S51 R37, §4 `DeployConfig`, `DeployService`; S20 D03–D04; CROSS-SPEC (wiring writer S36/S45/S53) |
| D06 | The S46/S39 seam matches: S46 R06 calls `TestGenerationService.GenerateNodeTests(spec, projectFileStore)`, which is exactly S39 §4 `GenerateNodeTests(spec *models.WorkflowSpec, out storage.FileStore) ([]string, error)`; S45 built the service with S39's real constructor. | S46 R06; S39 §4 (lines 68–71); S45 §4.1 |
| D07 | `forge verify` arrives with S61, but `forge simulate` needs `verify` passed (S03 pipeline order: build → verify → simulate; S44 R30). The simulate, accept and deploy rows therefore seed the verify phase through `PhaseService` in Go (start `verify`, record `verify_thresholds` approved by `verifier`, complete `verify`), the same production-code seeding S45 D09 uses. S61 replaces it with the real `forge verify` in its own rows. | S03 §4 `PipelinePhases`; S44 R30; S51 R03; S45 D09 |
| D08 | Builder entries match S46 §4.5's first prompt line `Write the body of workflow node "<id>" (kind <kind>).` and answer the `node_body` shape (`node_id`, `body_ts`, `prompt_md`, `notes`). Each has `max_uses` 1, so a rerun that called the builder would fail with exit 9 (R07). | S46 §4.5, node_body schema; S07 R06–R08 |
| D09 | Bodies and fixtures are written for the S05 x-posting fixture only: each body returns a value that satisfies its node's output schema and every `verify` assert of that node; `tests/fixtures/llm_responses.json` holds 20 recorded responses for the draft node; read connectors get one fixture each in S27's fixture format, giving one calendar item. Seven consecutive days always hold five weekdays, so the cron `3 posts per weekday` gives 15 posts for any 7-day window. | S44 §1 (PRD §12 check), T10; S35 R31, E32; S27 §4 (fixture format); S05 §4.6 |
| D10 | The S48/S49/S44 "three readers of S35 files" flag is a review item, not wiring; this spec keeps the services as written and lists it in §8. | REFINEMENTS S48, S49 |

## 4. Contracts
### 4.1 `internal/app/app.go` (changes on top of S45 §4.1)
```go
type App struct {
    // … every S11, S20, S28, S36 and S45 field …
    BuildService         services.BuildService         // S46
    TraceabilityService  services.TraceabilityService  // S47, for S54 via S61
    HolisticJudgeService services.HolisticJudgeService // S48, for S54 via S61
    AcceptanceService    services.AcceptanceService    // S49
    ReportRenderService  services.ReportRenderService  // S50, S54 may call RenderHTML
    ApprovalService      services.ApprovalService      // S51
    RunQueryService      services.RunQueryService      // S51
    DeployService        services.DeployService        // S51
    SpecDiffService      services.SpecDiffService      // S52, for S54, S56, S63
}

// repositorySet gains eight fields; newRepositorySet fills them.
//     traceabilityRepository  repositories.TraceabilityRepository  // NewTraceabilityRepository(forgeFileStore)
//     holisticJudgeRepository repositories.HolisticJudgeRepository // NewHolisticJudgeRepository(forgeFileStore)
//     acceptanceRepository    repositories.AcceptanceRepository    // NewAcceptanceRepository(forgeFileStore)
//     forgeReportRepository   repositories.ReportRepository        // NewReportRepository(forgeFileStore)
//     projectReportRepository repositories.ReportRepository        // NewReportRepository(projectFileStore)
//     deploymentRepository    repositories.DeploymentRepository    // NewDeploymentRepository(forgeFileStore)
//     runRepository           repositories.RunRepository           // NewRunRepository(forgeFileStore)
//     approvalRepository      repositories.ApprovalRepository      // NewApprovalRepository(forgeFileStore)

```
Call added to `NewAppWithDependencies`, right after S45's `addWaveFiveServices` call:
```go
    err = addWaveSixServices(application, builtRepositories, forgeFileStore)
    if err != nil {
        return nil, err
    }
```
```go
// addWaveSixServices builds the wave 6 services (S46–S52). Build needs S45's test services.
func addWaveSixServices(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) error {
    projectDirectory := application.AbsoluteProjectDirectory // S28 D11, set in addUsePolicyService
    addBuildService(application, projectDirectory)
    addVerificationHelpers(application, builtRepositories)
    addAcceptanceAndReport(application, builtRepositories, forgeFileStore)
    return addDeployServices(application, builtRepositories, forgeFileStore, projectDirectory)
}

// addBuildService builds the node-by-node build orchestrator (S46).
func addBuildService(application *App, projectDirectory string) {
    application.BuildService = services.NewBuildService(services.BuildDependencies{
        PhaseService: application.PhaseService, SpecService: application.SpecService,
        IntentService: application.IntentService, ProfileService: application.ProfileService,
        CompileService: application.CompileService, TestGenerationService: application.TestGenerationService,
        L1RunnerService: application.L1RunnerService, CoreAdapter: application.CoreAdapter,
        EventSink: application.EventLogService, ProjectFileStore: application.ProjectFileStore,
    }, services.BuildSettings{ProjectDirectory: projectDirectory, RandomSource: rand.Reader},
        application.Logger, time.Now)
}

// addVerificationHelpers builds traceability (S47), the holistic judge (S48) and spec diff (S52).
func addVerificationHelpers(application *App, builtRepositories repositorySet) {
    application.TraceabilityService = services.NewTraceabilityService(application.IntentService,
        application.SpecService, builtRepositories.researchRepository, builtRepositories.traceabilityRepository,
        application.Logger)
    humanLabelSource := services.NewAcceptanceHumanLabelSource(builtRepositories.acceptanceRepository)
    application.HolisticJudgeService = services.NewHolisticJudgeService(application.IntentService,
        builtRepositories.researchRepository, builtRepositories.simulationRepository, // S45; embeds S44's SimulationOutputReader
        builtRepositories.holisticJudgeRepository, humanLabelSource,
        application.JudgeAdapter, application.Logger, time.Now)
    application.SpecDiffService = services.NewSpecDiffService()
}

// addAcceptanceAndReport builds acceptance sampling (S49) and the HTML report (S50).
func addAcceptanceAndReport(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) {
    application.AcceptanceService = services.NewAcceptanceService(application.PhaseService,
        builtRepositories.forgeReportRepository, builtRepositories.simulationRepository, // S45 (S44 reader)
        builtRepositories.acceptanceRepository,
        application.SecretScanner, application.Logger, time.Now)
    application.ReportRenderService = services.NewReportRenderService(builtRepositories.forgeReportRepository,
        builtRepositories.projectReportRepository, forgeFileStore, application.ProjectFileStore,
        application.SecretScanner, application.Logger)
}
```
`forgeFileStore` is the parameter of `NewAppWithDependencies`, passed down because `App` keeps only the project store. The deploy helper:
```go
// addDeployServices builds approvals, run queries and the deploy service (S51).
func addDeployServices(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore,
    projectDirectory string) error {
    forgeDirectory, err := absoluteForgeDirectory(application.Config) // S45
    if err != nil {
        return err
    }
    application.ApprovalService = services.NewApprovalService(builtRepositories.approvalRepository,
        application.SecretScanner, application.Logger, time.Now)
    application.RunQueryService = services.NewRunQueryService(builtRepositories.runRepository,
        application.SecretScanner, application.Logger)
    deployConfig, err := config.LoadDeployConfig()
    if err != nil {
        application.DeployService = unavailableDeployService{reason: err} // D05: fail on first use, not at start-up
        return nil
    }
    application.DeployService = services.NewDeployService(services.DeployDependencies{
        PhaseService: application.PhaseService, IntentService: application.IntentService,
        SpecService: application.SpecService, ApprovalService: application.ApprovalService,
        DeploymentRepository: builtRepositories.deploymentRepository, RunRepository: builtRepositories.runRepository,
        Deployer: newDeployer(deployConfig, application.ProcessRunner, forgeFileStore, forgeDirectory),
        NodeRunner: application.NodeRunner, ProcessRunner: application.ProcessRunner,
        RunLock: adapters.NewFileRunLock(filepath.Join(forgeDirectory, "deploy", "run.lock")),
        ProjectFileStore: application.ProjectFileStore, SecretScanner: application.SecretScanner,
        Logger: application.Logger, CurrentTime: time.Now, RandomSource: rand.Reader,
    }, newDeploySettings(deployConfig, application.NodeConfig, forgeDirectory, projectDirectory))
    return nil
}

// newDeployer picks the scheduler adapter that FORGE_DEPLOYER resolved to (S51 R37).
func newDeployer(deployConfig config.DeployConfig, processRunner adapters.ProcessRunner,
    forgeFileStore storage.FileStore, forgeDirectory string) adapters.Deployer {
    if deployConfig.Deployer == config.DeployerFake {
        return adapters.NewFakeDeployer(forgeFileStore)
    }
    if deployConfig.Deployer == config.DeployerLaunchd {
        return adapters.NewLaunchdDeployer(deployConfig.LaunchctlCommand, processRunner,
            deployConfig.LaunchAgentsDirectory, deployConfig.UserID)
    }
    return adapters.NewCrontabDeployer(deployConfig.CrontabCommand, processRunner,
        filepath.Join(forgeDirectory, "deploy", "crontab.backup")) // S51 §4: absolute backup path
}

// newDeploySettings copies the resolved settings into S51's DeploySettings.
func newDeploySettings(deployConfig config.DeployConfig, nodeConfig config.NodeConfig,
    forgeDirectory string, projectDirectory string) services.DeploySettings {
    return services.DeploySettings{ForgeDirectory: forgeDirectory, ProjectDirectory: projectDirectory,
        ForgeExecutable: deployConfig.ForgeExecutable, NodeCommand: nodeConfig.Command,
        RunTimeout: deployConfig.RunTimeout, MachineZone: time.Local, BaseEnvironment: os.Environ()}
}

// unavailableDeployService stands in for a deploy service whose settings are wrong; every call returns that error (D05).
type unavailableDeployService struct {
    reason error
}

func (service unavailableDeployService) Deploy(ctx context.Context, target string) (*models.Deployment, error) {
    return nil, service.reason
}
func (service unavailableDeployService) Undeploy(ctx context.Context) (*models.Deployment, error) {
    return nil, service.reason
}
func (service unavailableDeployService) StartRun(ctx context.Context, scheduled bool) (models.RunOutcome, error) {
    return models.RunOutcome{}, service.reason
}
func (service unavailableDeployService) DecideRun(ctx context.Context,
    decision models.ApprovalDecision) (models.RunOutcome, error) {
    return models.RunOutcome{}, service.reason
}
```
`rand` is `crypto/rand`. `config.DeployerFake` / `config.DeployerLaunchd` are the names S51 must export for the resolved
values `fake` / `launchd` (S51 §4 `DeployConfig.Deployer` is a plain string today; cross-spec item in `.work/S53/review.md`);
if S51's merged code names them differently, use its constants (never bare strings). Argument lists
come from S46–S52 §4; if a merged return list differs, follow it and wrap errors the same way.

### 4.2 `internal/cli/root_command.go`
```go
    rootCommand.AddCommand(
        // … every command of S02, waves 1–3, S36 and S45 …
        newBuildCommand(application.BuildService),
        newAcceptCommand(application.AcceptanceService),
        newReportCommand(application.ReportRenderService),
        newDeployCommand(application.DeployService),
        newUndeployCommand(application.DeployService),
        newRunsCommand(application.RunQueryService, application.DeployService), // adds "start" (S51)
        newLogsCommand(application.RunQueryService),
        newApprovalsCommand(application.ApprovalService),
        newApproveCommand(application.DeployService),
        newRejectCommand(application.DeployService),
    )
```
| command | args | flags | exit codes |
|---|---|---|---|
| `forge build` | none | S46 §4 | S46 §4 (0, 1, 2, 3, 5, 6, 9, 10) |
| `forge accept` | none | `--run <id>`, `--answers <file>` | 0, 1, 2, 3, 6, 7, 10 |
| `forge report` | none | S50 §4 | 0, 1, 3 |
| `forge deploy` · `undeploy` · `runs` · `runs start` · `logs` · `approvals` · `approve` · `reject` | S51 §4.8 | S51 §4.8 | S51 §4.8, including 9 `ErrRunSecretMissing` (`run_secret_missing`) when `runs start` or `approve` would start node without a required secret (S51 R39); 2 from the D05 stand-in on a bad deploy setting |

### 4.3 Label source (`internal/services/acceptance_human_label_source.go`)
```go
// acceptanceHumanLabelSource gives the holistic judge (S48) the user's labels from forge accept (S49).
type acceptanceHumanLabelSource struct { acceptanceRepository repositories.AcceptanceRepository }

// NewAcceptanceHumanLabelSource returns a HumanLabelSource that reads S49's labels.jsonl.
func NewAcceptanceHumanLabelSource(acceptanceRepository repositories.AcceptanceRepository) HumanLabelSource

// FindHumanLabels returns the labels of runID's newest session, in file order (R02, R03).
func (source *acceptanceHumanLabelSource) FindHumanLabels(simulationRunID string) ([]HumanLabel, error)
```
Example: labels for `run-A` sessions 1, 1, 2 and `run-B` session 1 → `FindHumanLabels("run-A")` returns only the session-2 label.

### 4.4 e2e harness (`tests/e2e/wave_06_e2e_test.go`, `//go:build e2e`)
Reuse S11's `forgeEnvironment`, `runForgeWithEnvironment`, `writeForgeFile`, `readForgeFile`, and S45's
`seedSignedXPostingProject`, `writeWaveFiveScript`, `buildDesignScript` and answer files (same package).
```go
// buildWaveSixScript returns buildDesignScript(t, false) with one builder entry per body node of the
// x-posting spec appended to "core" (decode, append, encode).
func buildWaveSixScript(t *testing.T) string
// prepareBuiltXPostingProject seeds the project, runs gaps, gaps decide (adopt), design (pick b) and build with the
// real binary, writes the D09 fixtures, and returns the environment it used. It skips without Node ≥ 22.18.
func prepareBuiltXPostingProject(t *testing.T, dir string) []string
// seedVerifyPassed passes the verify phase through PhaseService on <dir>/.forge (D07).
func seedVerifyPassed(t *testing.T, dir string)
```
Builder entry (one per node whose kind has a body, `NodeKindHasBody`):
```json
{ "profile": "builder", "prompt_contains": "Write the body of workflow node \"draft\" (kind llm).", "max_uses": 1,
  "result": { "session_id": "sess-build-draft", "final_text": "body written",
    "structured_output": { "node_id": "draft", "body_ts": "<D09 body>", "prompt_md": "<prompt text>", "notes": "e2e fixture" },
    "stop_reason": "completed", "num_turns": 1,
    "usage": { "model": "", "input_tokens": 500, "output_tokens": 200, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.004 } } }
```
Answer file `acceptAllAnswers`: `acceptance.S01.verdict` … `acceptance.S07.verdict` = `pass`, each `acceptance.Sxx.reason` =
`looks right`, `acceptance.decision` = `yes`. `rejectAnswers`: the same with `acceptance.decision` = `no`.
Fake crontab (`<tmp>/fake-crontab`, 0755): with `-l` it prints `<tmp>/crontab.txt` (exit 1 with
`no crontab for user` when absent); with `-` it copies stdin to `<tmp>/crontab.txt`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/services/acceptance_human_label_source.go` | new | service adapter | §4.3 | `internal/services/project_service.go` (shape) |
| 2 | `internal/services/acceptance_human_label_source_test.go` | new | test | T01–T02 | `internal/services/project_service_test.go` |
| 3 | `internal/app/app.go` | changed | wiring | nine `App` fields, eight `repositorySet` fields, `addWaveSixServices` and helpers (§4.1) | S45 §4.1 |
| 4 | `internal/cli/root_command.go` | changed | command wiring | ten commands (§4.2) | itself |
| 5 | `internal/cli/cli_test.go` | changed | test | T03–T05 | S45 T01–T03 |
| 6 | `tests/e2e/wave_06_e2e_test.go` | new | e2e | §4.4, T07–T16 | `tests/e2e/wave_05_e2e_test.go` |
| 7 | `docs/features/002-forge-v1/README.md`, `docs/features/README.md` | changed | docs | R17 | their status lines |
| 8 | `docs/features/002-forge-v1/built/S53-wire-wave-6.md` | new | docs | what was wired | other `built/` notes |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | no label for the run | `FindHumanLabels` returns `[]HumanLabel{}` (not nil); S48 then judges without agreement |
| E02 | labels file corrupt | `*AcceptanceDecodeError` returned unchanged (R03) |
| E03 | `FORGE_DEPLOYER=bogus` | start-up succeeds and `forge version` exits 0; `forge deploy` (and `undeploy`, `runs start`, `approve`, `reject`) exit 2 naming `FORGE_DEPLOYER`; `forge approvals` still works (D05) |
| E04 | Node ≥ 22.18 missing | R16 rows skip; the report lists them NOT RUN |
| E05 | a builder prompt the script does not match | exit 9 `scripted_call_unmatched`; fix the script |
| E06 | a body does not satisfy its node's tests | `forge build` fails (S46: no retry on L1 failure); fix the D09 body, never the expected exit |
| E07 | second `forge build` calls the builder | the spent `max_uses` 1 entry makes it exit 9, so R07 fails loudly |
| E08 | simulate before verify passed | exit 5 (`ErrPhaseOutOfOrder`); D07 seeding prevents it in R09–R15 |
| E09 | fake crontab `-l` with no file | prints `no crontab for user`, exit 1; S51's crontab deployer treats that as an empty table |
| E10 | the fake deployer | installs nothing on the machine; T16 is safe on CI |

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R02 | unit | TestFindHumanLabelsReturnsOnlyTheNewestSessionOfTheRun | `internal/services/acceptance_human_label_source_test.go` | table: §4.3 example; no labels → empty non-nil; other run only → empty; file order kept |
| T02 | R03 | unit | TestFindHumanLabelsReturnsRepositoryErrorUnchanged | `internal/services/acceptance_human_label_source_test.go` | fake repository error → same error (`errors.Is`), nil labels |
| T03 | R01, R05 | unit | TestNewAppWithDependenciesBuildsWaveSixServices | `internal/cli/cli_test.go` | `t.Setenv("FORGE_DEPLOYER", "fake")`: no error; nine fields non-nil |
| T04 | R04 | command | TestRootCommandRegistersWaveSixCommands | `internal/cli/cli_test.go` | `Find` resolves the ten commands and `runs start` |
| T05 | R05 | unit | TestNewAppWithABadDeployerUsesAStandInDeployService | `internal/cli/cli_test.go` | `FORGE_DEPLOYER=bogus` → `NewAppWithDependencies` returns no error; `ApprovalService`, `RunQueryService` non-nil; each of the four `DeployService` methods returns `*apperrors.ErrInvalidInput` naming `FORGE_DEPLOYER` (exit 2); `version` through the root command exits 0 |
| T06 | R16 | review | Node-dependent rows skip with the exact reason | `tests/e2e/wave_06_e2e_test.go` | every row of R16 calls the one skip helper |
| T07 | R08 | e2e | TestBuildRefusesNarrowedWriteAllowlist | `tests/e2e/wave_06_e2e_test.go` | seeded, gaps, decide, design (pick b); write `.forge/profiles/builder.yaml` = the embedded builder profile without `prompts/**`; `forge build` → exit 2; no `src/`, no `prompts/` (S46 T28) |
| T08 | R06 | e2e | TestBuildWithScriptedBuilderWritesBodiesAndApprovesGate | `tests/e2e/wave_06_e2e_test.go` | `prepareBuiltXPostingProject`: build exit 0; each written `src/nodes/<id>/body.ts` first line = S46 marker; status `build_compiled` approved (S46 T26) |
| T09 | R07 | e2e | TestBuildRerunReusesBodies | `tests/e2e/wave_06_e2e_test.go` | after T08 steps, `forge build` again → exit 0; stdout marks every body node `reused` (S46 T27) |
| T10 | R09 | e2e | TestSimulateCompiledXPostingWeekShowsFifteenWeekdayPosts | `tests/e2e/wave_06_e2e_test.go` | prepared + `seedVerifyPassed`; `forge simulate --window 7d --seed 42` → exit 0; four files; 15 `it would call` lines; `0 on weekends`; ledger 15 lines with mode `simulate` (S44 T32, S35 T39, S27 T50) |
| T11 | R10 | e2e | TestSimulateWithFaultsKeepsLedgerFreeOfDuplicates | `tests/e2e/wave_06_e2e_test.go` | as T10 with `--faults`: plan file exists; `no_duplicate_effects` passed; `failures_notified` printed; transcript has `process_killed` (S44 T33, S35 T40) |
| T12 | R11 | e2e | TestAcceptAfterSimulationApprovesTheGate | `tests/e2e/wave_06_e2e_test.go` | after T10: run id from stdout; `forge accept --run <id> --answers acceptAllAnswers` → exit 0; `labels.jsonl` has one line per sample; status `simulation_accepted` approved (S49 T36) |
| T13 | R12 | e2e | TestAcceptRejectedBlocksTheSimulatePhase | `tests/e2e/wave_06_e2e_test.go` | `rejectAnswers` → exit 7; labels saved; phase `simulate` `blocked` (S49 T37) |
| T14 | R13 | e2e | TestReportWritesAnHTMLPageForTheLatestReport | `tests/e2e/wave_06_e2e_test.go` | `forge init`; `writeForgeFile("reports/verify-2026-11-28T09-00.json", testutil.PRDVerifyReportExampleJSON)`; `forge report` → exit 0; `.html` starts `<!DOCTYPE html>`; fresh dir → exit 3, stderr has `reports` (S50 T27–T28) |
| T15 | R14 | e2e | TestDeployWithCrontabInstallsOneForgeBlock | `tests/e2e/wave_06_e2e_test.go` | after T12; `FORGE_DEPLOYER=crontab`, `FORGE_CRONTAB_COMMAND=<tmp>/fake-crontab`; deploy exit 0, one block; undeploy exit 0; deploy again → one block (S51 T48) |
| T16 | R15 | e2e | TestFakeDeployRunWaitsForApprovalThenSucceeds | `tests/e2e/wave_06_e2e_test.go` | after T12; `FORGE_DEPLOYER=fake`; `forge deploy`; `forge runs start` → `waiting_approval`; `forge approvals` lists it; `forge approve <id>` → `run succeeded`; `forge runs` and `forge logs <id>` show `succeeded` (S51 T49) |
| T17 | R17 | review | README and index list wave-6 commands | `docs/features/002-forge-v1/README.md`, `docs/features/README.md` | `grep -n "forge build"` and `grep -n "forge deploy"` match |

## 8. Out of scope
- Any change to wave-6 source files; `forge verify` and its rows S47 T20, S48 T22 and S18 T25 second half (S61).
- Review items, not wiring: the three readers of S35 files (S44, S48, S49); S49's label → eval case mapping; S51's
  crontab backup mode 0644, stale-lock race and secrets for scheduled runs; S39 fixture stubs with `"inputs": null`
  (if T08 shows a generated test failing on them, record a blocker for S39/S46 rather than editing their files).
- **For S61 (wire-wave-7):** pass `application.TraceabilityService`, `application.HolisticJudgeService`,
  `application.SpecDiffService`, `application.L1RunnerService`, `application.EdgeTestService`,
  `application.SimulationService`, `application.LLMEvalService` and `application.TrajectoryEvalService` to S54's
  verify service; replace D07's seeding with a real `forge verify` in the new rows; reuse `prepareBuiltXPostingProject`.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | May S53 add `internal/services/acceptance_human_label_source{,_test}.go`, which is outside the usual wire Owns? | Yes (D01): S48 §8 and S49 §8 give the adapter to this spec, and `app.go` must hold no logic. The orchestrator records the Owns extension. |
| Q02 | Should a bad deploy setting use a stand-in like the core (S20 D03) instead of failing start-up? | Resolved by review: yes (D05), a stand-in `DeployService` that errors on first use; `forge version` keeps working. |
| Q03 | Is seeding the verify phase in Go acceptable before S61? | Yes (D07), through production `PhaseService` only; S61 adds the real-binary path. |

## 10. Verification
```bash
gofmt -l internal/ tests/ && go vet ./... && go build ./...
go test ./internal/services/ -run HumanLabels
go test ./internal/cli/... -run 'WaveSix|BadDeployer'
go test -tags e2e ./tests/e2e/ -run 'Build|Simulate|Accept|Report|Deploy' -v
make test-runtime
make verify
```
Rows of R16 are NOT RUN when Node ≥ 22.18 is missing; the report must say so.
