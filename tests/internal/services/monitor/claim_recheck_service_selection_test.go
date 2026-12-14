package monitor_test

import (
	"reflect"
	"testing"
	"time"

	monitor "harness_cli/internal/services/monitor"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/testutil"
)

// claimRecheckSelectionClaim returns a verified claim of the given facet with a CheckedAt (nil when checkedAt is nil).
func claimRecheckSelectionClaim(identifier string, facet string, text string, checkedAt *time.Time) researchmodels.Claim {
	claim := testutil.NewTestClaim(identifier, facet, researchmodels.ClaimLevelMust)
	claim.Claim = text
	claim.CheckedAt = checkedAt
	return claim
}

// claimRecheckSelectionTime returns a UTC time for the table rows.
func claimRecheckSelectionTime(year int, month time.Month, day int, hour int, minute int, second int) *time.Time {
	moment := time.Date(year, month, day, hour, minute, second, 0, time.UTC)
	return &moment
}

// claimRecheckSelectionSpec returns a spec whose given node cites the given rate_limit value.
func claimRecheckSelectionSpec(nodeIDsToRateLimits [][2]string) *designmodels.WorkflowSpec {
	spec := &designmodels.WorkflowSpec{}
	for _, pair := range nodeIDsToRateLimits {
		spec.Nodes = append(spec.Nodes, designmodels.SpecNode{ID: pair[0], Kind: designmodels.NodeKindAction, RateLimit: pair[1]})
	}
	return spec
}

// T01 (R01, R02, E24; spec §4.2 table): which claims are due and why.
func TestSelectDueClaimsAppliesScopeAndTwelveMonthRule(t *testing.T) {
	rejectedStale := claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetPlatform, "Platform fact", nil)
	rejectedStale.Status = researchmodels.ClaimStatusRejected
	rejectedStale.Stale = true
	legalStale := claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetLegal, "Law text", claimRecheckSelectionTime(2026, 11, 1, 0, 0, 0))
	legalStale.Stale = true
	boundSpec := claimRecheckSelectionSpec([][2]string{{"publish", "research://claims/C7"}})

	testCases := []struct {
		name       string
		claim      researchmodels.Claim
		spec       *designmodels.WorkflowSpec
		all        bool
		wantDue    bool
		wantReason string
		wantBound  []string
	}{
		{"platform one second before the cutoff", claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetPlatform, "Fact", claimRecheckSelectionTime(2025, 11, 28, 8, 59, 59)), nil, false, true, monitor.ClaimDueReasonCheckedTooLong, []string{}},
		{"platform exactly at the cutoff", claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetPlatform, "Fact", claimRecheckSelectionTime(2025, 11, 28, 9, 0, 0)), nil, false, false, "", nil},
		{"legal stale flag", legalStale, nil, false, true, monitor.ClaimDueReasonMarkedStale, []string{}},
		{"bound claim never checked", claimRecheckSelectionClaim("C7", researchmodels.ClaimFacetBestPractice, "Limit is 300 posts per 3 hours", nil), boundSpec, false, true, monitor.ClaimDueReasonNeverChecked, []string{"publish"}},
		{"legal claim out of scope", claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetLegal, "Law text", claimRecheckSelectionTime(2019, 1, 1, 0, 0, 0)), nil, false, false, "", nil},
		{"all requested", claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetLegal, "Law text", claimRecheckSelectionTime(2026, 11, 1, 0, 0, 0)), nil, true, true, monitor.ClaimDueReasonAllRequested, []string{}},
		{"rejected stale claim never due, even with all", rejectedStale, nil, true, false, "", nil},
		{"never checked but out of scope", claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetLegal, "Law text", nil), nil, false, false, "", nil},
		{"price words bring a legal claim into scope", claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetLegal, "The fee is 5 USD", nil), nil, false, true, monitor.ClaimDueReasonNeverChecked, []string{}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dueClaims := monitor.SelectDueClaims([]researchmodels.Claim{testCase.claim}, testCase.spec, testCase.all, testutil.FixedTime)

			if !testCase.wantDue {
				if len(dueClaims) != 0 {
					t.Fatalf("expected the claim not to be due, got %+v", dueClaims)
				}
				return
			}
			if len(dueClaims) != 1 || dueClaims[0].Reason != testCase.wantReason {
				t.Fatalf("expected one due claim with reason %q, got %+v", testCase.wantReason, dueClaims)
			}
			if !reflect.DeepEqual(dueClaims[0].BoundNodes, testCase.wantBound) {
				t.Errorf("expected bound nodes %v, got %v", testCase.wantBound, dueClaims[0].BoundNodes)
			}
		})
	}
}

// T01 (R01): several claims come back in input order, each with its own first matching reason.
func TestSelectDueClaimsKeepsInputOrderAndFirstReason(t *testing.T) {
	staleAndOld := claimRecheckSelectionClaim("C3", researchmodels.ClaimFacetPlatform, "Fact", claimRecheckSelectionTime(2020, 1, 1, 0, 0, 0))
	staleAndOld.Stale = true
	claims := []researchmodels.Claim{
		claimRecheckSelectionClaim("C2", researchmodels.ClaimFacetPlatform, "Fact", nil),
		claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetLegal, "Law", claimRecheckSelectionTime(2026, 11, 1, 0, 0, 0)),
		staleAndOld,
	}

	dueClaims := monitor.SelectDueClaims(claims, nil, true, testutil.FixedTime)

	gotReasons := []string{}
	gotIDs := []string{}
	for _, dueClaim := range dueClaims {
		gotIDs = append(gotIDs, dueClaim.Claim.ID)
		gotReasons = append(gotReasons, dueClaim.Reason)
	}
	if !reflect.DeepEqual(gotIDs, []string{"C2", "C1", "C3"}) {
		t.Errorf("expected input order C2, C1, C3, got %v", gotIDs)
	}
	wantReasons := []string{monitor.ClaimDueReasonNeverChecked, monitor.ClaimDueReasonAllRequested, monitor.ClaimDueReasonMarkedStale}
	if !reflect.DeepEqual(gotReasons, wantReasons) {
		t.Errorf("expected reasons %v (marked_stale wins over all_requested), got %v", wantReasons, gotReasons)
	}
}

