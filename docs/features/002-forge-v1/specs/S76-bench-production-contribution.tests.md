# S76 · ForgeBench task from a production failure — test manifest

Written by `feature-tdd` (steps 2–7) on 2026-12-09. The rows come from spec §7 (T01–T32) plus new rows T33–T44 from the
edge-case review. Each test has its row id in a comment above it. Every new package-level test name carries a domain
prefix (`benchContribution…`, `benchContributionMapping…`, `benchContributionChecks…`, `benchContributionErrorsTest…`,
`benchContributionRepositoryTest…`, `benchContributeRequestTest…`, `benchContributionMapper…`, `benchContributeCommand…`,
`anonymizerTest…`), so names cannot clash with the other wave-12 specs. The shared service fakes are in
`internal/services/bench_contribution_service_fakes_test.go` (spec §5 row 8): a recording FileStore wrapper that can fail
chosen calls, a counting clock, a counting S13 scanner, and an `OpenContributionTasks` opener over an `fstest.MapFS` built
from the memory store.

Status was measured on branch `feature/002-S76-bench-production-contribution` before any production change. Each of the
six packages fails to compile because the S76 types are missing, so every row in those packages is red. The test code was
also type-checked and vetted against throwaway stubs with the §4 signatures, in a scratch copy outside the worktree.
There, every row failed by assertion and none panicked. The only exception is the second T02 test, which passed because
the stub `Validate` returns nil. That test checks that valid input is accepted, so it can only fail when `Validate`
rejects valid input. The same scratch run also checked the fixtures:
- The seeded intent, fixture, spec and run index load back.
- The fixture's spec hash matches.
- The x-posting copy with id `prod-157f0f67e47d` gives 0 `CheckSpec` problems.
- The S13 scanner finds 2 secrets in the §4.3 example.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R24 (§4.9, finder E02) | TestBenchContributionErrorsHaveExitCodesCodesAndMessages, TestBenchContributionErrorsKeepTheirFields | internal/apperrors/bench_contribution_errors_test.go | red: compile (undefined: NewErrBenchContributionConsentRequired …) |
| T02 | R02 (E03–E06), R01 | TestBenchContributeRequestRejectsBadInput, TestBenchContributeRequestAcceptsValidInputWithOrWithoutConsent | internal/requests/bench_contribute_request_test.go | red: compile (undefined: BenchContributeRequest) |
| T03 | R17, R19 | TestBenchContributionRepositoryWritesFilesThatS59Loads, TestBenchContributionRepositoryTaskFileOmitsDefaultFileNames | internal/repositories/bench_contribution_repository_test.go | red: compile (undefined: NewBenchContributionRepository, models.BenchContribution …) |
| T04 | R08, R18 (finder E26, E36) | TestBenchContributionRepositoryRecordExistsAndDeletesDraftFiles, TestBenchContributionRepositoryDeletesOnlyItsOwnDraft, TestBenchContributionRepositoryFolderJoinsTheStoreRoot | internal/repositories/bench_contribution_repository_test.go | red: compile (undefined: BenchContributionFilePath, BenchContributionsDirectory) |
| T05 | R18 | TestBenchContributionRepositoryReturnsWriteErrorsUnchanged | internal/repositories/bench_contribution_repository_test.go | red: compile (undefined: NewBenchContributionRepository) |
| T06 | R09 (E33, E34, E35, E36) | TestAnonymizeTextAppliesEachRule | internal/services/anonymizer_test.go | red: compile (undefined: Anonymizer, NewAnonymizer, CollectKnownTerms; package also misses BenchContributionDependencies) |
| T07 | R11 (E30, E31) | TestAnonymizeTextIsIdempotentAndKeepsMarkers | internal/services/anonymizer_test.go | red: compile (undefined: NewAnonymizer) |
| T08 | R09, D05 (E32) | TestAnonymizeTextLeavesRunIDsDatesAndLongNumbers | internal/services/anonymizer_test.go | red: compile (undefined: NewAnonymizer) |
| T09 | R11 | TestAnonymizerCountsEveryRuleInOrderWithoutText | internal/services/anonymizer_test.go | red: compile (undefined: NewAnonymizer, models.AnonymizationCount) |
| T10 | R10 (E35) | TestCollectKnownTermsTakesSignerInputsOutputsHomeAndRedactTerms | internal/services/anonymizer_test.go | red: compile (undefined: CollectKnownTerms) |
| T11 | R08, D14 | TestContributionTaskIDIsProdPlusTwelveHexOfTheRunID | internal/services/bench_contribution_service_mapping_test.go | red: compile (undefined: ContributionTaskID) |
| T12 | R12 | TestBuildContributionTaskMapsGoalAndFailureGap | internal/services/bench_contribution_service_mapping_test.go | red: compile (undefined: BuildContributionTask, requests.BenchContributeRequest) |
| T13 | R13, D08 (E23, E24, finder E12, E23, E34) | TestBuildContributionOracleMapsLedgerAssertsAndCriteriaFailedNodeFirst | internal/services/bench_contribution_service_mapping_test.go | red: compile (undefined: BuildContributionOracle) |
| T14 | R14, D10 | TestBuildContributionPersonaUsesConstraintsStatedAssumptionsAndSeedGates | internal/services/bench_contribution_service_mapping_test.go | red: compile (undefined: BuildContributionPersona) |
| T15 | R15 (E40) | TestAnonymizeReferenceSpecReplacesIDAndListedTextFieldsOnly | internal/services/bench_contribution_service_mapping_test.go | red: compile (undefined: AnonymizeReferenceSpec) |
| T16 | R16 (§4.6 rules 1–10) | TestCheckContributionDraftReportsTheFirstBrokenRule | internal/services/bench_contribution_service_checks_test.go | red: compile (undefined: CheckContributionDraft, apperrors.ErrBenchContributionDraftInvalid) |
| T17 | R01, R22 (E01, E02) | TestContributeWithoutConsentReadsAndWritesNothing | internal/services/bench_contribution_service_test.go | red: compile (undefined: NewBenchContributionService, BenchContributionDependencies) |
| T18 | R03, R07 (E07–E11, finder E19, E20) | TestContributeRejectsMissingOrUnfailedRuns, TestContributeUsesTheLastIndexLineOfTheRun | internal/services/bench_contribution_service_test.go | red: compile (undefined: apperrors.ErrBenchContributionRunNotFound, NewBenchContributionService) |
| T19 | R04, R05, R06, R07 (E12–E16) | TestContributeRejectsMissingOrBrokenInputs | internal/services/bench_contribution_service_test.go | red: compile (undefined: apperrors.ErrBenchContributionFixtureMissing, apperrors.ErrLoadingBenchContributionInput) |
| T20 | R06 (E17) | TestContributeRefusesWhenTheSpecChangedSinceTheRun | internal/services/bench_contribution_service_test.go | red: compile (undefined: apperrors.ErrBenchContributionSpecChanged) |
| T21 | R08, D13, D14 (E18, E19) | TestContributeTwiceReturnsExistsAndChangesNothing | internal/services/bench_contribution_service_test.go | red: compile (undefined: apperrors.ErrBenchContributionExists, repositories.BenchContributionFilePath) |
| T22 | R12, R13, R14, R15, R17, R19, R23 (E39) | TestContributeWritesAnAnonymizedDraftThatPassesTheTaskChecks | internal/services/bench_contribution_service_test.go | red: compile (undefined: models.BenchContributionReviewNotes, NewBenchContributionService) |
| T23 | R16 (E20, E21, E22, E25) | TestContributeWithAnInvalidDraftWritesNothing | internal/services/bench_contribution_service_test.go | red: compile (undefined: apperrors.ErrBenchContributionDraftInvalid) |
| T24 | R17, R18 (E29) | TestContributeRemovesTheDraftWhenItDoesNotReload | internal/services/bench_contribution_service_test.go | red: compile (undefined: NewBenchContributionService) |
| T25 | R18 (E26, E27, E28, finder E29) | TestContributeRemovesPartialFilesWhenSavingFails | internal/services/bench_contribution_service_test.go | red: compile (undefined: apperrors.ErrSavingBenchContribution) |
| T26 | R20, R21, R22 (E38) | TestContributeReadsOnlyItsInputsAndWritesOnlyItsFolder | internal/services/bench_contribution_service_test.go | red: compile (undefined: repositories.BenchContributionsDirectory, NewBenchContributionService) |
| T27 | R23 | TestToBenchContributionDTOListsFilesCountsAndNotes | internal/mappers/bench_contribution_mapper_test.go | red: compile (undefined: models.BenchContributionResult, ToBenchContributionDTO, dtos.BenchContributionDTO) |
| T28 | R23 | TestBenchContributeCommandPrintsTheDraftFolderAndReviewNotes | internal/cli/bench_contribute_command_test.go | red: compile (undefined: newBenchContributeCommand, services.NewBenchContributionService) |
| T29 | R01, R02 (E01, E02) | TestBenchContributeCommandWithoutConsentExitsFiveAndWritesNothing | internal/cli/bench_contribute_command_test.go | red: compile (undefined: newBenchContributeCommand) |
| T30 | R02 (E03, E05) | TestBenchContributeCommandRejectsBadArgumentsWithExitTwo | internal/cli/bench_contribute_command_test.go | red: compile (undefined: newBenchContributeCommand, requests.BenchContributeRequest) |
| T31 | R01, R20 | TestBenchContributeWithoutConsentWritesNothing | tests/e2e/wave_12_e2e_test.go | not written here: e2e, handed to the wiring spec (S85 per spec §8; §7 says wire-wave-12) under spec §7 and testing.md |
| T32 | R17, R19, R23 | TestBenchContributeWritesADraftThatBenchRunAccepts | tests/e2e/wave_12_e2e_test.go | not written here: e2e, handed to the wiring spec (S85 per spec §8; §7 says wire-wave-12) under spec §7 and testing.md |
| T33 | §4.3, §4.9 (finder E01, E02) | TestNewAnonymizerReportsAPatternTooLargeToCompile | internal/services/anonymizer_test.go | red: compile (undefined: NewAnonymizer) |
| T34 | R09, §4.9 (finder E01, E02) | TestContributeReportsAnAnonymizerThatCannotBeBuilt | internal/services/bench_contribution_service_test.go | red: compile (undefined: apperrors.ErrBenchContributionAnonymizerFailed) |
| T35 | R14 (finder E07) | TestBuildContributionPersonaKeepsConstraintsThatAnonymizeTheSame | internal/services/bench_contribution_service_mapping_test.go | red: compile (undefined: BuildContributionPersona) |
| T36 | R17 (finder E08, E09) | TestBenchContributionRepositoryKeepsYAMLHostileTextsOnTheRoundTrip | internal/repositories/bench_contribution_repository_test.go | red: compile (undefined: NewBenchContributionRepository) |
| T37 | R09, §4.3 rule 3 (finder E10, E11) | TestAnonymizeTextRewritesURLVariants | internal/services/anonymizer_test.go | red: compile (undefined: NewAnonymizer) |
| T38 | R09, D05 (finder E13) | TestAnonymizeTextHandlesPhoneNeighbours | internal/services/anonymizer_test.go | red: compile (undefined: NewAnonymizer) |
| T39 | R02, §4.4 (finder E15, E18) | TestBenchContributeRequestRejectsInexactValuesAndEmptyTerms | internal/requests/bench_contribute_request_test.go | red: compile (undefined: BenchContributeRequest) |
| T40 | R01, R02, §4.8 (finder E15, E16, E17) | TestBenchContributeCommandChecksInputBeforeConsentAndKeepsFlagValues | internal/cli/bench_contribute_command_test.go | red: compile (undefined: newBenchContributeCommand) |
| T41 | R07 (finder E21) | TestContributeReportsUnreadableInputsByName | internal/services/bench_contribution_service_test.go | red: compile (undefined: apperrors.ErrLoadingBenchContributionInput) |
| T42 | R06 (finder E22) | TestContributeRefusesFixtureHashesThatAreBlankOrPrefixed | internal/services/bench_contribution_service_test.go | red: compile (undefined: apperrors.ErrBenchContributionSpecChanged) |
| T43 | R08 (finder E25) | TestContributeReportsAFailedExistsCheck | internal/services/bench_contribution_service_test.go | red: compile (undefined: apperrors.ErrLoadingBenchContributionInput, repositories.BenchContributionRecordFileName) |
| T44 | §4.2 (finder E38) | TestBenchContributionReviewNotesAreANewSliceOnEveryCall | internal/mappers/bench_contribution_mapper_test.go | red: compile (undefined: models.BenchContributionReviewNotes) |

