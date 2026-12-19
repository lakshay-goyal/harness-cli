package monitor_test

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	monitor "harness_cli/internal/services/monitor"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/researcherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/testutil"
)

// claimRecheckRun runs RecheckClaims with a background context.
func claimRecheckRun(fixture *claimRecheckFixture, request types.ClaimRecheckRequest) (types.ClaimRecheckResult, error) {
	return fixture.service().RecheckClaims(context.Background(), request)
}

// claimRecheckAssertNothingWritten fails when claims or audit changed.
func claimRecheckAssertNothingWritten(t *testing.T, fixture *claimRecheckFixture, claimsBefore []byte) {
	t.Helper()
	if !bytes.Equal(fixture.claimsFileBytes(), claimsBefore) {
		t.Errorf("the claims file must not change")
	}
	if len(fixture.phase.audit) != 0 {
		t.Errorf("no audit entry may be written, got %+v", fixture.phase.audit)
	}
	if fixture.repository.replaceCalls != 0 {
		t.Errorf("ReplaceClaims must not be called")
	}
}

// T07 (R04, R05, R10, E16, E26): an unchanged claim is confirmed with a fresh CheckedAt and no audit entry.
func TestRecheckClaimsConfirmsAnUnchangedClaim(t *testing.T) {
	claims := []researchmodels.Claim{claimRecheckTestDueClaim("C7", claimRecheckTestOldText), claimRecheckTestDueClaim("C12", "Another platform fact.")}
	fixture := newClaimRecheckFixture(t, claims, nil)
	fixture.core.answers["C7"] = claimRecheckCoreAnswer{output: claimRecheckTestAnswer(researchmodels.ClaimFacetPlatform, "x api basic tier allows  100 posts per 24 hours per user.", researchmodels.ClaimLevelMust)}

	result, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	if result.TotalClaims != 2 || len(result.Items) != 2 || result.SpecFound {
		t.Fatalf("expected 2 items for 2 claims and no spec, got %+v", result)
	}
	for _, item := range result.Items {
		if item.Outcome != monitor.ClaimRecheckOutcomeConfirmed || item.Reason != "" {
			t.Errorf("expected %s confirmed, got %+v", item.ClaimID, item)
		}
	}
	if len(result.ChangedClaims) != 0 || len(result.UnconfirmedClaims) != 0 || result.Impact != nil || result.Plan != nil {
		t.Errorf("expected nothing changed or unconfirmed, got %+v", result)
	}
	saved := fixture.savedClaims(t)
	if len(saved) != 2 || saved[0].ID != "C7" || saved[1].ID != "C12" {
		t.Fatalf("expected file order C7, C12, got %+v", saved)
	}
	for _, claim := range saved {
		if claim.Stale || claim.CheckedAt == nil || !claim.CheckedAt.Equal(testutil.FixedTime) || claim.Status != researchmodels.ClaimStatusVerified {
			t.Errorf("claim %s: expected verified, not stale, CheckedAt %v, got %+v", claim.ID, testutil.FixedTime, claim)
		}
	}
	if saved[0].Fact != "x api basic tier allows  100 posts per 24 hours per user." {
		t.Errorf("a confirmed claim stores the checked claim, got %q", saved[0].Fact)
	}
	if fixture.repository.replaceCalls != 1 || len(fixture.phase.audit) != 0 {
		t.Errorf("expected one ReplaceClaims and no audit, got %d and %d", fixture.repository.replaceCalls, len(fixture.phase.audit))
	}
	if len(*fixture.events) == 0 || (*fixture.events)[0] != "current_state" || !reflect.DeepEqual(fixture.specs.getSpecPaths, []string{"spec.yaml"}) {
		t.Errorf("expected CurrentState first and GetSpec(spec.yaml), got %v and %v", *fixture.events, fixture.specs.getSpecPaths)
	}
	if len(fixture.phase.forbiddenCalls) != 0 {
		t.Errorf("a re-check never changes a phase, got %v", fixture.phase.forbiddenCalls)
	}
}

