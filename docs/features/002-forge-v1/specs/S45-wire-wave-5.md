# S45 · Wire wave 5 (gaps, design, diff, simulate, and the verification layer services)

- **Feature:** 002-forge-v1 · **Tier:** light · **Wave:** 6 · **Depends on:** S11, S20, S28, S36, S37, S38, S39, S40, S41, S42, S43, S44
- **Requirements covered:** REQ-X03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Wave 5 built `forge gaps` (S37), `forge design` and `forge diff` (S38), `forge simulate` (S44) and five services with no
command yet: node test generation (S39), LLM node evals (S40), agent trajectory evals (S41), the L1 test runner (S42) and L2
edge tests (S43). None of them is reachable: only wire specs may edit `app.go` and `root_command.go`
(05-architecture.md §3.2, ADR 0006). S36 left the factory with the wave-4 services plus one shared `NodeRunner`
(S36 §4.1). S42 and S43 must share one `NodeTestFileRunner` (REFINEMENTS S43). S28 already widened `make test-runtime`
to every `*.test.ts` under `internal/assets/typescript` (S28 R06), so the edge harness self-tests run without a Makefile change.

Wave-5 specs handed these real-binary rows here: S37 T35–T36, S38 T47–T49 (with S32 T12), S42 T26, S43 T23, S44
T32–T34, S40 T29, S41 T17, S27 T50 and S35 T39–T40. Some of them cannot run yet, because `forge build` (S46) and
`forge verify` (S54) do not exist; §8 says where each one goes.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `NewAppWithDependencies` runs THE SYSTEM SHALL build, once each, `GapService`, `DesignService`, `TestGenerationService`, `LLMEvalService`, `TrajectoryEvalService`, `L1RunnerService`, `EdgeTestService` and `SimulationService` with the dependencies of §4.1, and keep each on `App` under that name. |
| R02 | THE SYSTEM SHALL build exactly one `*services.NodeTestFileRunner` from `App.NodeRunner` and pass that same value to `NewL1RunnerService` and, as its `EdgeTestFileRunner`, to `NewEdgeTestService`. |
| R03 | WHEN `NewRootCommand` runs THE SYSTEM SHALL register `newGapsCommand(application.GapService)`, `newDesignCommand(application.DesignService)`, `newDiffCommand(application.DesignService)` and `newSimulateCommand(application.SimulationService)`, so that `forge gaps decide` and `forge design pick` resolve as their sub-commands. |
| R04 | IF a wave-5 constructor returns an error, or the absolute Forge directory cannot be computed, THEN `NewAppWithDependencies` SHALL return `apperrors.ErrBuildingApplication` (exit 1) naming the part and keeping the cause, and build no `App`. |
| R05 | WHEN `forge gaps` runs on a project whose intake has passed and whose `claims.jsonl` holds verified claim `C7`, with the scripted researcher of §4.3 THE SYSTEM SHALL exit 0 and write `.forge/research/reference.json`, `gaps.json` and `brief.md`; WHEN `forge gaps decide --answers <file>` then adopts the must gap and defers the should gap THE SYSTEM SHALL exit 0, print `Gaps decided: adopted 1 · rejected 0 (0 override) · deferred 1. Research passed (gate gaps_acknowledged approved).`, and `forge status --json` SHALL show research `passed`. |
| R06 | WHEN the answers reject the must gap `G1` with `G1_override` = `no` THE SYSTEM SHALL exit 7 and `audit.jsonl` SHALL hold a `gaps_acknowledged` gate line with decision `rejected`; WHEN `forge gaps decide` runs again with `G1_override` = `yes` THE SYSTEM SHALL exit 0 and `audit.jsonl` SHALL hold a `gap_override` line. |
| R07 | WHEN `forge design --answers <file>` runs after research passed, with the scripted architect and scripted judge of §4.3 and the answer `design.pick_variant` = `b`, THE SYSTEM SHALL exit 0, write the 15 files `variants/{a,b,c}/{spec.yaml,score.json,review.json,lint.json,variant.json}`, make `.forge/spec.yaml` byte-equal to `variants/b/spec.yaml`, write each `review.json` with `"tag": "spec_review"`, and `forge status --json` SHALL list gate `variant_picked` approved. |
| R08 | WHEN `forge diff a b` runs after R07 THE SYSTEM SHALL exit 0 and print a comparison that has a `score` row. |
| R09 | WHEN `forge design --no-pick --answers <file>` has saved a variant `c` whose spec fails lint THEN `forge design pick c` SHALL exit 6 and `.forge/spec.yaml` SHALL NOT exist. |
| R10 | WHEN `forge simulate` runs on a project whose build and verify phases have not passed THE SYSTEM SHALL exit 5 and SHALL NOT create `.forge/sim/`. |
| R11 | WHEN Node ≥ 22.18 is on `PATH` and the wired `App` compiles the x-posting spec THEN `App.L1RunnerService.RunNodeTests(ctx, nil)` SHALL return one node result per spec node with no `pass` status (no test files exist yet), and `App.EdgeTestService.RunEdgeTests(ctx)` SHALL return one edge result per data edge and write files under `tests/edges/`. WHEN Node ≥ 22.18 is missing these checks SHALL be skipped with the reason `node >= 22.18 not available`. |
| R12 | WHEN wave 5 is wired THE SYSTEM SHALL record in `docs/features/002-forge-v1/README.md` and `docs/features/README.md` that `forge gaps`, `forge design`, `forge diff` and `forge simulate` are available. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Only hot spots change: `app.go`, `root_command.go`, `cli_test.go`, the new `wave_05_e2e_test.go` and the two README files. The Makefile is not touched (S28 R06 covers the edge harness). | 08-workflow.md row S45 and the D19 note; S28 §8 |
| D02 | Construction follows S11 D10: three new `repositorySet` fields and one `addWaveFiveServices` call after S36's `addWaveFourServices`; its helpers are each ≤ 40 lines. Errors are `ErrBuildingApplication` with a part name (S11 D05). | S11 §4.1, D05, D10; S36 §4.1 |
| D03 | One `NodeTestFileRunner` for S42 and S43, built from `App.NodeRunner`; it satisfies S43's `EdgeTestFileRunner`. S44 and S40 use `App.NodeRunner` itself. No second Node runner exists. | S42 §8; S43 §8; S36 §4.1 (`NodeRunner`) |
| D04 | Absolute directories: `ProjectDirectory` = `App.AbsoluteProjectDirectory` (S28 D11, already `filepath.Abs(Config.ProjectDirectory)`), `ForgeDirectory` = `filepath.Abs(Config.ForgeDirectory)`. S44 refuses a Forge directory that is not `<project>/.forge` (S44 R03), so a user with a different `FORGE_DIR` gets exit 2 from `forge simulate` only, not at start-up. | S44 R03; S40 `LLMEvalSettings` ("Both directories are absolute"); S38 `WorkingDirectory` ("absolute project folder") |
| D05 | `RandomSource` for S38 and S44 is `crypto/rand.Reader`; `GoldenCaseModel` for S40 is the core's builder model. | S38 §8; S44 §8; S40 Q04 |
| D06 | S41 gets `services.NewNoTrajectorySource()`, so agent nodes are `unknown` until S54 supplies a real source. | S41 §8; REFINEMENTS S41 |
| D07 | The services with no command (S39–S43) are kept on `App` for S46 and S54. Their real-binary rows wait for those commands (§8). S42 T26 and S43 T23 ask for "the wired service", so this spec proves them in e2e-tagged Go tests that build the real `App` with `app.NewApp` and real Node (R11). | S42 T26; S43 T23; S46 §8; S54 |
| D08 | `forge simulate` calls `SimulatePhase`, which starts the `simulate` phase first, so it needs `verify` passed, which comes after `build` (S44 R30; S03 `PipelinePhases`). Stub node bodies throw `not_built` (S34 §4.6). So the success scenarios (S44 T32–T33, S27 T50, S35 T39–T40) need `forge build` (S46, wired by S53); only the "not built" refusal runs here. | S44 R30, R34; S34 §4.6; S03 §4.2 (order guard) |
| D09 | e2e set-up that no wave-5 command can produce (a signed x-posting intent with intake passed, verified claims) is written by the test through production code: S04 `IntentRepository.SaveIntent` with a signature hashed by `IntentService.IntentHash`, S06 `ResearchRepository` for claims, and S03 `PhaseService` calls (start intake, record `intent_signed` approved by user, complete intake), all on a `storage.NewLocalFileStore(<dir>/.forge)`. Every later step runs the real binary. | S23 R20 (x-posting spec, intent and claims pass every lint rule); S03 §4.2; S04 §4 |
| D10 | Claim recency is checked against the real clock in e2e, so the seeding helper sets every source date of the fixture claims to the current UTC day before saving. | S23 §4 (claim age = newest source date); S31 (recency) |
| D11 | Variant proposals are built in Go from `x_posting_valid.yaml`: the spec is loaded with S05 `SpecRepository.FindSpec` and put in the proposal's `spec` field with `json.Marshal`. Variant `c` is the same spec with the `idempotency_key` of its `external_write` node removed, which S23's external-write rule rejects. | S38 T49 ("script makes c miss an idempotency key"); S38 §4 `VariantProposal`; S23 R20 |
| D12 | The `StartPhase(design)` re-run flag of S38 is resolved by S03 §4.2: `StartPhase` from `running` resumes and from `blocked` restarts, so a second `forge design` works. T12 runs design with `--no-pick` and then `pick`. | S03 §4.2 rows 1–2; REFINEMENTS S38 flag |