## Edge cases from the review (not in spec §7) and where they went

| edge | decision | where |
|---|---|---|
| E01 very long goal or known term | new rows: a known-terms pattern too large to compile is an error (16 MiB term), and the service maps it to `ErrBenchContributionAnonymizerFailed`. No length cap is added, because the spec defines none. A long goal is only a slower regex run, which is out of scope | T33, T34 |
| E02 `ErrBenchContributionAnonymizerFailed` never reached | new rows | T01 (message), T33, T34 |
| E03 known term with a newline or 5,000 characters | out of scope: such a term is a literal (`regexp.QuoteMeta`) and matches only its own text, which is safe. The only failure is a pattern too large to compile, which T33 and T34 cover | T33, T34 |
| E04 NFD/NFC, zero-width characters, fullwidth digits | out of scope: Unicode normalisation needs `golang.org/x/text`, a new dependency that needs an ADR (simple-code.md). D04 and review note 1 say a human reviews every text | — |
| E05 lower-cased markers in keywords and `contains_any` | out of scope: the spec fixes this behaviour (§4.5 persona example and the task keywords). The texts are anonymized exactly once, before they are lower-cased, and never again | T12, T14 |
| E06 persona recall reads anonymized text | out of scope: the spec chose this (§4.5 table and example, D10). Storing the original text would put personal data in the draft. Review note 3 asks the user to rewrite the answers | T14 |
| E07 identical constraints, or constraints identical after anonymizing | new row: both are kept as H1 and H2, and `CheckPersona` still passes | T35 |
| E08 multi-line value | new row (YAML round trip) | T36 |
| E09 YAML-hostile strings | new row | T36 |
| E10 URL variants | new row (see D?? on the URL authority below) | T37 |
| E11 URL-like text without `://` | covered for `mailto:` (the email rule catches it, T37). A bare domain or `localhost:8080/x` is out of scope: no rule in §4.3 matches it, and review note 1 covers it | T37 |
| E12 digit run in a ledger rule (`at most 1234567 posts`) | covered: case added to T13. The run becomes `[PHONE]` and the rule is skipped. An oracle left empty is exit 6, as T23 shows (fail closed) | T13, T23 |
| E13 phone separators | new row for an extension, digits glued to a letter, and a comma between two numbers. A tab or newline between digits is out of scope: D05 fixes the separator set, and review note 1 covers it | T38 |
| E14 home with a trailing slash, Windows backslash or symlink | out of scope: `os.UserHomeDir` gives no trailing slash on macOS or Linux, the only platforms the scheduler supports. A symlinked path is a different string, and review note 1 covers it | — |
| E15 `--redact ""`, repeated, or with a comma | new rows: an empty or blank term is exit 2 naming its number (T39). The flag repeats, and a comma stays inside one term (T40) | T39, T40 |
| E16 invalid input together with no `--consent` | new row: `Validate` runs first (R02), so the exit is 2, not 5 | T40 |
| E17 `--consent=maybe`, an unknown flag, a flag without its value | new row: every flag parse error is exit 2 (see D?? below) | T40 |
| E18 case, spaces or an explicit empty value in a flag | new row: exact match only, so exit 2 | T39 |
| E19 `forge init` never ran | covered: no runs.jsonl gives exit 3 `ErrBenchContributionRunNotFound`. The spec has no phase guard | T18 |
| E20 blank lines, an unknown status, the same run id twice | covered: case added for an unknown status (exit 2 naming it). S51's repository already skips blank lines. Last entry wins (T18) | T18 |
| E21 unreadable runs.jsonl, fixture or spec | new row | T41 |
| E22 blank or `sha256:`-prefixed fixture hash | new row: exit 4. The message shows a hash shorter than 12 characters whole (T01 case) | T42, T01 |
| E23 fixture `run_id` differs; failed node not in the spec | the failed-node part is covered: case added, so candidates fall back to spec order (T13). A different `run_id` is out of scope: S55 writes the fixture at `regressions/<run-id>.json` from the same run, and the spec defines no check for it | T13 |
| E24 `FindIntent` returns `nil, nil`, no signature, old schema | covered: no signature (T10); an old schema is a decode error (T19). `nil, nil` is out of scope: S04's `FindIntent` never returns it (intent_repository.go:117-128) | T10, T19 |
| E25 `ContributionRecordExists` fails | new row (see D?? below) | T43 |
| E26 empty or corrupt `contribution.json` | covered: by D13 the file's presence marks a complete draft, so this is exit 4 (T04, T21), and the user deletes the folder | T04, T21 |
| E27 two calls at the same time for one run | out of scope: the CLI runs as one process, there is no locking FileStore primitive, and ADR 0005 allows no goroutines here. Each file is written atomically | — |
| E28 empty folder left after a failure | out of scope: `storage.FileStore` cannot remove a folder. The `ErrSavingBenchContribution` message says the partial draft was removed, and a rerun rewrites into the same folder | — |
| E29–E31 | covered (spec rows) | T24, T25 |
| E32 a `prod-<hex>` id passes S05 | covered | T15, T16, T22 |
| E33 personal data in fields copied unchanged (trigger, schema `format`/`required`, `uses`, `in`) | out of scope: R15 fixes the anonymized field list, and every other field must stay unchanged (T15 asserts this). Review notes 1 and 2 cover the rest | T15 |
| E34 `uses` variants | covered: cases added to T13 for `mcp:x/` (blank operation, so not a candidate) and `mcp:x/threads/create` (operation `threads/create`). A capitalised `Ledger:` or `mcp: x/y` is out of scope: the spec says the prefix is matched exactly | T13 |
| E35 duplicate triples that differ in case or spacing | covered for spacing: a padded assert is a duplicate after trimming (T13). A case difference is out of scope: the two checks are equivalent and pass or fail together | T13 |
| E36 spaces in FORGE_DIR | covered: `ContributionFolder` on a root that holds a space (T04). The rest is wiring (S85) | T04 |
| E37 non-UTC clock | out of scope: no contract requires UTC for these fields, and an RFC 3339 time with an offset is the same instant | — |
| E38 review notes are a new slice | new row | T44 |
| E39 delete and rerun | covered: the task id is deterministic (T11), and a folder without `contribution.json` is rewritten (T21) | T11, T21 |
| E40 | covered (spec row) | T26, T02 |

