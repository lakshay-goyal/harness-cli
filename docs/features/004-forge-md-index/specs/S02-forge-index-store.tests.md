# S02 · forge-index-store · test manifest

Written by `feature-tdd` on 2026-12-11 in worktree `../harness_cli-worktrees/004-S02` (branch `feature/004-S02-forge-index-store`).
Every row below is red now. All four packages fail to compile because the production names do not exist yet.
The rows that change `LocalFileStore.WriteFile` behaviour were also run in a scratch copy of `internal/storage` that had today's
`WriteFile` and stubs only for the missing names (`temporaryFilePath` = `<file>.tmp`, as today). The behavioural red reason
quoted for those rows comes from that run.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R04.6 | TestForgeIndexErrorsHaveTheirExitAndErrorCodes | internal/apperrors/sharederrors/forge_index_errors_test.go | red: compile, undefined `NewErrWritingForgeIndex` / `NewErrReadingForgeIndex` |
| T02 | R04.6 | TestWrappingForgeIndexErrorsKeepsTheCause | internal/apperrors/sharederrors/forge_index_errors_test.go | red: compile, undefined `ErrWritingForgeIndex` / `ErrReadingForgeIndex` |
| T03 | R06.1 | TestForgeIndexHeaderTemplateHasElevenLinesAndEachTokenOnce | internal/assets/forge_index_assets_test.go | red: compile, undefined `assets.ForgeIndexHeaderTemplate` |
| T04 | R04.3 | TestForgeIndexRepositoryReportsWhetherFORGEmdExists | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile, undefined `NewForgeIndexRepository` |
| T04b | R04.7 | TestForgeIndexRepositoryReturnsTheStoreExistsError | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T05 | R04.4 | TestForgeIndexRepositoryFindTextOfAMissingFileIsNotExist | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T06 | R04.4 | TestForgeIndexRepositoryFindTextReturnsTheBytesUnchanged | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T07 | R04.4 | TestForgeIndexRepositoryReturnsTheStoreReadError | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T08 | R04.2 | TestForgeIndexRepositoryReturnsTheStoreWriteError | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T09 | R04.5 | TestForgeIndexRepositoryStorageLocationNamesFORGEmd | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T10 | R04.1 | TestForgeIndexRepositoryWritesFORGEmdInAProjectFolderWithSpaces | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T11 | R06.1 | TestForgeIndexRepositorySavesTheFifteenLineInitFile | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile, undefined `sharedmodels.ForgeIndex`, `assets.ForgeIndexHeaderTemplate` |
| T12 | R06.2 | TestForgeIndexRepositoryRendersEachPointOnItsOwnLineInOrder | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T13 | R06.2 | TestForgeIndexRepositoryWritesTheHeadingOnlyWhenThereAreNoPoints | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package); includes X26 |
| T14 | R12.1 | TestForgeIndexRepositorySplitsUserTextAndTheForgeBlock | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T15 | R12.3 | TestForgeIndexRepositoryRoundTripKeepsEveryByte | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package); includes X24 |
| T16 | R12.4 | TestForgeIndexRepositoryWithoutABlockKeepsAllTextAsUserText | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T17 | R12.4 | TestForgeIndexRepositoryAppendsTheBlockAfterOneBlankLine | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package); includes X27 |
| T18 | R12.2 | TestForgeIndexRepositoryDropsNonPointLinesAndDuplicatePaths | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T19 | R12.7 | TestForgeIndexRepositoryParsesPointLineVariants | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package); includes X20 |
| T20 | R12.5 | TestForgeIndexRepositoryPairsTheLastStartMarkerWithTheNextEndMarker | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package); includes E22, X16–X19, X25 |
| T20 | R12.5 | TestForgeIndexRepositoryKeepsEveryUserLineAfterADanglingStartMarkerIsSaved | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package); the "saved then re-read" half of T20 (E06) |
| T21 | R12.6 | TestForgeIndexRepositoryWritesLineBreaksInAPointAsSpaces | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T22 | R12.8 | TestForgeIndexRepositoryKeepsALongFileWhole | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package); includes X23 |
| T23 | R04.11 | TestLocalFileStoreIsSymbolicLinkSeesTheLinkItself | internal/storage/link_check_test.go | red: compile, `(*LocalFileStore).IsSymbolicLink` undefined |
| T23 | R04.11 | TestLocalFileStoreIsSymbolicLinkDoesNotRefuseAFileUnderALinkedRoot | internal/storage/link_check_test.go | red: compile (same package); the E28 half of T23 |
| T24 | R04.11 | TestLocalFileStoreIsSymbolicLinkReturnsOtherLstatErrors | internal/storage/link_check_test.go | red: compile (same package) |
| T25 | R04.11 | TestAsLinkCheckingFileStoreKeepsLinkCheckersAndReportsNoLinkForOthers | internal/storage/link_check_test.go | red: compile, undefined `AsLinkCheckingFileStore`, `LinkCheckingFileStore` |
| T26 | R04.8 | TestForgeIndexRepositoryRefusesToReadFORGEmdThroughALink | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile, undefined `storage.ErrSymbolicLink` |
| T27 | R04.8, R04.12 | TestForgeIndexRepositoryChecksForALinkBeforeEveryRead | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T28 | R04.9 | TestForgeIndexRepositoryReportsALinkedFORGEmdAsExistingWithoutFollowingIt | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T29 | R04.8, R04.9 | TestForgeIndexRepositoryReturnsTheLinkCheckError | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T30 | R04.10 | TestForgeIndexRepositorySaveReplacesALinkAndKeepsItsTarget | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package) |
| T31 | R04.12 | TestForgeMdLinkedToASecretIsNeitherInlinedNorRewritten | tests/e2e/ (S06) | not written here: e2e, handed to S06 |
| T32 | R04.13, R04.14 | TestLocalWriteFileNeverWritesThroughALinkAtTheTemporaryPath | internal/storage/local_file_store_test.go | red: compile; behaviour on today's code: all 3 rows fail, "expected FORGE.md to be a regular file" (the link at FORGE.md.tmp is renamed onto FORGE.md) |
| T33 | R04.15 | TestLocalWriteFileGivesTheFileTheStoreFileMode | internal/storage/local_file_store_test.go | red: compile; behaviour on today's code: stale-0666 row fails, "expected mode -rw-r--r--, got -rw-rw-rw-"; the new file, 0600 and 0444 (X07) rows pass today (guards) |
| T34 | R04.14 | TestLocalWriteFileIsNotBlockedByStaleTemporaryFiles | internal/storage/local_file_store_test.go | red: compile; behaviour on today's code: 0444 row fails "FORGE.md.tmp: permission denied", folder row fails "FORGE.md.tmp: is a directory"; the `.write-STALE.tmp` row passes today (guard) |
| T35 | R04.16 | TestLocalWriteFileLeavesNoTemporaryFileWhenItFails | internal/storage/local_file_store_test.go | red: compile; behaviour on today's code: non-empty-folder row fails, "FORGE.md.tmp" is left behind; the read-only-root and closed-file rows pass against the stub (guards) |
| T36 | R04.17 | TestLocalWriteFileTemporaryNamesAreSkippedByListFiles | internal/storage/local_file_store_test.go | red: compile; behaviour against today's name: no `.write-` prefix, the same path twice, the name grows with the target (254 bytes) |
| T37 | R04.4 | TestForgeIndexRepositoryReturnsTheDiskReadErrorForAnUnreadableFORGEmd | internal/repositories/sharedrepositories/forge_index_repository_test.go | red: compile (same package). New row from X29/X30 |

