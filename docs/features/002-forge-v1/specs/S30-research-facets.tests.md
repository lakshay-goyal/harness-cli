# S30 · Research facets: test manifest

Written by `feature-tdd` on 2026-12-09, on branch `feature/002-S30-research-facets` (base `feature/002-forge-v1`).
Rows T01–T26 come from spec §7. Rows T27–T44 are new: T27–T43 come from the edge-case-finder list (step 2, below), and T44 splits the second half of T05 (profile errors passed through) into its own test, so every row has exactly one test.
"red: compile" means the package does not build, so every test in it fails. The missing names for each row are in brackets. Every row below is red today. None is green-before.
Run: `go test ./internal/repositories/ -run 'FacetProgress'` and `go test -race ./internal/services/ -run 'Facet|ResearchRunID'`.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R21 | TestFacetClaimsSchemaIsDraft07WithClosedObjects | `internal/services/research_facet_service_output_test.go` | red: compile (undefined: assets.FacetClaimsSchemaJSON) |
| T02 | R18 | TestFacetProgressRepositoryRoundTripsAndRejectsBadFiles | `internal/repositories/facet_progress_repository_test.go` | red: compile (undefined: models.FacetProgress, FacetRecord, FacetOutput, FacetStatus*, CurrentFacetProgressSchemaVersion, NewFacetProgressRepository, apperrors.ErrFacetProgressCorrupt, ErrUnsupportedFacetProgressVersion) |
| T03 | R19 | TestDeleteFacetProgressRemovesProgressAndStagedOutputs | `internal/repositories/facet_progress_repository_test.go` | red: compile (undefined: NewFacetProgressRepository, models.FacetProgress) |
| T04 | R04 | TestRunFacetsWithUnsignedIntentReturnsNotSigned | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, ResearchFacetDependencies, ResearchFacetSettings, ResearchFacetService, apperrors.ErrResearchIntentNotSigned) |
| T05 | R05 | TestRunFacetsWithUnsafeProfileRunsNothing | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrResearchProfileUnsafe) |
| T06 | R01, R02 | TestRunFacetsRunsSixFacetsWithResearcherSettings | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, ResearchFacetSettings, assets.FacetClaimsSchemaJSON) |
| T07 | R03 | TestFacetPromptKeepsIntentTextInsideDataBlock | `internal/services/research_facet_service_output_test.go` | red: compile (undefined: NewResearchFacetService) |
| T08 | R13, R15, R16 | TestRunFacetsAppendsUnverifiedClaimsInFacetOrder | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, models.FacetProgress, FacetStatusAppended) |
| T09 | R13 | TestRunFacetsContinuesClaimIDsAfterExistingClaims | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService) |
| T10 | R08 | TestFacetOutputRulesRejectBadOutput | `internal/services/research_facet_service_output_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrResearchFacetsFailed, models.FacetStatusFailed) |
| T11 | R09 | TestRunFacetsOneFailedFacetKeepsTheOthers | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrResearchFacetsFailed, models.FacetStatusFailed, FacetStatusStaged) |
| T12 | R10 | TestRunFacetsParentCancelStopsEveryFacet | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrResearchCancelled, models.FacetStatusPending) |
| T13 | R11 | TestRunFacetsStagedSaveFailureCancelsSiblings | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrSavingFacetProgress) |
| T14 | R06, R07 | TestRunFacetsCheckpointsRunningBeforeTheFanOut | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService, models.FacetProgress, FacetStatusRunning) |
| T15 | R12 | TestRunFacetsResumeRunsOnlyUnfinishedFacets | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService, models.FacetRecord, repositories.NewFacetProgressRepository) |
| T16 | R12 | TestRunFacetsTreatsStagedFileWithoutRecordAsDone | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService, models.FacetOutput, FacetRecord) |
| T17 | R14 | TestRunFacetsFinishesAnInterruptedAppendWithoutDuplicates | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService, models.FacetStatusAppending, FacetStatusAppended) |
| T18 | R16 | TestRunFacetsAfterCompletionCallsNoAgent | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService) |
| T19 | R06 | TestRunFacetsWithProgressOfAnotherIntentReturnsConflict | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrFacetProgressForOtherIntent) |
| T20 | R17 | TestRunFacetsForwardsBufferedEventsInFacetOrder | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, models.FacetStatusStaged) |
| T21 | R18 | TestRunFacetsWrapsStorageFailures | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrLoadingFacetProgress, ErrSavingFacetProgress) |
| T22 | R19 | TestResetFacetsClearsProgressAndClaims | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, ResearchFacetService.ResetFacets) |
| T23 | R20 | TestRunFacetsLogsOneLinePerFacetWithoutClaimText | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService) |
| T24 | R22 | TestNewResearchRunIDHasTheContractFormat | `internal/services/research_facet_service_test.go` | red: compile (undefined: newResearchRunID, apperrors.NewErrResearchInternal, ErrResearchInternal) |
| T25 | R01, R13 | TestResearchFacetsWithScriptedCoreWritesClaims | `tests/e2e/` (S69's research e2e) | not written here: e2e handed to S69, which adds `forge research` |
| T26 | R12 | TestResearchResumesAfterKill | `tests/e2e/` (S69's research e2e) | not written here: e2e handed to S69, which adds `forge research` |
| T27 | R04 (finder E02) | TestRunFacetsUsesTheLatestIntentSignedGateDecision | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService) |
| T28 | R04 (finder E03) | TestRunFacetsReturnsLookupErrorsBeforeTouchingResearchFiles | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService) |
| T29 | R02 (finder E07) | TestRunFacetsWithNegativeCallTimeoutUsesTheDefault | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, ResearchFacetSettings) |
| T30 | R18 (finder E08, E11) | TestRunFacetsWithCorruptProgressFileStopsWithoutOverwriting | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrFacetProgressCorrupt, ErrUnsupportedFacetProgressVersion) |
| T31 | R18, §4.1 (finder E10) | TestRunFacetsWithMalformedFacetListReturnsCorrupt | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService, models.FacetProgress, apperrors.ErrFacetProgressCorrupt) |
| T32 | R06, §4.4 (finder E13) | TestRunFacetsOtherIntentConflictWithShortHashes | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrFacetProgressForOtherIntent) |
| T33 | R12, R18 (finder E14) | TestRunFacetsWithCorruptStagedOutputReturnsCorrupt | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrFacetProgressCorrupt, ErrUnsupportedFacetProgressVersion) |
| T34 | R07, R12 (spec E09; finder E18, E19) | TestRunFacetsRerunsOnlyTheFacetThatDidNotFinish | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService, models.FacetRecord, FacetStatusStaged) |
| T35 | R13 (finder E23, E24) | TestRunFacetsNumbersClaimsAfterTheHighestValidClaimID | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService) |
| T36 | R13, R16 (spec E17; finder E25) | TestRunFacetsWithNoClaimsFromAnyFacetReturnsAnEmptyList | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, models.FacetStatusAppended) |
| T37 | R13, R14, R18 (finder E26) | TestRunFacetsAfterAFailedProgressSaveAroundTheAppendResumesWithoutDuplicates | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrSavingFacetProgress) |
| T38 | §4.3 step 10–11, R17 (finder E29) | TestRunFacetsPicksTheErrorInTheStatedOrder | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrSavingFacetProgress, ErrResearchCancelled) |
| T39 | R10 (finder E30) | TestRunFacetsWithAnAlreadyCancelledContextRunsNothing | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrResearchCancelled) |
| T40 | R10, R12 (finder E32) | TestRunFacetsKeepsAFacetThatFinishedAsTheParentWasCancelled | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, repositories.FacetProgressRepository) |
| T41 | R12, R18 (finder E34) | TestRunFacetsRecoversStagedOutputsAfterTheProgressSaveFails | `internal/services/research_facet_service_resume_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrSavingFacetProgress) |
| T42 | R02, R03, R15 (spec E28; finder E40) | TestRunFacetsUsesTheUTCDateOfTheClock | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService) |
| T43 | R18, R19 (finder E42) | TestResetFacetsReturnsStorageFailures | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService, apperrors.ErrSavingFacetProgress) |
| T44 | R05 (second half of spec T05) | TestRunFacetsPassesProfileErrorsThroughUnchanged | `internal/services/research_facet_service_test.go` | red: compile (undefined: NewResearchFacetService) |

