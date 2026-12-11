# S03 · forge-index-service · test manifest

Written by `feature-tdd` on 2026-12-11 in worktree `../harness_cli-worktrees/004-S03` (branch `feature/004-S03-forge-index-service`).
Every row is red now: `internal/mappers/sharedmappers` and `internal/services/shared` fail to compile because
`ToNewForgeIndex`, `NewForgeIndexService`, `ForgeIndexSettings`, `ForgeIndexService`, `ForgeFolderPathFromProjectRoot` and `IndexPointsForPhase` do not exist yet.
Tests use the real merged S02 repository on `storage.NewMemoryFileStore()`.

## Carried review notes (specs/.work/S03/review-round3.md)
- F01 into T08 (blank and `.forge/` input give the `.forge` points); F03 into new T28 (log capture); F06 into T19/T21 (exists-failing store); F07 into new T29 (forge folder moved between phases).
- F02, F04, F05 (D51), F08 need no test.

## Edge cases added by edge-case-finder (verified into the plan)
| id | case | disposition |
|---|---|---|
| N02 | FORGE.md is a symbolic link | new row T30 (init keeps it; read and add give `ErrReadingForgeIndex` with `storage.ErrSymbolicLink`, not "missing") |
| N05, N06 | forge folder is the project's parent (`..`, `../x`); relative or blank inputs | folded into T07 |
| N13, N14 | NBSP-only goal; goal that looks like a heading | folded into T03 and T02 |
| N15, N16 | create twice; FORGE.md absent after a failed save | folded into T12 and T13 |
| N18, N19 | unknown or `Intake`-case phase; returned slice is fresh | folded into T08 |
| N21 | `LineCount` equals the real line breaks stored | folded into T11 |
| N22 | logging of the create failure and none for add/read | new row T28 (overrides spec section 8 "Asserting log lines"; carries F03) |
| N01 | free text inside the Forge block is dropped when the block is rewritten | out of scope: S02 repository design (`forge_index_repository.go` `collectIndexPoints`); recorded for the human |
| N04 | forge folder holding a line break does not round-trip | out of scope: known limit |
| N07 | symlinked roots (`/tmp` vs `/private/tmp`) | out of scope: known limit |
| N08, N09, N10, N11, N12 | spaces in folder, FORGE_DIR move, differently spelled paths, duplicate lines, empty or inverted block | N09 is T29; the rest are covered by S02 rows or left as known limits |
| N17, N20 | create race after the exists check; nil logger | out of scope: known limit |

## Rows
| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R05.1 | TestToNewForgeIndexPutsTheGoalOnTheLineUnderGoal | internal/mappers/sharedmappers/forge_index_mapper_test.go | red: does not compile, undefined production symbols |
| T02 | R05.2, E02, E03 | TestToNewForgeIndexWritesLineBreaksInTheGoalAsSpaces | internal/mappers/sharedmappers/forge_index_mapper_test.go | red: does not compile, undefined production symbols |
| T03 | R05.3, E01 | TestToNewForgeIndexUsesThePlaceholderForAnEmptyGoal | internal/mappers/sharedmappers/forge_index_mapper_test.go | red: does not compile, undefined production symbols |
| T04 | R06.1, E18, E20, E25 | TestToNewForgeIndexFillsTheForgeFolderAndTheInitPoint | internal/mappers/sharedmappers/forge_index_mapper_test.go | red: does not compile, undefined production symbols |
| T05 | E04 | TestToNewForgeIndexDoesNotExpandTokensTypedInTheGoal | internal/mappers/sharedmappers/forge_index_mapper_test.go | red: does not compile, undefined production symbols |
| T06 | R11.1 | TestToNewForgeIndexTextBeforeBlockHasElevenLines | internal/mappers/sharedmappers/forge_index_mapper_test.go | red: does not compile, undefined production symbols |
| T07 | R06.3, E17-E19, E23 | TestForgeFolderPathFromProjectRoot | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T08 | R06.2, E20 | TestIndexPointsForPhaseListsTheFixedPoints | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T09 | R06.4, R07.1, D24 | TestIndexPointsNeverNameAPathAnAgentMayNotRead | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T10 | R04.1, R11.1, E20 | TestCreateForgeIndexWritesTheFifteenLineInitFile | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T11 | R11.1, R05, E01-E03 | TestCreateForgeIndexAlwaysWritesFifteenLines | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T12 | R04.2, E06 | TestCreateForgeIndexKeepsAnExistingFile | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T13 | R04.3, E08 | TestCreateForgeIndexReturnsWritingErrorWhenSaveFails | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T14 | R04.3, E07 | TestCreateForgeIndexReturnsWritingErrorWhenTheExistsCheckFails | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T15 | R12.1 | TestAddIndexPointsForPhaseAddsThePhasePointsAfterTheInitPoint | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T16 | R12.2, E10 | TestAddIndexPointsForPhaseTwiceChangesNothing | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T17 | R12.1, E11 | TestAddIndexPointsForPhaseReplacesAPointInPlace | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T18 | R12.3, E13, E14 | TestAddIndexPointsForPhaseKeepsUserTextByteForByte | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T19 | R12.5, E09, F06 | TestAddIndexPointsForPhaseDoesNothingWithoutAFile | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T20 | R12.4, E12 | TestAddIndexPointsForPhaseAppendsABlockToAUserFile | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T21 | R12.5, E15, F06 | TestAddIndexPointsForPhaseSkipsPhasesWithoutPoints | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T22 | R12.6, E21, E24 | TestAddIndexPointsForPhaseReturnsTypedErrors | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T23 | R07.1, F02 | TestForgeBlockAfterEveryPhaseHasAtMostEighteenLines | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T24 | R07.1, E16 | TestAddIndexPointsForPhaseDoesNotCutALongFile | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T25 | R04.4, E22 | TestReadForgeIndexTextReturnsTheTextOrEmpty | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T26 | R04.4 | TestReadForgeIndexTextReturnsReadingErrorOnOtherFailures | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T27 | R12, R05, E05 | TestInitFileWithAMarkerLookingGoalStillGrowsOneBlock | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T28 | R04.3, R04.4, R12.6, F03 | TestForgeIndexServiceLogsOnlyTheCreateSaveFailure | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T29 | R12.1, D17, F07 | TestAddIndexPointsForPhaseAfterTheForgeFolderMovedKeepsOldPointsAndAddsNewOnes | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
| T30 | R04.4, R12.6, D28, D42 | TestForgeIndexServiceTreatsASymbolicLinkAsAnExistingFileThatCannotBeRead | internal/services/shared/forge_index_service_test.go | red: does not compile, undefined production symbols |
