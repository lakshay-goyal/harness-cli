# S71 · Wire wave 9

- **Feature:** 002-forge-v1 · **Tier:** light · **Wave:** 10 · **Depends on:** S68, S69, S70
- **Requirements covered:** REQ-X03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Wave 9 adds the pipeline orchestrator (S69: `forge new`, `forge resume`, `forge research`) and the ForgeBench A/B
runner (S70: `forge bench ab`). Wave specs may not edit `app.go` or `root_command.go` (05-architecture.md §3.2,
ADR 0006), so after wave 9 neither service is built and none of the four commands exists. S69 §8 hands its wiring to
this spec (`S69-pipeline-orchestrator.md:380`), and S70 §8 asks for `ab` under S67's `bench` command
(`S70-ab-paired-runner.md:514`), which S68 built as the `benchCommand` variable (S68 §4.3).

Two research rows were handed "to S69, which adds `forge research`" by S30 (T25, T26) and S31 (T34, T35), and S36 kept
the quote verifier on the Go text extractor "until S69" (S36 D05). S69 did not pick these up. `forge research` becomes a
real command here, so this spec adds the rows that need only the scripted core, and records the Python one (Q01).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the App is built THE SYSTEM SHALL call `addWaveNineServices(application, builtRepositories)` right after S68's `addWaveEightServices` and SHALL build the pipeline service and then the A/B service. |
| R02 | WHEN the pipeline service is built THE SYSTEM SHALL pass `PipelineDependencies` with the App's project, phase, intent, intake, research facet, quote verifier, gap, design, build, fix loop, simulation and acceptance services, the research repository, `App.EventLogService` as `EventLog`, the logger, `App.CurrentTime` (S68 D04) and `crypto/rand.Reader`, and `PipelineSettings{ProjectDirectory: <absolute FORGE_PROJECT_DIR>}`. |
| R03 | WHEN the pipeline service is built THE SYSTEM SHALL pass `App.AbsoluteProjectDirectory` (S28 D11) as `PipelineSettings.ProjectDirectory`, so a relative `FORGE_PROJECT_DIR` reaches S69 absolute; a failure to make it absolute is already S11/S28's `ErrBuildingApplication` (exit 1) before this helper runs. |
| R04 | WHEN the A/B service is built THE SYSTEM SHALL pass `BenchABDependencies` with `App.BenchRunnerService`, `App.BenchScorecardService`, `App.ProcessRunner`, an `ABResultRepository` on the project store, `crypto/rand.Reader`, the logger and `App.CurrentTime`. |
| R05 | WHEN the root command is built THE SYSTEM SHALL register `forge new`, `forge resume` and `forge research` with S69's constructors and add `newBenchABCommand(App.BenchABService)` to S68's `benchCommand`, so `forge bench` lists `ab`, `run` and `score`. |
| R06 | WHILE the pipeline runs its verify step THE SYSTEM SHALL use `App.FixLoopService` (S68, possibly the bad-budget stand-in), so `forge new` with a bad `FORGE_FIX_MAX_TRIES` stops at verify with that error. |
| R07 | WHEN `make test-e2e` runs THE SYSTEM SHALL run one real-binary test for each of S69 T24–T26, S70 T31 second half (broken candidate → exit 9), S30 T25–T26 and S31 T35. S70 T31 first half (two scripted builds → exit 0, `ab_result.json`) needs `forge exec` in the child binaries, which S73 registers, so it is handed to S73 (D09). |
| R08 | WHEN this spec is merged THE SYSTEM SHALL add the wave 9 row, the four commands, and S31 T34 as NOT RUN with its reason to `## Wiring status` in the feature README, and update the features index line. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Only hot spots change: `app.go`, `root_command.go`, `cli_test.go`, the new `wave_09_e2e_test.go` and the two README files. | 08-workflow.md row S71 and D19; WRITER-BRIEF §4 |
| D02 | One `addWaveNineServices` helper after `addWaveEightServices`, one new `repositorySet` field, same error shape. Candidate Apps (S68 D03) also run it; nothing calls their pipeline. | S11 D10; S53 §4.1; S68 §4.1 |
| D03 | The pipeline gets the S68 `FixLoopService`, not the verify service, because S69's verify step is "verify + fix loop". | S69 §4 (`PipelineDependencies.FixLoopService`); REFINEMENTS S69 |
| D04 | The A/B service uses `App.ProcessRunner` (S20's one runner), as S68 did for the bench runner; S70 §8's `adapters.NewProcessRunner()` builds the same stateless type. | S70 §8; S68 §4.1; S20 §4.1 |
| D05 | `ab` is added to S68's `benchCommand` variable; S67's `newBenchCommand` already holds `run`. | S67 §4 (`S67-bench-runner.md:408`); S68 D10 |
| D06 | The quote verifier stays on the Go extractor (nil sidecar client). A Python client must start lazily and be closed at exit like the core; no spec defines that client, and `sidecar.Start` starts at once. | S36 D05; S31 R07 (nil client → Go extractor); S09 §4 (`Start(ctx, spec, handlers)`, `S09-sidecar-protocol-go-client.md:158`) |
| D07 | S30 T26 "resume after kill" is driven by a scripted facet entry with a `failure` and `max_uses` 1 (exit 9), because the scripted core has no delay; the rerun then re-runs only that facet. This proves the resume rule without timing. | S07 R06, R14 (`S07-core-adapter-contract.md:27,35`); S30 T26 |
| D08 | The e2e rows reuse S11's helpers and S68's `scriptedWaveEightEnvironment` from the same `e2e` package; S70 T31 builds the binary twice with `go build -o` into `t.TempDir()`. | S11 §4.5; S68 §4.4; S70 T31 |
| D09 | S70 T31's success half runs `forge bench ab`, whose children are `forge exec --json --persona …` (S67 R14, D01). `forge exec` (S72) is registered only by S73 (wave 11), so binaries built at this wave have no `exec` and that half could not pass; it moves to S73. The broken-candidate half fails before any child runs (S70), so it stays here. | S67 R14, D01; S70 T31, D11; 08-workflow.md S73 row |

## 4. Contracts

### 4.1 `internal/app/app.go` (changes on top of S68 §4.1)
```go
type App struct {
    // … every field up to S68 …
    PipelineService services.PipelineService // S69, for S72 via S73
    BenchABService  services.BenchABService  // S70
}

// repositorySet gains one field; newRepositorySet fills it.
//     abResultRepository repositories.ABResultRepository // repositories.NewABResultRepository(projectFileStore)
```
Call added to `newApplication` (S68 D04), right after S68's `addWaveEightServices` call:
```go
    err = addWaveNineServices(application, builtRepositories)
    if err != nil {
        return nil, err
    }
```
```go
// addWaveNineServices builds the pipeline (S69) and the A/B runner (S70). Both need wave 8 services.
func addWaveNineServices(application *App, builtRepositories repositorySet) error {
    addPipelineService(application, builtRepositories, application.AbsoluteProjectDirectory) // S28 D11
    application.BenchABService = services.NewBenchABService(services.BenchABDependencies{
        BenchRunner: application.BenchRunnerService, ScorecardService: application.BenchScorecardService,
        ProcessRunner: application.ProcessRunner, ABResultRepository: builtRepositories.abResultRepository,
        RandomSource: rand.Reader, Logger: application.Logger, CurrentTime: application.CurrentTime, // S68 D04
    })
    return nil
}

// addPipelineService builds the orchestrator that runs every phase in order (S69).
func addPipelineService(application *App, builtRepositories repositorySet, projectDirectory string) {
    application.PipelineService = services.NewPipelineService(services.PipelineDependencies{
        ProjectService: application.ProjectService, PhaseService: application.PhaseService,
        IntentService: application.IntentService, IntakeService: application.IntakeService,
        ResearchFacetService: application.ResearchFacetService,
        ResearchRepository:   builtRepositories.researchRepository,
        QuoteVerifierService: application.QuoteVerifierService, GapService: application.GapService,
        DesignService: application.DesignService, BuildService: application.BuildService,
        FixLoopService: application.FixLoopService, SimulationService: application.SimulationService,
        AcceptanceService: application.AcceptanceService, EventLog: application.EventLogService,
        Logger: application.Logger, Clock: application.CurrentTime, RandomSource: rand.Reader,
    }, services.PipelineSettings{ProjectDirectory: projectDirectory})
}
```
`rand` is `crypto/rand`. `App.AbsoluteProjectDirectory` is set by S28's `addUsePolicyService`; making it absolute
already fails start-up with `ErrBuildingApplication` there (S11 R04, S28 D11), so this helper has no error to handle (R03).
`addWaveNineServices` keeps its `error` result for the same shape as the other wave helpers and returns nil.

### 4.2 `internal/cli/root_command.go`
```go
    benchCommand := newBenchCommand(application.BenchRunnerService)                  // S68, unchanged
    benchCommand.AddCommand(newBenchScoreCommand(application.BenchScorecardService)) // S68, unchanged
    benchCommand.AddCommand(newBenchABCommand(application.BenchABService))           // S70

    rootCommand.AddCommand(
        // … every command up to S68 …
        newNewCommand(application.PipelineService),      // S69
        newResumeCommand(application.PipelineService),   // S69
        newResearchCommand(application.PipelineService), // S69
    )
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge new` | `"<goal>"` (exactly 1) | `--answers file`, `--use-defaults` | S69 §4 progress lines | 0, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10 |
| `forge resume` | none | `--answers file` | S69 §4 progress lines | 0, 1, 2, 3, 5, 6, 7, 8, 9, 10 |
| `forge research` | none | `--answers file` | S69 §4 progress lines | 0, 1, 2, 3, 5, 6, 7, 9, 10 |
| `forge bench ab` | none | `--baseline`, `--candidate` (both required), `--tasks`, `--filter`, `--out`, `--task-timeout`, `--workers`, `--json` | S70 §4 | 0, 6, plus S70's error codes (2, 9, 10 …) |
| `forge bench` | — | — | help listing `ab`, `run`, `score` | 0 |

`execute.go` does not change.

### 4.3 e2e (`tests/e2e/wave_09_e2e_test.go`, `//go:build e2e`)
Reuses S11's helpers and S68's `scriptedWaveEightEnvironment` (D08). Adds:
```go
// waveNinePipelineScript returns an S07 §4.5 core script with one entry per agent call of the job-search task
// (intake classifier, six research facets, gap analysis, design variants, builder per node, judge entries),
// each max_uses 0, so one script serves forge new, forge resume and forge research.
func waveNinePipelineScript() string

// writeAllGatesApprovedAnswers writes an --answers file that approves every gate and picks variant "a".
func writeAllGatesApprovedAnswers(t *testing.T, directory string) string

// buildForgeBinary runs `go build -o <dir>/forge ./cmd/forge` from the repo root and returns the path.
func buildForgeBinary(t *testing.T, directory string) string
```
The prompt substrings come from each step spec's §4 (S29, S30, S37, S38, S46, S48); the builder writes them in one
place so a changed prompt fails one helper, not many tests.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/app/app.go` | changed | wiring | §4.1 | itself (S68 shape) |
| 2 | `internal/cli/root_command.go` | changed | cli | §4.2 | itself |
| 3 | `internal/cli/cli_test.go` | changed | test | T01–T03 | itself |
| 4 | `tests/e2e/wave_09_e2e_test.go` | new | e2e | §4.3 helpers and T04–T10 | `tests/e2e/wave_08_e2e_test.go` |
| 5 | `docs/features/002-forge-v1/README.md` | changed | docs | `## Wiring status`: wave 9 row, four commands, S31 T34 NOT RUN (Q01) | itself |
| 6 | `docs/features/README.md` (features index) | changed | docs | 002 line lists wave 9 wired | itself |
| 7 | `docs/features/002-forge-v1/built/S71-wire-wave-9.md` | new | docs | what was wired, the Python extractor note | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `forge bench --help` | lists `ab`, `run`, `score` |
| E02 | `forge bench ab --baseline A --candidate /nonexistent` | exit 9, no `<out>/ab/` folder (S70) |
| E03 | `FORGE_FIX_MAX_TRIES=99 forge new …` | pipeline stops at verify with exit 2 naming `FORGE_FIX_MAX_TRIES` (S68 stand-in) |
| E04 | `FORGE_PROJECT_DIR` is relative (`.`) | `PipelineSettings.ProjectDirectory` is absolute; the project name is the folder's base name (S69) |
| E05 | `forge new` with answers that do not pick a variant | exit 2 `answer_missing`, design `running` (S69 T25, E35); `forge design pick a` then `forge resume` exit 0 |
| E06 | a research facet fails once (scripted `failure`, `max_uses` 1) | `forge research` exit 9; rerun re-runs only that facet, the others are not called again (D07) |
| E07 | no Python on `PATH` | quote verification uses the Go extractor with the same statuses (S31 T35) |
| E08 | `forge new` twice in the same folder | S69's rule: the project is created only when none exists |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02, R04 | command | TestNewAppWithDependenciesBuildsEveryWaveNineService | `internal/cli/cli_test.go` | no error; `PipelineService` and `BenchABService` non-nil |
| T02 | R05 | command | TestRootCommandRegistersWaveNineCommands | `internal/cli/cli_test.go` | `NewRootCommand(app)` finds `new`, `resume`, `research`, `bench ab`; `bench` has `ab`, `run`, `score` (E01) |
| T03 | R06 | command | TestNewStopsAtVerifyWithABadFixBudget | `internal/cli/cli_test.go` | `t.Setenv("FORGE_FIX_MAX_TRIES", "99")`, memory stores seeded with a passed build phase as S53 does, `RunWithApp(…, "resume")` returns exit 2 naming `FORGE_FIX_MAX_TRIES` (E03) |
| T04 | R02, R03, R05, R07 | e2e | TestNewRunsTheFullPipelineWithScriptedCore | `tests/e2e/wave_09_e2e_test.go` | S69 T24: `forge new "<job-search goal>" --answers <all approved>`: exit 0, six `passed` lines, `Done:` line, `state.json` simulate `passed`, deploy `pending` (E04) |
| T05 | R05, R07 | e2e | TestResumeAfterPauseContinuesFromDesign | `tests/e2e/wave_09_e2e_test.go` | S69 T25 / E05 |
| T06 | R05, R07 | e2e | TestResearchMarksLaterPhasesStale | `tests/e2e/wave_09_e2e_test.go` | S69 T26: after T04's run, `forge research` → `forge status` shows design…simulate `stale` |
| T07 | R07 | e2e | TestResearchFacetsWithScriptedCoreWritesClaims | `tests/e2e/wave_09_e2e_test.go` | S30 T25: `.forge/research/claims.jsonl` has claims, `facets.json` lists all six facets |
| T08 | R07 | e2e | TestResearchResumesAfterAFailedFacet | `tests/e2e/wave_09_e2e_test.go` | S30 T26 via D07 / E06 |
| T09 | R07 | e2e | TestResearchVerifiesQuotesWithoutPython | `tests/e2e/wave_09_e2e_test.go` | S31 T35: `PATH` without python, scripted judge, local fixture server in test mode (S31 §4): one `verified` and one `rejected` claim in `claims.jsonl` (E07) |
| T10 | R04, R05, R07 | e2e | TestBenchABWithABrokenCandidateExits9 | `tests/e2e/wave_09_e2e_test.go` | S70 T31 second half: `buildForgeBinary` once as baseline; `forge bench ab --baseline <A> --candidate /nonexistent --filter email` → exit 9 and no `ab/` folder (E02). The success half is S73's (D09) |
| T11 | R08 | doc check | none (reviewer check) | `docs/features/002-forge-v1/README.md` | `grep -n "wire-wave-9" docs/features/002-forge-v1/README.md` prints the wave 9 row; `grep -n "S31 T34" …` prints `NOT RUN` with the reason |

## 8. Out of scope
- Any change to S69 or S70 source files.
- `forge exec` (S72) and the full journey test: S73.
- The Python text extractor and S31 T34 (Q01).
- Review items: S69's assumption about S38 `RunDesign` returning nil. (S69 now emits `phase_changed` itself, S69 R27/D17; nothing to wire.)
- **For S73 (wire-wave-10-closeout):** pass `App.PipelineService` to S72's exec service; reuse `waveNinePipelineScript`,
  `writeAllGatesApprovedAnswers` and `buildForgeBinary` in the journey test; add S70 T31's success half (two scripted
  builds → `forge bench ab` exit 0, `ab_result.json`) once `forge exec` is registered (D09).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Who wires the Python text extractor (S36 D05 said "until S69"; S69 did not)? | Nobody yet: the Go extractor stays (D06). S31 T34 is recorded NOT RUN in the README with the reason "no lazy Python sidecar client is specified". REVIEW FLAG for the orchestrator: a follow-up spec should add a lazily started, closed-once Python client. |
| Q02 | How to test "resume after kill" without a slow scripted entry? | A scripted `failure` once (D07); a real kill test needs a delay field in S07's script format. |
| Q03 | Should the A/B service get its own process runner? | No (D04). |

## 10. Verification
```bash
gofmt -l . && go build ./... && go vet ./... && go vet -tags e2e ./...
go test ./internal/app/... ./internal/cli/...
go test -tags e2e -run 'TestNewRunsTheFullPipeline|TestResumeAfterPause|TestResearchMarksLaterPhasesStale|TestResearchFacetsWithScriptedCore|TestResearchResumesAfterAFailedFacet|TestResearchVerifiesQuotesWithoutPython|TestBenchAB' -v ./tests/e2e/...
./bin/forge bench --help        # lists ab, run, score
grep -n "wire-wave-9" docs/features/002-forge-v1/README.md
make verify
```