## 4. Contracts
### 4.1 `internal/app/app.go` (changes on top of S36 §4.1)
Same pattern as S11 D10 / S28 / S36: new repositories go into `repositorySet`, services are added by
`addXxx(application, builtRepositories)` helpers, failures are `apperrors.NewErrBuildingApplication(part, err)` (exit 1).
```go
type App struct {
    // … every S11, S20, S28 and S36 field …
    GapService            services.GapService            // S37
    DesignService         services.DesignService         // S38
    TestGenerationService services.TestGenerationService // S39, for S46
    LLMEvalService        services.LLMEvalService        // S40, for S46, S54
    TrajectoryEvalService services.TrajectoryEvalService // S41, for S54
    L1RunnerService       services.L1RunnerService       // S42, for S46, S54
    EdgeTestService       services.EdgeTestService       // S43, for S54
    SimulationService     services.SimulationService     // S44
}

// repositorySet gains three fields; newRepositorySet fills them.
//     variantRepository    repositories.VariantRepository    // repositories.NewVariantRepository(forgeFileStore)
//     evalRepository       repositories.EvalRepository       // repositories.NewEvalRepository(projectFileStore, forgeFileStore)
//     simulationRepository repositories.SimulationRepository // repositories.NewSimulationRepository(forgeFileStore, projectFileStore)

const nodeTestTemplatesPart = "node test templates"
```
Call added to `NewAppWithDependencies`, right after S36's `addWaveFourServices` call:
```go
    err = addWaveFiveServices(application, builtRepositories)
    if err != nil {
        return nil, err
    }
```
```go
// addWaveFiveServices builds the wave 5 services (S37–S44). It needs S36's NodeRunner, SpecReviewService
// and DesignScoringService, so it runs after addWaveFourServices.
func addWaveFiveServices(application *App, builtRepositories repositorySet) error {
    projectDirectory := application.AbsoluteProjectDirectory // S28 D11: already absolute
    forgeDirectory, err := absoluteForgeDirectory(application.Config)
    if err != nil {
        return err
    }
    addGapAndDesignServices(application, builtRepositories, projectDirectory)
    err = addNodeTestServices(application)
    if err != nil {
        return err
    }
    addEvalServices(application, builtRepositories, projectDirectory, forgeDirectory)
    addSimulationService(application, builtRepositories, projectDirectory, forgeDirectory)
    return nil
}

// absoluteForgeDirectory returns FORGE_DIR made absolute (S40 and S44 need absolute folders).
func absoluteForgeDirectory(appConfig config.Config) (string, error) {
    forgeDirectory, err := filepath.Abs(appConfig.ForgeDirectory)
    if err != nil {
        return "", apperrors.NewErrBuildingApplication(config.ForgeDirectoryEnvName, err)
    }
    return forgeDirectory, nil
}

// builderModelName returns FORGE_BUILDER_MODEL, or the default with bad core settings (like S28's helperModelName).
func builderModelName() string {
    coreConfig, err := config.LoadCoreConfig()
    if err != nil {
        return config.DefaultBuilderModel
    }
    return coreConfig.BuilderModel
}

// addGapAndDesignServices builds gap analysis (S37) and design variants (S38).
func addGapAndDesignServices(application *App, builtRepositories repositorySet, projectDirectory string) {
    application.GapService = services.NewGapService(services.GapDependencies{
        PhaseService: application.PhaseService, IntentService: application.IntentService,
        ResearchRepository: builtRepositories.researchRepository, ProfileService: application.ProfileService,
        CoreAdapter: application.CoreAdapter, EventSink: application.EventLogService,
    }, services.GapSettings{WorkingDirectory: projectDirectory}, application.Logger, time.Now)
    application.DesignService = services.NewDesignService(services.DesignServiceDependencies{
        PhaseService: application.PhaseService, IntentService: application.IntentService,
        ResearchRepository: builtRepositories.researchRepository, SpecService: application.SpecService,
        SpecRepository: builtRepositories.specRepository, VariantRepository: builtRepositories.variantRepository,
        ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
        EventSink: application.EventLogService, SpecLintService: application.SpecLintService,
        LintRules: newLintRules(application.CostService, application.SecretScanner), // S28; same rules, same order
        SpecReviewService: application.SpecReviewService, CostService: application.CostService,
        DesignScoringService: application.DesignScoringService, WorkingDirectory: projectDirectory,
        Logger: application.Logger, Clock: time.Now, RandomSource: rand.Reader,
    })
}

// addNodeTestServices builds test generation (S39), the one shared test-file runner, L1 (S42) and L2 (S43).
func addNodeTestServices(application *App) error {
    testGenerationService, err := services.NewTestGenerationService(assets.NodeTestTemplateFiles, application.Logger)
    if err != nil {
        return apperrors.NewErrBuildingApplication(nodeTestTemplatesPart, err)
    }
    application.TestGenerationService = testGenerationService
    nodeTestFileRunner := services.NewNodeTestFileRunner(application.NodeRunner, application.ProjectFileStore,
        services.DefaultNodeTestFileRunnerSettings())
    application.L1RunnerService = services.NewL1RunnerService(application.SpecService, nodeTestFileRunner,
        services.DefaultL1RunnerSettings(), application.Logger)
    application.EdgeTestService = services.NewEdgeTestService(application.SpecService, nodeTestFileRunner,
        application.ProjectFileStore, services.DefaultEdgeTestSettings(), application.Logger)
    return nil
}

// addEvalServices builds LLM node evals (S40) and agent trajectory evals (S41).
func addEvalServices(application *App, builtRepositories repositorySet, projectDirectory string, forgeDirectory string) {
    evalSetGenerator := services.NewEvalSetGenerator(application.CoreAdapter, application.Logger)
    application.LLMEvalService = services.NewLLMEvalService(application.SpecService,
        builtRepositories.intentRepository, builtRepositories.researchRepository, builtRepositories.evalRepository,
        evalSetGenerator, application.NodeRunner, application.JudgeAdapter,
        services.LLMEvalSettings{ProjectDirectory: projectDirectory, ForgeDirectory: forgeDirectory,
            GoldenCaseModel: builderModelName()}, application.Logger, time.Now)
    application.TrajectoryEvalService = services.NewTrajectoryEvalService(application.SpecService,
        builtRepositories.intentRepository, services.NewNoTrajectorySource(), application.JudgeAdapter, application.Logger)
}

// addSimulationService builds the L3 simulation service (S44).
func addSimulationService(application *App, builtRepositories repositorySet, projectDirectory string, forgeDirectory string) {
    application.SimulationService = services.NewSimulationService(services.SimulationDependencies{
        PhaseService: application.PhaseService, SpecService: application.SpecService,
        IntentService: application.IntentService, SimulationRepository: builtRepositories.simulationRepository,
        NodeRunner: application.NodeRunner,
    }, services.SimulationSettings{ProjectDirectory: projectDirectory, StateDirectory: forgeDirectory,
        RandomSource: rand.Reader, NodeCommand: application.NodeConfig.Command}, application.Logger, time.Now)
}
```
`rand` is `crypto/rand`. `newLintRules` builds stateless rule values, so a second call gives the same rules in the same
order as the lint service's list (S28 D01); the design prompt and the lint run therefore name the same rules. If a
merged constructor's return list differs from the one written here, follow the merged signature and wrap its error
the same way (R04). If `config.DefaultBuilderModel` has another name in S07's merged code, use that constant.

