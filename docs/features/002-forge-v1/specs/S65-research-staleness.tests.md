# S65 · Research staleness re-check: test manifest

Written by `feature-tdd` on 2026-12-09, on branch `feature/002-S65-research-staleness` (base `feature/002-forge-v1`).
Rows T01–T21 come from spec §7. Rows T24–T29 are new, from the edge-case-finder list (decisions below). T22 and T23 are e2e rows handed to wire-wave-8 (S68, `tests/e2e/wave_08_e2e_test.go`); they are not written here.
"red: compile" means the package does not build, so every test in it fails. Every row below is red today. None is green-before.
Run: `go test ./internal/services/ -run 'ClaimRecheck|SelectDueClaims|RateLimitBoundNodes|ClaimValueChanged|RecheckClaims|RecheckBeforeDeploy|ClaimCheckedDeploy|DecodeClaimRecheck|BuildClaimRecheck'` and `go test ./internal/cli/ -run ClaimsRecheck`.

Missing names in `internal/services`: ClaimRecheckService, ClaimRecheckDependencies, ClaimRecheckSettings (including `RandomSource`, see D?? below), ClaimRecheckRequest, ClaimRecheckResult, ClaimRecheckItem, NewClaimRecheckService, NewClaimCheckedDeployService, SelectDueClaims, RateLimitBoundNodes, ClaimValueChanged, decodeClaimRecheckOutput, newClaimRecheckCandidate, claimRecheckOutputClaim, claimRecheckOutputSource, ClaimDueReason*, ClaimRecheckOutcome*, AuditKindClaim*, and in `apperrors`: ErrClaimsUnconfirmed, ErrClaimsBlockDeploy, ErrClaimRecheckCancelled, ErrClaimRecheckInternal with their constructors. In `internal/cli`: newClaimsCommand (plus the `services.*` names above).

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02 | TestSelectDueClaimsAppliesScopeAndTwelveMonthRule, TestSelectDueClaimsKeepsInputOrderAndFirstReason | `internal/services/claim_recheck_service_selection_test.go` | red: compile (undefined: SelectDueClaims, ClaimDueReason*) |
| T02 | R03 | TestRateLimitBoundNodesFindsNodesCitingTheClaim | `internal/services/claim_recheck_service_selection_test.go` | red: compile (undefined: RateLimitBoundNodes) |
| T03 | R08 | TestDecodeClaimRecheckOutputRejectsBrokenAnswers | `internal/services/claim_recheck_service_output_test.go` | red: compile (undefined: decodeClaimRecheckOutput) |
| T04 | R09 | TestClaimRecheckCandidateKeepsIdentityAndResetsVerification | `internal/services/claim_recheck_service_output_test.go` | red: compile (undefined: newClaimRecheckCandidate, claimRecheckOutputClaim) |
| T05 | R13 | TestClaimValueChangedIgnoresCaseSpaceAndTrailingPeriod | `internal/services/claim_recheck_service_output_test.go` | red: compile (undefined: ClaimValueChanged) |
| T06 | R07 | TestBuildClaimRecheckRequestUsesResearcherProfileAndMarksDataUntrusted, TestBuildClaimRecheckRequestPrefersTheSettingsTokenBudget, TestBuildClaimRecheckRequestGivesEveryClaimItsOwnRunID | `internal/services/claim_recheck_service_prompt_test.go` | red: compile (undefined: NewClaimRecheckService, ClaimRecheckSettings) |
| T07 | R04, R05, R10 | TestRecheckClaimsConfirmsAnUnchangedClaim | `internal/services/claim_recheck_service_test.go` | red: compile (undefined: NewClaimRecheckService, ClaimRecheckRequest) |
| T08 | R11, R17, R18 | TestRecheckClaimsWithChangedLimitRecordsAuditAndImpact | `internal/services/claim_recheck_service_test.go` | red: compile (undefined: NewClaimRecheckService, AuditKindClaimChanged) |
| T09 | R08, R12, R14, R19 | TestRecheckClaimsKeepsUnconfirmedClaimsStaleAndReturnsBlocked | `internal/services/claim_recheck_service_test.go` | red: compile (undefined: apperrors.ErrClaimsUnconfirmed, ClaimRecheckOutcomeUnconfirmed) |
| T10 | R06 | TestRecheckClaimsWithNothingDueWritesNothing | `internal/services/claim_recheck_service_test.go` | red: compile (undefined: NewClaimRecheckService) |
| T11 | R01 | TestRecheckClaimsAllRechecksEveryNonRejectedClaim | `internal/services/claim_recheck_service_test.go` | red: compile (undefined: ClaimRecheckRequest, apperrors.ErrClaimsUnconfirmed) |
| T12 | R02, R05 | TestRecheckClaimsWithoutSpecUsesRecencyScopeOnly | `internal/services/claim_recheck_service_test.go` | red: compile (undefined: NewClaimRecheckService) |
| T13 | R04, R16 | TestRecheckClaimsAbortsWithoutSavingOnDependencyErrors | `internal/services/claim_recheck_service_test.go` | red: compile (undefined: ClaimRecheckSettings.RandomSource, apperrors.ErrClaimRecheckInternal) |
| T14 | R15 | TestRecheckClaimsCancelledSavesNothing | `internal/services/claim_recheck_service_test.go` | red: compile (undefined: apperrors.ErrClaimRecheckCancelled) |
| T15 | R17 | TestRecheckClaimsWritesAuditBeforeClaimsAndReportsSaveFailures | `internal/services/claim_recheck_service_test.go` | red: compile (undefined: NewClaimRecheckService) |
| T16 | R20 | TestRecheckClaimsLogsIdsAndOutcomesOnly | `internal/services/claim_recheck_service_test.go` | red: compile (undefined: NewClaimRecheckService) |
| T17 | R21, R22 | TestRecheckBeforeDeployBlocksOnPendingBoundChanges, TestRecheckBeforeDeployBlocksOnClaimsFoundByTheCheckItself, TestRecheckBeforeDeployReportsInternalAndUpstreamErrors | `internal/services/claim_recheck_service_deploy_test.go` | red: compile (undefined: apperrors.ErrClaimsBlockDeploy, ErrClaimRecheckInternal, AuditKindClaimChanged) |
| T18 | R23 | TestClaimCheckedDeployServiceRechecksBeforeDeployOnly | `internal/services/claim_recheck_service_deploy_test.go` | red: compile (undefined: NewClaimCheckedDeployService) |
| T19 | R19, R22 | TestClaimRecheckErrorsCarryExitCodesAndMessages | `internal/services/claim_recheck_service_test.go` | red: compile (undefined: apperrors.NewErrClaimsUnconfirmed, NewErrClaimsBlockDeploy, NewErrClaimRecheckCancelled, NewErrClaimRecheckInternal) |
| T20 | R24 | TestClaimsRecheckCommandPrintsOutcomesAndNextStep | `internal/cli/claims_command_test.go` | red: compile (undefined: newClaimsCommand, services.ClaimRecheckResult) |
| T21 | R24 | TestClaimsRecheckCommandRejectsArgsAndPassesErrors | `internal/cli/claims_command_test.go` | red: compile (undefined: newClaimsCommand) |
| T22 | R24, R10 | (handed to wire-wave-8 / S68) | `tests/e2e/wave_08_e2e_test.go` | not written here |
| T23 | R22, R23 | (handed to wire-wave-8 / S68) | `tests/e2e/wave_08_e2e_test.go` | not written here |
| T24 | R01 (E10, E13, E14, E15) | TestSelectDueClaimsHandlesOddTimesAndDuplicates | `internal/services/claim_recheck_service_selection_test.go` | red: compile (undefined: SelectDueClaims) |
| T25 | R03 (E09) | TestRateLimitBoundNodesIgnoresLookalikeReferences | `internal/services/claim_recheck_service_selection_test.go` | red: compile (undefined: RateLimitBoundNodes) |
| T26 | R09 (E14) | TestClaimRecheckCandidateUsesTheUTCDate | `internal/services/claim_recheck_service_output_test.go` | red: compile (undefined: newClaimRecheckCandidate) |
| T27 | R07 (E06) | TestBuildClaimRecheckRequestEscapesClaimTextThatClosesTheDataTag | `internal/services/claim_recheck_service_prompt_test.go` | red: compile (undefined: NewClaimRecheckService) |
| T28 | (reserved) | not used: the extra T03/T05 rows for E04 and E18 live inside T03 and T05 | - | - |
| T29 | R10 (E14) | TestRecheckClaimsUsesUTCForCheckedAt | `internal/services/claim_recheck_service_test.go` | red: compile (undefined: NewClaimRecheckService) |