Every other package still builds and vets (`go build ./...`, and `go vet` on every package except `internal/services` and `internal/repositories`).
A throwaway implementation of the spec §4 contract was written outside the repo, in the session scratchpad, to check that the tests agree with each other and with the spec. All 42 written tests passed against it, five times in a row with `-race`. Four deliberate bugs in it were each caught: sibling cancel counted as failure (T12, T13), first gate decision wins (T04, T27), planned claims appended twice (T17, T37), and events forwarded before `facets.json` is saved (T20). It was not committed, and no production file in the worktree was touched.

Fakes (D16) live in `internal/services/research_facet_service_fakes_test.go`: `fakeFacetCore`, `fakeResearchPhaseService`, `fakeResearchIntentService`, `fakeResearcherProfileService`, `recordingFacetSink`, as spec §7 names them, plus small store wrappers (`facetWriteFailingStore`, `facetReadFailingStore`, `facetAppendFailingStore`, `facetDeleteFailingStore`, `facetCountingAppendStore`, `facetTouchRecordingStore`). Every new package-level name carries a `facet`/`research` word. The fake core keeps every record in a per-facet slot of a fixed-size array, so workers never share memory.

## Edge cases found in step 1 and not in spec §7 (step 2)

| finder id | decision |
|---|---|
| E01 | Covered by T04. |
| E02 | Covered by T04 (cases added: no gate, an old approval followed by a rejection, only another gate approved) and new row T27 (a rejection followed by an approval passes). |
| E03 | New row T28. A `CurrentState` or `IntentHash` error is returned unchanged, before any research file is touched and with no agent call. |
| E04 | Covered by T05. |
| E05 | Covered by T05 (cases added: `.forge/research/../../src/**`, `.forge/researchX/**`, `.forge/research` without the slash). |
| E06 | Covered by T05 (cases added: profile budget 0 with settings 0, settings budget -1) and T06 (settings budget 5000 wins over the profile's). |
| E07 | New row T29 for a negative timeout (it means the default). An empty `WorkingDirectory` is out of scope: wiring (S36) always passes `config.ProjectDirectory`, and the core refuses a bad folder. T06 checks that a folder with a space is passed through unchanged. |
| E08 | Covered by T02 (repository) and new row T30 (service level: exit 1, file not overwritten, no agent call). |
| E09 | Covered by T02 (cases added: `schema_version` 0, -1, and `"1"` as text are all corrupt). |
| E10 | New row T31. |
| E11 | Covered by T02 and T30 (an empty file is corrupt, not a fresh start). |
| E12 | Covered by T19. |
| E13 | New row T32. |
| E14 | New row T33. A corrupt staged output for a facet whose record has a run id fails the call with `ErrFacetProgressCorrupt` (R18 as written), before any run. |
| E15 | Covered by T16. |
| E16 | Covered by T16 (subtest added: `facets.json` deleted while old staged files remain, so all six run). |
| E17 | Covered by T18. |
| E18 | New row T34 (a real two-call run: `platform` fails, then only `platform` runs again). |
| E19 | New row T34 (subtest: a `pending` facet with an old run id gets a fresh run id and `Attempts + 1`). |
| E20 | Covered by T17 (case added: every planned id is already present, so there is no append). |
| E21 | Out of scope for a half line: the `FileStore.AppendFile` contract (`internal/storage`, "On a failed write no part of data stays in the file") rules out a half-written line. A corrupt `claims.jsonl` from any other cause is returned unchanged as S06 `ErrResearchFileCorrupt` (T21, case added). |
| E22 | Out of scope. Planned ids always continue after the highest `C` number that was in the file when they were planned (R13), and only this append writes them. An id that is already present can only come from this run's own interrupted append. |
| E23 | New row T35. |
| E24 | Covered by T08 and T22 (missing file starts at `C1`) and T35 (an empty file starts at `C1`). |
| E25 | New row T36. |
| E26 | New row T37 (both the `appending` save and the final `appended` save fail; a rerun has no duplicates and no new agent call). |
| E27 | Covered by T11 (case added: two failures named in PRD order with the exact message). |
| E28 | Covered by T11 (case added: a 250-rune `é` error is cut to exactly 200 runes and stays valid UTF-8). |
| E29 | New row T38. |
| E30 | New row T39. |
| E31 | Covered by T11 (per-facet deadline → `timeout`) and T12 (parent deadline → exit 10, wraps `context.DeadlineExceeded`). |
| E32 | New row T40. A facet that finishes as the parent is cancelled may end `staged` (then its file carries the record's run id) or `pending`. Nothing is lost: the next call finishes with all 12 claims. |
| E33 | Covered by T13. |
| E34 | New row T41. |
| E35 | Covered by T20 (cap, dropped count, sink failure). A nil `EventSink` is out of scope: §4.3 says all dependencies are required, and no service in the repo nil-checks its constructor dependencies. |
| E36 | Covered by running the service tests with `-race` (`make test-race`). The fakes write only per-facet slots. |
| E37 | Covered by T10 (cases added: `claims: null`, `claims` missing, white-space-only claim, empty and ten `applies_to` tags, a claim that sets its own `status`, an exact 2000-byte URL, 1000-rune quote, five sources, an error on the second claim, and rule order). |
| E38 | Covered by T11 (cases added: `null` and white-space-only output are `missing_output`) and T10 (cases added: `{}`, `[]` and a bare string are `invalid_output`). |
| E39 | Covered by T07, T08 and T10 (a claim that sets `status` is refused by `DisallowUnknownFields`). |
| E40 | New row T42. |
| E41 | Covered by T24 at the constructor level. `crypto/rand.Read` cannot fail on Go 1.24+ (go.mod says `go 1.24`), and §4.3 gives no seam, so the `run_id` branch stays a defensive return, as in S24 (T42 of S24). |
| E42 | Covered by T22 (no files → nil) and new row T43 (delete failure and `ReplaceClaims` failure). |
| E43 | Covered by T02 (unknown facet `../x` refused on find and save; nothing written). |
| E44 | Out of scope. The service only uses forge-relative paths through the `FileStore`; `WorkingDirectory` is passed through unchanged (T06 uses `/work/demo project`). |

## Decisions

- D?? · 2026-12-09 · S30 a lookup error from `PhaseService.CurrentState` or `IntentService.IntentHash` during the R04 guard is returned unchanged (like the S08 profile errors in R05), before any research file is read or written and with no agent call (T28) · source: finder E03; spec R04, R05 · by: feature-tdd
- D?? · 2026-12-09 · S30 "latest `intent_signed` gate" means the last `intent_signed` entry in `ProjectState.Gates` (oldest first). Entries of other gates are ignored. Approved-then-rejected is not signed; rejected-then-approved is signed (T04, T27) · source: finder E02; models.ProjectState.Gates comment "oldest first" · by: feature-tdd
- D?? · 2026-12-09 · S30 R05 allowlist check is a plain prefix test on `.forge/research/` (with the slash) plus a `..` test, so `.forge/researchX/**` and a bare `.forge/research` are unsafe. The problem text for both is `write allowlist entry "<entry>" is outside .forge/research/`. A negative `settings.FacetTokenBudget` is used as given (only 0 falls back) and so is unsafe (T05) · source: finder E05, E06; spec R02, R05 · by: feature-tdd
- D?? · 2026-12-09 · S30 `FacetCallTimeout` ≤ 0 means the 20-minute default (T29) · source: finder E07; spec §4.3 "0 = default" (safest reading for negatives) · by: feature-tdd
- D?? · 2026-12-09 · S30 `facets.json` must hold exactly six records, in `ResearchFacetNames()` order, each with a known status. Anything else (wrong count, duplicate, unknown or out-of-order facet, unknown status) is `ErrFacetProgressCorrupt` for `research/facets.json`; nothing is changed and no agent runs (T31). An empty file is corrupt, not a fresh start (T30) · source: finder E10, E11; spec §4.1 "always six, in ResearchFacetNames order" · by: feature-tdd
- D?? · 2026-12-09 · S30 the exit-4 message takes the first 8 characters of each hash, or the whole hash when it is shorter (T32) · source: finder E13; spec §4.4 · by: feature-tdd
- D?? · 2026-12-09 · S30 a corrupt or newer staged output for a facet whose record has a run id fails the call (R18 as written: `ErrFacetProgressCorrupt` or `ErrUnsupportedFacetProgressVersion` with the output's file name), before any run and without changing `facets.json`. It is not silently re-run (T33) · source: finder E14; spec R18 · by: feature-tdd
- D?? · 2026-12-09 · S30 `nextClaimNumber` counts only ids of the form `C` followed by decimal digits that fit in an `int`. Other ids (`X7`, `Cabc`, an id too large for an `int`) are ignored. `C0` counts as 0. An empty or missing file starts at `C1` (T35) · source: finder E23, E24; spec R13 · by: feature-tdd
- D?? · 2026-12-09 · S30 a run where every facet returns `claims: []` ends with every facet `appended`, `claim_count` 0, and returns an empty, non-nil slice, now and on the next call (T36) · source: finder E25; spec E17, R16 · by: feature-tdd
- D?? · 2026-12-09 · S30 claim-file failures: a raw `AppendClaims` or `ReplaceClaims` failure becomes S06 `ErrSavingResearch` for `research/claims.jsonl`, and a raw `FindClaims` read failure becomes S06 `ErrLoadingResearch`, both keeping the cause (exit 1). Typed S06 errors (`ErrResearchFileCorrupt`, `ErrUnsupportedResearchVersion`) are returned unchanged. The S06 repository returns raw storage errors (`research_repository.go:45-54`), and go-layers.md forbids raw storage errors leaking out of a service (T21, T43) · source: spec R18, T21 ("S06 ErrSavingResearch"); .claude/rules/go-layers.md · by: feature-tdd
- D?? · 2026-12-09 · S30 when several outcomes happen in one call, the error follows §4.3 steps 9–11: a `facets.json` save failure first, then the sink error (R17), then cancellation (exit 10), then a staged-save failure (exit 1), then failed facets (exit 7) (T38) · source: finder E29; spec §4.3 · by: feature-tdd
- D?? · 2026-12-09 · S30 a worker whose context was cancelled (parent cancel or a sibling's staged-save failure) and that has no valid output gets no failure code, so its facet goes back to `pending`, even if the core returned an error or an `aborted` stop. A completed, valid output that arrives as the cancel happens may still be staged; a `staged` record always has its staged file with the same run id (T12, T13, T39, T40) · source: finder E30, E32, E33; spec R10, R11 · by: feature-tdd
- D?? · 2026-12-09 · S30 model output that is empty, only white space, or `null` is `missing_output`. `{}`, an array or a bare string is `invalid_output`. A missing or `null` `claims` is `invalid_output` with path `claims`. Every `invalid_output` reason starts with `<path>: ` (for example `claims[0].sources[0].url: …`), and the facet rule's reason is exactly `facet: expected <asked>, got <given>` (T10, T11) · source: finder E37, E38; spec §4.4, §4.5, E15 · by: feature-tdd
- D?? · 2026-12-09 · S30 run ids, the prompt's "Today is" date and every source's `retrieved` date use the UTC value of the service clock, taken once per `RunFacets` call (T42) · source: finder E40; spec R02, R15 · by: feature-tdd
- D?? · 2026-12-09 · S30 `ResetFacets` wraps a delete failure in `ErrSavingFacetProgress` and a `ReplaceClaims` failure in S06 `ErrSavingResearch`, logs it with `logger.Error`, and returns it (exit 1). The test does not fix the order of the two steps (T43) · source: finder E42; spec R18, R19 · by: feature-tdd
- D?? · 2026-12-09 · S30 `newResearchRunID(now time.Time) (string, error)` has the same shape as S24 `newPolicyRunID`. The `run_id` failure path is checked through `apperrors.NewErrResearchInternal`, because `crypto/rand.Read` cannot fail on Go 1.24+ (T24) · source: finder E41; spec R22; internal/services/use_policy_service.go:406 · by: feature-tdd
- D?? · 2026-12-09 · S30 the facet log lines are the Info lines that carry a `facet` attribute (the message text is free). The dropped-events Warn is exactly `facet events dropped` and names the facet and the count (T20, T23) · source: spec R17, R20 (message of the facet line not given) · by: feature-tdd
