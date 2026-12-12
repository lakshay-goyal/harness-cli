# S01 · Fail-soft quote check with a judge model codex can run

- **Feature:** 009-research-loop-fixes · **Tier:** deep · **Wave:** 1 · **Depends on:** none
- **Requirements covered:** R01, R02, R03, R04, R05, R07, R08, R09, R10, R11, R12, R16
- **Implementation style:** beginner-first. Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action, checks in their own homes, no per-step file splits. That rule wins over the file split in section 5.
- **Base code:** the working tree with the uncommitted feature-008 changes (06-context.md, D1718). This spec touches no 008 file.

## 1. Problem
The quote check asks codex to judge with the person's login model (`--model deepseek/deepseek-v4.1-flash`),
which codex cannot run, so every judge call fails (`quote_verifier_service.go:409-415`,
`judge_adapter_factory.go:75-82`, `codex_judge_adapter.go:175-186`). Three failures in a row then abort the whole
check with exit 9, and because claims are saved only at the end, every check is lost
(`quote_verifier_service.go:186-189,389-395`). Research never reaches the gap analysis, and the gap analysis
itself tells the user to run `forge research` again, which starts over (`gap_errors.go:19-21`).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN the fallback judge sends a request to codex THE SYSTEM SHALL start codex without `--model`, whatever `Model` the caller set. |
| R02 | WHEN codex is missing (not on PATH, or not found when it starts) THE SYSTEM SHALL send the caller's request, `Model` included, to the core judge unchanged. |
| R03 | THE SYSTEM SHALL keep the helper model choice (`FORGE_HELPER_MODEL`, else the login model, else `claude-haiku-5-5`) and keep sending it as the quote check's `JudgeRequest.Model`. |
| R04 | IF the judge fails or gives a malformed verdict for a source THEN THE SYSTEM SHALL mark only that source `judge_error`, give its claim status `unverified` with `unchecked_reason` `judge_error` when no source supports it, and go on with the next claim without returning an error. |
| R04 | WHEN the judge has failed 3 times in a row in one run THE SYSTEM SHALL make no further judge call in that run and give every later source that needs the judge the outcome `judge_error`. |
| R04 | WHEN a claim is checked and its status is not `unverified`, or no source has outcome `judge_error`, THE SYSTEM SHALL save it with no `unchecked_reason`. |
| R05 | WHEN a claim has been checked THE SYSTEM SHALL write it to `research/claims.jsonl` (merged with the saved claims and every claim checked before it in this run) before checking the next claim. |
| R05 | IF writing `claims.jsonl` fails THEN THE SYSTEM SHALL stop the run with `ErrSavingResearch` (exit 1) and keep the claims written before. |
| R07 | WHEN the run's context is cancelled THE SYSTEM SHALL stop with `ErrQuoteVerificationCancelled` (exit 10) and keep every claim checked before the cancel. |
| R08 | IF 5 page fetches fail with a network error and none succeeded in the run THEN THE SYSTEM SHALL stop with `ErrQuoteVerificationAborted` (exit 9) and keep every claim checked before the stop. |
| R09 | WHEN the quote check finishes with some claims left unchecked by the judge THE SYSTEM SHALL return the checked claims with no error, so the research step of the pipeline goes on to the gap analysis. |
| R10 | IF the gap analysis finds no verified fresh claim and at least one claim has `unchecked_reason` `judge_error` THEN THE SYSTEM SHALL block research with the reason `no verified claims: the judge could not check the claims` and return `ErrNoVerifiedClaims` (exit 7) whose message gives the count and says to fix the judge or retry later without starting research over. |
| R11 | WHEN a quote check run finishes without error with one or more checked claims that have `unchecked_reason` `judge_error` THE SYSTEM SHALL log exactly one Warn line with their count and whether the judge was stopped, and no claim or page text. |
| R12 | WHEN `forge research` runs and the judge fails for some claims but at least one claim is verified THE SYSTEM SHALL finish research up to the gap decisions and exit with the usual code (0 when the gaps are decided), with the Warn line on stderr. |
| R16 | WHEN `RunFacets` is called and every facet is already done THE SYSTEM SHALL make no researcher call. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Codex gets no model; the core judge keeps the model it gets today | decisions.md D1709 (03-answers.json Q01) |
| D02 | The model is cleared in `fallbackJudgeAdapter.askCodex`, not in the quote verifier or the codex adapter; spec review via codex is fixed too | D1722 |
| D03 | After 3 judge failures in a row, no more judge calls this run; pages are still matched, so a claim with every quote missing can still be `rejected` | D1710, D1723 |
| D04 | A claim the judge could not check stays `unverified` with `unchecked_reason: judge_error`; set only when status is `unverified` and a source is `judge_error` | D1711, D1720 |
| D05 | Claim schema version stays 1; the field is additive and omitted when empty | D1719 |
| D06 | Save after each claim with the existing atomic `ReplaceClaims`; no new repository method | D1724 |
| D07 | The network stop stays (exit 9); claims checked before it stay saved | D1712 (Q04) |
| D08 | Unchecked claims do not change the exit code; one Warn line gives the count | D1715 (Q07) |
| D09 | Zero verified claims still block research (exit 7); the message names the judge when it failed | D1716 (Q08) |
| D10 | No change to `pipeline_service.go`; fail-soft inside the verifier is enough | D1725 |
| D11 | R01's "e2e with a scripted judge that fails on a foreign model" is proved by the factory unit test instead: the codex command line is fully visible through the fake runner, and a fake codex binary would need the whole codex event protocol | D1729 |