## Edge-case decisions (step 2)

| edge case | decision |
|---|---|
| E01, E02 | covered by T10, T12 (corrupt line) |
| E03 | blank line mid-file counts as corrupt: sub-test in T12. A candidate keeps the old `SchemaVersion`: T04 |
| E04 | NBSP counts as white space; NFC and NFD forms differ (fail safe: `changed`); RTL text compares by characters: rows in T05 |
| E05 | out of scope: S30 length rules apply to the candidate via `CheckClaim` (S31); the spec has no audit truncation rule, so none is tested |
| E06 | T27 (JSON escaping keeps `</claim_data>` out of the prompt: exactly two occurrences) |
| E07 | out of scope: audit lines are JSON, so newline and `;` are safe, and S63's parser of `was:/now:` is S63's test |
| E08 | T02 (`C7` vs `C70`, case, nil spec) |
| E09 | T25 |
| E10 | T24 (duplicate ids keep input order in selection). Service-level duplicate handling is out of scope: S06 owns claim-file integrity |
| E11 | out of scope: facet validity is S30/S31's rule; a wrong answer facet is T03/T09 |
| E12 | T01 |
| E13 | T24 (zero CheckedAt is due, future CheckedAt is not) |
| E14 | T24 (zones), T26, T29 |
| E15 | T24 (leap day: cutoff is 1 March) |
| E16 | T13 (run-id failure through the new `RandomSource` setting), T06 (pattern) |
| E17 | `stopped:budget` row added to T09. An empty stop reason is out of scope (adapters always set one) |
| E18 | rows in T03: empty, `null`, array, trailing data, two objects → `invalid_output:output`. `claims: null` is not pinned (spec silent) |
| E19 | T14 sub-test: a cancelled caller wins over a deadline error returned at the same time |
| E20 | T14 sub-test (already cancelled with due claims → exit 10). T10 sub-test: cancelled context with nothing due → no error (R06 wins) |
| E21 | out of scope: cannot be forced deterministically and the deploy gate still blocks (fail closed); R15 says "no audit on cancel" and T14 covers cancel during a run |
| E22 | T15 sub-test: audit fails on the 2nd of 3 appends; entry 1 stays; no save |
| E23, E24 | T07 (read error through `ReplaceClaims` is E22 in T15), T12 |
| E25 | T13 "corrupt state" row (unchanged, before any read) |
| E26 | T07 asserts no phase-changing PhaseService call (D14) |
| E27 | T17 rows: gate at the same instant stays pending; zero `DecidedAt` clears nothing; another gate name does not clear |
| E28 | T17 row: audit time in another zone compares as an instant |
| E29 | T17 row `C99` (unbound) is not pending |
| E30 | T17 row "no spec": nothing is bound, nothing pending |
| E31 | T17 sub-test and T18 sub-test: `ErrCoreUpstream` stops the deploy, inner not called |
| E32 | T11 second-run check; the deploy repeat is covered by T17 |
| E33 | T21 sub-test: unknown flag fails (exit not 0, today exit 1 via Cobra), service not called. `--all=false` in T20 |
| E34 | T21 sub-test: empty-string argument is exit 2 |
| E35 | T21 sub-test: `forge claims` alone prints help with `recheck`, exit 0. `forge claims bogus` is Cobra's own behaviour: out of scope |
| E36 | T21 sub-test: an empty-result error prints no table |
| E37 | T20 pins the single-id format of the spec. The multi-id `--claims C7, C9` join is shell-unsafe; not pinned here, flagged for S63 (see decisions) |
| E38 | out of scope: not a re-check rule |
| E39 | T12 sub-test: an unreadable claims file passes the read error through |
| E40 | T16 and T17 (warn line holds ids only; claim text, quote, URL absent) |