// T08 (R11, R17, R18, E17): a changed limit is audited, saved under the same id, and planned for re-verification.
func TestRecheckClaimsWithChangedLimitRecordsAuditAndImpact(t *testing.T) {
	claims := testutil.NewXPostingClaims()
	claims[0].Fact = claimRecheckTestOldText
	fixture := newClaimRecheckFixture(t, claims, claimRecheckTestLoadXPostingSpec(t))
	fixture.core.answers["C7"] = claimRecheckCoreAnswer{output: claimRecheckTestAnswer(researchmodels.ClaimFacetPlatform, claimRecheckTestNewText, researchmodels.ClaimLevelMust)}

	result, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

	if err != nil {
		t.Fatalf("expected success, got %v", err)
	}
	item := result.Items[0]
	if item.Outcome != monitor.ClaimRecheckOutcomeChanged || item.DueReason != monitor.ClaimDueReasonNeverChecked || item.OldText != claimRecheckTestOldText || item.NewText != claimRecheckTestNewText {
		t.Errorf("unexpected item %+v", item)
	}
	if !reflect.DeepEqual(item.BoundNodes, []string{"publish"}) || !reflect.DeepEqual(result.ChangedClaims, []string{"C7"}) || !result.SpecFound {
		t.Errorf("expected bound [publish], changed [C7], spec found, got %+v", result)
	}
	saved := fixture.savedClaims(t)
	if len(saved) != 1 || saved[0].ID != "C7" || saved[0].Fact != claimRecheckTestNewText || saved[0].CheckedAt == nil || !saved[0].CheckedAt.Equal(testutil.FixedTime) || saved[0].Stale {
		t.Errorf("expected C7 saved with the new text and CheckedAt now, got %+v", saved)
	}
	if len(fixture.phase.audit) != 1 {
		t.Fatalf("expected one audit entry, got %+v", fixture.phase.audit)
	}
	entry := fixture.phase.audit[0]
	wantDetail := "was: " + claimRecheckTestOldText + "; now: " + claimRecheckTestNewText
	if entry.Kind != monitor.AuditKindClaimChanged || entry.Subject != "C7" || entry.Detail != wantDetail || entry.By != "forge" {
		t.Errorf("unexpected audit entry %+v", entry)
	}
	if result.Impact == nil || !claimRecheckContains(result.Impact.ImpactedNodes, "publish") {
		t.Errorf("expected publish among the impacted nodes, got %+v", result.Impact)
	}
	if result.Plan == nil || result.Plan.Bump != designmodels.VersionBumpMinor || result.Plan.Reaccept != designmodels.ReacceptIfLimitTightened || !reflect.DeepEqual(result.Plan.ClaimsToRecheck, []string{"C7"}) {
		t.Errorf("expected minor bump, if_limit_tightened and claims [C7], got %+v", result.Plan)
	}
	wantOrder := []string{"audit:claim_changed:C7", "replace"}
	if got := (*fixture.events)[len(*fixture.events)-2:]; !reflect.DeepEqual(got, wantOrder) {
		t.Errorf("expected the audit before the save, got %v", *fixture.events)
	}
}

// claimRecheckContains reports whether the list holds the text.
func claimRecheckContains(list []string, text string) bool {
	for _, item := range list {
		if item == text {
			return true
		}
	}
	return false
}

