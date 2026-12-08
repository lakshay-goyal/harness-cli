# S28 · Wire wave 3

- **Feature:** 002-forge-v1 · **Tier:** light · **Wave:** 4 · **Depends on:** S20, S21, S22, S23, S24, S25, S26, S27
- **Requirements covered:** REQ-X03
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
Wave 3 adds the verify-report model (S21), cost projection with rule L0-08 (S22), six L0 policy rules (S23), the
use-policy classifier (S24), the intake slot engine (S25) and the TypeScript runtime (S26, S27). None of them may
edit `app.go` or the `Makefile` (05-architecture.md §3.2). So after wave 3 `forge lint` still runs only the two
graph rules that S20 registered (`newLintRules`, S20 §4.1), the cost, use-policy and slot services are not built,
and `make test-runtime` runs only `internal/assets/typescript/runtime` (S02 §4.9 and Q04), so TypeScript tests that
later specs add next to other assets would be reported NOT RUN (REVIEW FLAG from S43). This spec wires wave 3 into
the S11/S20 shape, makes `forge lint` run all nine L0 rules, widens `test-runtime`, and adds the real-binary tests
that wave 3 handed to wire-wave-3. Wave 3 adds no command, so `root_command.go` does not change.

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the App is built THE SYSTEM SHALL build `CostService` from `services.NewCostService(assets.ModelPricesJSON, time.Now)` before the lint service. IF it returns an error THEN the App SHALL not build and SHALL return `ErrBuildingApplication` with part `model prices` (exit 1). |
| R02 | WHEN the lint service is built THE SYSTEM SHALL pass, in rule-id order, L0-01 `NewDAGRule()`, L0-02 `NewBindingsRule()`, L0-03 `NewExternalWriteRule()`, L0-04 `NewAutonomyGateRule()`, L0-05 `NewLiteralSecretsRule(application.SecretScanner)`, L0-06 `NewRateLimitClaimRule()`, L0-07 `NewTraceabilityRule()`, L0-08 `NewCostBudgetRule(application.CostService)` and L0-09 `NewDataEgressRule()`, all built by `newLintRules`. |
| R03 | WHEN the App is built THE SYSTEM SHALL load `services.LoadIntentSlotCatalog(assets.IntentSlotsYAML)` and build `SlotEngine` from it. IF loading fails THEN the App SHALL not build and SHALL return `ErrBuildingApplication` with part `intent slot catalog` (exit 1). |
| R04 | WHEN the App is built THE SYSTEM SHALL build `UsePolicyService` with `App.CoreAdapter`, `App.EventLogService` as its event sink, `UsePolicySettings{RulesJSON: assets.UsePolicyRulesJSON, VerdictSchemaJSON: assets.UsePolicyVerdictSchemaJSON, HelperModel: <FORGE_HELPER_MODEL>, WorkingDirectory: <Config.ProjectDirectory made absolute>}`, the logger and `time.Now`, and keep that absolute folder on `App.AbsoluteProjectDirectory`. IF making it absolute fails THEN the App SHALL not build and SHALL return `ErrBuildingApplication` naming `FORGE_PROJECT_DIR` (exit 1). |
| R05 | IF `config.LoadCoreConfig()` fails while the helper model is read THEN THE SYSTEM SHALL use `config.DefaultHelperModel` and still build the App, because the core stand-in (S20 D03) already returns that error on the first classifier call. |
| R06 | WHEN `make test-runtime` runs THE SYSTEM SHALL run every `*.test.ts` file under `internal/assets/typescript` (runtime, project, tests and any later folder) with `node --test`, and still print `typescript-runtime: NOT RUN (<reason>)` when Node ≥ 22.18 is missing. |
| R07 | WHEN `make test-e2e` runs THE SYSTEM SHALL run one real-binary test for each wave 3 row handed to wire-wave-3: S22 T19, S23 T21 and S25 T29. |
| R08 | WHEN this spec is merged THE SYSTEM SHALL add the wave 3 row and wave 3's handed-on rows to `## Wiring status` in the feature README. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | The rule list is in rule-id order L0-01 … L0-09 in the one function `newLintRules(costService, secretScanner)`. S12 sorts findings itself; a fixed order keeps the `rules` count and any per-rule output stable. | S20 D02; S12 §4 (sorted report); S22 §4.8; S23 §4.10 |
| D02 | L0-05 gets the App's `SecretScanner` (S20) instead of a new `services.NewSecretScanner()`, so one scanner serves logs, events, the error line and lint. It satisfies `lintrules.LiteralSecretFinder` (`FindLiteralSecrets`). | S23 §4.10, §4 (`LiteralSecretFinder`); S13 §4 (`SecretScanner`); S20 §4.1 |
| D03 | `CostService` is built before the lint service, because L0-08 needs it. The cost service satisfies `lintrules.MonthlyCostProjector` (`ProjectMonthlyCost`). | S22 §4 (`CostService`, `MonthlyCostProjector`) |
| D04 | Failures of the two embedded assets (`ModelPricesJSON`, `IntentSlotsYAML`) stop start-up with `ErrBuildingApplication` (exit 1) and keep the cause. They are bugs in the binary, not user input. | S22 §4.8 ("a returned error stops start-up (exit 1)"); S25 §4.2 and Q07; S11 §4.4 |
| D05 | The helper model is read through a small `helperModelName()` that falls back to `config.DefaultHelperModel` when the core settings are bad. The error is not lost: the core stand-in returns it on the first `Run` (S20 D03). This keeps `forge version` working with `FORGE_CORE=nope` (S11 R05). | S24 §4 (`HelperModel` from S07 core config); S07 §4 (`DefaultHelperModel`); S20 D03 |
| D06 | `UsePolicyService` and `SlotEngine` are only built and kept on `App`; S36 hands them to S29's `IntakeService`. No command is registered for wave 3. | S24 §8; S25 §8 |
| D07 | `make test-runtime` changes its suite folder from `internal/assets/typescript/runtime` to `internal/assets/typescript` and its command to `node --test "**/*.test.ts"`. Templates end in `.tmpl` (`edge.test.ts.tmpl`, `eval_runner.ts.tmpl`), so every `*.test.ts` there is a real test. This replaces S02 Q04's default. | REFINEMENTS S43 REVIEW FLAG; S02 §4.9, Q04; S43 §4 (`edge.test.ts.tmpl`); 08-workflow.md D19 (wire specs own `Makefile`); `.work/S28/research.md` |
| D08 | S21, S26 and S27 add nothing to wire. Their real-binary rows wait for the commands that use them: S21 T24 → S61, S26 T43 → S36, S27 T50 → S45. S24 T28–T29 and S25 T30 need `forge intake` → S36. | S21 §8; S26 §8; S27 §8; S24 §7; S25 §7 |
| D09 | S22 T19 and S23 T21 named `tests/e2e/forge_e2e_test.go`, which no wire spec owns (05-architecture.md §3.2). They go into `tests/e2e/wave_03_e2e_test.go`. S22 T19 uses S23's x-posting intent and claims, because with all nine rules the job-search intent does not match the x-posting spec. | 05-architecture.md §3.2; S23 §4.8 |
| D10 | The e2e tests seed `.forge/` through the real repositories (`repositories.NewIntentRepository`, `repositories.NewResearchRepository` on `storage.NewLocalFileStore`), so the files are written exactly as Forge writes them. | S04 §4 (`SaveIntent`); S06 §4 (`AppendClaims`); S11 D12 |
| D11 | `UsePolicySettings.WorkingDirectory` is `filepath.Abs(Config.ProjectDirectory)`, the same folder S11 gives the tool gate, because S24 sends it as `AgentRunRequest.WorkingDirectory` and S17 R04 rejects a relative one. It is kept on `App.AbsoluteProjectDirectory` so the test can check it and later wire specs pass the same value to other agent runs. | S24 §4 (`WorkingDirectory`, required, absolute), §8; S17 R04; S11 R04 |

