# S28 wire-wave-3: test manifest

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R03, R04 | TestNewAppWithDependenciesBuildsEveryWaveThreeService | internal/cli/cli_test.go | red: compile (application.CostService, SlotEngine, UsePolicyService, AbsoluteProjectDirectory undefined) |
| T02 | R05 | TestAppBuildsWithBadCoreSettingsAndTheDefaultHelperModel | internal/cli/cli_test.go | red: compile (application.UsePolicyService undefined) |
| T03 | R02 | TestLintThroughTheAppRunsAllNineRules | internal/cli/cli_test.go | red: compile (same package); once it compiles it fails on `9 rules` (now 2) |
| T04 | R03, R07 | TestForgeStartsWithTheEmbeddedSlotCatalog | tests/e2e/wave_03_e2e_test.go | green-before: guards start-up behaviour that already works (`forge version`, exit 0, empty stderr); must stay green |
| T05 | R02, R07 | TestLintCatchesEachSeededPolicyDefect | tests/e2e/wave_03_e2e_test.go | red: assertion (clean project prints `2 rules`, not `9 rules`) |
| T06 | R01, R02, R07 | TestLintReportsProjectedCostOverBudget | tests/e2e/wave_03_e2e_test.go | red: assertion (budget 0.01 exits 0, expected 6 with error L0-08) |
| T07 | R06 | TestMakefileRunsEveryTypeScriptAssetTest (Makefile grep; manual `make test-runtime` checks stay in spec section 10) | tests/e2e/wave_03_e2e_test.go | red: assertion (Makefile still points at internal/assets/typescript/runtime) |
| T08 | R08 | none (reviewer grep of README) | docs/features/002-forge-v1/README.md | not a Go test; checked in review |
| T09 | R04, R05, D05 (new, E02 E03 E04 E05 E40) | TestHelperModelNameReadsTheEnvironmentOrFallsBackToTheDefault | internal/app/app_wave_three_test.go | red: compile (package app: tests call newLintRules with two arguments, and app has no AbsoluteProjectDirectory) |
| T10 | R04, D11 (new, E07 E08 E40) | TestAppKeepsTheProjectDirectoryAsOneAbsolutePath | internal/app/app_wave_three_test.go | red: compile (application.AbsoluteProjectDirectory undefined) |
| T11 | R02, D01 (new, E15 E16) | TestNewLintRulesListsTheNineRulesInRuleIdOrder (replaces S20 T27, which asserted 2 rules) | internal/app/app_lint_rules_test.go | red: compile (too many arguments in call to newLintRules) |
| T12 | R05, D05 (new, E01) | TestForgeVersionStartsWithABadCoreSetting | tests/e2e/wave_03_e2e_test.go | green-before: guards start-up behaviour that already works (FORGE_CORE=nope, version exits 0); must stay green |

## Edge-case decisions (step 2)

| edge case | decision |
|---|---|
| E01 (FORGE_CORE=nope) | covered: spec E01, T02; new T12 adds the real-binary check. The first-call error is S20/S24 territory |
| E02 | new row T09 |
| E03 (blank or whitespace helper model) | blank/unset: T09 row "unset". Whitespace: out of scope, S07 owns trimming and its test says models are not trimmed |
| E04 | new row T09 (scripted core without a script) |
| E05 (helperModelName reads the environment) | T09 and T02 use `t.Setenv`; T01 and T03 use the ambient value, which only affects the model name, not asserted |
| E06 | covered: spec E11, T01 |
| E07 | new row T10 (relative path, space) |
| E08 (made absolute twice) | out of scope for tests: both calls run in one process in one build; T10 proves the final value is absolute and correct |
| E09 (filepath.Abs failure unreachable) | out of scope: not forceable (spec E12, Q01) |
| E10 (relative FORGE_DIR) | out of scope: S11 owns store roots; e2e runs set an absolute FORGE_DIR |
| E11 (broken embedded assets) | out of scope: spec Q01 |
| E12 (nil on failure) | out of scope: failure paths are not forceable (Q01); T01 checks success |
| E13 (build order) | covered: T03 and T05 would panic or miss L0-08 if the order were wrong |
| E14 | covered: T02 |
| E15 | new row T11 |
| E16 | handled: the existing S20 T27 in app_lint_rules_test.go is rewritten as T11 for the new signature and nine rules. The `2 rules` strings in lint_command_test.go and lint_mapper_test.go use fake reports and stay valid |
| E17 (scanner identity) | out of scope: not observable without production hooks; T05 proves L0-05 works |
| E18 | covered: spec E06, T05 |
| E19 (lint with no intent) | out of scope: S12 and S22 own missing-input behaviour |
| E20 (budget 0 or negative) | out of scope: S22 owns boundary values; T06 only uses values far from the threshold (also E21) |
| E21 | covered: T06 uses 15 and 0.01 only |
| E22, E23 | out of scope: S12 regression; its tests use fake services and a fixed rule count |
| E24 | covered: T05 uses `t.TempDir()` and a file name without spaces |
| E25 | partly covered: T05 asserts each file's own rule; "other rules quiet" is out of scope |
| E26 | covered: `testutil.SpecTestdata` fails with a clear message |
| E27 | covered: `seedXPostingProject` calls `t.Fatalf` on any error |
| E28 | handled: `seedXPostingProject` fails if `.forge` already exists |
| E29 | covered: T04 |
| E30 | already handled: `forgeEnvironment` drops every inherited `FORGE_*` variable (wave 1 T06) |
| E31, E32 | T07 checks the Makefile line; `**/*.test.ts` matching and `.tmpl` exclusion verified at execute time with `make test-runtime` |
| E33, E34, E35 | covered by spec section 10 commands (build check), not Go tests |
| E36 | T08 |
| E37, E38 | handled: new names use the prefix `waveThree`, or the spec's `seedXPostingProject`; grep showed no clash |
| E39 | covered: T06 counts `Error:` lines |