// T09 (R08, R12, R14, R19; E08 to E12, E15, E30): every way a claim stays unconfirmed, and the next claim still runs.
func TestRecheckClaimsKeepsUnconfirmedClaimsStaleAndReturnsBlocked(t *testing.T) {
	twoClaims := `{"facet":"platform","claims":[` +
		`{"fact":"A","meaning":"advice","level":"must","sources":[{"url":"https://example.com/a","quote":"q"}],"applies_to":[]},` +
		`{"fact":"B","meaning":"advice","level":"must","sources":[{"url":"https://example.com/b","quote":"q"}],"applies_to":[]}]}`
	testCases := []struct {
		name       string
		answer     claimRecheckCoreAnswer
		outcome    claimRecheckVerifierOutcome
		timeout    time.Duration
		wantReason string
	}{
		{"E08 two claims", claimRecheckCoreAnswer{output: twoClaims}, claimRecheckVerifierOutcome{}, 0, "invalid_output:claims"},
		{"E09 wrong facet", claimRecheckCoreAnswer{output: claimRecheckTestAnswer(researchmodels.ClaimFacetLegal, "A", "must")}, claimRecheckVerifierOutcome{}, 0, "invalid_output:facet"},
		{"E10 empty claims", claimRecheckCoreAnswer{output: `{"facet":"platform","claims":[]}`}, claimRecheckVerifierOutcome{}, 0, "no_claim_returned"},
		{"E11 max turns", claimRecheckCoreAnswer{stopReason: coreadapters.StopReasonMaxTurns}, claimRecheckVerifierOutcome{}, 0, "stopped:max_turns"},
		{"budget stop", claimRecheckCoreAnswer{stopReason: coreadapters.StopReasonBudget}, claimRecheckVerifierOutcome{}, 0, "stopped:budget"},
		{"E12 deadline", claimRecheckCoreAnswer{waitForContext: true}, claimRecheckVerifierOutcome{}, 20 * time.Millisecond, "timeout"},
		{"E15 single source", claimRecheckCoreAnswer{}, claimRecheckVerifierOutcome{status: researchmodels.ClaimStatusSingleSource}, 0, "not_verified:single_source"},
		{"rejected by the verifier", claimRecheckCoreAnswer{}, claimRecheckVerifierOutcome{status: researchmodels.ClaimStatusRejected}, 0, "not_verified:rejected"},
		{"E30 verified but stale", claimRecheckCoreAnswer{}, claimRecheckVerifierOutcome{status: researchmodels.ClaimStatusVerified, stale: true}, 0, "stale_source"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			claims := []researchmodels.Claim{claimRecheckTestDueClaim("C9", "first fact"), claimRecheckTestDueClaim("C10", "second fact")}
			fixture := newClaimRecheckFixture(t, claims, nil)
			fixture.settings.CallTimeout = testCase.timeout
			fixture.core.answers["C9"] = testCase.answer
			fixture.verifier.outcomes["C9"] = testCase.outcome
			oldClaims := fixture.savedClaims(t)

			result, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

			var unconfirmedError *monitorerrors.ErrClaimsUnconfirmed
			if !errors.As(err, &unconfirmedError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeBlocked {
				t.Fatalf("expected ErrClaimsUnconfirmed with exit 7, got %v", err)
			}
			if !reflect.DeepEqual(unconfirmedError.ClaimIDs, []string{"C9"}) || !reflect.DeepEqual(result.UnconfirmedClaims, []string{"C9"}) {
				t.Errorf("expected C9 unconfirmed, got %v and %v", unconfirmedError.ClaimIDs, result.UnconfirmedClaims)
			}
			if len(result.Items) != 2 || result.Items[0].Outcome != monitor.ClaimRecheckOutcomeUnconfirmed || result.Items[0].Reason != testCase.wantReason {
				t.Fatalf("expected C9 unconfirmed with %q, got %+v", testCase.wantReason, result.Items)
			}
			if result.Items[1].ClaimID != "C10" || result.Items[1].Outcome != monitor.ClaimRecheckOutcomeConfirmed || len(fixture.core.claimIDs) != 2 {
				t.Errorf("expected C10 to run and be confirmed, got %+v after %v", result.Items[1], fixture.core.claimIDs)
			}
			saved := fixture.savedClaims(t)
			wantOldKept := oldClaims[0]
			wantOldKept.Stale = true
			if !reflect.DeepEqual(saved[0], wantOldKept) {
				t.Errorf("expected the old claim kept with Stale true:\nwant %+v\ngot  %+v", wantOldKept, saved[0])
			}
			if len(fixture.phase.audit) != 1 || fixture.phase.audit[0].Kind != monitor.AuditKindClaimUnconfirmed || fixture.phase.audit[0].Subject != "C9" || fixture.phase.audit[0].Detail != testCase.wantReason {
				t.Errorf("expected one claim_unconfirmed audit entry with the reason, got %+v", fixture.phase.audit)
			}
		})
	}
}

// T10 (R06, E01, E02): nothing due means no agent, no audit and no write, and no error.
func TestRecheckClaimsWithNothingDueWritesNothing(t *testing.T) {
	t.Run("no claims file", func(t *testing.T) {
		fixture := newClaimRecheckFixture(t, nil, nil)

		result, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

		if err != nil || result.TotalClaims != 0 || len(result.Items) != 0 {
			t.Fatalf("expected an empty result and no error, got %+v and %v", result, err)
		}
		if exists, _ := fixture.store.FileExists("runs/current/work/research/claims.jsonl"); exists || len(fixture.core.requests) != 0 || len(fixture.phase.audit) != 0 {
			t.Errorf("nothing may be written or run")
		}
	})
	t.Run("nine current claims", func(t *testing.T) {
		claims := []researchmodels.Claim{}
		for _, identifier := range []string{"C1", "C2", "C3", "C4", "C5", "C6", "C7", "C8", "C9"} {
			claims = append(claims, claimRecheckTestCurrentClaim(identifier, "fact "+identifier))
		}
		fixture := newClaimRecheckFixture(t, claims, nil)
		before := fixture.claimsFileBytes()

		result, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

		if err != nil || result.TotalClaims != 9 || len(result.Items) != 0 || len(result.ChangedClaims) != 0 {
			t.Fatalf("expected 9 total, no items, no error, got %+v and %v", result, err)
		}
		claimRecheckAssertNothingWritten(t, fixture, before)
		if len(fixture.core.requests) != 0 || len(fixture.sink.Events) != 0 {
			t.Errorf("no agent may run")
		}
	})
	t.Run("a cancelled context with nothing due is still no error (R06)", func(t *testing.T) {
		fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claimRecheckTestCurrentClaim("C1", "fact")}, nil)
		cancelledContext, cancel := context.WithCancel(context.Background())
		cancel()

		_, err := fixture.service().RecheckClaims(cancelledContext, types.ClaimRecheckRequest{})

		if err != nil {
			t.Errorf("expected no error when nothing is due, got %v", err)
		}
	})
}

