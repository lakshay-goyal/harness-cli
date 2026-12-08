# S06 research artifacts: test manifest

All rows are red now. The package `internal/repositories` (and `internal/testutil`, which also breaks `internal/cli`, `internal/services` and `internal/storage` test builds that import it) fails to compile until the S06 models, errors and repository exist.
Red reason for every row: compile (undefined: `models.Claim`, `models.Gap`, `models.GapList`, `models.ReferenceWorkflow`, `apperrors.NewErrResearchFileCorrupt`, `NewResearchRepository`, `encodeClaimLine`, ...).

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R18 | TestResearchErrorsReportTheirExitAndErrorCodes | internal/repositories/research_repository_errors_test.go | red: compile (undefined: apperrors.NewErrResearchFileCorrupt) |
| T02 | R18 | TestWrappingResearchErrorsUnwrapToTheirCause | internal/repositories/research_repository_errors_test.go | red: compile (undefined: apperrors.NewErrSavingResearch) |
| T03 | R10 | TestPRDExampleClaimLineRoundTripsByteForByte | internal/repositories/research_repository_test.go | red: compile (undefined: models.Claim, encodeClaimLine) |
| T04 | R01, R04 | TestAppendClaimsThenFindClaimsReturnsThemInOrder | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T05 | R01 | TestAppendClaimsWritesAllLinesInOneAppend | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T06 | R02 | TestAppendClaimsWithNoClaimsWritesNothing | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T07 | R03 | TestAppendClaimsReturnsTheStorageErrorWhenAppendFails | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T08 | R05 | TestFindClaimsWithoutAFileReturnsAnEmptyList | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T09 | R04 | TestFindClaimsReadsTheAcceptedLineShapes | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T10 | R06 | TestFindClaimsRejectsACorruptLineWithItsLineNumber | internal/repositories/research_repository_test.go | red: compile (undefined: apperrors.ErrResearchFileCorrupt) |
| T11 | R07 | TestFindClaimsRejectsANewerClaimVersion | internal/repositories/research_repository_test.go | red: compile (undefined: apperrors.ErrUnsupportedResearchVersion) |
| T12 | R04 | TestClaimsWithLongUnicodeQuotesAndTimesRoundTrip | internal/repositories/research_repository_test.go | red: compile (undefined: models.Claim) |
| T13 | R09 | TestReplaceClaimsOverwritesTheWholeFile | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T14 | R09, R17 | TestResearchWritesKeepThePreviousFileWhenWriteFails | internal/repositories/research_repository_test.go | red: compile (undefined: ResearchRepository) |
| T15 | R11 | TestSaveReferenceThenFindReferenceReturnsTheSameSteps | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T16 | R12 | TestSaveGapsThenFindGapsReturnsTheSameDecisions | internal/repositories/research_repository_test.go | red: compile (undefined: models.Gap) |
| T17 | R11, R12 | TestSaveResearchFilesWritesVersionAndEmptyListsWithoutChangingTheCaller | internal/repositories/research_repository_test.go | red: compile (undefined: models.GapList) |
| T18 | R13 | TestFindReferenceAndGapsWithoutAFileReturnNotExist | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T19 | R14 | TestFindGapsAndReferenceRejectCorruptOrNewerFiles | internal/repositories/research_repository_test.go | red: compile (undefined: ResearchGapsFile) |
| T20 | R15 | TestSaveGapsAndReferenceWithNilReturnInvalidInput | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T21 | R16 | TestSaveBriefStoresTheMarkdownUnchanged | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T22 | R08 | TestResearchFindsReturnTheStorageErrorWhenReadFails | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T23 | R19 | TestResearchTestBuildersRoundTripThroughTheRepository | internal/repositories/research_repository_test.go | red: compile (undefined: testutil.NewTestClaim chain, models.*) |
| T24 | R05, R04 | TestFindClaimsWithAnEmptyFileReturnsAnEmptyList | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T25 | R04, R06, D05 | TestFindClaimsTreatsExtraNewlinesAndBareCarriageReturnsAsBlankLines | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T26 | R06 | TestFindClaimsRejectsMoreCorruptLineShapes | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T27 | R04, R06 | TestFindClaimsReadsAnExplicitZeroOrNullVersionAsOne | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T28 | R01 | TestAppendClaimsSetsVersionOneOnACopyAndLeavesTheCallerClaimsAlone | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T29 | R01 | TestClaimsWithNewlinesInTextStayOnOneLine | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T30 | R01, R04 | TestClaimCheckedAtWithAnOffsetReadsBackAsTheSameInstant | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T31 | R11, R12 | TestFindReferenceAndGapsReturnNonNilListsForStoredEmptyLists | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T32 | R16 | TestSaveBriefWithNilBytesWritesAnEmptyFile | internal/repositories/research_repository_test.go | red: compile (undefined: NewResearchRepository) |
| T33 | R18 | TestCorruptResearchErrorWithoutCauseUnwrapsToNil | internal/repositories/research_repository_errors_test.go | red: compile (undefined: apperrors.NewErrResearchFileCorrupt) |

Test helper (no row): `internal/testutil/research_fakes.go` (spec 4.5), red: compile (undefined: models.Claim ...).

## Edge-case decisions (not already in spec section 7)

| edge case | decision |
|---|---|
| E01-E03 | covered: T06, T09, T07 |
| E04 (append after a file with no final newline) | out of scope: no repair step; the glued line would be reported corrupt by FindClaims. S30 owns writing; noted for hand-over |
| E05 (0-byte file) | new row T24 |
| E06 ("\n", "\n\n") | new row T25 |
| E07 (bare CR line) | new row T25 |
| E08, E09 | covered: T10 (E06, E07, E08 rows) |
| E10 (` null `) | new row T26 |
| E11 (spaces-only id) | new row T26 |
| E12-E13 | covered: T10, T11 |
| E14 (explicit version 0 / null) | new row T27; decision: read as 1 (omitempty cannot tell them apart from missing) |
| E15 (version string, huge) | new row T26 |
| E16 (negative corroboration) | out of scope: repository does not validate ranges (D02). Fractional corroboration is in T26 |
| E17 (wrong field types) | new row T26 (line number kept) |
| E18 (bytes after object) | new row T26 |
| E19 (case-insensitive keys, duplicates) | out of scope: accepted encoding/json behaviour, low risk |
| E20 (ReplaceClaims drops unknown fields) | out of scope: noted for hand-over |
| E21 (nil Sources/AppliesTo written as null) | out of scope: R01 has no normalisation rule; round trip is stable |
| E22 (append claim with blank id) | out of scope: no repository validation (D02); S30 must guard |
| E23 (caller version 5) | new row T28 |
| E24 (invalid UTF-8 lossy) | out of scope: noted; long/unicode/& covered by T12, T03 |
| E25 (newline in text) | new row T29 |
| E26 (non-UTC CheckedAt) | new row T30 |
| E27, E28 | covered: T13, T14 |
| E29 (encode failure) | out of scope: unreachable for these models |
| E30 | covered: T19 |
| E31 (empty or trailing garbage reference file, negative version) | folded into T19 |
| E32 (stored empty list reads non-nil) | new row T31 |
| E33-E36 | covered: T20, T17, T18, T22 |
| E37 (nil brief) | new row T32 |
| E38, E39, E40 | out of scope: no guards in the repository; no cross-process locking (documented hand-over) |
| E41 (nil Err unwrap, line-0 message) | line-0 message in T01; nil unwrap new row T33 |