## Edge cases from `edge-case-finder` (X01–X34), verified into the plan
| id | decision |
|---|---|
| X06 | covered by T30 (real `LocalFileStore`, the target is a link, rename replaces it) |
| X07 | new case in T33 (replacing a 0444 file) |
| X16, X17, X18, X19, X25 | new cases in T20 |
| X20 | new cases in T19 (backtick in the path, `` `: `` in the description, `*` bullet, tab after the dash, no space after the colon, trailing whitespace) |
| X23 | new case in T22 (one 1 MiB line; no `bufio.Scanner` limit) |
| X24 | new case in T15 (invalid UTF-8 and NUL round-trip) |
| X26 | new case in T13 (`HasForgeBlock` true, nil `Points`) |
| X27 | new case in T17 (`TextAfterBlock` written right after an appended block) |
| X29, X30 | new row T37 (FORGE.md is a folder; FORGE.md mode 0000, skipped as root and on Windows) |
| X04, X05, X11, X13, X14, X33 | already covered: `go.mod:3` (Go 1.24, `rand.Text`), OQ13 (clash fails closed), `os.File.Write` contract, R04.16, E46/D47, E45 |
| X01 | out of scope: `ListFiles` hiding every `*.tmp` name is pre-existing (`local_file_store.go:156,211`) and unchanged |
| X02 | out of scope: a crash leaves a dot-file the user may see in `git status`, as `FORGE.md.tmp` does today; never cleaned (D47) |
| X03 | out of scope: `agent_sdk_eval_runner.go:300-313` walk, already listed in spec section 5 |
| X08, X09 | out of scope: `fullPath` and the folder of the temporary file are unchanged from today; the rename stays in one folder |
| X10 | out of scope: an empty relative path is not a caller pattern; same behaviour class as today (`<root>.tmp` outside the root) |
| X12 | out of scope: no fsync, same as today; "atomic" means against a process crash |
| X15 | out of scope: covered in spirit by T10 + T35 (`assertNoTemporaryFilesLeft`) |
| X21, X22 | out of scope: R12.3 limits the byte-for-byte round trip to rendered blocks with paths without `` `: ``; normalising descriptions is S03's |
| X28, X31, X32, X34 | out of scope: each call builds a new slice; the repository only uses the constant name; callers never pass a nil store; no clock is used |