// T11 (R01, E23): All re-checks every non-rejected claim in order; a second run only repeats unconfirmed ones.
func TestRecheckClaimsAllRechecksEveryNonRejectedClaim(t *testing.T) {
	legal := claimRecheckTestCurrentClaim("C1", "Law text")
	legal.Facet = researchmodels.ClaimFacetLegal
	rejected := claimRecheckTestDueClaim("C2", "Rejected fact")
	rejected.Status = researchmodels.ClaimStatusRejected
	rejected.Stale = true
	fixture := newClaimRecheckFixture(t, []researchmodels.Claim{legal, rejected, claimRecheckTestDueClaim("C3", "Platform fact"), claimRecheckTestDueClaim("C4", "Unconfirmable fact")}, nil)
	fixture.verifier.outcomes["C4"] = claimRecheckVerifierOutcome{status: researchmodels.ClaimStatusSingleSource}

	result, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{All: true})

	var unconfirmedError *monitorerrors.ErrClaimsUnconfirmed
	if !errors.As(err, &unconfirmedError) {
		t.Fatalf("expected ErrClaimsUnconfirmed for C4, got %v", err)
	}
	if !reflect.DeepEqual(fixture.core.claimIDs, []string{"C1", "C3", "C4"}) {
		t.Errorf("expected one researcher call each for C1, C3, C4 in order, got %v", fixture.core.claimIDs)
	}
	if result.Items[0].DueReason != monitor.ClaimDueReasonAllRequested {
		t.Errorf("expected all_requested for the legal claim, got %q", result.Items[0].DueReason)
	}

	fixture.core.claimIDs = nil
	_, secondError := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

	if !errors.As(secondError, &unconfirmedError) || !reflect.DeepEqual(fixture.core.claimIDs, []string{"C4"}) {
		t.Errorf("expected the second run to repeat only C4, got %v and %v", fixture.core.claimIDs, secondError)
	}
}

// T12 (R02, R05, E05, E06, E07, E39): no spec means recency scope only; other load errors pass through untouched.
func TestRecheckClaimsWithoutSpecUsesRecencyScopeOnly(t *testing.T) {
	t.Run("no spec.yaml", func(t *testing.T) {
		bestPractice := claimRecheckTestDueClaim("C1", "Best practice text")
		bestPractice.Facet = researchmodels.ClaimFacetBestPractice
		bestPractice.CheckedAt = nil
		fixture := newClaimRecheckFixture(t, []researchmodels.Claim{bestPractice, claimRecheckTestDueClaim("C7", claimRecheckTestOldText)}, nil)
		fixture.core.answers["C7"] = claimRecheckCoreAnswer{output: claimRecheckTestAnswer(researchmodels.ClaimFacetPlatform, claimRecheckTestNewText, researchmodels.ClaimLevelMust)}

		result, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

		if err != nil || result.SpecFound || len(result.Items) != 1 || result.Items[0].ClaimID != "C7" {
			t.Fatalf("expected only the platform claim re-checked without a spec, got %+v and %v", result, err)
		}
		if len(result.Items[0].BoundNodes) != 0 || result.Impact != nil || result.Plan != nil || !reflect.DeepEqual(result.ChangedClaims, []string{"C7"}) {
			t.Errorf("expected no bound nodes, no impact and no plan, got %+v", result)
		}
	})
	t.Run("malformed spec", func(t *testing.T) {
		fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claimRecheckTestDueClaim("C7", "fact")}, nil)
		specProblem := errors.New("spec.yaml is malformed")
		fixture.specs.err = specProblem
		before := fixture.claimsFileBytes()

		_, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

		if !errors.Is(err, specProblem) || len(fixture.core.requests) != 0 {
			t.Errorf("expected the spec error and no agent run, got %v", err)
		}
		claimRecheckAssertNothingWritten(t, fixture, before)
	})
	t.Run("corrupt claims file", func(t *testing.T) {
		fixture := newClaimRecheckFixture(t, nil, nil)
		if err := fixture.store.WriteFile("runs/current/work/research/claims.jsonl", []byte("{not json}\n")); err != nil {
			t.Fatal(err)
		}

		_, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

		if err == nil || len(fixture.core.requests) != 0 || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected an exit 1 load error and no agent run, got %v", err)
		}
	})
	t.Run("a blank line in the middle of the claims file is corrupt", func(t *testing.T) {
		fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claimRecheckTestDueClaim("C1", "a")}, nil)
		data := append(fixture.claimsFileBytes(), []byte("\n")...)
		data = append(data, fixture.claimsFileBytes()...)
		if err := fixture.store.WriteFile("runs/current/work/research/claims.jsonl", data); err != nil {
			t.Fatal(err)
		}

		_, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

		if err == nil || len(fixture.core.requests) != 0 {
			t.Errorf("expected a load error and no agent run, got %v", err)
		}
	})
	t.Run("an unreadable claims file", func(t *testing.T) {
		fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claimRecheckTestDueClaim("C1", "a")}, nil)
		fixture.store.failReads = true

		_, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

		var loadingError *researcherrors.ErrLoadingResearch
		if !errors.As(err, &loadingError) || !errors.Is(err, testutil.ErrDiskFull) || len(fixture.core.requests) != 0 {
			t.Errorf("expected a typed ErrLoadingResearch wrapping the read error, got %v", err)
		}
	})
}

