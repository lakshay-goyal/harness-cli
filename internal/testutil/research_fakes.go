package testutil

import "harness_cli/internal/models/researchmodels"

// PRDExampleClaimLine is the legacy version-1 PRD §9.2 claim line (claim field) used by migration tests (no trailing newline).
const PRDExampleClaimLine = `{"id":"C14","facet":"platform","claim":"Bulk senders to Gmail must support one-click unsubscribe","level":"must","sources":[{"url":"https://example.com/sender-guidelines?lang=en&section=unsubscribe","quote":"Bulk senders must support one-click unsubscribe","retrieved":"2026-11-27","published":"2023-10"}],"corroboration":2,"confidence":"high","applies_to":["draft","send"]}`

// NewTestClaim returns a verified claim with one primary source, checked at FixedTime.
func NewTestClaim(identifier string, facet string, level string) researchmodels.Claim {
	checkedAt := FixedTime
	return researchmodels.Claim{
		ID:    identifier,
		Facet: facet,
		Fact:  "Claim text for " + identifier,
		Level: level,
		Sources: []researchmodels.ClaimSource{
			{
				URL:       "https://example.com/source-" + identifier,
				Quote:     "Quote for " + identifier,
				Retrieved: "2026-11-27",
				Primary:   true,
			},
		},
		Corroboration: 1,
		Confidence:    researchmodels.ClaimConfidenceHigh,
		AppliesTo:     []string{fixtureDraftNodeID},
		Status:        researchmodels.ClaimStatusVerified,
		CheckedAt:     &checkedAt,
	}
}

// NewTestGap returns a gap that cites claim C1.
func NewTestGap(identifier string, severity string, decision string) researchmodels.Gap {
	return researchmodels.Gap{
		ID:           identifier,
		Severity:     severity,
		RequestSays:  "request says for " + identifier,
		PracticeSays: "practice says for " + identifier,
		ClaimIDs:     []string{"C1"},
		Decision:     decision,
		Reason:       "reason for " + identifier,
		Override:     true,
	}
}

// NewTestGapList returns a version-1 gap list holding the given gaps in order.
func NewTestGapList(gaps []researchmodels.Gap) *researchmodels.GapList {
	return &researchmodels.GapList{SchemaVersion: researchmodels.CurrentGapListSchemaVersion, Gaps: gaps}
}

// NewTestReferenceWorkflow returns a version-1 reference workflow with two steps that cite C1 and C2.
func NewTestReferenceWorkflow() *researchmodels.ReferenceWorkflow {
	return &researchmodels.ReferenceWorkflow{
		SchemaVersion: researchmodels.CurrentReferenceWorkflowSchemaVersion,
		Steps: []researchmodels.ReferenceStep{
			{Order: 1, Text: "First step", ClaimIDs: []string{"C1"}},
			{Order: 2, Text: "Second step", ClaimIDs: []string{"C2"}},
		},
	}
}
