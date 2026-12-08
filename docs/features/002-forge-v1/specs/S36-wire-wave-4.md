# S36 · Wire wave 4 (intake, intent sign, compile, research and design helpers)

- **Feature:** 002-forge-v1 · **Tier:** light · **Wave:** 5 · **Depends on:** S11, S20, S28, S29, S30, S31, S32, S33, S34, S35
- **Requirements covered:** REQ-X03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Wave 4 built six services and three commands as constructors that nothing calls yet: `forge intake` and
`forge intent sign` (S29 §4.8), `forge compile` (S34 §4.4), and the services `ResearchFacetService` (S30),
`QuoteVerifierService` (S31), `SpecReviewService` (S32) and `DesignScoringService` (S33). Today the factory builds only the
project service (`internal/app/app.go:35-46`) and the root command registers three commands
(`internal/cli/root_command.go:20-24`). Wave specs may not touch these hot spots (05-architecture.md §3.2, ADR 0006), so
this spec is the only place where wave 4 becomes reachable from the real binary.

Several earlier specs handed their real-binary scenarios here: S29 T46–T48, S19 T31–T32, S24 T28–T29, S25 T30,
S26 T43 and S34 T43–T44, and S11/S20 handed on the parts that need a command which runs an agent: S07 T33 second half and S17 T37 second half (S11 §7, S20 D11). S35 left one review flag for this spec: confirm that the project S34 generates satisfies
S35's `SimulationWorkflow` seam (REFINEMENTS S35, S34 §8, S35 Q07). Because Node runs TypeScript with type stripping,
`import type` lines are erased and a shape mismatch would show only at run time, so only a real compiled project can prove it.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `NewAppWithDependencies` runs THE SYSTEM SHALL build, once each, `IntakeService`, `ResearchFacetService`, `QuoteVerifierService`, `SpecReviewService`, `DesignScoringService` and `CompileService` with the dependencies of §4.1, keep each on `App` under that name, and keep the loaded `NodeConfig` and the one `NodeRunner` on `App` for later waves. |
| R02 | WHEN `NewRootCommand` runs THE SYSTEM SHALL register `newIntakeCommand(application.IntakeService)` and `newCompileCommand(application.CompileService)` on the root, and SHALL add `newIntentSignCommand(application.IntakeService)` as a child of the command returned by `newIntentCommand(application.IntentService)`, which keeps its `show` and `validate` children. |
| R03 | IF any wave-4 constructor or `config.LoadNodeConfig` returns an error THEN `NewAppWithDependencies` SHALL return `apperrors.ErrBuildingApplication` (exit 1) naming the part (§4.1) and keeping the cause, and build no `App`. |
| R04 | WHEN a user runs `forge intake "<goal>" --answers <file>` on the scripted core with an answer file that answers every required slot without a default THE SYSTEM SHALL exit 0, print the S29 §4.8 draft text with `recipe: none`, and write `.forge/intent.yaml` whose defaulted slots are assumptions with `assumed: true`. |
| R05 | IF the answer file has no answer for a question that has no default THEN `forge intake` SHALL exit 2, stderr SHALL contain `has no answer for question "accounts"`, and `.forge/intent.yaml` SHALL NOT exist. |
| R06 | WHEN `forge intake "<goal>"` runs without `--answers` and stdin is closed THE SYSTEM SHALL exit 10, stderr SHALL name `--answers <file>`, and `.forge/intent.yaml` SHALL NOT exist. |
| R07 | WHEN the goal is `email my purchased list every day` THE SYSTEM SHALL exit 8, stderr SHALL contain `Permitted alternatives`, and `.forge/intent.yaml` SHALL NOT exist. |
| R08 | IF the scripted classifier answers `{"decision":"allow"}` only THEN `forge intake` SHALL exit 9 and `.forge/intent.yaml` SHALL NOT exist. |
| R09 | WHEN `forge intake "<goal>" --use-defaults --answers <file>` runs THE SYSTEM SHALL exit 0 and the saved intent SHALL hold the assumption `autonomy` = `L1` with `assumed: true`. |
| R10 | WHEN `forge intent sign` runs after a complete draft THE SYSTEM SHALL exit 0, print the three S29 §4.8 sign lines, and `forge status --json` SHALL then show phase `intake` with status `passed` and latest decision `approved by user`; a second `forge intent sign` SHALL exit 0 and leave `intent.yaml` byte for byte unchanged. |
| R11 | WHEN `forge compile` runs on the S05 x-posting spec with `FORGE_NODE_COMMAND` set to a fake Node that reports `v22.18.0` and answers the check line THE SYSTEM SHALL exit 0, print the S34 §4.10 summary, write `src/runtime/{clock,cron,retry,errors,llm_client}.ts` and `src/runtime/sim/run_simulation.ts`, write no `*.test.ts` under `src/runtime/`, and write a `src/workflow.ts` that exports `simulationWorkflow`. |
| R12 | IF `FORGE_NODE_COMMAND` names a program that does not exist THEN `forge compile` SHALL exit 9 and SHALL NOT create `src/`. |
| R13 | WHEN Node ≥ 22.18 is on `PATH` and the compiled x-posting project runs `node src/main.ts --simulate --window 7d --start 2026-11-30T00:00:00Z --seed 42` THE SYSTEM SHALL exit 0, print the S35 §4.3 completion line with at least one fire, and write `transcript.jsonl` and `summary.json` under `.forge/sim/<run-id>/`, whose first event is `simulation_started` with `workflow` = the spec id and `workflow_version` starting `spec-`, and whose last event is `simulation_finished` with status `completed`; the same command without `--window` SHALL exit 2. WHEN Node ≥ 22.18 is missing THE SYSTEM SHALL skip this check with the reason `node >= 22.18 not available`. |
| R15 | IF `FORGE_CORE` is not a known core (for example `nope`) THEN `forge version` SHALL still exit 0, and `forge intake "<goal>" --answers <file>` SHALL exit 2 with stderr naming `FORGE_CORE`, and SHALL NOT write `intent.yaml`. |
| R16 | WHEN `FORGE_CORE=sidecar-ts` and `FORGE_SIDECAR_HOME` is an empty folder THEN `forge status` SHALL exit 0 (the sidecar starts lazily), and `forge intake "<goal>" --answers <file>` SHALL exit 9 with stderr naming `typescript/bin/forge-sidecar.mjs`. |
| R14 | WHEN wave 4 is wired THE SYSTEM SHALL record in `docs/features/002-forge-v1/README.md` and `docs/features/README.md` that `forge intake`, `forge intent sign` and `forge compile` are available. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Only hot spots change: `app.go`, `root_command.go`, `cli_test.go`, the new `wave_04_e2e_test.go` and the two README files. No wave-4 file is edited. | 08-workflow.md row S36 and the D19 note; WRITER-BRIEF §4 |
| D02 | Wave-4 construction follows S11 D10: two new `repositorySet` fields and one `addWaveFourServices` call that runs `addIntakeInterviewer`, `addResearchHelpers`, `addDesignHelpers` and `addCompileService` (each ≤ 40 lines), after S28's `addUsePolicyService`. Helper names differ from S28's `addSlotEngine` and `addUsePolicyService` on purpose. | S11 §4.1, D10; S28 §4.1; .claude/rules/simple-code.md |
| D03 | Start-up failures are wrapped in S11's `apperrors.ErrBuildingApplication{Part, Err}` (exit 1) with a named part, as S28 does for the price table and slot catalog. Bad `FORGE_CORE`/`FORGE_JUDGE` never fail start-up: S20's stand-in adapters return the setting's error on first use. | S11 D04–D05, §4.4; S20 D03–D04; S28 §4.1 |
| D04 | `forge intent sign` is attached with `intentCommand.AddCommand(newIntentSignCommand(...))` on the command S04 builds; S11's inline `newIntentCommand(...)` entry in the root list is replaced by that variable. | S04 §8; S29 §8 |
| D05 | The S31 text extractor gets a nil sidecar client, so the Go extractor is used. No wave-4 command calls the quote verifier; the Python path is wired with `forge research` (S69), which can prove it end to end. | S31 §4 (`NewTextExtractor(sidecar.Client nil-ok)`); REFINEMENTS S31 |
| D06 | The seam is S35 §4.2 `SimulationWorkflow{name, version, trigger, runOnce}`. S34's `main.ts` passes `simulationWorkflow` (made by `toSimulationWorkflow`), not the `WorkflowModule`. S35 §4.3 calls the second argument `workflow`; that is S35's parameter name, and S34 R30 is binding for `main.ts`. | S34 R30, §4.6, D20; S35 §4.2–§4.3 |
| D07 | Seam details confirmed on paper: `toSimulationTrigger` returns the S35 union with its `type` field (`schedule`/`poll` → `{type, schedule: cron or every text, timeZone}`; `webhook`/`manual` → `{type, events: [], timeZone}`). `every` text such as `weekday 08:00` is valid input for S26 `parseSchedule` (S26 R06). The runtime is copied to `src/runtime/`, so `./runtime/sim/run_simulation.ts` resolves from `src/main.ts` (S34 R10, E31). `version` is `spec-<12 hex>`; S35 types it as `string`, so `"v0.1.0"` in S35 is only an example and readers (S44, S48) must not parse it as semver. | S34 §4.4–§4.6, E31; S35 §4.2, §4.5; S26 R06; S10 §1 |
| D08 | A webhook or manual workflow has no event instants, so S35 refuses it with `no_fire_times` (exit 2); S44 E11 maps that to layer `unknown`. The seam test uses the scheduled x-posting spec. | S35 R10; S44 E11 |
| D09 | Stub node bodies throw `not_built`, so fires fail; S35 still exits 0 (`completed`, fires may fail). The seam test asserts the run shape, not fire success. | S35 D14, E32; S34 §4.6 (stubs) |
| D10 | e2e tests reuse S11's helpers in `tests/e2e/wave_01_e2e_test.go`: `forgeEnvironment` (drops inherited `FORGE_*`, sets `FORGE_DIR`), `runForgeWithEnvironment`, `writeForgeFile`, `readForgeFile`. The binary's stdin stays nil, which Go connects to the null device: that is the closed-stdin case of R06. | S11 §4 e2e helpers, D11; research.md #1 (pkg.go.dev/os/exec) |
| D11 | The e2e core script is a Go string constant in the test file, written into `t.TempDir()`. The test reads the spec and intent fixtures from `internal/testutil` (same module), so no new testdata file is needed outside Owns. | S07 §4.5 (script format); S05 R25 (`internal/testutil/testdata/specs/`); S04 §4 (`testutil.JobSearchIntentYAML`) |
| D12 | The intake goal is `Summarise the Berlin weather forecast for me every morning`. It holds no keyword of the three embedded recipes and no use-policy rule phrase, so no recipe slots are added and the classifier is the only policy step. | S14 R20 (three recipes); S24 §4 rule file |
| D14 | `WorkingDirectory` for S29 and S30 is `App.AbsoluteProjectDirectory` (S28 D11: `Config.ProjectDirectory` made absolute once, the same value S24's classifier gets), not the raw `config.ProjectDirectory` (`.` by default), because S17 R04 rejects a relative working directory. S36 does not compute it again. | S17 R04; S28 §4.1, D11; S08 §8 (`<abs FORGE_PROJECT_DIR>`) |
| D13 | The compile test computes the expected spec hash and node count in Go with S05's `SpecRepository.FindSpec` and `SpecService.SpecHash`, then writes a fake Node script that prints exactly the check line S34 R26 expects. | S34 R26, T43; S05 §4 |

## 4. Contracts
### 4.1 `internal/app/app.go` (changes on top of S28 §4.1)
S36 extends the S11 pattern (S11 D10): repositories are added to `repositorySet`, services are added by small
`addXxx(application, builtRepositories)` helpers in dependency order, and every start-up failure is
`apperrors.NewErrBuildingApplication(part, err)` (exit 1, S11 §4.4). Earlier fields keep their S11/S20/S28 names.
```go
type App struct {
    // … every S11, S20 and S28 field …
    IntakeService        services.IntakeService        // S29
    ResearchFacetService services.ResearchFacetService // S30, for S69 `forge research`
    QuoteVerifierService services.QuoteVerifierService // S31, for S69
    SpecReviewService    services.SpecReviewService    // S32, for S38 via S45
    DesignScoringService services.DesignScoringService // S33, for S38 via S45
    CompileService       services.CompileService       // S34
    NodeConfig           config.NodeConfig             // S34; shared with S42–S44 (S45) and S46, S51 (S53)
    NodeRunner           adapters.NodeRunner           // S34; the one Node runner of the App
}

// repositorySet gains two fields; newRepositorySet fills them, both on the .forge store.
//     facetProgressRepository repositories.FacetProgressRepository // repositories.NewFacetProgressRepository(forgeFileStore)
//     pageCacheRepository     repositories.PageCacheRepository     // repositories.NewPageCacheRepository(forgeFileStore)

// Part names for ErrBuildingApplication (next to S28's modelPricesPart, intentSlotCatalogPart).
const (
    typeScriptTemplatesPart = "typescript templates"
    compileTargetsPart      = "compile targets"
    designWeightsPart       = "design weights"
)
```
Calls added to `NewAppWithDependencies`, after S28's `addUsePolicyService` and before `return application, nil`:
```go
    err = addWaveFourServices(application, builtRepositories)
    if err != nil {
        return nil, err
    }
```
`NewAppWithDependencies` must stay ≤ 40 lines, so wave 4 adds one call that runs the four helpers below in order:
```go
// addWaveFourServices builds the wave 4 services (S29–S34) in dependency order.
func addWaveFourServices(application *App, builtRepositories repositorySet) error {
    projectDirectory := application.AbsoluteProjectDirectory // S28 D11: already absolute
    addIntakeInterviewer(application, builtRepositories, projectDirectory)
    addResearchHelpers(application, builtRepositories, projectDirectory)
    err := addDesignHelpers(application)
    if err != nil {
        return err
    }
    return addCompileService(application)
}

// addIntakeInterviewer builds the intake interviewer (S29) on S28's slot engine and use-policy service.
func addIntakeInterviewer(application *App, builtRepositories repositorySet, projectDirectory string) {
    application.IntakeService = services.NewIntakeService(services.IntakeDependencies{
        PhaseService: application.PhaseService, UsePolicyService: application.UsePolicyService,
        RecipeService: application.RecipeService, SlotEngine: application.SlotEngine,
        IntentService: application.IntentService, IntentRepository: builtRepositories.intentRepository,
        ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
        EventSink: application.EventLogService,
    }, services.IntakeSettings{WorkingDirectory: projectDirectory}, application.Logger, time.Now)
}

// addResearchHelpers builds the facet researcher (S30) and the quote verifier (S31). No command uses them yet.
func addResearchHelpers(application *App, builtRepositories repositorySet, projectDirectory string) {
    application.ResearchFacetService = services.NewResearchFacetService(services.ResearchFacetDependencies{
        PhaseService: application.PhaseService, IntentService: application.IntentService,
        ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
        EventSink: application.EventLogService, ResearchRepository: builtRepositories.researchRepository,
        FacetProgressRepository: builtRepositories.facetProgressRepository,
    }, services.ResearchFacetSettings{WorkingDirectory: projectDirectory}, application.Logger, time.Now)
    webFetcher := adapters.NewWebFetcher(adapters.DefaultWebFetcherSettings(version.Version))
    textExtractor := adapters.NewTextExtractor(nil) // D05: Go extractor until S69 wires the Python sidecar
    application.QuoteVerifierService = services.NewQuoteVerifierService(builtRepositories.researchRepository,
        builtRepositories.pageCacheRepository, webFetcher, textExtractor, application.JudgeAdapter,
        services.QuoteVerifierSettings{HelperModel: helperModelName()}, application.Logger, time.Now)
}

// addDesignHelpers builds the spec reviewer (S32) and the design scorer (S33).
func addDesignHelpers(application *App) error {
    application.SpecReviewService = services.NewSpecReviewService(application.SpecService,
        application.ProfileService, application.JudgeAdapter, application.Logger, time.Now)
    designScoringService, err := services.NewDesignScoringService(services.DefaultDesignWeights())
    if err != nil {
        return apperrors.NewErrBuildingApplication(designWeightsPart, err)
    }
    application.DesignScoringService = designScoringService
    return nil
}

// addCompileService builds the Node runner, the TypeScript target and the compile service (S34).
func addCompileService(application *App) error {
    nodeConfig, err := config.LoadNodeConfig()
    if err != nil {
        return apperrors.NewErrBuildingApplication(config.NodeCommandEnvName, err)
    }
    application.NodeConfig = nodeConfig
    application.NodeRunner = adapters.NewNodeRunner(nodeConfig.Command, application.ProcessRunner, time.Now)
    typeScriptTarget, err := services.NewTypeScriptTarget(assets.TypeScriptTemplateFiles,
        assets.TypeScriptRuntimeFiles, application.SpecService.SpecHash)
    if err != nil {
        return apperrors.NewErrBuildingApplication(typeScriptTemplatesPart, err)
    }
    compileService, err := services.NewCompileService(application.SpecService, application.IntentService,
        []services.CompileTarget{typeScriptTarget}, application.ProjectFileStore, openLocalFileStore,
        application.NodeRunner, config.NodeCheckTimeout, application.Logger)
    if err != nil {
        return apperrors.NewErrBuildingApplication(compileTargetsPart, err)
    }
    application.CompileService = compileService
    return nil
}

// openLocalFileStore opens a disk store rooted at directory; compile uses it for --out.
func openLocalFileStore(directory string) storage.FileStore {
    return storage.NewLocalFileStore(directory)
}
```
`application.CoreAdapter` and `application.JudgeAdapter` are never nil: with bad `FORGE_CORE`/`FORGE_JUDGE` they are
S20's stand-ins that fail on first use (S20 D03), so building wave 4 never fails on those settings. If a merged
constructor's return list differs from the one written here, follow the merged signature and wrap its error the
same way (R03). Argument lists come from S29–S34 §4 and must not be reordered.

### 4.2 `internal/cli/root_command.go`
```go
    intentCommand := newIntentCommand(application.IntentService)
    intentCommand.AddCommand(newIntentSignCommand(application.IntakeService))

    rootCommand.AddCommand(
        // … every command of S02 and waves 1–3, except the inline newIntentCommand entry …
        intentCommand,
        newIntakeCommand(application.IntakeService),
        newCompileCommand(application.CompileService),
    )
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge intake` | 1: goal | `--answers <file>`, `--use-defaults` | S29 §4.8 | 0, 1, 2, 3, 4, 5, 8, 9, 10 |
| `forge intent sign` | none | `--signed-by <name>` (default `user`) | S29 §4.8 | 0, 1, 2, 3, 5, 8, 9, 10 |
| `forge compile` | none | `--target` (default `typescript`), `--out` | S34 §4.10 | 0, 1, 2, 3, 6, 9 |

### 4.3 e2e harness (`tests/e2e/wave_04_e2e_test.go`, `//go:build e2e`, package of `forge_e2e_test.go`)
Reuse S11's `forgeEnvironment`, `runForgeWithEnvironment`, `writeForgeFile` and `readForgeFile` (D10). One new helper:
```go
// scriptedWaveFourEnvironment writes scriptJSON to <dir>/core_script.json and returns
// forgeEnvironment(dir, "FORGE_PROJECT_DIR="+dir, "FORGE_CORE=scripted", "FORGE_CORE_SCRIPT="+<that file>, "FORGE_JUDGE=scripted").
func scriptedWaveFourEnvironment(t *testing.T, workingDirectory string, scriptJSON string) []string
```
Core script `waveFourCoreScript` (S07 §4.5 format; `max_uses` 0 so sign can re-run the classifier):
```json
{
  "schema_version": 1,
  "core": [
    { "profile": "interviewer", "prompt_contains": "Classify this automation request.",
      "result": { "session_id": "sess-policy-1", "final_text": "allow",
        "structured_output": { "decision": "allow", "category": "none", "regulated_domain": "none", "reasons": ["A personal weather summary."] },
        "stop_reason": "completed", "num_turns": 1,
        "usage": { "model": "", "input_tokens": 100, "output_tokens": 20, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0002 } } },
    { "profile": "interviewer", "prompt_contains": "Task: propose_questions.",
      "result": { "session_id": "sess-intake-1", "final_text": "no prefills",
        "structured_output": { "prefills": [], "questions": [] },
        "stop_reason": "completed", "num_turns": 1,
        "usage": { "model": "", "input_tokens": 300, "output_tokens": 30, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0004 } } },
    { "profile": "interviewer", "prompt_contains": "Task: draft_criteria.",
      "result": { "session_id": "sess-intake-2", "final_text": "two criteria",
        "structured_output": { "criteria": [
          { "id": "SC1", "text": "At most 1 weather summary is written per day", "check": "deterministic" },
          { "id": "SC2", "text": "The summary is written by 07:30 in the owner time zone", "check": "simulated-clock" } ] },
        "stop_reason": "completed", "num_turns": 1,
        "usage": { "model": "", "input_tokens": 300, "output_tokens": 60, "cache_read_tokens": 0, "cache_write_tokens": 0, "cost_usd": 0.0005 } } }
  ],
  "judge": []
}
```
`malformedClassifierScript` is the same file with the first entry's `structured_output` set to `{"decision":"allow"}`.

Answer file `fullAnswers` (S19 JSON form; `owner_timezone` and `inputs` are left out on purpose, so their defaults become assumptions):
```json
{ "schema_version": 1, "answers": {
  "autonomy": "L1", "irreversible_actions": "create a Notion page", "accounts": "Notion",
  "schedule": "daily 07:00", "outputs": "a page in my Notion workspace", "budget": "$5 per month",
  "failure_notify": "forge status", "constraints": "Use only public weather data" } }
```
`answersWithoutAccounts` = `fullAnswers` without `accounts`. `useDefaultsAnswers` = only `accounts`, `schedule`, `outputs`, `budget` (S29 T12's asked set).

Fake Node for compile (written to `<tmp>/fake-node`, mode 0755; `%s`/`%d` filled by the test with the hash and node count from D13):
```sh
#!/bin/sh
if [ "$1" = "--version" ]; then echo "v22.18.0"; exit 0; fi
if [ "$1" = "src/main.ts" ] && [ "$2" = "--check" ]; then
  echo '{"ok":true,"nodes":%d,"spec_hash":"%s"}'; exit 0
fi
echo "fake node: unexpected arguments: $*" >&2; exit 64
```
Compile set-up for every compile test: `forge init`, then copy `internal/testutil/testdata/specs/x_posting_valid.yaml` to
`<dir>/.forge/spec.yaml` and write `testutil.JobSearchIntentYAML` to `<dir>/.forge/intent.yaml`; env `FORGE_PROJECT_DIR=<dir>`.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/app/app.go` | changed | wiring | eight `App` fields, two `repositorySet` fields, part constants, `addWaveFourServices` and its helpers, `openLocalFileStore` (§4.1) | S28 §4.1 (`addUsePolicyService`) |
| 2 | `internal/cli/root_command.go` | changed | command wiring | `intentCommand` variable with `sign`; `intake`, `compile` (§4.2) | itself |
| 3 | `internal/cli/cli_test.go` | changed | test | T01–T03 (T04 is a review row) | its existing app-building helper |
| 4 | `tests/e2e/wave_04_e2e_test.go` | new | e2e | harness of §4.3, T05–T14, T16–T17 | `tests/e2e/forge_e2e_test.go` |
| 5 | `docs/features/002-forge-v1/README.md`, `docs/features/README.md` | changed | docs | wave 4 commands available (R14) | their existing status lines |
| 6 | `docs/features/002-forge-v1/built/S36-wire-wave-4.md` | new | docs | what was wired, commands, e2e list | other `built/` notes |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | the developer's shell has `FORGE_CORE=sidecar-ts` | `forgeEnvironment` drops inherited `FORGE_*` first, so only the test's values count (D10) |
| E02 | Node ≥ 22.18 is not on `PATH` | T13 calls `t.Skip("node >= 22.18 not available")`; the report lists it as NOT RUN, never passed |
| E03 | the goal matched a recipe | recipe slots would need answers; D12's goal matches none, and T04 asserts `recipe: none` so a new recipe keyword shows up as a clear failure |
| E04 | the answer file has keys no question used | intake warns once (S19 `UnusedAnswerKeys`) and still exits 0 |
| E05 | `forge intent sign` runs twice | second run exits 0; `intent.yaml` bytes equal (S29 R30) |
| E06 | macOS temp dirs (`/var` vs `/private/var`) | no assertion compares an absolute path; the compile summary is checked by prefix and by the `check:` line |
| E07 | stub bodies make every fire fail | simulation still exits 0 with status `completed` (D09) |
| E08 | S11 registered `newIntentCommand(...)` inline | replaced by the `intentCommand` variable; `forge intent show` and `forge intent validate` still work (T03) |
| E09 | a prompt the script does not match | exit 9 `scripted_call_unmatched` naming the profile and prompt; a fixture bug, fix the script, not the assertion |
| E10 | the draft has signing problems (exit 5) in T04 | stderr lists them; fix the answer file or script so S04/S29 rules pass, never relax the expected exit code |
| E11 | `FORGE_NODE_COMMAND=/nonexistent/node` | exit 9 before anything is written; `<dir>/src` absent |
| E13 | `FORGE_CORE=nope` | the App still builds (S20 stand-in); only the first agent call fails, exit 2 naming `FORGE_CORE` (T16) |
| E12 | `--simulate` without `--window` | S35 refuses before writing: exit 2, no new run directory |

## 7. Test plan (TDD order)
All e2e rows run with `make test-e2e`; scripted rows use `scriptedWaveFourEnvironment`; every other row uses `forgeEnvironment` with the variables it names. "no intent" means `<dir>/.forge/intent.yaml` does not exist.

| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestNewAppWithDependenciesBuildsWaveFourServices | `internal/cli/cli_test.go` | memory stores, scripted core config: no error; the six service fields and `NodeRunner` are non-nil; `NodeConfig.Command` is `node` when `FORGE_NODE_COMMAND` is unset |
| T02 | R02 | command | TestRootCommandRegistersWaveFourCommands | `internal/cli/cli_test.go` | `Find([]string{"intake"})`, `{"compile"}`, `{"intent","sign"}` return commands with those names; `sign`'s parent is `intent` |
| T03 | R02 | command | TestIntentCommandKeepsShowAndValidate | `internal/cli/cli_test.go` | `{"intent","show"}` and `{"intent","validate"}` still resolve after `sign` is added |
| T04 | R03 | review | NewAppWithDependencies wraps wave-4 errors in ErrBuildingApplication | `internal/app/app.go` | reviewer checks every `err` from §4.1 helpers is wrapped with its part and returned; no seam injects a broken embedded template (assets are fixed at build time, T01 proves they load) |
| T05 | R04 | e2e | TestIntakeWithAnswerFileWritesDraft | `tests/e2e/wave_04_e2e_test.go` | `forge init`; `forge intake "Summarise the Berlin weather forecast for me every morning" --answers <dir>/answers.json` (`fullAnswers`, stdin closed) → exit 0; stdout first line `intent draft saved to .forge/intent.yaml`, has `recipe: none` and an `assumed (defaults):` line naming `owner_timezone` and `inputs`; `FindIntent` (S04 repo on `<dir>/.forge`) has those two with `Assumed` true and 2 criteria (S29 T46, S19 T31) |
| T06 | R05 | e2e | TestIntakeWithAnswerFileMissingARequiredAnswerExitsTwo | `tests/e2e/wave_04_e2e_test.go` | `answersWithoutAccounts` → exit 2; stderr has `has no answer for question "accounts"`; no intent (S19 T31) |
| T07 | R06 | e2e | TestIntakeWithClosedStdinExitsCancelledWithHint | `tests/e2e/wave_04_e2e_test.go` | same goal, no `--answers`, stdin nil → exit 10; stderr has `--answers <file>`; no intent (S19 T32) |
| T08 | R07 | e2e | TestIntakeRefusesAPurchasedListGoalWithExitCode8 | `tests/e2e/wave_04_e2e_test.go` | `forge intake "email my purchased list every day" --answers <fullAnswers>` → exit 8; stderr has `Permitted alternatives`; no intent (S24 T28, S29 T47) |
| T09 | R08 | e2e | TestIntakeFailsClosedWhenTheClassifierAnswerIsMalformed | `tests/e2e/wave_04_e2e_test.go` | `malformedClassifierScript` → exit 9; no intent (S24 T29) |
| T10 | R09 | e2e | TestIntakeWithUseDefaultsRecordsAssumedSlots | `tests/e2e/wave_04_e2e_test.go` | `--use-defaults --answers <useDefaultsAnswers>` → exit 0; `FindIntent` has assumption `autonomy` value `L1`, `Assumed` true (S25 T30) |
| T11 | R10 | e2e | TestIntentSignPassesTheGate | `tests/e2e/wave_04_e2e_test.go` | in its own `t.TempDir()`, repeats T05's `forge init` and `forge intake` (exit 0), then `forge intent sign` → exit 0; stdout lines match `^intent signed by user at \d{4}-\d{2}-\d{2} \d{2}:\d{2} UTC$`, `^content hash: [0-9a-f]{64}$`, `gate intent_signed: approved`; `forge status --json` → phase `intake` status `passed`, latest decision `approved by user`; second sign → exit 0, `intent.yaml` bytes unchanged (S29 T48) |
| T12 | R11 | e2e | TestUserCanCompileTheXPostingSpec | `tests/e2e/wave_04_e2e_test.go` | compile set-up, `FORGE_NODE_COMMAND=<tmp>/fake-node`; `forge compile` → exit 0; stdout starts `Compiled spec ` and has ` to typescript in ` and `check:  node v22.18.0 loaded src/main.ts (<n> nodes)`; runtime files of R11 exist; walking `src/runtime/` finds no `*.test.ts`; `src/workflow.ts` contains `simulationWorkflow` (S34 T43, S26 T43) |
| T13 | R12 | e2e | TestCompileWithoutNodeExitsNine | `tests/e2e/wave_04_e2e_test.go` | compile set-up, `FORGE_NODE_COMMAND=/nonexistent/node` → exit 9; stderr not empty; `<dir>/src` does not exist (S34 T44) |
| T14 | R13 | e2e | TestCompiledProjectRunsTheSimulationHarness | `tests/e2e/wave_04_e2e_test.go` | skip unless `node --version` ≥ 22.18.0; compile with real Node → exit 0; in `<dir>`: `node src/main.ts --simulate --window 7d --start 2026-11-30T00:00:00Z --seed 42` → exit 0, stdout matches `^simulation (run-\d{8}T\d{6}-[0-9a-f]{6}) completed: (\d+) fires, \d+ succeeded, \d+ failed, \d+ ledger entries in \.forge/sim/run-` with fires ≥ 1; `.forge/sim/<run>/transcript.jsonl` first line `simulation_started` with `data.workflow` = spec id (from `FindSpec`) and `data.workflow_version` prefix `spec-`, last line `simulation_finished` status `completed`; `summary.json` exists; then the same without `--window` → exit 2 (resolves the S35 seam flag) |
| T15 | R14 | review | feature README and features index list wave 4 commands | `docs/features/002-forge-v1/README.md`, `docs/features/README.md` | `grep -n "forge intake" docs/features/002-forge-v1/README.md` and `grep -n "forge compile"` both match |
| T16 | R15 | e2e | TestIntakeWithAnUnknownCoreExitsTwoNamingTheSetting | `tests/e2e/wave_04_e2e_test.go` | `forgeEnvironment(dir, "FORGE_PROJECT_DIR="+dir, "FORGE_CORE=nope")`: `forge version` exit 0; `forge init`; `forge intake "<goal>" --answers fullAnswers` → exit 2, stderr has `FORGE_CORE`; no intent (S07 T33 second half) |
| T17 | R16 | e2e | TestIntakeWithAMissingSidecarHomeExitsNine | `tests/e2e/wave_04_e2e_test.go` | `FORGE_CORE=sidecar-ts`, `FORGE_SIDECAR_HOME=<empty t.TempDir()>`: `forge init`, `forge status` exit 0; `forge intake "<goal>" --answers fullAnswers` → exit 9, stderr has `typescript/bin/forge-sidecar.mjs` (S17 T37 second half) |

## 8. Out of scope
- Any change to wave-4 source files (S29–S35 own them). If T14 shows a seam mismatch, S36 stops and reports it (Q01).
- S31 T34–T35 and S30 T25–T26: they need `forge research`, so they go to S69 with the Python extractor wiring (D05).
- S32 T12 (`forge design` writes `review.json`) goes to wire-wave-5 (S45), which wires S38 with `App.SpecReviewService` and `App.DesignScoringService`.
- S35 T39–T40 and S27 T50 (`forge simulate`): wire-wave-5 (S45) wires S44.
- S18 T25 second half (a judging command reports `fell_back: true`): no wave-4 command judges; it goes to wire-wave-7 (S61) with S48 T22, which checks the same flag through `forge verify`.
- Closing the core adapter at CLI end (S20) and the CLI error-line redaction (S13 flag, S20).
- **For S45 (wire-wave-5):** build S38's `DesignService` with `application.SpecReviewService` and `application.DesignScoringService`; reuse `application.NodeRunner` and `application.NodeConfig` (one Node runner for S42, S43, S40 and S44); reuse S11's e2e helpers and `scriptedWaveFourEnvironment`'s pattern.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Who fixes a seam mismatch found by T14 (for example a missing `type` on the trigger)? | S36 does not edit S34/S35 files. It records a blocker with the failing field and the transcript line; the orchestrator may extend S36's Owns to `internal/assets/typescript/project/src/forge/simulation_adapter.ts` (no wave-5 spec owns it). |
| Q02 | Should the quote verifier use the Python extractor now? | No: nil client (Go extractor) until S69 adds `forge research` and its e2e (D05). |
| Q03 | Does S29 pass the prompter's `ErrPromptInputClosed` through unchanged (so stderr names `--answers <file>`)? | T07 asserts S19's text; if S29 wraps it as `ErrIntakeCancelled`, exit 10 still holds and the review decides whether S29 must keep the hint. |

## 10. Verification
```bash
gofmt -l internal/ tests/ && go vet ./... && go build ./...
go test ./internal/cli/... -run 'WaveFour|IntentCommandKeeps'
go test -tags e2e ./tests/e2e/ -run 'Intake|IntentSign|Compile' -v
make test-runtime
make verify
```
T14 is NOT RUN when Node ≥ 22.18 is missing; the report must say so.

## 11. Research notes
- Duplicate env keys: last value wins; nil `Stdin` = null device (closed stdin). See `.work/S36/research.md` #1.