// T13 (R04, R16, E04, E14, E20, E25): a failing dependency stops the run, and nothing is saved.
func TestRecheckClaimsAbortsWithoutSavingOnDependencyErrors(t *testing.T) {
	genericProblem := errors.New("a dependency broke")
	testCases := []struct {
		name         string
		prepare      func(fixture *claimRecheckFixture)
		wantExitCode int
		wantIs       error
		wantReason   string
		wantRuns     int
	}{
		{"no project", func(fixture *claimRecheckFixture) {
			fixture.phase.stateError = sharederrors.NewErrProjectNotFound("/x")
		}, sharederrors.ExitCodeNotFound, nil, "", 0},
		{"corrupt state", func(fixture *claimRecheckFixture) { fixture.phase.stateError = genericProblem }, sharederrors.ExitCodeInternalError, genericProblem, "", 0},
		{"profile error", func(fixture *claimRecheckFixture) { fixture.profiles.profileError = genericProblem }, sharederrors.ExitCodeInternalError, genericProblem, "", 0},
		{"system prompt error", func(fixture *claimRecheckFixture) { fixture.profiles.systemPromptError = genericProblem }, sharederrors.ExitCodeInternalError, genericProblem, "", 0},
		{"core upstream on claim 2", func(fixture *claimRecheckFixture) {
			fixture.core.answers["C2"] = claimRecheckCoreAnswer{err: sharederrors.NewErrCoreUpstream("overloaded")}
			fixture.core.answers["C1"] = claimRecheckCoreAnswer{output: claimRecheckTestAnswer(researchmodels.ClaimFacetPlatform, "a changed text", researchmodels.ClaimLevelMust)}
		}, sharederrors.ExitCodeDependencyUnavailable, nil, "", 2},
		{"CheckClaim error", func(fixture *claimRecheckFixture) {
			fixture.verifier.outcomes["C1"] = claimRecheckVerifierOutcome{err: genericProblem}
		}, sharederrors.ExitCodeInternalError, genericProblem, "", 1},
		{"run id failure", func(fixture *claimRecheckFixture) { fixture.settings.RandomSource = claimRecheckFailingReader{} }, sharederrors.ExitCodeInternalError, nil, "run_id", 0},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			claims := []researchmodels.Claim{claimRecheckTestDueClaim("C1", "first"), claimRecheckTestDueClaim("C2", "second"), claimRecheckTestDueClaim("C3", "third")}
			fixture := newClaimRecheckFixture(t, claims, nil)
			testCase.prepare(fixture)
			before := fixture.claimsFileBytes()

			_, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

			if err == nil || sharederrors.ExitCodeFor(err) != testCase.wantExitCode {
				t.Fatalf("expected exit %d, got %v", testCase.wantExitCode, err)
			}
			if testCase.wantIs != nil && !errors.Is(err, testCase.wantIs) {
				t.Errorf("expected the dependency error unchanged, got %v", err)
			}
			if testCase.wantReason != "" {
				var internalError *monitorerrors.ErrClaimRecheckInternal
				if !errors.As(err, &internalError) || internalError.Reason != testCase.wantReason {
					t.Errorf("expected ErrClaimRecheckInternal reason %q, got %v", testCase.wantReason, err)
				}
			}
			if len(fixture.core.requests) != testCase.wantRuns {
				t.Errorf("expected %d researcher runs, got %d", testCase.wantRuns, len(fixture.core.requests))
			}
			claimRecheckAssertNothingWritten(t, fixture, before)
		})
	}

	t.Run("no project reads nothing else", func(t *testing.T) {
		fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claimRecheckTestDueClaim("C1", "first")}, nil)
		fixture.phase.stateError = sharederrors.NewErrProjectNotFound("/x")

		_, _ = claimRecheckRun(fixture, types.ClaimRecheckRequest{})

		if len(fixture.specs.getSpecPaths) != 0 {
			t.Errorf("the spec must not be read before CurrentState succeeds")
		}
	})
}