### 4.2 `internal/cli/root_command.go`
```go
    rootCommand.AddCommand(
        // … every command of S02, waves 1–3 and S36 …
        newGapsCommand(application.GapService),       // adds "decide" itself (S37)
        newDesignCommand(application.DesignService),   // adds "pick" itself (S38)
        newDiffCommand(application.DesignService),
        newSimulateCommand(application.SimulationService),
    )
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge gaps` | none | `--json`, `--refresh` | S37 §4 | 0, 1, 3, 5, 7, 9, 10 |
| `forge gaps decide` | none | `--answers <file>` | S37 R25 line | 0, 2, 3, 4, 7, 10 |
| `forge design` | none | `--variants <n>`, `--answers <file>`, `--no-pick`, `--json` | S38 §4 | 0, 1, 2, 3, 4, 5, 6, 9, 10 |
| `forge design pick` | 1: `a`/`b`/`c` | `--json` | pick line | 0, 1, 2, 3, 4, 5, 6 |
| `forge diff` | 2 letters | `--json` | comparison | 0, 1, 2, 3 |
| `forge simulate` | none | `--window` (`7d`), `--faults`, `--seed` (1), `--json` | S44 §4.7 | 0, 1, 2, 3, 5, 6, 7, 9, 10 |

S38 §4 says `newDesignCommand` adds `newDesignPickCommand` itself, so S45 does not register `pick` again (a second
`AddCommand` would give two `pick` children).

