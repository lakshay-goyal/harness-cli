# S45 test manifest (wire wave 5)

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02 | TestNewAppWithDependenciesBuildsWaveFiveServices | internal/cli/cli_test.go | red: compile (undefined: App.GapService and the other seven wave-5 App fields) |
| T02 | R03 | TestRootCommandRegistersWaveFiveCommands | internal/cli/cli_test.go | red: compile (undefined: App.GapService and the other seven wave-5 App fields) (same package) |
| T03 | R03 | TestWaveFourCommandsStillRegisteredAfterWaveFive | internal/cli/cli_test.go | red: compile (undefined: App.GapService and the other seven wave-5 App fields) (same package). Guards behaviour that exists; red only through the package compile |
| T04 | R04 | (review-only: wave-5 errors wrapped in app.go) | internal/app/app.go | not a test; reviewer checks at feature-review |
| T05 | R05 | TestGapsWritesFilesAndDecideAdoptPassesResearch | tests/e2e/wave_05_e2e_test.go | red: compile (e2e package uses App.L1RunnerService); after compile the binary has no gaps command |
| T06 | R06 | TestGapsDecideRejectingAMustGapExitsSevenUntilOverridden | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T07 | R07 | TestDesignProposesThreeVariantsAndPicksB | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T08 | R10 | TestSimulateBeforeBuildExitsWithGateNotPassed | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T09 | R08 | TestDiffComparesTwoSavedVariants | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T11 | R11 | TestWiredLayerServicesRunOnACompiledProject | tests/e2e/wave_05_e2e_test.go | red: compile (undefined App.L1RunnerService, App.EdgeTestService); NOT RUN when node >= 22.18 is missing |
| T12 | R09 | TestDesignPickRefusesAVariantThatFailedLint | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T13 | R12 | (review-only: README lines) | docs/features/002-forge-v1/README.md, docs/features/README.md | not a test |
| T14 | R07 | TestDesignReviewsEachVariantWithTheScriptedJudge | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T15 | R01, E13 | TestNewAppWithDependenciesBuildsWaveFiveServicesWithABrokenCoreSetting | internal/cli/cli_test.go | red: compile (undefined: App.GapService and the other seven wave-5 App fields) (same package) |
| T16 | R03, E03, E14, E15 | TestForgeStartsWithASpacedProjectFolderAndARelativeForgeDirectory | tests/e2e/wave_05_e2e_test.go | red: compile (same package); green-before once compiled (guards start-up that already works) |
| T17 | R05, E17 | TestGapsRunTwiceKeepsOneValidGapsFile | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T18 | R05, E18 | TestGapsDecideTwiceExitsFourAndWritesNoSecondGate | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T19 | R05, E19 | TestGapsDecideWithAMissingAnswersFileExitsThree | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T20 | R07, E23 | TestDesignBeforeResearchPassedExitsFive | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T21 | R07, E24 | TestDesignWithAnUnsupportedVariantCountExitsTwo | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T22 | R07, E25, E26 | TestDesignPickWithABadLetterExitsTwoAndWithoutVariantsExitsThree | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T23 | R08, E30, E31 | TestDiffWithBadArgumentsExitsTwoAndWithoutVariantsExitsThree | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T24 | R10, E32 | TestSimulateWithABadWindowOrSeedExitsTwo | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |
| T25 | R03, E35 | TestRootCommandRegistersEachWaveFiveCommandOnce | internal/cli/cli_test.go | red: compile (undefined: App.GapService and the other seven wave-5 App fields) (same package) |
| T26 | R07, E07, E28 | TestDesignRunTwiceKeepsSpecEqualToThePickedVariant | tests/e2e/wave_05_e2e_test.go | red: compile (same package) |

## Edge-case decisions (step 2)

| edge | decision |
|---|---|
| E01 | covered: T11 skips with "node >= 22.18 not available" |
| E02 | covered: seeding helper sets today's UTC date (D10); used by T05-T07, T09, T12, T14 |
| E03, E14, E15 | new row T16 (start-up with spaced folder and relative FORGE_DIR). The simulate exit 2 for a foreign FORGE_DIR is not tested here: the guard order against the phase check (exit 5) is S44's, covered by S44 unit tests (R03) |
| E04 | out of scope: a prompt mismatch exits 9 and surfaces in every scripted row (T05-T07, T12, T14); pinning prompts to S37/S38 is their unit tests' job |
| E05 | covered: T12 |
| E06 | covered: S37 unit tests (spec §6) |
| E07, E28 | new row T26 (design run twice) |
| E08, E34 | covered: T08 |
| E09 | covered: S11 D11 and its test; every e2e row uses forgeEnvironment |
| E10 | out of scope: no seam injects a broken template or filepath.Abs failure; review-only T04 |
| E11 | covered: T01 (non-nil fields) and T05-T07 would panic on a nil dependency |
| E12 | out of scope: both lists come from unexported newLintRules; reviewer checks (Q02) |
| E13 | new row T15 |
| E16 | out of scope: the shared runner is unexported; reviewer checks R02 |
| E17 | new row T17 |
| E18, E22 | new row T18 (exit 4 per S37 R24); E22 covered by T06 |
| E19 | new row T19 |
| E20, E21, E27 | out of scope: input validation owned by S37/S38 unit and command tests (S37 E18/E19, R18, R21) |
| E23 | new row T20 |
| E24 | new row T21 |
| E25, E26 | new row T22 |
| E29 | out of scope: atomic writes are LocalFileStore's (tested there); pick order checks are S38's |
| E30, E31 | new row T23 |
| E32 | new row T24 (bad window or seed on a fresh project; validation runs before the phase guard per S44 R02) |
| E33 | same as E03 |
| E35 | new row T25 |
| E36 | covered: T03; help output of earlier commands is unchanged because only AddCommand lines are added |
| E37 | covered: D10 takes one UTC day; no fixed clock is possible in the real binary (accepted risk across midnight UTC) |
| E38 | covered: T11 |
| E39 | partly: T11 asserts 1..len(spec.Edges) edge results (the x-posting spec has data edges and control edges are reported as notes). A zero-edge spec is S43's unit test |
| E40 | applied: helpers are prefixed waveFive (waveFiveWriteScript, waveFiveSeedSignedXPostingProject, waveFiveBuildDesignScript); the spec's unprefixed names are renamed |