// T14 (R15, E13, E19, E20): a cancelled caller context returns exit 10 and saves nothing.
func TestRecheckClaimsCancelledSavesNothing(t *testing.T) {
	newThreeClaims := func(t *testing.T) *claimRecheckFixture {
		t.Helper()

		claims := []researchmodels.Claim{claimRecheckTestDueClaim("C1", "first"), claimRecheckTestDueClaim("C2", "second"), claimRecheckTestDueClaim("C3", "third")}
		fixture := newClaimRecheckFixture(t, claims, nil)
		fixture.core.answers["C1"] = claimRecheckCoreAnswer{output: claimRecheckTestAnswer(researchmodels.ClaimFacetPlatform, "a changed text", researchmodels.ClaimLevelMust)}
		return fixture
	}
	assertCancelled := func(t *testing.T, fixture *claimRecheckFixture, err error, before []byte) {
		t.Helper()
		var cancelledError *monitorerrors.ErrClaimRecheckCancelled
		if !errors.As(err, &cancelledError) || !errors.Is(err, context.Canceled) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
			t.Errorf("expected ErrClaimRecheckCancelled (exit 10) wrapping context.Canceled, got %v", err)
		}
		claimRecheckAssertNothingWritten(t, fixture, before)
	}

	t.Run("during claim 2 of 3", func(t *testing.T) {
		fixture := newThreeClaims(t)
		callContext, cancel := context.WithCancel(context.Background())
		defer cancel()
		fixture.core.answers["C2"] = claimRecheckCoreAnswer{waitForContext: true}
		fixture.core.onCall = func(callNumber int) {
			if callNumber == 2 {
				cancel()
			}
		}
		before := fixture.claimsFileBytes()

		_, err := fixture.service().RecheckClaims(callContext, types.ClaimRecheckRequest{})

		assertCancelled(t, fixture, err, before)
		if len(fixture.core.requests) != 2 {
			t.Errorf("expected the run to stop after claim 2, got %d runs", len(fixture.core.requests))
		}
	})
	t.Run("already cancelled before the first claim", func(t *testing.T) {
		fixture := newThreeClaims(t)
		callContext, cancel := context.WithCancel(context.Background())
		cancel()
		before := fixture.claimsFileBytes()

		_, err := fixture.service().RecheckClaims(callContext, types.ClaimRecheckRequest{})

		assertCancelled(t, fixture, err, before)
	})
	t.Run("cancel arriving through the verifier error", func(t *testing.T) {
		fixture := newThreeClaims(t)
		callContext, cancel := context.WithCancel(context.Background())
		defer cancel()
		fixture.verifier.outcomes["C1"] = claimRecheckVerifierOutcome{err: errors.New("verifier stopped")}
		fixture.verifier.onCheck = cancel
		before := fixture.claimsFileBytes()

		_, err := fixture.service().RecheckClaims(callContext, types.ClaimRecheckRequest{})

		assertCancelled(t, fixture, err, before)
	})
	t.Run("cancel after the last claim was checked saves nothing", func(t *testing.T) {
		fixture := newThreeClaims(t)
		callContext, cancel := context.WithCancel(context.Background())
		defer cancel()
		fixture.verifier.onCheck = cancel
		before := fixture.claimsFileBytes()

		_, err := fixture.service().RecheckClaims(callContext, types.ClaimRecheckRequest{})

		assertCancelled(t, fixture, err, before)
	})
	t.Run("cancel wins when the core reports a deadline at the same time", func(t *testing.T) {
		fixture := newThreeClaims(t)
		callContext, cancel := context.WithCancel(context.Background())
		defer cancel()
		fixture.core.answers["C1"] = claimRecheckCoreAnswer{err: context.DeadlineExceeded}
		fixture.core.onCall = func(callNumber int) { cancel() }
		before := fixture.claimsFileBytes()

		_, err := fixture.service().RecheckClaims(callContext, types.ClaimRecheckRequest{})

		var cancelledError *monitorerrors.ErrClaimRecheckCancelled
		if !errors.As(err, &cancelledError) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeCancelled {
			t.Errorf("expected cancelled (exit 10), not a timeout outcome, got %v", err)
		}
		claimRecheckAssertNothingWritten(t, fixture, before)
	})
}