## New decisions

- D?? · 2026-12-09 · S65 run ids need a seam for a failing random reader (E20, T13), and the spec's constructor has no place for one. The tests set `ClaimRecheckSettings.RandomSource io.Reader` (zero value = `crypto/rand.Reader`). It is an added optional field; every name and signature in §4 is unchanged · source: finder E16, spec §6 E20, ADR 0005 pattern (`RandomSource` in S51/S28 deps) · by: feature-tdd
- D?? · 2026-12-09 · S65 tests build the request through `RecheckClaims` and read the core's recorded `AgentRunRequest`, because §4.4 names no function for building the request (T06) · source: spec §4.4 · by: feature-tdd
- D?? · 2026-12-09 · S65: a zero-time `CheckedAt` is due, a future `CheckedAt` is not, and the cutoff compares instants (zone does not matter) · source: finder E13, E14, spec R01 · by: feature-tdd
- D?? · 2026-12-09 · S65: a cancelled caller context beats a deadline error from the core, and a cancelled context with nothing due is not an error (R06) · source: finder E19, E20, spec R14, R15, R06 · by: feature-tdd
- D?? · 2026-12-09 · S65: the multi-claim `Next:` line joins ids with ", " as the spec says, which is not shell-safe for `forge update --claims`; the test pins only the single-id example. S63 should say what `--claims` parses · source: finder E37, spec §4.7 · by: feature-tdd
- D?? · 2026-12-09 · S65: unknown flags on `forge claims recheck` keep Cobra's behaviour (exit 1); only positional arguments get exit 2 (D16) · source: finder E33, spec D16 · by: feature-tdd
