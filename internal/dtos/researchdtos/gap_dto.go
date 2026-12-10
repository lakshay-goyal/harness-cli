package researchdtos

// GapAnalysisDTO is what `forge gaps` shows: the reference workflow, the gaps and their counts.
type GapAnalysisDTO struct {
	Reference []ReferenceStepDTO `json:"reference"`
	Gaps      []GapDTO           `json:"gaps"`
	Counts    GapCountsDTO       `json:"counts"`
	Pending   int                `json:"pending"`  // gaps still waiting for a decision
	Analyzed  bool               `json:"analyzed"` // true when this run called the researcher
}

// ReferenceStepDTO is one step of the reference workflow and the claims behind it.
type ReferenceStepDTO struct {
	Order    int      `json:"order"`
	Text     string   `json:"text"`
	ClaimIDs []string `json:"claim_ids"`
}

// GapDTO is one gap between the user's request and good practice, with the user's decision.
type GapDTO struct {
	ID           string   `json:"id"`
	Severity     string   `json:"severity"`
	RequestSays  string   `json:"request_says"`
	PracticeSays string   `json:"practice_says"`
	ClaimIDs     []string `json:"claim_ids"`
	Decision     string   `json:"decision"`
	Reason       string   `json:"reason"`
	Override     bool     `json:"override"`
}

// GapCountsDTO counts the gaps of each severity.
type GapCountsDTO struct {
	Must   int `json:"must"`
	Should int `json:"should"`
	Could  int `json:"could"`
}

// GapDecisionCountsDTO counts the decisions of a gap list, for the summary line of `forge gaps decide`.
type GapDecisionCountsDTO struct {
	Adopted   int `json:"adopted"`
	Rejected  int `json:"rejected"`
	Deferred  int `json:"deferred"`
	Overrides int `json:"overrides"` // rejected must gaps the user overrode
}