## 4. Contracts

### 4.1 App (`internal/app/app.go`, changes on top of S20 §4.1)
```go
type App struct {
    // … every S11 and S20 field …
    CostService              services.CostService      // S22
    SlotEngine               services.SlotEngine       // S25
    UsePolicyService         services.UsePolicyService // S24
    AbsoluteProjectDirectory string                    // Config.ProjectDirectory made absolute (D11)
}

func NewAppWithDependencies(appConfig config.Config, forgeFileStore storage.FileStore,
    projectFileStore storage.FileStore, appLogger *slog.Logger) (*App, error) {
    application := &App{Config: appConfig, Logger: appLogger, ProjectFileStore: projectFileStore,
        SecretScanner: services.NewSecretScanner()}
    builtRepositories := newRepositorySet(forgeFileStore, projectFileStore)
    addProjectServices(application, builtRepositories)
    addContractServices(application, builtRepositories)
    addEventLogService(application, builtRepositories)
    err := addAgentServices(application, builtRepositories)
    if err != nil {
        return nil, err
    }
    err = addCostService(application)
    if err != nil {
        return nil, err
    }
    addLintService(application, builtRepositories) // now calls newLintRules(application.CostService, application.SecretScanner)
    addRecipeService(application, builtRepositories)
    addAgentAdapters(application)
    err = addSlotEngine(application)
    if err != nil {
        return nil, err
    }
    err = addUsePolicyService(application)
    if err != nil {
        return nil, err
    }
    return application, nil
}

// addCostService builds the cost service from the embedded price table (S22).
func addCostService(application *App) error {
    costService, err := services.NewCostService(assets.ModelPricesJSON, time.Now)
    if err != nil {
        return apperrors.NewErrBuildingApplication(modelPricesPart, err)
    }
    application.CostService = costService
    return nil
}

// newLintRules lists every L0 rule in rule-id order (D01). Each wire spec appends its wave's rules here.
func newLintRules(costService services.CostService, secretScanner services.SecretScanner) []lintrules.Rule {
    return []lintrules.Rule{
        lintrules.NewDAGRule(),                        // L0-01 (S12)
        lintrules.NewBindingsRule(),                   // L0-02 (S12)
        lintrules.NewExternalWriteRule(),              // L0-03 (S23)
        lintrules.NewAutonomyGateRule(),               // L0-04 (S23)
        lintrules.NewLiteralSecretsRule(secretScanner), // L0-05 (S23)
        lintrules.NewRateLimitClaimRule(),             // L0-06 (S23)
        lintrules.NewTraceabilityRule(),               // L0-07 (S23)
        lintrules.NewCostBudgetRule(costService),      // L0-08 (S22)
        lintrules.NewDataEgressRule(),                 // L0-09 (S23)
    }
}

// addSlotEngine loads the embedded intent slot catalog and builds the slot engine (S25).
func addSlotEngine(application *App) error {
    catalog, err := services.LoadIntentSlotCatalog(assets.IntentSlotsYAML)
    if err != nil {
        return apperrors.NewErrBuildingApplication(intentSlotCatalogPart, err)
    }
    application.SlotEngine = services.NewSlotEngine(catalog)
    return nil
}

// addUsePolicyService builds the use-policy classifier. It needs CoreAdapter and EventLogService,
// so it runs after addAgentAdapters. Its run needs an absolute working directory (S24, S17 R04; D11).
func addUsePolicyService(application *App) error {
    workingDirectory, err := filepath.Abs(application.Config.ProjectDirectory)
    if err != nil {
        return apperrors.NewErrBuildingApplication(config.ProjectDirectoryEnvName, err)
    }
    application.AbsoluteProjectDirectory = workingDirectory
    usePolicySettings := services.UsePolicySettings{
        RulesJSON:         assets.UsePolicyRulesJSON,
        VerdictSchemaJSON: assets.UsePolicyVerdictSchemaJSON,
        HelperModel:       helperModelName(),
        WorkingDirectory:  workingDirectory,
    }
    application.UsePolicyService = services.NewUsePolicyService(application.CoreAdapter,
        application.EventLogService, usePolicySettings, application.Logger, time.Now)
    return nil
}

// helperModelName returns FORGE_HELPER_MODEL. With bad core settings it returns the default model:
// the core stand-in already fails the first call with that setting's error (D05).
func helperModelName() string {
    coreConfig, err := config.LoadCoreConfig()
    if err != nil {
        return config.DefaultHelperModel
    }
    return coreConfig.HelperModel
}

const (
    modelPricesPart       = "model prices"
    intentSlotCatalogPart = "intent slot catalog"
)
```
Build order (S11 steps 0–4, S20 steps, then):