## Decisions taken in this stage (to append to decisions.md)

- D?? · 2026-12-09 · URL rule (§4.3 rule 3): the authority ends at the first `/`, `?` or `#` (RFC 3986), so `https://h?x=1` and `https://h#f` become `https://h/[URL]`. A `file:///…` URL has an empty host and becomes `file:///[URL]`. The scheme and host keep their original spelling, and a port stays with the host · source: default (fail closed; S76 §4.3 rule 3 leaves the authority end open) · by: feature-tdd
- D?? · 2026-12-09 · A load error that has no exit code names its artifact by FORGE_DIR-relative path: `deploy/runs.jsonl`, `regressions/<run-id>.json`, `intent.yaml`. A failure of `ContributionRecordExists` is also `ErrLoadingBenchContributionInput` (exit 1), with artifact `contributions/bench/<task-id>/contribution.json`, and nothing is written · source: default (S76 R07, R08 give no mapping) · by: feature-tdd
- D?? · 2026-12-09 · `ErrBenchContributionSpecChanged` shows the first 12 characters of each hash, or the whole hash when it is shorter, so it never panics. The fixture hash is compared byte for byte, so a blank, `sha256:`-prefixed or upper-case hash is exit 4 · source: default (06-contracts.md §8 "hashes bare lowercase hex") · by: feature-tdd
- D?? · 2026-12-09 · `forge bench contribute` turns every flag parse error into `ErrInvalidInput` (exit 2) with `SetFlagErrorFunc`, the same as `bench_ab_command.go:59`. This keeps the spec's exit codes within 0–6 · source: S76 §4.8 exit codes; internal/cli/bench_ab_command.go:59 · by: feature-tdd
- D?? · 2026-12-09 · When `NewAnonymizer` fails, the service returns `ErrBenchContributionAnonymizerFailed` (exit 1) before any write. No known-term length cap is added · source: S76 §4.3, §4.9 · by: feature-tdd
- D?? · 2026-12-09 · When the reload through S59 fails, the `ErrBenchContributionDraftInvalid` reason is the S59 error text. When the reloaded draft fails the checks, the reason is that check's reason · source: S76 R18, E29 ("exit 6 with the S59 reason") · by: feature-tdd