// T15 (R17, D09, E21, E22): the audit is written before the claims; failures leave the right things behind.
func TestRecheckClaimsWritesAuditBeforeClaimsAndReportsSaveFailures(t *testing.T) {
	threeChanges := func(t *testing.T) *claimRecheckFixture {
		t.Helper()

		claims := []researchmodels.Claim{claimRecheckTestDueClaim("C1", "one"), claimRecheckTestDueClaim("C2", "two"), claimRecheckTestDueClaim("C3", "three")}
		fixture := newClaimRecheckFixture(t, claims, nil)
		for _, identifier := range []string{"C1", "C2", "C3"} {
			fixture.core.answers[identifier] = claimRecheckCoreAnswer{output: claimRecheckTestAnswer(researchmodels.ClaimFacetPlatform, "new "+identifier, researchmodels.ClaimLevelMust)}
		}
		fixture.verifier.outcomes["C2"] = claimRecheckVerifierOutcome{status: researchmodels.ClaimStatusSingleSource}
		return fixture
	}

	t.Run("audit entries come in claims order, then one save", func(t *testing.T) {
		fixture := threeChanges(t)

		_, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

		var unconfirmedError *monitorerrors.ErrClaimsUnconfirmed
		if !errors.As(err, &unconfirmedError) {
			t.Fatalf("expected ErrClaimsUnconfirmed, got %v", err)
		}
		wantTail := []string{"audit:claim_changed:C1", "audit:claim_unconfirmed:C2", "audit:claim_changed:C3", "replace"}
		if got := (*fixture.events)[len(*fixture.events)-4:]; !reflect.DeepEqual(got, wantTail) {
			t.Errorf("expected %v, got %v", wantTail, *fixture.events)
		}
	})
	t.Run("E21 the first audit append fails", func(t *testing.T) {
		fixture := threeChanges(t)
		fixture.phase.appendFailOnCall = 1
		before := fixture.claimsFileBytes()

		_, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected the audit error, got %v", err)
		}
		claimRecheckAssertNothingWritten(t, fixture, before)
	})
	t.Run("the second of three audit appends fails", func(t *testing.T) {
		fixture := threeChanges(t)
		fixture.phase.appendFailOnCall = 2
		before := fixture.claimsFileBytes()

		_, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

		if !errors.Is(err, testutil.ErrDiskFull) || fixture.repository.replaceCalls != 0 || !bytes.Equal(fixture.claimsFileBytes(), before) {
			t.Errorf("expected the audit error and no save, got %v with %d saves", err, fixture.repository.replaceCalls)
		}
		if len(fixture.phase.audit) != 1 {
			t.Errorf("entry 1 stays written, got %+v", fixture.phase.audit)
		}
	})
	t.Run("E22 saving the claims fails after the audit", func(t *testing.T) {
		fixture := threeChanges(t)
		fixture.store.failWrites = true

		_, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{})

		var savingError *researcherrors.ErrSavingResearch
		if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) || sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
			t.Errorf("expected ErrSavingResearch (exit 1) wrapping the disk error, got %v", err)
		}
		if len(fixture.phase.audit) != 3 {
			t.Errorf("the audit entries stay so the deploy check still blocks, got %+v", fixture.phase.audit)
		}
	})
}

// T16 (R20, E29): logs carry ids, reasons, outcomes and counts, never claim text, quotes or URLs.
func TestRecheckClaimsLogsIdsAndOutcomesOnly(t *testing.T) {
	changed := claimRecheckTestDueClaim("C7", claimRecheckTestTextMarker+" old")
	changed.Sources[0].Quote = claimRecheckTestQuoteMarker
	changed.Sources[0].URL = claimRecheckTestURLMarker
	unconfirmed := claimRecheckTestDueClaim("C9", claimRecheckTestTextMarker+" other")
	fixture := newClaimRecheckFixture(t, []researchmodels.Claim{changed, unconfirmed}, nil)
	fixture.core.answers["C7"] = claimRecheckCoreAnswer{output: claimRecheckTestAnswer(researchmodels.ClaimFacetPlatform, claimRecheckTestTextMarker+" new", researchmodels.ClaimLevelMust)}
	fixture.verifier.outcomes["C9"] = claimRecheckVerifierOutcome{status: researchmodels.ClaimStatusSingleSource}

	_, _ = claimRecheckRun(fixture, types.ClaimRecheckRequest{})

	logText := fixture.logBuffer.String()
	for _, want := range []string{"claim_id=C7", "claim_id=C9", "due_reason=checked_over_12_months_ago", "outcome=changed", "outcome=unconfirmed", "total=2", "checked=2", "changed=1", "unconfirmed=1"} {
		if !strings.Contains(logText, want) {
			t.Errorf("expected the log to contain %q, got:\n%s", want, logText)
		}
	}
	for _, forbidden := range []string{claimRecheckTestTextMarker, claimRecheckTestQuoteMarker, claimRecheckTestURLMarker, "Re-check one research claim"} {
		if strings.Contains(logText, forbidden) {
			t.Errorf("the log must not contain %q:\n%s", forbidden, logText)
		}
	}
}

