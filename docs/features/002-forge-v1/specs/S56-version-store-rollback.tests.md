# S56 · Immutable version store, promotion rule, history and rollback: test manifest

Written by `feature-tdd` on 2026-12-09. Run:
`go test ./internal/services/ -run 'Version|Promot|CanPromote|History|Rollback'`,
`go test ./internal/repositories/ -run Version`, `go test ./internal/cli/ -run 'History|Rollback'`.

Red proof: `go test` on `internal/services`, `internal/repositories` and `internal/cli` fails to build. Every compile error is
an undefined S56 contract symbol (`models.WorkflowVersion*`, `models.Version*`, `models.LiveVersion*`, `models.Promotion*`,
`models.RollbackCause*`, `apperrors.ErrVersion*`/`ErrPromotionRefused`/`ErrNoLiveVersion`/`ErrNoEarlierVersion`/
`ErrSavingVersion`/`ErrLoading…`, `repositories.NewVersionRepository`, `VersionRepository`, `VersionDecodeError`,
`NewVersionService`, `VersionService`, `RecordVersionRequest`, `PromoteRequest`, `RollbackRequest`, `CanPromote`,
`ParseWorkflowVersion`, `FormatWorkflowVersion`, `CompareWorkflowVersions`, `NextWorkflowVersion`, `newHistoryCommand`,
`newRollbackCommand`). `go test -gcflags=-e` shows no other kind of error. `go build ./...` still passes.
A second check ran in a throwaway copy under the session scratchpad, not in the worktree. It used a do-nothing stub of the
§4 contract. All test files compiled and `go vet` passed. Every test function below failed on its own run: each failed
on an assertion, except T08, which hit a nil-pointer panic on the stub's nil meta.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestParseWorkflowVersionAcceptsOnlyStrictSemver | internal/services/version_service_semver_test.go | red: compile (undefined: ParseWorkflowVersion, models.WorkflowVersionNumber) |
| T02 | R02 | TestCompareWorkflowVersionsOrdersNumerically | internal/services/version_service_semver_test.go | red: compile (undefined: CompareWorkflowVersions, FormatWorkflowVersion) |
| T03 | R03 | TestNextWorkflowVersionAppliesEachBump | internal/services/version_service_semver_test.go | red: compile (undefined: NextWorkflowVersion, models.WorkflowVersionBump*) |
| T04 | R16, R19 | TestCanPromoteChecksEvidenceRules | internal/services/promotion_rule_test.go | red: compile (undefined: CanPromote, models.PromotionEvidence) |
| T05 | R16, R17 | TestCanPromoteComparesQualityMetricsOnly | internal/services/promotion_rule_test.go | red: compile (undefined: CanPromote, models.PromotionRuleMetric*) |
| T06 | R16, R18 | TestCanPromoteFlagsCriterionThatStoppedPassing | internal/services/promotion_rule_test.go | red: compile (undefined: CanPromote, models.PromotionRuleCriterionRegressed) |
| T07 | R16 | TestCanPromoteRefusesMissingOrUnverifiedReport | internal/services/promotion_rule_test.go | red: compile (undefined: CanPromote, models.PromotionCandidate) |
| T08 | R15 | TestVersionRepositoryRoundTripsIndexLiveAndMeta | internal/repositories/version_repository_test.go | red: compile (undefined: NewVersionRepository, VersionDecodeError) |
| T09 | R07, R08 | TestVersionRepositoryReadsSourcesFromBothStores | internal/repositories/version_repository_test.go | red: compile (undefined: NewVersionRepository, models.VersionSourceFile) |
| T10 | R07, R11, R12 | TestVersionRepositoryWritesVersionFilesUnderVersionFolder | internal/repositories/version_repository_test.go | red: compile (undefined: NewVersionRepository, models.WorkflowVersionMeta) |
| T11 | R04, R07, R12 | TestRecordFirstVersionStoresV100WithMetaLast | internal/services/version_service_test.go | red: compile (undefined: NewVersionService, RecordVersionRequest) |
| T12 | R04, R05 | TestRecordVersionRejectsBumpAndTriggerThatDoNotFitTheStore | internal/services/version_service_test.go | red: compile (undefined: NewVersionService) |
| T13 | R05 | TestRecordVersionNumbersFromHighestIndexedVersion | internal/services/version_service_test.go | red: compile (undefined: NewVersionService, models.VersionIndex) |
| T14 | R06 | TestRecordVersionRejectsBadPathsAndTriggerText | internal/services/version_service_test.go | red: compile (undefined: NewVersionService) |
| T15 | R08 | TestRecordVersionReportsMissingOrUnreadableSources | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrVersionSourceNotFound, apperrors.ErrLoadingVersionSource) |
| T16 | R09 | TestRecordVersionRefusesReportThatDidNotPass | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrVersionNotVerified, apperrors.ErrVersionSourceInvalid) |
| T17 | R10 | TestRecordVersionRefusesReportForAnotherSpec | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrVersionReportMismatch) |
| T18 | R11 | TestRecordVersionSavesDiffFromLiveParent | internal/services/version_service_test.go | red: compile (undefined: NewVersionService, PromoteRequest) |
| T19 | R13 | TestRecordVersionNeverRewritesACompleteVersion | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrVersionAlreadyExists) |
| T20 | R14 | TestRecordVersionWriteFailureLeavesIncompleteVersion | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrSavingVersion) |
| T21 | R15 | TestVersionServiceRejectsDamagedStoreFiles | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrVersionStoreCorrupt, apperrors.ErrLoadingVersionStore) |
| T22 | R20 | TestPromoteMovesLivePointerWhenRuleAllows | internal/services/version_service_test.go | red: compile (undefined: PromoteRequest, models.LiveVersionChange) |
| T23 | R21 | TestPromoteRefusedByRuleKeepsLivePointer | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrPromotionRefused) |
| T24 | R21 | TestPromoteRejectsUnknownIncompleteLiveAndOlderVersions | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrVersionNotNewer) |
| T25 | R22, R26 | TestRollbackWithoutTargetGoesToNewestEarlierLiveVersion | internal/services/version_service_test.go | red: compile (undefined: RollbackRequest, models.LiveVersionChangeRollback) |
| T26 | R22, R24 | TestRollbackWithNothingToGoBackToReturnsNotFound | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrNoEarlierVersion) |
| T27 | R23 | TestRollbackToTargetChecksTheTarget | internal/services/version_service_test.go | red: compile (undefined: RollbackRequest) |
| T28 | R25 | TestRollbackRefusesTamperedVersion | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrVersionCorrupt) |
| T29 | R26 | TestRollbackRejectsUnknownCauseAndBadNote | internal/services/version_service_test.go | red: compile (undefined: RollbackRequest, models.RollbackCauseMonitorTrip) |
| T30 | R27 | TestHistoryListsVersionsNewestFirstWithStatus | internal/services/version_service_test.go | red: compile (undefined: models.VersionStatus*) |
| T31 | R30 | TestVersionServiceNeverLogsTriggerDetailOrNote | internal/services/version_service_test.go | red: compile (undefined: NewVersionService, RollbackRequest) |
| T32 | R28 | TestHistoryCommandPrintsTimeline | internal/cli/history_command_test.go | red: compile (undefined: newHistoryCommand, models.VersionHistory) |
| T33 | R29 | TestRollbackCommandSwapsPointerAndPrints | internal/cli/rollback_command_test.go | red: compile (undefined: newRollbackCommand, services.RollbackRequest) |
| T34 | R04, R20, R22, R28, R29 | TestHistoryAndRollbackOnRealBinary | tests/e2e/wave_07_e2e_test.go | not written here: e2e handed to wire-wave-7 (S61), per testing.md; NOT RUN until S61 wires the commands |
| T35 | R06 | TestRecordVersionAcceptsTriggerDetailAtTheLimit | internal/services/version_service_test.go | red: compile (undefined: NewVersionService) |
| T36 | R06, R07 | TestRecordVersionCopiesSourcesWithSpacesInTheirPaths | internal/services/version_service_test.go | red: compile (undefined: NewVersionService) |
| T37 | R07, R12 | TestRecordVersionHandlesMissingOrEmptyLockAndPrompts | internal/services/version_service_test.go | red: compile (undefined: NewVersionService) |
| T38 | R10 | TestRecordVersionReturnsSpecErrorsUnchanged | internal/services/version_service_test.go | red: compile (undefined: NewVersionService) |
| T39 | R07, R12 | TestRecordVersionRetryListsOnlyFilesOfTheLastAttempt | internal/services/version_service_test.go | red: compile (undefined: NewVersionService) |
| T40 | R15 | TestVersionServiceRejectsMalformedIndexEntries | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrVersionStoreCorrupt) |
| T41 | R15, R27 | TestVersionServiceRejectsLivePointerToUnknownVersion | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrVersionStoreCorrupt, RollbackRequest) |
| T42 | R11 | TestRecordVersionFailsWhenParentSpecIsMissing | internal/services/version_service_test.go | red: compile (undefined: NewVersionService) |
| T43 | R20, R25 | TestPromoteFailsClosedWhenAStoredReportIsDamaged | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrVersionCorrupt, PromoteRequest) |
| T44 | R20 | TestPromoteAfterRollbackRollsForwardThroughTheRule | internal/services/version_service_test.go | red: compile (undefined: PromoteRequest, RollbackRequest) |
| T45 | R25 | TestRollbackRefusesMetaWithUnsafeFileList | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrVersionCorrupt, models.WorkflowVersionMeta) |
| T46 | R14, R26 | TestRollbackWriteFailureKeepsOldPointer | internal/services/version_service_test.go | red: compile (undefined: apperrors.ErrSavingVersion) |
| T47 | §4.9 | TestHistoryAndRollbackCommandsRefuseBadFlags | internal/cli/rollback_command_test.go | red: compile (undefined: newHistoryCommand, newRollbackCommand) |