### 4.3 e2e harness (`tests/e2e/wave_05_e2e_test.go`, `//go:build e2e`)
Reuse S11's `forgeEnvironment`, `runForgeWithEnvironment`, `writeForgeFile`, `readForgeFile` (S11 §4) and copy the
shape of S36's `scriptedWaveFourEnvironment`. New helpers (file-local names):
```go
// writeWaveFiveScript writes scriptJSON to <dir>/core_script.json and returns forgeEnvironment(dir,
// "FORGE_PROJECT_DIR="+dir, "FORGE_CORE=scripted", "FORGE_CORE_SCRIPT="+<that file>, "FORGE_JUDGE=scripted").
func writeWaveFiveScript(t *testing.T, dir string, scriptJSON string) []string
// seedSignedXPostingProject runs `forge init`, then (D09, D10) saves testutil.NewXPostingIntent() with a valid
// signature, saves testutil.NewXPostingClaims() with today's source dates, and passes the intake phase.
func seedSignedXPostingProject(t *testing.T, dir string)
// buildDesignScript returns the core script of the design rows: researcher + architect + judge entries below.
func buildDesignScript(t *testing.T, variantCBreaksLint bool) string
```
Script entries (S07 §4.5 format; `max_uses` 0; usage blocks as in S36 §4.3):