## 4. Contracts
```go
// internal/models/researchmodels/claim.go
// Why a claim is still unverified after a quote check (feature 009). Empty when it was checked.
const ClaimUncheckedReasonJudgeError = "judge_error"

type Claim struct {
	ID            string        `json:"id"`
	Facet         string        `json:"facet"`
	Claim         string        `json:"claim"`
	Level         string        `json:"level"`
	Sources       []ClaimSource `json:"sources"`
	Corroboration int           `json:"corroboration"`
	Confidence    string        `json:"confidence"`
	AppliesTo     []string      `json:"applies_to"`
	Status        string        `json:"status,omitempty"`
	CheckedAt     *time.Time    `json:"checked_at,omitempty"`
	Stale         bool          `json:"stale,omitempty"`
	UncheckedReason string      `json:"unchecked_reason,omitempty"` // NEW: ClaimUncheckedReasonJudgeError or ""
	SchemaVersion int           `json:"schema_version,omitempty"`   // CurrentClaimSchemaVersion stays 1
}

// internal/services/research/quote_verifier_service.go — interface signatures unchanged, doc comment changes:
type QuoteVerifierService interface {
	// VerifyClaims checks every claim and saves each one to research/claims.jsonl as soon as it is checked, then
	// returns the checked claims in input order. A judge failure only marks its claim; only bad input, a cancel,
	// the network stop, a run-id failure or a storage error return an error, and claims checked before them stay saved.
	VerifyClaims(ctx context.Context, claims []researchmodels.Claim) ([]researchmodels.Claim, error)
	// CheckClaim checks one claim and returns the detail. It does not save claims.
	CheckClaim(ctx context.Context, claim researchmodels.Claim) (ClaimCheck, error)
}

// per-run memory gains no field (the judge is stopped when the count reaches 3; no judge call, so no reset, can follow); maximumConsecutiveJudgeFailures (3) stays; quoteJudgeAbortReason is removed.
type quoteVerificationRun struct {
	// … existing fields …
	consecutiveJudgeFailures int // unchanged; NEW meaning: at maximumConsecutiveJudgeFailures the judge is stopped for this run
}

// internal/apperrors/researcherrors/gap_errors.go
type ErrNoVerifiedClaims struct {
	ClaimsJudgeCouldNotCheck int // NEW
}
func NewErrNoVerifiedClaims() error                                               // unchanged, count 0
func NewErrNoVerifiedClaimsAfterJudgeFailures(claimsJudgeCouldNotCheck int) error // NEW
// Error() with count 0 (unchanged):
//   no verified claims to build the reference workflow from; run "forge research" again
// Error() with count K > 0:
//   no verified claims to build the reference workflow from: the judge could not check K claims; fix the judge (codex, or FORGE_JUDGE) or retry later in forge (run_research without from_scratch) instead of starting research over
// ExitCode() 7 (ExitCodeBlocked), ErrorCode() "no_verified_claims" — both unchanged.

// internal/services/research/gap_service_guards.go
func guardHasVerifiedGapClaims(verifiedClaims []researchmodels.Claim, allClaims []researchmodels.Claim) error

// internal/services/research/gap_service.go — new block reason constant beside gapBlockReasonNoClaims (:104)
const gapBlockReasonJudgeFailed = "no verified claims: the judge could not check the claims"
```

