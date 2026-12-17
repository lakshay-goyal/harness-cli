package monitor_test

import (
	"reflect"
	"strings"
	"testing"
	"time"

	monitor "harness_cli/internal/services/monitor"
	"harness_cli/internal/types"

	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/testutil"
)

// claimRecheckOutputBase is one valid answer for a platform claim; table rows change one part of it.
const claimRecheckOutputBase = `{"facet":"platform","claims":[{"fact":"X API Basic tier allows 50 posts per 24 hours per user","meaning":"advice","level":"must","sources":[{"url":"https://example.com/docs","quote":"50 posts per 24 hours","published":"2026-10","primary":true}],"applies_to":["publish"]}]}`

// T03 (R08, §4.5; E18): every broken rule gives its path, an empty list gives no claim and no path.
func TestDecodeClaimRecheckOutputRejectsBrokenAnswers(t *testing.T) {
	tooManySources := `{"url":"https://example.com/a","quote":"q","published":"2026-10"}`
	sixSources := strings.TrimSuffix(strings.Repeat(tooManySources+",", 6), ",")
	oneClaim := `{"fact":"A claim","meaning":"advice","level":"must","sources":[{"url":"https://example.com/a","quote":"q"}],"applies_to":[]}`
	testCases := []struct {
		name     string
		output   string
		wantPath string
	}{
		{"not JSON", `not json`, "output"},
		{"empty output", ``, "output"},
		{"null", `null`, "output"},
		{"an array", `[]`, "output"},
		{"trailing data", claimRecheckOutputBase + ` {}`, "output"},
		{"two concatenated objects", claimRecheckOutputBase + claimRecheckOutputBase, "output"},
		{"unknown field", `{"facet":"platform","claims":[],"extra":1}`, "output"},
		{"wrong facet", strings.Replace(claimRecheckOutputBase, `"facet":"platform"`, `"facet":"legal"`, 1), "facet"},
		{"two claims", `{"facet":"platform","claims":[` + oneClaim + `,` + oneClaim + `]}`, "claims"},
		{"blank claim", strings.Replace(claimRecheckOutputBase, "X API Basic tier allows 50 posts per 24 hours per user", "   ", 1), "claims[0].fact"},
		{"bad level", strings.Replace(claimRecheckOutputBase, `"level":"must"`, `"level":"always"`, 1), "claims[0].level"},
		{"zero sources", `{"facet":"platform","claims":[{"fact":"A","meaning":"advice","level":"must","sources":[],"applies_to":[]}]}`, "claims[0].sources"},
		{"six sources", `{"facet":"platform","claims":[{"fact":"A","meaning":"advice","level":"must","sources":[` + sixSources + `],"applies_to":[]}]}`, "claims[0].sources"},
		{"ftp url", strings.Replace(claimRecheckOutputBase, "https://example.com/docs", "ftp://example.com/docs", 1), "claims[0].sources[0].url"},
		{"blank quote", strings.Replace(claimRecheckOutputBase, "50 posts per 24 hours\"", " \"", 1), "claims[0].sources[0].quote"},
		{"bad published", strings.Replace(claimRecheckOutputBase, `"published":"2026-10"`, `"published":"last year"`, 1), "claims[0].sources[0].published"},
		{"bad applies_to", strings.Replace(claimRecheckOutputBase, `["publish"]`, `["Publish Node"]`, 1), "claims[0].applies_to"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			claim, brokenPath := monitor.DecodeClaimRecheckOutput([]byte(testCase.output), researchmodels.ClaimFacetPlatform)

			if claim != nil || brokenPath != testCase.wantPath {
				t.Errorf("expected no claim and path %q, got %+v and %q", testCase.wantPath, claim, brokenPath)
			}
		})
	}

	t.Run("second source path carries its index", func(t *testing.T) {
		output := `{"facet":"platform","claims":[{"fact":"A","meaning":"advice","level":"must","sources":[{"url":"https://example.com/a","quote":"q"},{"url":"ftp://x.com","quote":"q"}],"applies_to":[]}]}`
		_, brokenPath := monitor.DecodeClaimRecheckOutput([]byte(output), researchmodels.ClaimFacetPlatform)
		if brokenPath != "claims[0].sources[1].url" {
			t.Errorf("expected claims[0].sources[1].url, got %q", brokenPath)
		}
	})
	t.Run("an empty list is not an error", func(t *testing.T) {
		claim, brokenPath := monitor.DecodeClaimRecheckOutput([]byte(`{"facet":"platform","claims":[]}`), researchmodels.ClaimFacetPlatform)
		if claim != nil || brokenPath != "" {
			t.Errorf("expected nil and no path, got %+v and %q", claim, brokenPath)
		}
	})
	t.Run("one valid claim is returned", func(t *testing.T) {
		claim, brokenPath := monitor.DecodeClaimRecheckOutput([]byte(claimRecheckOutputBase), researchmodels.ClaimFacetPlatform)
		if brokenPath != "" || claim == nil || claim.Level != "must" || len(claim.Sources) != 1 || claim.Sources[0].URL != "https://example.com/docs" {
			t.Errorf("expected the claim, got %+v and %q", claim, brokenPath)
		}
	})
}

