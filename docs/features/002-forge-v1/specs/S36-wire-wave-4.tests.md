# S36 test manifest (wire wave 4)

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestNewAppWithDependenciesBuildsWaveFourServices | internal/cli/cli_test.go | red: compile (undefined: App.IntakeService, ResearchFacetService, QuoteVerifierService, SpecReviewService, DesignScoringService, CompileService, NodeRunner, NodeConfig) |
| T02 | R02 | TestRootCommandRegistersWaveFourCommands | internal/cli/cli_test.go | red: compile (same package as T01) |
| T03 | R02 | TestIntentCommandKeepsShowAndValidate | internal/cli/cli_test.go | red: compile (same package as T01) |
| T04 | R03 | review row (ErrBuildingApplication wrapping in app.go) | internal/app/app.go | not a test; checked in review |
| T05 | R04 | TestIntakeWithAnswerFileWritesDraft | tests/e2e/wave_04_e2e_test.go | red: assertion (unknown command "intake", exit 1) |
| T06 | R05 | TestIntakeWithAnswerFileMissingARequiredAnswerExitsTwo | tests/e2e/wave_04_e2e_test.go | red: assertion (exit 1, unknown command "intake") |
| T07 | R06 | TestIntakeWithClosedStdinExitsCancelledWithHint | tests/e2e/wave_04_e2e_test.go | red: assertion (exit 1, unknown command "intake") |
| T08 | R07 | TestIntakeRefusesAPurchasedListGoalWithExitCode8 | tests/e2e/wave_04_e2e_test.go | red: assertion (exit 1, unknown command "intake") |
| T09 | R08 | TestIntakeFailsClosedWhenTheClassifierAnswerIsMalformed | tests/e2e/wave_04_e2e_test.go | red: assertion (exit 1, unknown command "intake") |
| T10 | R09 | TestIntakeWithUseDefaultsRecordsAssumedSlots | tests/e2e/wave_04_e2e_test.go | red: assertion (exit 1, unknown command "intake") |
| T11 | R10 | TestIntentSignPassesTheGate | tests/e2e/wave_04_e2e_test.go | red: assertion (intake step exits 1, unknown command) |
| T12 | R11 | TestUserCanCompileTheXPostingSpec | tests/e2e/wave_04_e2e_test.go | red: assertion (exit 1, unknown command "compile") |
| T13 | R12 | TestCompileWithoutNodeExitsNine | tests/e2e/wave_04_e2e_test.go | red: assertion (exit 1 instead of 9) |
| T14 | R13 | TestCompiledProjectRunsTheSimulationHarness | tests/e2e/wave_04_e2e_test.go | red: assertion (compile exits 1; Node >= 22.18 was present, so not skipped; skips with "node >= 22.18 not available" otherwise = NOT RUN) |
| T15 | R14 | review row (README lists wave 4 commands) | docs/features/002-forge-v1/README.md, docs/features/README.md | not a test; checked in review |
| T16 | R15 | TestIntakeWithAnUnknownCoreExitsTwoNamingTheSetting | tests/e2e/wave_04_e2e_test.go | red: assertion (exit 1, unknown command "intake") |
| T17 | R16 | TestIntakeWithAMissingSidecarHomeExitsNine | tests/e2e/wave_04_e2e_test.go | red: assertion (exit 1, unknown command "intake") |

## Edge-case decisions (not already in spec section 7)

| edge case | decision |
|---|---|
| E01-E14 (spec E01-E13 mirrored) | covered by the spec rows named in the finder table (T05, T11, T12-T14, T16, T17) |
| E15, E16 | out of scope for a test: no env value makes `LoadNodeConfig` fail without a seam; covered by review row T04 |
| E17, E19, E20, E24, E26, E27 | out of scope: S29 and S19 own intake argument, answer-file and sign-guard behaviour; S36 only wires |
| E18 | out of scope: S29 and S04 own the YAML round trip |
| E21, E23 | out of scope: temp dirs have no spaces; path handling belongs to S19 and S34 |
| E22 | covered by S28 T01 (`AbsoluteProjectDirectory` is absolute) and spec D14; no new S36 row |
| E25 | out of scope: intake re-run policy belongs to S29 |
| E28 | covered by T11 regex (UTC format); S29 owns the conversion |
| E29 | partly covered by T11 (bytes unchanged); event log count is S29 R30 |
| E30-E35 | out of scope: S34 owns compile guards, target and out handling, write errors and Node version checks |
| E36 | out of scope: S34 T01 covers the unset and blank cases of `LoadNodeConfig` |
| E37 | out of scope: low risk |
| E38 | covered by T11 (sign re-runs the classifier with `max_uses` 0) |
| E39, E40 | covered by T14 (fires >= 1, scheduled spec) and spec D08 |

New rows added: 0.