// T29 (E14): a clock in another zone still stamps CheckedAt and the audit in UTC dates.
func TestRecheckClaimsUsesUTCForCheckedAt(t *testing.T) {
	zone := time.FixedZone("plus14", 14*60*60)
	fixture := newClaimRecheckFixture(t, []researchmodels.Claim{claimRecheckTestDueClaim("C7", claimRecheckTestOldText)}, nil)
	fixture.now = func() time.Time { return testutil.FixedTime.In(zone) }

	if _, err := claimRecheckRun(fixture, types.ClaimRecheckRequest{}); err != nil {
		t.Fatalf("expected success, got %v", err)
	}

	saved := fixture.savedClaims(t)
	if saved[0].CheckedAt == nil || !saved[0].CheckedAt.Equal(testutil.FixedTime) || saved[0].CheckedAt.Location() != time.UTC {
		t.Errorf("expected CheckedAt %v in UTC, got %v", testutil.FixedTime, saved[0].CheckedAt)
	}
	if !claimRecheckRunIDPattern.MatchString(fixture.core.requests[0].RunID) {
		t.Errorf("expected the run id built from the UTC time, got %q", fixture.core.requests[0].RunID)
	}
}

// T19 (R19, R22, §4.3): messages, error codes, exit codes and Unwrap of the four errors.
func TestClaimRecheckErrorsCarryExitCodesAndMessages(t *testing.T) {
	cause := errors.New("disk full")
	unconfirmed := monitorerrors.NewErrClaimsUnconfirmed([]string{"C9", "C12"})
	blockBoth := monitorerrors.NewErrClaimsBlockDeploy([]string{"C7"}, []string{"C9"})
	blockChanged := monitorerrors.NewErrClaimsBlockDeploy([]string{"C7"}, nil)
	blockUnconfirmed := monitorerrors.NewErrClaimsBlockDeploy(nil, []string{"C9"})
	cancelled := monitorerrors.NewErrClaimRecheckCancelled(context.Canceled)
	internal := monitorerrors.NewErrClaimRecheckInternal("list_audit", cause)

	testCases := []struct {
		name         string
		err          error
		wantMessage  string
		wantExitCode int
	}{
		{"unconfirmed", unconfirmed, `research claims C9, C12 could not be confirmed and stay marked stale; check their sources or re-run "forge research", then run "forge claims recheck"`, 7},
		{"block both", blockBoth, `deploy stopped: research claims changed since the last verification (C7) or could not be confirmed (C9); run "forge update" for changes and "forge claims recheck" for unconfirmed claims`, 7},
		{"block changed only", blockChanged, `deploy stopped: research claims changed since the last verification (C7); run "forge update" for changes`, 7},
		{"block unconfirmed only", blockUnconfirmed, `deploy stopped: research claims could not be confirmed (C9); run "forge claims recheck" for unconfirmed claims`, 7},
		{"cancelled", cancelled, `claim re-check cancelled; nothing was saved`, 10},
		{"internal", internal, `claim re-check failed (list_audit): disk full`, 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if testCase.err.Error() != testCase.wantMessage {
				t.Errorf("expected message %q, got %q", testCase.wantMessage, testCase.err.Error())
			}
			if sharederrors.ExitCodeFor(testCase.err) != testCase.wantExitCode {
				t.Errorf("expected exit code %d, got %d", testCase.wantExitCode, sharederrors.ExitCodeFor(testCase.err))
			}
		})
	}
	if !errors.Is(cancelled, context.Canceled) || !errors.Is(internal, cause) {
		t.Errorf("Unwrap must reach the wrapped errors")
	}
	var codeHolder interface{ ErrorCode() string }
	wantCodes := map[string]error{"claims_unconfirmed": unconfirmed, "claims_block_deploy": blockBoth, "claim_recheck_cancelled": cancelled, "claim_recheck_internal": internal}
	for wantCode, err := range wantCodes {
		if !errors.As(err, &codeHolder) || codeHolder.ErrorCode() != wantCode {
			t.Errorf("expected error code %q, got %v", wantCode, err)
		}
	}
}