| step | builds | needs |
|---|---|---|
| 4b | `CostService` | `assets.ModelPricesJSON`, `time.Now` |
| 5 | `SpecLintService` with nine rules | `CostService`, `SecretScanner`, S20's repositories |
| 8 | `SlotEngine` | `assets.IntentSlotsYAML` |
| 9 | `AbsoluteProjectDirectory`, `UsePolicyService` | `Config.ProjectDirectory`, step 7 `CoreAdapter`, step 3 `EventLogService`, `assets.UsePolicyRulesJSON`, `assets.UsePolicyVerdictSchemaJSON`, `FORGE_HELPER_MODEL` |

`internal/cli/root_command.go` and `internal/cli/execute.go` do not change.

### 4.2 Makefile (`test-runtime`)
```make
test-runtime: ## Run every TypeScript asset test under internal/assets/typescript (NOT RUN when node is missing)
	./scripts/run_or_not_run.sh typescript-runtime internal/assets/typescript node 22.18 node --test "**/*.test.ts"
```
The label stays `typescript-runtime`, so the output lines of S02 §4.8 do not change. `verify` keeps `test-runtime`.

### 4.3 Changed output
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge lint` | none | `--file`, `--json` | `Lint spec.yaml: PASS · 0 errors · <n> warnings · 9 rules` (was `2 rules`); findings may now carry `L0-03` … `L0-09` | 0, 1, 2, 3, 6 |
| any command | — | — | `Error: could not start forge: model prices: <cause>` or `…: intent slot catalog: <cause>` if an embedded asset is broken | 1 |
| `make test-runtime` | — | — | `typescript-runtime: passed` / `FAILED` / `NOT RUN (<reason>)` | 0, non-zero on failure |

### 4.4 e2e (`tests/e2e/wave_03_e2e_test.go`)
Reuses S11's `forgeEnvironment`, `runForgeWithEnvironment`, `writeForgeFile`. Adds:
```go
// seedXPostingProject writes the S05 x-posting spec as .forge/spec.yaml, the S23 x-posting intent (with its
// budget set to budgetUSDPerMonth) through the intent repository, and the S23 claims through the research
// repository, all on storage.NewLocalFileStore(<workingDirectory>/.forge).
func seedXPostingProject(t *testing.T, workingDirectory string, budgetUSDPerMonth float64)
```
It sets `intent.Budget.LLMUSDPerMonth = budgetUSDPerMonth` on `testutil.NewXPostingIntent()` (S04 §4 `IntentBudget`),
calls `SaveIntent`, then `AppendClaims(testutil.NewXPostingClaims())`. The default budget in the tests is 15, the
fixture's own value.

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `internal/app/app.go` | changed | wiring | §4.1 | itself (S20 shape) |
| 2 | `internal/cli/cli_test.go` | changed | test | T01–T03 | itself |
| 3 | `Makefile` | changed | build | §4.2 | itself |
| 4 | `tests/e2e/wave_03_e2e_test.go` | new | e2e | §4.4 helper and T04–T06 | `tests/e2e/wave_02_e2e_test.go` |
| 5 | `docs/features/002-forge-v1/README.md` | changed | docs | `## Wiring status`: wave 3 row; handed-on rows of D08; note that `test-runtime` now covers all of `internal/assets/typescript` | itself |
| 6 | `docs/features/002-forge-v1/built/S28-wire-wave-3.md` | new | docs | what was wired, the nine-rule list, the Makefile change | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | `FORGE_CORE=nope` | App builds; `UsePolicyService` gets `claude-haiku-5-5`; its first classifier call returns `ErrInvalidInput` naming `FORGE_CORE` (from the core stand-in) |
| E02 | `FORGE_HELPER_MODEL=claude-sonnet-5-5`, valid core settings | `UsePolicySettings.HelperModel == "claude-sonnet-5-5"` |
| E11 | command tests build the App with `config.Config{}` (`ProjectDirectory` empty) | `AbsoluteProjectDirectory` is the test's working folder, absolute; it is the classifier's `WorkingDirectory` (D11) |
| E12 | `filepath.Abs` fails | `Error: could not start forge: FORGE_PROJECT_DIR: <cause>`, exit 1; not forced in tests (S11 Q01) |
| E03 | x-posting spec, x-posting intent (budget 15), x-posting claims | `forge lint` exit 0, stdout has `PASS` and `9 rules` |
| E04 | same, budget 0.01 | `forge lint` exit 6, stdout has `error L0-08`, stderr one `Error:` line |
| E05 | the S05 §4.6 seeded-defect files `lint_l0_03_external_write_unprotected.yaml`, `lint_l0_04_missing_human_gate.yaml`, `lint_l0_05_literal_secret.yaml`, `lint_l0_06_rate_limit_unknown_claim.yaml`, `lint_l0_07_criterion_uncovered.yaml`, `lint_l0_09_egress_undeclared.yaml`, read with `testutil.SpecTestdata`, copied into `.forge/` and run with `--file` | each exit 6 with `error L0-0n` for its own rule |
| E06 | the `lint_l0_05` file holds a literal key | stdout and stderr never contain `sk-ant` |
| E07 | `forge version` in an empty `t.TempDir()` | exit 0, stderr empty (slot catalog and prices load at start) |
| E08 | broken embedded prices or slot catalog | `Error: could not start forge: model prices: …` or `intent slot catalog: …`, exit 1; not forced in tests (Q01) |
| E09 | Node missing or older than 22.18 | `make test-runtime` prints `typescript-runtime: NOT RUN (…)` and exits 0 |
| E10 | a `*.test.ts` added later under `internal/assets/typescript/tests/nodes/` | runs with `make test-runtime` without a Makefile change |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01, R03, R04 | command | TestNewAppWithDependenciesBuildsEveryWaveThreeService | `internal/cli/cli_test.go` | no error; `CostService`, `SlotEngine`, `UsePolicyService` non-nil; `filepath.IsAbs(AbsoluteProjectDirectory)` and it equals `filepath.Abs("")` (E11) |
| T02 | R05 | command | TestAppBuildsWithBadCoreSettingsAndTheDefaultHelperModel | `internal/cli/cli_test.go` | `t.Setenv("FORGE_CORE", "nope")`; `NewAppWithDependencies` returns no error and a non-nil `UsePolicyService` (E01) |
| T03 | R02 | command | TestLintThroughTheAppRunsAllNineRules | `internal/cli/cli_test.go` | memory `.forge` store seeded like §4.4 (spec, x-posting intent, claims); `RunWithApp(…, "lint")` exits 0 and stdout has `9 rules`; with budget 0.01 exits 6 with `error L0-08` |
| T04 | R03, R07 | e2e | TestForgeStartsWithTheEmbeddedSlotCatalog | `tests/e2e/wave_03_e2e_test.go` | S25 T29 / E07 |
| T05 | R02, R07 | e2e | TestLintCatchesEachSeededPolicyDefect | `tests/e2e/wave_03_e2e_test.go` | S23 T21: `seedXPostingProject(t, dir, 15)`; `forge lint` exit 0 (E03); table over the six E05 files → exit 6 and `error L0-0n` (E05); the `lint_l0_05` run never prints `sk-ant` (E06) |
| T06 | R01, R02, R07 | e2e | TestLintReportsProjectedCostOverBudget | `tests/e2e/wave_03_e2e_test.go` | S22 T19: budget 15 → exit 0; `seedXPostingProject(t, otherDir, 0.01)` → exit 6, stdout has `error L0-08` (E04) |
| T07 | R06 | build check | none (Makefile check) | `Makefile` | `make test-runtime` prints exactly one `typescript-runtime:` line; with `PATH=/usr/bin:/bin` and no node there it prints `NOT RUN (node is not installed)` (E09); `grep -n 'internal/assets/typescript node 22.18 node --test "\*\*/\*.test.ts"' Makefile` prints the line |
| T08 | R08 | doc check | none (reviewer check) | `docs/features/002-forge-v1/README.md` | `grep -n "wire-wave-3" docs/features/002-forge-v1/README.md` prints the wave 3 row and its handed-on rows |