| kind | profile / match | structured output |
|---|---|---|
| core | `researcher`, `Task: draft_reference_and_gaps.` | `{"steps":[{"text":"Post at most 3 times per day","claim_ids":["C7"]}],"gaps":[{"severity":"must","request_says":"post whenever content is ready","practice_says":"stay inside the platform rate limit","claim_ids":["C7"]},{"severity":"should","request_says":"no retry rule","practice_says":"retry rate-limited posts later","claim_ids":["C7"]}]}` |
| core | `architect`, `design context · run` | none (`final_text` `"context read"`, `session_id` `"sess-design-base"`) |
| core | `architect`, `variant: a · style: conservative` | proposal `{"schema_version":1,"variant":"a","style":"conservative","title":"Approve every post","summary":"A human approves each post.","tradeoffs":["slower"],"spec":<fixture spec>}` |
| core | `architect`, `variant: b · style: balanced` | same with `"variant":"b","style":"balanced"` |
| core | `architect`, `variant: c · style: autonomous` | same with `"variant":"c","style":"autonomous"`; `spec` without the idempotency key when `variantCBreaksLint` (D11) |
| judge | `rubric_contains` `""`, `materials_contains` `""` | result `{"verdict":{"findings":[{"severity":"minor","node":"","problem":"the summary does not mention the retry rule","fix":"name the retry rule in the summary"}]},"model_family":"gpt","fell_back":false,"usage":{…}}` (S32 R06 schema; one minor finding so S32 T12 can see the scripted findings; S38 R20 does not let review findings block a pick) |

