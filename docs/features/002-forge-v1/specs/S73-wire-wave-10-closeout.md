# S73 · Wire wave 10 and close out

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 11 · **Depends on:** S71, S72
- **Requirements covered:** REQ-X03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Wave 10 adds headless `forge exec --json` (S72). Wave specs may not edit `app.go` or `root_command.go`
(05-architecture.md §3.2, ADR 0006), so the exec service is not built and `forge exec` does not exist. S67's bench
runner starts one `forge exec --json --persona <file> --stop-after simulate -- "<goal>"` child per task
(REFINEMENTS S67), so ForgeBench cannot run a real task until this spec registers it.

This is also the last spec of the feature. Every wave was proven alone by its `wave_NN_e2e_test.go`, but nothing yet
runs the user journey of PRD §8 from an idea to a scheduled workflow in one go: `forge new` → report → deploy → a run →
monitor → undeploy. SPEC-NOTES (wire-wave specs) asks S73 for `tests/e2e/journey_e2e_test.go`. The feature README and
the features index must end in their final, done state (AGENTS.md §8 item 3).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the App is built THE SYSTEM SHALL call `addWaveTenServices(application)` right after S71's `addWaveNineServices` and SHALL build `App.ExecService` with `services.NewExecService`. |
| R02 | WHEN the exec service is built THE SYSTEM SHALL pass `App.PipelineService`, `App.PhaseService`, `App.EventLogService` as `EventLog`, `services.NewExecInputOpener()`, the S20 `scannerEventRedactor` over `App.SecretScanner` as `Redactor`, `crypto/rand.Reader`, the logger and `App.CurrentTime` (S68 D04). |
| R03 | WHEN the root command is built THE SYSTEM SHALL register `newExecCommand(App.ExecService)`. |
| R04 | WHEN `forge exec --json --persona <file> --stop-after simulate -- "<goal>"` runs (the S67 child command line) THE SYSTEM SHALL accept every flag and SHALL exit with the pipeline's code, never with exit 2 for an unknown flag. |
| R05 | WHEN `make test-e2e` runs THE SYSTEM SHALL run one real-binary test for each of S72 T25–T26, S59 T22 and the success half of S70 T31 (handed on by S71 D09, because its bench children need `forge exec`). |
| R10 | WHEN a wave-10 test runs `forge exec --persona <file>` THE SYSTEM SHALL use a persona file whose `gates:` block (D25, S59's format) lists every gate the test must pass, using S59's gate ids: `sign_intent: approve` for a run that stops after intake, and `sign_intent: approve`, `design_pick: recommended` and `accept: approve` for a run that stops after simulate; gap questions follow the persona's hidden requirements, not the block (S59 §4); S72 approves only those gates. |
| R06 | WHEN `make test-e2e` runs THE SYSTEM SHALL run `TestUserJourneyFromIdeaToScheduledRun` in `tests/e2e/journey_e2e_test.go`: scripted core and judge, `FORGE_DEPLOYER=fake`, `forge new` with an answers file, then `forge status`, `forge report`, `forge deploy --target local-cron`, `forge runs start`, `forge runs`, `forge monitor` and `forge undeploy`, each with the exit code and files of §4.3. |
| R07 | IF Node ≥ 22.18 is not on `PATH` THEN THE SYSTEM SHALL skip the journey with the reason `node >= 22.18 not available`, and the README SHALL list it as NOT RUN in that case, never as passed. |
| R08 | WHILE the journey runs THE SYSTEM SHALL never print a secret: no stdout or stderr of any step contains the fake key the test plants in the environment (`sk-ant-journey-…`). |
| R09 | WHEN this spec is merged THE SYSTEM SHALL bring the feature README to its final state (summary, full command table, wiring status for waves 1–10, the NOT RUN list with reasons, the open review items) and mark 002-forge-v1 as built in the features index. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Only hot spots and owned files change: `app.go`, `root_command.go`, `cli_test.go`, `wave_10_e2e_test.go`, `journey_e2e_test.go`, the feature README and the features index. | 08-workflow.md row S73 and D19; WRITER-BRIEF §4 |
| D02 | The exec redactor is S20's `scannerEventRedactor{scanner: application.SecretScanner}`, the same bridge the event log uses, so exec events and logged events are redacted the same way. | S72 §8 ("S13 redactor"); S20 D05 (`S20-wire-wave-2.md:38`) |
| D03 | `addWaveTenServices` takes no repository set: the exec service uses services only. It returns nothing; `NewExecService` has no error. | S72 §4 (`NewExecService(dependencies) ExecService`) |
| D04 | The journey runs through deploy and one manual run, then undeploys. Canary promotion needs several scheduled runs and is covered by S51 and S63 rows. | caller hand-over (journey through deploy with `FORGE_DEPLOYER=fake`); SPEC-NOTES wire-wave specs; S51 §4.8; S63 T33 (S68) |
| D05 | The journey reuses S71's `waveNinePipelineScript` and `writeAllGatesApprovedAnswers`, and S68's `scriptedWaveEightEnvironment` (which sets `FORGE_DEPLOYER=fake`), from the same `e2e` package. | S71 §4.3, §8; S68 §4.4 |
| D06 | Node-less hosts skip the journey with S53's reason text, because build and L1 run generated TypeScript. | S53 R16 (`S53-wire-wave-6.md:35`); AGENTS.md §8 item 5 |
| D07 | The S67→S72 flag hand-over (REVIEW FLAG on S72) is proven by R04's real-binary row, not by reading code. | REFINEMENTS S72 REVIEW FLAG; S72 §4 command row (`S72-headless-exec.md:285`) |
| D08 | Closeout items aimed at files this spec does not own are recorded in the README's open review items, not fixed: `docs/README.md` index row for `polyglot-sidecars.md` (S01 Q01), the 06-contracts `ValidateSpec` row (CROSS-SPEC R1, RFC owner), the two profile decode-error patterns (CROSS-SPEC R2 note, S08). | S01 Q01 (`S01-foundation-docs-adrs.md:222`); CROSS-SPEC.md; AGENTS.md §9 |
| D09 | Persona gates follow D25: S72 approves a gate only when the persona's `gates:` block lists it, and never an override. The tests copy the job-search seed persona from `assets.BenchTaskFiles`; if that seed's block lacks a gate a row needs, the test writes the copy with the block S59 §4 defines (never a new field), so a missing gate fails as a paused run (exit 5), not as a passed test. `build_compiled` and `verify_thresholds` are not persona gates (the system and the verifier record them, S46, S54). | decisions.md D25 (03-answers.json Q04); S59 §4 persona `gates:` block; S72 §4 |
| D10 | The bench child runs in S67's layout: working directory and `FORGE_PROJECT_DIR` = `<run-dir>/<task-id>/workspace`, `FORGE_DIR` = `<run-dir>/<task-id>/workspace/.forge`, persona beside `workspace/` (S67 D02, D04, D18; S66 R04). T06 reproduces that layout so the child-flag test runs the child exactly as S67 starts it. | S67 D02, D04, D18, R14; S66 R04 |

## 4. Contracts

### 4.1 `internal/app/app.go` (changes on top of S71 §4.1)
```go
type App struct {
    // … every field up to S71 …
    ExecService services.ExecService // S72
}
```
Call added to `newApplication`, right after S71's `addWaveNineServices` call:
```go
    addWaveTenServices(application)
```
```go
// addWaveTenServices builds headless exec (S72). It needs S71's pipeline service.
func addWaveTenServices(application *App) {
    application.ExecService = services.NewExecService(services.ExecDependencies{
        PipelineService: application.PipelineService,
        PhaseService:    application.PhaseService,
        EventLog:        application.EventLogService,
        InputOpener:     services.NewExecInputOpener(),
        Redactor:        scannerEventRedactor{scanner: application.SecretScanner}, // S20 D05
        RandomSource:    rand.Reader,
        Logger:          application.Logger,
        CurrentTime:     application.CurrentTime, // S68 D04
    })
}
```
Candidate Apps (S68 D03) also build an exec service; nothing calls it.

### 4.2 `internal/cli/root_command.go`
```go
    rootCommand.AddCommand(
        // … every command up to S71 …
        newExecCommand(application.ExecService), // S72
    )
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge exec` | `<goal>` (exactly one; `--` allowed before it) | `--json` (required), `--answers <file>`, `--persona <file>`, `--output-schema <file>`, `--stop-after <phase>` | JSONL envelope lines (S72 §4.3) on stdout, the last one the result; logs on stderr | the pipeline's code (0, 5, 6, 7, 8, 9, 10, 1); 2 bad input; 3 input file missing; 6 schema mismatch |

`execute.go` does not change.

### 4.3 Journey (`tests/e2e/journey_e2e_test.go`, `//go:build e2e`)
```go
// TestUserJourneyFromIdeaToScheduledRun runs the PRD §8 journey on the real binary with fake adapters.
func TestUserJourneyFromIdeaToScheduledRun(t *testing.T)

// requireNodeForJourney skips the test with "node >= 22.18 not available" when node is missing or older (D06).
func requireNodeForJourney(t *testing.T)

// journeySecretValue is planted in the environment as FORGE_TEST_PLANTED_KEY; no step may print it (R08).
const journeySecretValue = "sk-ant-journey-000000000000000000000000"
```
Setup: `dir := t.TempDir()`; `environment := scriptedWaveEightEnvironment(t, dir, waveNinePipelineScript(),
"FORGE_TEST_PLANTED_KEY="+journeySecretValue)`; `answers := writeAllGatesApprovedAnswers(t, dir)`.

| step | command | expected |
|---|---|---|
| 1 | `forge new "<job-search goal>" --answers <answers>` | exit 0; `Done:` line; `.forge/state.json` intake…simulate `passed`, deploy `pending`; the deploy hint names `forge deploy` |
| 2 | `forge status` | exit 0; verify and simulate `passed`; gates `verify_thresholds` and `simulation_accepted` approved |
| 3 | `forge report` | exit 0; one `reports/verify-*.html` page exists in the project folder; the page has no `<script` |
| 4 | `forge deploy --target local-cron` | exit 0; the fake deployer's state file holds one entry; the env sets `FORGE_CRONTAB_COMMAND` and `FORGE_LAUNCHCTL_COMMAND` to `/nonexistent/…`, so any real scheduler call would fail the step (E06) |
| 5 | `forge runs start` | exit 0; one run under `.forge/runs/`; status `succeeded` or `waiting_approval` (the job-search spec's human gate) |
| 6 | `forge runs` | exit 0; lists the run id of step 5 |
| 7 | `forge monitor` | exit 0 (fewer than 5 runs: no check is `tripped`); no new line in `alerts.jsonl` |
| 8 | `forge undeploy` | exit 0; the fake deployer's state file holds no entry |
| all | every step | stdout and stderr never contain `journeySecretValue` (R08); stdout of steps 1–8 has no `"kind":` JSON line (only `forge exec` prints JSONL) |

### 4.4 e2e (`tests/e2e/wave_10_e2e_test.go`, `//go:build e2e`)
Reuses S11's helpers, S68's `scriptedWaveEightEnvironment` and S71's `waveNinePipelineScript` /
`writeAllGatesApprovedAnswers`. Adds:
```go
// decodeExecLines splits stdout into lines, fails the test if any line is not a JSON object, and returns them.
func decodeExecLines(t *testing.T, stdout string) []map[string]any
```
Persona files come from the embedded seed tasks: the test copies `job-search-agent/persona.yaml` out of
`assets.BenchTaskFiles` (S59) into `t.TempDir()` and makes sure its `gates:` block lists the gates of R10 (D09).
```go
// writeJourneyPersona copies the job-search seed persona to <dir>/persona.yaml with a gates: block (S59 §4, D25)
// that lists exactly the given gate names, and returns the path.
func writeJourneyPersona(t *testing.T, directory string, gateNames []string) string

// prepareBenchChildLayout makes <dir>/<taskID>/workspace/ and returns it plus forgeEnvironment-style entries
// FORGE_PROJECT_DIR=<workspace> and FORGE_DIR=<workspace>/.forge (D10, S67 D02).
func prepareBenchChildLayout(t *testing.T, directory string, taskID string) (workspaceDirectory string, environment []string)
```

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/app/app.go` | changed | wiring | §4.1 | itself (S71 shape) |
| 2 | `internal/cli/root_command.go` | changed | cli | §4.2 | itself |
| 3 | `internal/cli/cli_test.go` | changed | test | T01–T02 | itself |
| 4 | `tests/e2e/wave_10_e2e_test.go` | new | e2e | §4.4 helpers and T03–T06, T10 | `tests/e2e/wave_09_e2e_test.go` |
| 5 | `tests/e2e/journey_e2e_test.go` | new | e2e | §4.3 and T07–T08 | `tests/e2e/wave_09_e2e_test.go` |
| 6 | `docs/features/002-forge-v1/README.md` | changed | docs | final state (R09): summary; every command with args, flags and exit codes; files by layer; wiring status waves 1–10; NOT RUN list with reasons (S31 T34 from S71 Q01, Node-less and Python-less rows); open review items (D08 and every REVIEW FLAG still open in REFINEMENTS) | `docs/features/001-project-init/README.md` |
| 7 | `docs/features/README.md` (features index) | changed | docs | 002-forge-v1 row → built, link to its README | itself |
| 8 | `docs/features/002-forge-v1/built/S73-wire-wave-10-closeout.md` | new | docs | what was wired, the journey steps, what did not run | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `forge exec "goal"` without `--json` | exit 2 (S72 D01), stdout empty |
| E02 | `forge exec --json --persona p.yaml --stop-after simulate -- "<goal>"` | flags accepted; exit is the pipeline's code (0 with a full scripted run); never `unknown flag` |
| E03 | `forge exec --json --answers missing.json -- "<goal>"` | exit 3, one result line on stdout naming the missing file |
| E04 | Node missing | journey skipped with `node >= 22.18 not available`; README NOT RUN |
| E05 | a planted secret in the environment | never printed by any journey step (R08) |
| E06 | `FORGE_DEPLOYER=fake` | no real scheduler is touched; deploy and undeploy change only the fake state file |
| E07 | step 5 stops at the human gate | `waiting_approval` is accepted; step 7 still exits 0 |
| E08 | `forge exec` stdout | every line is JSON, exactly one `kind: result` line and it is last; logs go to stderr only |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R02 | command | TestNewAppWithDependenciesBuildsTheExecService | `internal/cli/cli_test.go` | no error; `ExecService` non-nil |
| T02 | R03 | command | TestRootCommandRegistersExec | `internal/cli/cli_test.go` | `NewRootCommand(app)` finds `exec` with flags `json`, `answers`, `persona`, `output-schema`, `stop-after`; `RunWithApp(…, "exec", "goal")` without `--json` exits 2 (E01) |
| T03 | R03, R05 | e2e | TestExecJSONWithScriptedCoreStopsAfterResearchAndPrintsResult | `tests/e2e/wave_10_e2e_test.go` | S72 T25: `forge exec --json --answers a.json --stop-after research -- "<goal>"`; exit 0; `decodeExecLines` passes; last line `kind` `result` with `stopped_after`; stderr has no JSON line (E08) |
| T04 | R05, R10 | e2e | TestExecWithPersonaNeverOverridesMustGap | `tests/e2e/wave_10_e2e_test.go` | S72 T26: job-search seed persona with gates `sign_intent: approve`, `design_pick: recommended` (gap answers come from its hidden requirements); must gap rejected → exit 7; result lists override `never_override_must_gap` (a listed gate never approves an override, D25) |
| T05 | R05, R10 | e2e | TestExecWithPersonaRevealsOnlyAskedRequirements | `tests/e2e/wave_10_e2e_test.go` | S59 T22: `--persona <copied persona.yaml with gates sign_intent: approve>` `--stop-after intake`; exit 0; the signed `intent.yaml` holds a requirement the persona revealed and none it was not asked about |
| T06 | R04, R10 | e2e | TestExecAcceptsTheBenchRunnerChildCommandLine | `tests/e2e/wave_10_e2e_test.go` | `prepareBenchChildLayout(t, dir, "job-search-agent")` (D10); persona at `<dir>/job-search-agent/persona.yaml` with the four simulate gates of R10; the S67 child line `forge exec --json --persona <abs persona> --stop-after simulate -- "<goal>"` run in the workspace with the scripted core: exit 0, stderr has no `unknown flag`, and `<workspace>/.forge/state.json` shows simulate `passed` (E02); `--answers missing.json` → exit 3 (E03); the simulate half skips without Node ≥ 22.18 with S53's reason (D06) |
| T07 | R06, R08 | e2e | TestUserJourneyFromIdeaToScheduledRun | `tests/e2e/journey_e2e_test.go` | §4.3 steps 1–8 and the "all" row (E05, E06, E07) |
| T08 | R07 | e2e | TestUserJourneyFromIdeaToScheduledRun (Node-less run) | `tests/e2e/journey_e2e_test.go` | with `PATH` holding go but no node, the test reports `SKIP` with `node >= 22.18 not available` (E04); checked by running `go test -tags e2e -run TestUserJourney -v` with that `PATH` |
| T09 | R09 | doc check | none (reviewer check) | `docs/features/002-forge-v1/README.md`, `docs/features/README.md` | `grep -n "wire-wave-10" docs/features/002-forge-v1/README.md` prints the wave 10 row; `grep -n "NOT RUN" …` lists S31 T34 with a reason; the index row for 002-forge-v1 says built |
| T10 | R05 | e2e | TestBenchABWithTwoScriptedBuildsShips | `tests/e2e/wave_10_e2e_test.go` | S70 T31 first half (S71 D09): S71's `buildForgeBinary` twice into `t.TempDir()`; `forge bench ab --baseline <A> --candidate <B> --filter email` with `FORGE_CORE=scripted`, `FORGE_CORE_SCRIPT`, `FORGE_JUDGE=scripted`: exit 0 and `<out>/ab/<run-id>/ab_result.json` exists; skips without Node ≥ 22.18 with S53's reason (D06) |

## 8. Out of scope
- Any change to S72 source files, or to any wave spec's files.
- Files this spec does not own (D08): `docs/README.md`, `06-contracts.md`, profile decode errors in S08's code. They are
  listed in the README's open review items for the branch review (`feature-review-branch`).
- The Python text extractor (S71 Q01), canary promotion across several scheduled runs (S51, S63), and `forge bench run`
  with real `forge exec` children on live models (M3 milestone).
- `progress.md` and `decisions.md` lines: the orchestrator writes them.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should S73 add the `docs/README.md` row for `polyglot-sidecars.md` (S01 Q01 names "the closeout spec")? | No: not in the Owns cell. Listed as an open review item (D08). REVIEW FLAG for the orchestrator to extend Owns or give it to the docs pass. |
| Q02 | Which decode-error pattern wins (CROSS-SPEC R2 note: repositories vs apperrors)? | Not decided here (code outside Owns); recorded for the branch review. |
| Q03 | Should the journey reach canary promotion? | No (D04); one run, monitor, undeploy. |
| Q04 | The job-search spec has a human gate; is `waiting_approval` an acceptable end for step 5? | Yes (E07): the journey proves scheduling and a run start, not approval; approve/reject are S51/S53 rows. |
| Q05 | What if S59's seed persona already has a `gates:` block different from R10's list? | `writeJourneyPersona` writes exactly R10's list (D09), so each row controls its own gates and does not depend on the seed's choice. |

## 10. Verification
```bash
gofmt -l . && go build ./... && go vet ./... && go vet -tags e2e ./...
go test ./internal/app/... ./internal/cli/...
go test -tags e2e -run 'TestExec|TestUserJourneyFromIdeaToScheduledRun' -v ./tests/e2e/...
PATH="$(dirname "$(command -v go)"):/usr/bin:/bin" go test -tags e2e -run TestUserJourney -v ./tests/e2e/...   # SKIP: node >= 22.18 not available (when node is in neither folder)
grep -n "wire-wave-10" docs/features/002-forge-v1/README.md
grep -n "NOT RUN" docs/features/002-forge-v1/README.md
make verify
```

## 11. Research notes
- No new search: the journey reuses the repo's own e2e harness and scripted adapters (`.work/S73/research.md`).