// T24 (E10, E13, E14, E15): a future or zero CheckedAt, a non-UTC clock, a leap day and duplicate ids.
func TestSelectDueClaimsHandlesOddTimesAndDuplicates(t *testing.T) {
	zeroTime := time.Time{}
	futureTime := testutil.FixedTime.Add(48 * time.Hour)
	eastZone := time.FixedZone("plus14", 14*60*60)
	westZone := time.FixedZone("minus12", -12*60*60)

	t.Run("a zero CheckedAt is due", func(t *testing.T) {
		claim := claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetPlatform, "Fact", &zeroTime)
		if due := monitor.SelectDueClaims([]researchmodels.Claim{claim}, nil, false, testutil.FixedTime); len(due) != 1 || due[0].Reason != monitor.ClaimDueReasonCheckedTooLong {
			t.Errorf("expected due with %s, got %+v", monitor.ClaimDueReasonCheckedTooLong, due)
		}
	})
	t.Run("a CheckedAt in the future is not due", func(t *testing.T) {
		claim := claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetPlatform, "Fact", &futureTime)
		if due := monitor.SelectDueClaims([]researchmodels.Claim{claim}, nil, false, testutil.FixedTime); len(due) != 0 {
			t.Errorf("expected nothing due, got %+v", due)
		}
	})
	t.Run("the same instant in another zone gives the same answer", func(t *testing.T) {
		claim := claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetPlatform, "Fact", claimRecheckSelectionTime(2025, 11, 28, 8, 59, 59))
		for _, zone := range []*time.Location{eastZone, westZone, time.UTC} {
			due := monitor.SelectDueClaims([]researchmodels.Claim{claim}, nil, false, testutil.FixedTime.In(zone))
			if len(due) != 1 {
				t.Errorf("zone %s: expected the claim due, got %+v", zone, due)
			}
		}
	})
	t.Run("a leap day moves the cutoff to 1 March", func(t *testing.T) {
		leapDay := time.Date(2028, 2, 29, 9, 0, 0, 0, time.UTC)
		beforeCutoff := claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetPlatform, "Fact", claimRecheckSelectionTime(2027, 3, 1, 8, 59, 59))
		atCutoff := claimRecheckSelectionClaim("C2", researchmodels.ClaimFacetPlatform, "Fact", claimRecheckSelectionTime(2027, 3, 1, 9, 0, 0))
		due := monitor.SelectDueClaims([]researchmodels.Claim{beforeCutoff, atCutoff}, nil, false, leapDay)
		if len(due) != 1 || due[0].Claim.ID != "C1" {
			t.Errorf("expected only C1 due (cutoff 2027-03-01 09:00 UTC), got %+v", due)
		}
	})
	t.Run("duplicate ids are both kept in input order", func(t *testing.T) {
		first := claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetPlatform, "First", nil)
		second := claimRecheckSelectionClaim("C1", researchmodels.ClaimFacetPlatform, "Second", nil)
		due := monitor.SelectDueClaims([]researchmodels.Claim{first, second}, nil, false, testutil.FixedTime)
		if len(due) != 2 || due[0].Claim.Claim != "First" || due[1].Claim.Claim != "Second" {
			t.Errorf("expected both claims in input order, got %+v", due)
		}
	})
}

// T02 (R03): bound nodes are listed in spec order and only on an exact match.
func TestRateLimitBoundNodesFindsNodesCitingTheClaim(t *testing.T) {
	spec := claimRecheckSelectionSpec([][2]string{
		{"draft", ""},
		{"publish", "research://claims/C7"},
		{"notify", "research://claims/C70"},
		{"archive", "research://claims/C7"},
	})

	testCases := []struct {
		name    string
		spec    *designmodels.WorkflowSpec
		claimID string
		want    []string
	}{
		{"two nodes in spec order", spec, "C7", []string{"publish", "archive"}},
		{"C7 does not match C70", spec, "C70", []string{"notify"}},
		{"no match", spec, "C9", []string{}},
		{"nil spec", nil, "C7", []string{}},
		{"id is case sensitive", spec, "c7", []string{}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			got := monitor.RateLimitBoundNodes(testCase.spec, testCase.claimID)
			if got == nil || !reflect.DeepEqual(got, testCase.want) {
				t.Errorf("expected %v (never nil), got %#v", testCase.want, got)
			}
		})
	}
}

// T25 (E09): a rate_limit that only looks like the reference binds nothing.
func TestRateLimitBoundNodesIgnoresLookalikeReferences(t *testing.T) {
	lookalikes := []string{"", " research://claims/C7", "research://claims/C7 ", "research://claims/C7/", "RESEARCH://claims/C7", "research://claims/"}
	for _, lookalike := range lookalikes {
		spec := claimRecheckSelectionSpec([][2]string{{"publish", lookalike}})
		if got := monitor.RateLimitBoundNodes(spec, "C7"); len(got) != 0 {
			t.Errorf("rate_limit %q must not bind C7, got %v", lookalike, got)
		}
	}
}