Warn line (logged by the quote verifier, once per `VerifyClaims` run, only when the count is > 0):
`level=WARN msg="claims left unverified because the judge failed" claims=<K> judge_stopped=<true|false>` (`judge_stopped` is `consecutiveJudgeFailures >= maximumConsecutiveJudgeFailures` at the end of the run)

| command | args | flags | output | exit codes |
|---|---|---|---|---|
| `forge research` / `forge new` / `forge resume` / `forge exec` | unchanged | unchanged | stdout unchanged; the Warn line above on stderr when K > 0 | 0 or the gate's code when K > 0 and a claim is verified (was 9); 7 when no claim is verified; 9 only for the network stop; 10 on cancel; 1 on a claims write failure |

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/models/researchmodels/claim.go | changed | model | `ClaimUncheckedReasonJudgeError` + `UncheckedReason` field | `Status`/`Stale` in the same file |
| 2 | internal/apperrors/researcherrors/gap_errors.go | changed | errors | `ClaimsJudgeCouldNotCheck`, `NewErrNoVerifiedClaimsAfterJudgeFailures`, two messages | `ErrGapAnalysisFailed` in the same file |
| 3 | internal/adapters/judge_adapter_factory.go | changed | adapter factory | `askCodex` sends a copy of the request with `Model = ""`; `askFallback` keeps getting the original | — |
| 4 | internal/services/research/quote_verifier_service.go | changed | service | `VerifyClaims`: save after each claim (helper `saveCheckedClaim`), one Warn line at the end (helper `warnAboutClaimsTheJudgeCouldNotCheck`); `checkClaim`: set `UncheckedReason` (helper `claimUncheckedReason(status, sourceChecks)`); `judgeQuoteSupport`: no abort; skip the call when `consecutiveJudgeFailures` has reached 3; remove `quoteJudgeAbortReason`; update doc comments | the existing `VerifyClaims` story |
| 5 | internal/services/research/gap_service_guards.go | changed | guard | `guardHasVerifiedGapClaims(verified, all)` returns `NewErrNoVerifiedClaimsAfterJudgeFailures(K)` when K > 0 (helper `countClaimsTheJudgeCouldNotCheck`) | the same function |
| 6 | internal/services/research/gap_service.go | changed | service | `runGapAnalysis` step 2: `loadGapClaims` + `selectVerifiedGapClaims`, guard with all claims, block with the reason from the one-line helper `gapBlockReasonFor(err error) string` (below the feature function: `gapBlockReasonJudgeFailed` when `errors.As` finds `ErrNoVerifiedClaims` with K > 0, else `gapBlockReasonNoClaims`); remove `loadVerifiedGapClaims` (its only caller) | — |
| 7 | the `_test.go` files of rows 2–6, `research_facet_service_test.go`, and new `tests/e2e/research_fail_soft_e2e_test.go` | changed/new | tests | section 7 | `tests/e2e/wave_09_e2e_test.go:452-480` |