Answer files (S19 JSON form):
- `gapsAdoptAnswers`: `{"adopt_all":"no","G1":"adopt","G2":"defer"}`
- `gapsRejectAnswers`: `{"adopt_all":"no","G1":"reject","G1_reason":"Not needed for this test","G1_override":"no","G2":"adopt"}`
- `gapsOverrideAnswers`: as `gapsRejectAnswers` with `"G1_override":"yes"`
- `designPickBAnswers`: `{"design.pick_variant":"b"}`

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/app/app.go` | changed | wiring | eight `App` fields, three `repositorySet` fields, `addWaveFiveServices` and its helpers (§4.1) | S36 §4.1 |
| 2 | `internal/cli/root_command.go` | changed | command wiring | four commands (§4.2) | itself |
| 3 | `internal/cli/cli_test.go` | changed | test | T01–T03 | S36 T01–T03 |
| 4 | `tests/e2e/wave_05_e2e_test.go` | new | e2e | harness of §4.3, T05–T12, T14 | `tests/e2e/wave_04_e2e_test.go` |
| 5 | `docs/features/002-forge-v1/README.md`, `docs/features/README.md` | changed | docs | wave-5 commands (R12) | their status lines |
| 6 | `docs/features/002-forge-v1/built/S45-wire-wave-5.md` | new | docs | what was wired | other `built/` notes |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | Node ≥ 22.18 missing | T11 skips with `node >= 22.18 not available`; the report lists it as NOT RUN |
| E02 | fixture claim dates are old | the seeding helper sets today's date (D10); without it the claim-age rule could fail lint and break T09 |
| E03 | `FORGE_DIR` is not `<project>/.forge` | start-up still works; `forge simulate` exits 2 (`ErrSimulationMisconfigured`, S44 R03) |
| E04 | a scripted prompt is not matched | exit 9 `scripted_call_unmatched`; fix the script, never the expected code |
| E05 | variant `c` fails lint | it is still saved with `lint.json`; `forge design pick c` exits 6 (T12) |
| E06 | `forge gaps decide` before `forge gaps` | exit 3 (`gaps.json` missing, S37 R15); not tested here (S37 unit tests own it) |
| E07 | design run while the phase is `running` | `StartPhase` resumes (D12) |
| E08 | `forge simulate` on a fresh project | exit 5 before any Node call; no `.forge/sim/` (T08) |
| E09 | the developer's shell sets `FORGE_CORE` or `FORGE_JUDGE` | `forgeEnvironment` drops inherited `FORGE_*` first (S11 D11) |

## 7. Test plan (TDD order)
"Seeded" means `seedSignedXPostingProject`; scripted rows use `writeWaveFiveScript(t, dir, buildDesignScript(t, …))`.

| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02 | unit | TestNewAppWithDependenciesBuildsWaveFiveServices | `internal/cli/cli_test.go` | no error; the eight fields are non-nil |
| T02 | R03 | command | TestRootCommandRegistersWaveFiveCommands | `internal/cli/cli_test.go` | `Find` resolves `gaps`, `gaps decide`, `design`, `design pick`, `diff`, `simulate` |
| T03 | R03 | command | TestWaveFourCommandsStillRegisteredAfterWaveFive | `internal/cli/cli_test.go` | `intake`, `intent sign`, `compile` still resolve |
| T04 | R04 | review | NewAppWithDependencies returns wave-5 errors unchanged | `internal/app/app.go` | reviewer checks the `filepath.Abs` and `NewTestGenerationService` errors are wrapped with their part and returned; no seam injects broken embedded templates (T01 proves they load) |
| T05 | R05 | e2e | TestGapsWritesFilesAndDecideAdoptPassesResearch | `tests/e2e/wave_05_e2e_test.go` | seeded; `forge gaps` → exit 0, three files exist; `forge gaps decide --answers gapsAdoptAnswers` → exit 0, exact R05 line; `forge status --json` research `passed` (S37 T35) |
| T06 | R06 | e2e | TestGapsDecideRejectingAMustGapExitsSevenUntilOverridden | `tests/e2e/wave_05_e2e_test.go` | seeded; `forge gaps`; decide with `gapsRejectAnswers` → exit 7, `audit.jsonl` has `gaps_acknowledged` and `rejected`; decide with `gapsOverrideAnswers` → exit 0, `audit.jsonl` has `gap_override` (S37 T36) |
| T07 | R07 | e2e | TestDesignProposesThreeVariantsAndPicksB | `tests/e2e/wave_05_e2e_test.go` | seeded; gaps + decide (adopt); `forge design --answers designPickBAnswers` → exit 0; 15 files; spec bytes equal; each `review.json` has `"tag": "spec_review"`; status lists `variant_picked` approved (S38 T47) |
| T08 | R10 | e2e | TestSimulateBeforeBuildExitsWithGateNotPassed | `tests/e2e/wave_05_e2e_test.go` | `forge init`, copy x-posting spec and `testutil.JobSearchIntentYAML` (S36 §4.3 compile set-up) → `forge simulate` exit 5; `<dir>/.forge/sim` absent (S44 T34) |
| T09 | R08 | e2e | TestDiffComparesTwoSavedVariants | `tests/e2e/wave_05_e2e_test.go` | after T07's steps in its own dir: `forge diff a b` → exit 0, stdout has `score` (S38 T48) |
| T11 | R11 | e2e | TestWiredLayerServicesRunOnACompiledProject | `tests/e2e/wave_05_e2e_test.go` | skip unless Node ≥ 22.18; `t.Setenv` FORGE_DIR / FORGE_PROJECT_DIR; `config.Load()` then `app.NewApp(config)`, failing the test on either error; compile set-up then `CompileService.Compile(ctx, "", "")`; `L1RunnerService.RunNodeTests(ctx, nil)` → one result per node, none `pass`; `EdgeTestService.RunEdgeTests(ctx)` → one result per data edge, `tests/edges/edge_harness.ts` exists (S42 T26, S43 T23) |
| T12 | R09 | e2e | TestDesignPickRefusesAVariantThatFailedLint | `tests/e2e/wave_05_e2e_test.go` | seeded; gaps + decide; script with `variantCBreaksLint`; `forge design --no-pick --answers designPickBAnswers` → exit 0, `variants/c/lint.json` exists; `forge design pick c` → exit 6; `.forge/spec.yaml` absent (S38 T49) |
| T14 | R07 | e2e | TestDesignReviewsEachVariantWithTheScriptedJudge | `tests/e2e/wave_05_e2e_test.go` | S32 T12: seeded; gaps + decide (adopt); `FORGE_JUDGE=scripted`; `forge design --no-pick --answers designPickBAnswers` → exit 0; for each of `a`, `b`, `c`, `variants/<x>/review.json` decodes as `models.SpecReview` with `Tag` `spec_review`, `Reviewer` `spec_reviewer`, `SpecPath` `variants/<x>/spec.yaml`, and exactly one finding `F1` severity `minor` with the scripted problem text (proves S38 passes `App.SpecReviewService`, built on the scripted judge, and saves its record) |
| T13 | R12 | review | README and index list wave-5 commands | `docs/features/002-forge-v1/README.md`, `docs/features/README.md` | `grep -n "forge design"` and `grep -n "forge simulate"` match |

## 8. Out of scope
- Any change to wave-5 source files (S37–S44 own them).
- **Handed to wire-wave-6 (S53)**, which wires `forge build` (S46) with scripted builder entries: S44 T32 (15 weekday posts), S44 T33 (faults, no duplicate effects), S27 T50 (ledger, no live call), S35 T39 (three files under `.forge/sim/<run-id>/`) and S35 T40 (kill rule, `process_killed`). Each needs built bodies and the `build` phase passed (D08). S53 can reuse `seedSignedXPostingProject` by copying it, then run gaps, decide, design and build.
- **Handed to wire-wave-7 (S61)**, which wires `forge verify` (S54): S40 T29 (eval with `FORGE_EVAL_LLM_FIXTURE`) and S41 T17 (agent node `unknown`), because both ask for the real binary and no command runs L1 evals yet.
- The S44 flag "S39 must ignore `ledger:` asserts" and the S40/S43 `--eval-node` I/O agreement: reviewer items, not wiring.
- **For S53 (wire-wave-6):** pass `application.TestGenerationService`, `application.L1RunnerService` and `application.LLMEvalService` to S46's build service; use `application.NodeRunner`; pass `builtRepositories.simulationRepository` (it embeds S44's `repositories.SimulationOutputReader`) as the `simulationOutputReader` of S48/S49; use `application.AbsoluteProjectDirectory` for working directories; follow the same `repositorySet` / `addXxx` pattern.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should the e2e tests seed state in Go instead of running every command? | Yes, only for what no wired command can produce yet (signed x-posting intent, verified claims, intake passed), through production repositories and services (D09). |
| Q02 | Should the design service get the lint rule slice from the lint service instead of a second `newLintRules` call? | No: rules are stateless values, and S12's `SpecLintService` exposes no rule list; a second call keeps one source of truth, `newLintRules` (S28). |
| Q03 | Should `forge simulate` success rows wait for S53 or run here on hand-written bodies? | Wait for S53 (D08): hand-written bodies would test fixtures, not the product path. |

## 10. Verification
```bash
gofmt -l internal/ tests/ && go vet ./... && go build ./...
go test ./internal/cli/... -run 'WaveFive|WaveFour'
go test -tags e2e ./tests/e2e/ -run 'Gaps|Design|Diff|Simulate|WiredLayer' -v
make test-runtime
make verify
```
T11 is NOT RUN when Node ≥ 22.18 is missing; the report must say so.