## 8. Out of scope
- Any command for S21, S22, S24, S25, S26, S27 (none exist); their later rows (D08).
- Handing `SlotEngine` and `UsePolicyService` to `IntakeService` and registering `forge intake` / `forge intent sign` (S36).
- REVIEW FLAGS not about wiring: S23 fixtures outside its Owns file; hash format (S04/S05 vs S14). They are
  fixed in the review pass (S22's errors already moved to `internal/apperrors/cost_errors.go`, S22 D15). This spec only uses their exported names.

REVIEW FLAGS this spec resolves:
- "make test-runtime covers only runtime/" (REFINEMENTS S43): resolved by R06 / D07.
- "S22/S23 rules registration": resolved by R02 / D01–D03.
- "S23 wire with `services.NewSecretScanner()`": the App's one scanner is used instead (D02).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | How do we test the start-up failure for broken embedded assets (E08)? | Not forced: the assets are compiled into the binary and `NewAppWithDependencies` takes no asset parameters. S22's and S25's own tests cover bad documents; the wiring returns the error, never drops it. |
| Q02 | Should a bad `FORGE_HELPER_MODEL` value stop start-up? | No: `LoadCoreConfig` only trims it and blank means the default (S07 R02), and the model name is checked by the core at run time. |

## 10. Verification
```bash
gofmt -l . && go build ./... && go vet ./... && go vet -tags e2e ./...
go test ./internal/app/... ./internal/cli/...
go test -tags e2e -run 'TestForgeStartsWithTheEmbeddedSlotCatalog|TestLintCatchesEachSeededPolicyDefect|TestLintReportsProjectedCostOverBudget' -v ./tests/e2e/...
make test-runtime                                   # typescript-runtime: passed / FAILED / NOT RUN (<reason>)
PATH=/usr/bin:/bin make test-runtime                # NOT RUN (node is not installed) when node is not in /usr/bin
FORGE_CORE=nope ./bin/forge version; echo "exit $?"  # exit 0
grep -n "wire-wave-3" docs/features/002-forge-v1/README.md
make verify
```

## 11. Research notes
- One glob for every asset test, no hand-kept list (`.work/S28/research.md` items 1–2).