The new `VerifyClaims` story (about 35 lines):
```go
// 1. Nothing to check means nothing to fetch, judge or write.
// 2. Guard the claims.  3. Load the saved claims once.  4. Start the run.
// 5. Check each claim in order and save it at once; a cancel, the network stop or a save error stop the run,
//    and what was saved stays saved.
for _, claim := range claims {
	claimCheck, err := service.checkClaim(ctx, run, claim)
	if err != nil {
		return nil, err
	}
	checkedClaims = append(checkedClaims, claimCheck.Claim)
	savedClaims, err = service.saveCheckedClaim(savedClaims, claimCheck.Claim)
	if err != nil {
		return nil, err
	}
}
// 6. Say once how many claims the judge could not check.
service.warnAboutClaimsTheJudgeCouldNotCheck(run, checkedClaims)
return checkedClaims, nil
```

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | judge fails, fails, succeeds, fails, fails | no stop; count resets on the success; statuses `unverified,unverified,verified,unverified,unverified`; failed ones carry `judge_error` |
| E02 | judge stopped, a later claim's quote is not on its page | that claim is `rejected` with no judge call and no `unchecked_reason` |
| E03 | claim with one `fetch_failed` source and one `judge_error` source | `unverified` with `unchecked_reason: judge_error` |
| E04 | claim saved with `judge_error` is checked again and the judge says supports | status from the table, `unchecked_reason` cleared |
| E05 | claim with only `fetch_failed` or `robots_disallowed` sources | `unverified`, no `unchecked_reason` |
| E06 | writing `claims.jsonl` fails on the 2nd claim | `ErrSavingResearch` (exit 1); claim 1 is saved; claim 2 and later are not |
| E07 | cancel during the judge call of claim 3 | `ErrQuoteVerificationCancelled` (exit 10); claims 1–2 saved; claim 3 unchanged |
| E08 | 5 network failures and no success (claims 1–5) | exit 9 after the 5th fetch; claims 1–4 saved as `unverified` (fetch_failed, no reason); claim 5 unchanged |
| E09 | the same claim text, quote and URL twice in a run | judged once, also after a stop |
| E10 | a checked claim with an id not in the saved file | appended at the end, in input order, on its own save |
| E11 | empty input | no fetch, no judge call, no write, no Warn line |
| E12 | codex not on PATH, request model `deepseek/deepseek-v4.1-flash` | core judge runs with that model (`FellBack: true`), as today |
| E13 | codex on PATH but not found when started (race) | core judge gets the original request, model included |
| E14 | caller sets no model (monitor, verify) | codex command unchanged (no `--model`), core judge uses its profile model |
| E15 | old `claims.jsonl` lines without `unchecked_reason` | read as `""`; written back without the key |
| E16 | every claim is `judge_error` | gap analysis blocks research with `gapBlockReasonJudgeFailed`; `ErrNoVerifiedClaims` with K, exit 7; no researcher call |
| E17 | no verified claims, none with `judge_error` (for example all fetch_failed) | unchanged block reason and message |
| E18 | `CheckClaim` (single claim, used by claim recheck) | sets `UncheckedReason` on the returned claim, writes nothing, logs no Warn count line |
| E19 | all facets done, `RunFacets` called again | returns this research run's claims; zero researcher calls |
| E20 | the network stop, a cancel or a save error after some `judge_error` claims | the error is returned and no count Warn line is logged (the claims and their reason are saved; the agent's result reports the count, S03) |

## 7. Test plan (TDD order)
| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R01 | unit | TestCodexJudgeIsNeverGivenTheRequestedModel | internal/adapters/judge_adapter_factory_test.go | codex found, request `Model: "deepseek/deepseek-v4.1-flash"`: the codex command has no `--model` and no model id |
| T02 | R02 | unit | TestCoreFallbackJudgeKeepsTheRequestedModel | internal/adapters/judge_adapter_factory_test.go | codex missing (LookPath fails) and codex vanished (start not found): `core.Requests[0].Model` is the requested model (E12, E13) |
| T03 | R03 | unit | existing `helperModelName` tests in internal/app/app_wave_three_test.go and the model check in TestCheckClaimJudgesAFoundQuoteWithTheFixedRubric | internal/app/app_wave_three_test.go, internal/services/research/quote_verifier_service_test.go | stay green unchanged: helper model choice and `JudgeRequest.Model` unchanged |
| T04 | R04 | unit | TestVerifyClaimsMarksAJudgeFailureOnItsClaimAndGoesOn | internal/services/research/quote_verifier_service_test.go | judge fails for claim 2 of 5: no error, 5 claims returned and saved, claim 2 `unverified` + `judge_error`, the others have no reason |
| T05 | R04 | unit | TestVerifyClaimsStopsAskingTheJudgeAfterThreeFailuresInARow | internal/services/research/quote_verifier_service_test.go | replaces subtest "the judge fails for 3 sources in a row": 4 claims, judge always fails: exactly 3 judge calls, no error, all 4 saved `unverified` + `judge_error` |
| T06 | R04 | unit | subtest "a judge success resets the count" (extended) | internal/services/research/quote_verifier_service_test.go | E01, plus the reasons per claim |
| T07 | R04 | unit | TestVerifyClaimsAfterAJudgeStopStillRejectsMissingQuotes | internal/services/research/quote_verifier_service_test.go | E02: no 4th judge call; the claim with a missing quote is `rejected` |
| T08 | R04 | unit | TestCheckClaimSetsTheUncheckedReasonOnlyForAJudgeError | internal/services/research/quote_verifier_service_test.go | table E03, E04, E05, E18 |
| T09 | R05 | unit | TestVerifyClaimsSavesEachClaimAsSoonAsItIsChecked | internal/services/research/quote_verifier_service_test.go | a store that records each write of `research/claims.jsonl`: one write per claim, write k holds claims 1..k checked and the rest as saved before; E10 |
| T10 | R05 | unit | TestVerifyClaimsKeepsEarlierClaimsWhenASaveFails | internal/services/research/quote_verifier_service_test.go | E06: `ErrSavingResearch`, exit 1, claim 1 saved; the existing row "claims save fails" in TestVerifyClaimsReturnsPageCacheErrorsWithoutSaving stays green |
| T11 | R07 | unit | TestVerifyClaimsStopsOnCancellationAndKeepsCheckedClaims | internal/services/research/quote_verifier_service_test.go | replaces TestVerifyClaimsStopsOnCancellationWithoutSaving: E07, exit 10, cause kept |
| T12 | R08 | unit | subtest "five network failures with no success" (rewritten) | internal/services/research/quote_verifier_service_test.go | E08: exit 9 after 5 fetches, claims 1–4 saved, claim 5 and the seeded C7 unchanged |
| T13 | R11 | unit | TestVerifyClaimsLogsOneWarnLineWithTheJudgeErrorCount | internal/services/research/quote_verifier_service_test.go | 3 judge failures: exactly one WARN line with `claims=3` and `judge_stopped=true`, no claim or page text; E11 logs none; "one warn line per abort" subtest rewritten to the network stop |
| T14 | R10 | unit | TestGapErrorsHaveTheirExitCodesAndMessages (new row) | internal/apperrors/researcherrors/gap_errors_test.go | `NewErrNoVerifiedClaimsAfterJudgeFailures(3)`: exit 7, code `no_verified_claims`, the K message; count 0 keeps the old message |
| T15 | R10 | unit | TestAnalyzeGapsWithOnlyJudgeErrorsBlocksResearchNamingTheJudge | internal/services/research/gap_service_test.go | E16: block reason `gapBlockReasonJudgeFailed`, error count 2, no researcher call |
| T16 | R10 | unit | existing TestAnalyzeGapsWithNoVerifiedClaimsBlocksResearchWithoutCallingTheAgent | internal/services/research/gap_service_test.go | E17 stays green with the old reason |
| T17 | R16 | unit | TestRunFacetsWhenEveryFacetIsDoneCallsNoResearcher | internal/services/research/research_facet_service_test.go | E19: second `RunFacets` makes zero core calls and returns this research run's claims |
| T18 | R09, R12 | e2e | TestResearchGoesOnToTheGapsWhenTheJudgeFailsForOneClaim | tests/e2e/research_fail_soft_e2e_test.go | `forge research --answers` with a scripted judge `failure` entry for one claim other than C1 (matched by `materials_contains`; the scripted gap entry cites C1, so C1 must be verified) and verdicts for the rest: exit 0, `gaps.json` written, that claim `unverified` + `"unchecked_reason":"judge_error"` in `claims.jsonl`, stderr has the Warn line with `claims=1` |
| T19 | R10 | e2e | TestResearchWithAJudgeThatAlwaysFailsBlocksNamingTheJudge | tests/e2e/research_fail_soft_e2e_test.go | scripted judge always fails: exit 7, stderr names the judge, every claim saved with `judge_error` (none lost) |

## 8. Out of scope
- A judge-model setting such as `FORGE_JUDGE_MODEL` (D1709), any change to `helperModelName`, the use policy or `internal/config`.
- Making the network stop fail-soft (D1712).
- The agent's `run_research` result and `from_scratch` (S03); the agent loop and prompt (S02).
- The plain "run forge research again" message of `ErrNoVerifiedClaims` (kept; only the judge case changes).
- A spend cap (D1717).

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| — | none | — |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/adapters/... ./internal/apperrors/researcherrors/... ./internal/services/research/... ./internal/app/...
go test -tags e2e ./tests/e2e/ -run 'TestResearchGoesOnToTheGapsWhenTheJudgeFailsForOneClaim|TestResearchWithAJudgeThatAlwaysFailsBlocksNamingTheJudge'
make verify
```