Shared test helpers: `internal/services/version_service_fakes_test.go` (`versionTestStore`, `versionTestDiffer`,
`versionTestHarness` and the `versionTest*` funcs). It is inside the Owns glob `int/services/version_service*`.
The fake `VersionService` for the commands (`versionCommandFakeService`) is in `internal/cli/history_command_test.go`.

## Edge cases from edge-case-finder (step 2)
Rows E01–E04, E15, E17, E18, E25, E26, E33, E34, E36, E38, E45, E46, E48, E49, E57, E61 and E65 were already in spec §6/§7 and are covered by the rows the finder named.

| finder id | edge case | decision |
|---|---|---|
| E04 | detail of exactly 500 characters, or 500 emoji | new row T35 (500 ASCII, 500 emoji, unicode, empty are accepted). 501 emoji added to T14 |
| E05 | detail with U+007F, U+0085, U+2028 | covered by T14 (U+007F and C1 U+0085 cases added). U+2028 is out of scope: it is not a control character (category Zl), so R06 allows it |
| E06 | blank detail, blank/whitespace spec path, empty spec path | blank detail: T35. Whitespace spec path: T14. Empty spec path means `spec.yaml`: T11 records with `SpecPath: ""` |
| E07 | `x.JSON`, `x.json/`, `.YAML` | covered by T14 (three cases added) |
| E08 | `..`, absolute, backslash, NUL in paths | covered by T14 (backslash and NUL report paths, `..` and absolute spec paths added) |
| E09 | paths with spaces | new row T36. Also in T09 (`reports/verify 1.json`, `prompts/a b.md`) and T32 (a forge dir containing a space, printed unquoted) |
| E10 | relative FORGE_DIR in `StorageLocation` | covered by T10: the location is exactly `RootDirectory() + "/" + path`, for the memory store and for a LocalFileStore. Making it absolute is out of scope (config's job) |
| E11 | nested `prompts/sub/`, `*.tmp`, names with spaces | covered by T09: only files directly in `prompts/` are returned (R07 "directly inside"). Nested folders are left out on purpose |
| E12 | empty `forge.lock` | covered by T09 (found, no bytes) and new row T37 (lock_hash = SHA-256 of empty input) |
| E13 | `prompts` is a file, or a source is unreadable | covered by T15 (prompts-is-a-file and unreadable prompt cases added) and T09 (raw `storage.ErrNotDirectory`) |
| E14 | large or binary content | covered by T11 and T09/T10 (prompt bytes hold NUL and 0xff and must stay byte-equal) |
| E16 | corrupt spec YAML | new row T38 |
| E19 | empty, short or differently cased report `spec_hash` | covered by T17 (three cases added; no panic on the 12-character prefix) |
| E20, E21 | retry after a failed check; stale prompt or lock files | new row T39 |
| E22 | the same record run twice | covered by T12 (E02: initial twice is exit 2) and T18 (a later minor record takes v1.1.0) |
| E23 | `diff.json` or `index.json` write fails | covered by T20 (both cases added) |
| E24 | leftover `*.tmp` files | covered by T11 (files list is exactly the files written) and T09 (`*.tmp` not returned) |
| E27 | malformed or duplicate index entry | new row T40 |
| E28 | `live.json` names a version missing from the index, or a non-version | new row T41 |
| E29 | `live.json` with empty `live_version` | covered by T26 (case added: `ErrNoLiveVersion`) |
| E30 | live parent's stored spec missing | new row T42 |
| E31 | differ returns an empty diff | covered by T18 (case added) |
| E32 | `Promote` with a malformed version | covered by T24 (three cases added) |
| E35 | damaged candidate report, or missing live report, at promote | new row T43 |
| E37 | promote a newer version after a rollback | new row T44 |
| E39 | NaN, Inf, -0.1, 1.5, 1e-1, `0.9200` vs `0.92` | covered by T05 (cases added) |
| E40 | `5/0`, `7/6`, `-1/3`, `1/2/3`, huge fractions | covered by T05 (cases added). `01/02` is out of scope (unspecified, no test) |
| E41 | candidate node with no `Metrics` map | covered by T05 (case added) |
| E42 | no L1/L4 layer, duplicate node ids | no layer: T05 case added. Duplicate node ids: out of scope, because S21 report producers write one result per node and the spec defines no behaviour |
| E43 | criterion status `PASS`, duplicate or empty ids | `PASS` (exact match): T06. Duplicate and empty ids: out of scope (unspecified; S21 writes unique ids) |
| E44 | negative run or passed, negative required, succeeded over required, tripped plus incomplete | covered by T04 (cases added) |
| E47 | `--to ""` | covered by T33 (`--to=` case: `ToVersion ""`) |
| E50 | extra unlisted file in the target | covered by T28 (case added: rollback succeeds) |
| E51 | unsafe `files` path or a wrong `content_hash` in the target meta | new row T45 |
| E52 | empty or wrong-case cause | covered by T29 (cases added) |
| E53 | `live.json` write fails on rollback | new row T46 |
| E54 | rollback/promote on a corrupt store | covered by T21 (every method, and no write) |
| E55 | non-UTC clock printed as UTC | covered by T32 (v1.2.0 has a +01:00 time and prints `09:00 UTC`) |
| E56 | clock going backward, or the same instant | covered by T25: every change has the same `FixedTime`, so order must come from version numbers and list position |
| E58 | long versions, column widths | covered by T32 (`v10.10.10` case, printed by the §4.10 format with no truncation) |
| E59 | numeric history order | covered by T30 (case added) and T13 (numeric highest) |
| E60 | live again vs retired status | covered by T30 (v1.1.0 is live again after a rollback, v1.2.0 retired) |
| E62 | bad flags on the commands | new row T47 |
| E63 | exit 6 exists | covered by T23 (asserts `ExitCodeCheckFailed` == 6; the code already exists in `exit_codes.go`, so no doc change is needed) |
| E64 | detail/note in error-path logs | covered by T31 (a failing record and a failing rollback added) |
| E66 | `meta.json` exists for an unindexed number | covered by T19 (this is exactly its setup) |
| E67 | two Forge processes at once | out of scope: spec §8 |

## Choices the tests pin (open in the spec; recorded as decisions)
- The 500 limit counts characters (runes), not bytes. A control character is any Unicode Cc rune (`unicode.IsControl`), so C1 U+0085 is refused and U+2028 is allowed (T14, T35).
- The report path is refused when it has a backslash or a NUL, does not end exactly in `.json` (case-sensitive), or ends in `/`. The spec path uses S05's rules, but the error field is `spec_path` (T14).
- Report `spec_hash` is compared exactly. Upper case, empty or short hashes are a mismatch, never a panic (T17).
- On a retry, `meta.json` lists only the files written in that attempt. Stale files from an earlier attempt may stay on disk but are never listed (T39).
- An index entry that is not a strict version, or a number listed twice, makes `index.json` corrupt. A `live_version` that is not in the index, or is not a version, makes `live.json` corrupt (T40, T41). An empty `live_version` means nothing is live (T26).
- A missing parent spec fails the record with a typed error before the diff. The tests do not pin the error type; the default is S05's `GetSpec` error returned unchanged (T42).
- `Promote` checks the candidate's files (D15) before it reads the candidate's stored report, so an edited report gives `ErrVersionCorrupt` (report.json). A missing live report fails with exit 1 (T43).
- The file check refuses a `files` path that is absolute or has a `..` segment, and also checks `content_hash`. Both give `ErrVersionCorrupt` for the version (T45).
- `Rollback` input errors use the fields `cause` and `note` (T29). Flag errors on `history`/`rollback` give exit 2 (as in deploy/simulate) and never call the service (T47).