// T04 (R09, E18): the candidate keeps identity, resets verification and stamps today's UTC date.
func TestClaimRecheckCandidateKeepsIdentityAndResetsVerification(t *testing.T) {
	checkedAt := testutil.FixedTime.AddDate(-1, 0, 0)
	oldClaim := testutil.NewTestClaim("C7", researchmodels.ClaimFacetPlatform, researchmodels.ClaimLevelShould)
	oldClaim.CheckedAt = &checkedAt
	oldClaim.Stale = true
	oldClaim.Corroboration = 3
	oldClaim.SchemaVersion = researchmodels.CurrentClaimSchemaVersion
	oldClaim.AppliesTo = []string{"publish", "draft"}
	answer := types.ClaimRecheckOutputClaim{
		Fact: "  New text  ", Meaning: "advice",
		Level: researchmodels.ClaimLevelMust,
		Sources: []types.ClaimRecheckOutputSource{
			{URL: "https://example.com/a", Quote: "quote a", Published: "2026-10", Primary: true},
			{URL: "https://example.com/b", Quote: "quote b"},
		},
		AppliesTo: []string{"archive"},
	}

	candidate := monitor.NewClaimRecheckCandidate(oldClaim, answer, testutil.FixedTime)

	if candidate.ID != "C7" || candidate.Facet != researchmodels.ClaimFacetPlatform || candidate.SchemaVersion != researchmodels.CurrentClaimSchemaVersion {
		t.Errorf("identity not kept: %+v", candidate)
	}
	if candidate.Fact != "New text" || candidate.Level != researchmodels.ClaimLevelMust || !reflect.DeepEqual(candidate.AppliesTo, []string{"archive"}) {
		t.Errorf("answer fields not used: %+v", candidate)
	}
	if candidate.Status != researchmodels.ClaimStatusUnverified || candidate.Corroboration != 0 || candidate.Confidence != researchmodels.ClaimConfidenceLow {
		t.Errorf("verification not reset: %+v", candidate)
	}
	if candidate.CheckedAt != nil || candidate.Stale {
		t.Errorf("expected CheckedAt nil and Stale false, got %v and %v", candidate.CheckedAt, candidate.Stale)
	}
	if len(candidate.Sources) != 2 || candidate.Sources[0].Retrieved != "2026-11-28" || candidate.Sources[1].Retrieved != "2026-11-28" {
		t.Errorf("expected Retrieved 2026-11-28 on every source, got %+v", candidate.Sources)
	}
	if !candidate.Sources[0].Primary || candidate.Sources[0].Published != "2026-10" || candidate.Sources[0].Quote != "quote a" {
		t.Errorf("source fields not copied: %+v", candidate.Sources[0])
	}

	t.Run("an empty applies_to keeps the old one", func(t *testing.T) {
		answer.AppliesTo = nil
		kept := monitor.NewClaimRecheckCandidate(oldClaim, answer, testutil.FixedTime)
		if !reflect.DeepEqual(kept.AppliesTo, []string{"publish", "draft"}) {
			t.Errorf("expected the old applies_to, got %v", kept.AppliesTo)
		}
	})
}

// T26 (E14): a clock in another zone still stamps today's UTC date.
func TestClaimRecheckCandidateUsesTheUTCDate(t *testing.T) {
	lateEvening := testutil.FixedTime.Add(15 * time.Hour) // 2026-11-29 00:00 UTC
	answer := types.ClaimRecheckOutputClaim{Fact: "A", Meaning: "advice", Level: "must", Sources: []types.ClaimRecheckOutputSource{{URL: "https://example.com/a", Quote: "q"}}}
	zones := []*time.Location{time.FixedZone("minus12", -12*3600), time.FixedZone("plus14", 14*3600)}
	for _, zone := range zones {
		candidate := monitor.NewClaimRecheckCandidate(testutil.NewTestClaim("C1", researchmodels.ClaimFacetPlatform, "must"), answer, lateEvening.In(zone))
		if candidate.Sources[0].Retrieved != "2026-11-29" {
			t.Errorf("zone %s: expected the UTC date 2026-11-29, got %s", zone, candidate.Sources[0].Retrieved)
		}
	}
}

// T05 (R13, E04): level and normalised text decide "changed".
func TestClaimValueChangedIgnoresCaseSpaceAndTrailingPeriod(t *testing.T) {
	testCases := []struct {
		name       string
		oldText    string
		newText    string
		oldLevel   string
		newLevel   string
		wantChange bool
	}{
		{"case, spacing and trailing period", "X allows 300 posts per 3 hours.", "x allows  300 posts per 3 hours", "must", "must", false},
		{"different number", "X allows 300 posts", "X allows 200 posts", "must", "must", true},
		{"level changed", "same text", "same text", "should", "must", true},
		{"tabs and newlines collapse", "a b\tc", "a\n b   c", "must", "must", false},
		{"only one trailing period is dropped", "text..", "text.", "must", "must", true},
		{"non-breaking space counts as white space", "a b", "a b", "must", "must", false},
		{"unicode is not normalised (fail safe: changed)", "café", "café", "must", "must", true},
		{"right-to-left text compares by characters", "שלום 5", "שלום 6", "must", "must", true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			oldClaim := researchmodels.Claim{Fact: testCase.oldText, Level: testCase.oldLevel}
			newClaim := researchmodels.Claim{Fact: testCase.newText, Level: testCase.newLevel}

			if got := monitor.ClaimValueChanged(oldClaim, newClaim); got != testCase.wantChange {
				t.Errorf("expected changed=%v, got %v", testCase.wantChange, got)
			}
		})
	}
}
