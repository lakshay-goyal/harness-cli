package researchmodels

import "harness_cli/internal/models/sharedmodels"

// CurrentGapListSchemaVersion is the version of research/gaps.json.
const CurrentGapListSchemaVersion = 1

// How serious a gap is (PRD §9.3).
const (
	GapSeverityMust   = "must"   // legal, terms of service or data-loss risk
	GapSeverityShould = "should" // quality or reliability
	GapSeverityCould  = "could"  // nice to have
)

// What the user decided about a gap.
const (
	GapDecisionPending  = "pending"
	GapDecisionAdopted  = "adopted"
	GapDecisionRejected = "rejected"
	GapDecisionDeferred = "deferred"
)

// Gap is one difference between what the user asked for and what practice says.
type Gap struct {
	ID           string   `json:"id"` // G1, G2, …
	Severity     string   `json:"severity"`
	RequestSays  string   `json:"request_says"`
	PracticeSays string   `json:"practice_says"`
	ClaimIDs     []string `json:"claim_ids"`
	Decision     string   `json:"decision"`
	Reason       string   `json:"reason,omitempty"`
	Override     bool     `json:"override"`
}

// GapList is what Forge saves in research/gaps.json.
type GapList struct {
	SchemaVersion int                         `json:"schema_version"`
	Target        *sharedmodels.ProductTarget `json:"target,omitempty"` // the framework this research is about
	Gaps          []Gap                       `json:"gaps"`
}
