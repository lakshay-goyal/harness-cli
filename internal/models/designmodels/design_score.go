package designmodels

// CurrentDesignScoreSchemaVersion is the version of variants/<x>/score.json.
const CurrentDesignScoreSchemaVersion = 1

// Design criteria, in the order they are always reported.
const (
	DesignCriterionIntentCoverage = "intent_coverage"
	DesignCriterionReliability    = "reliability"
	DesignCriterionBestPractice   = "best_practice"
	DesignCriterionRiskCompliance = "risk_compliance"
	DesignCriterionRunCost        = "run_cost"
	DesignCriterionHumanEffort    = "human_effort"
)

// MaxDesignPoints is the best score a criterion can get (basis points).
const MaxDesignPoints = 10000

// DesignWeights are the percentages of each criterion in the total. They add up to 100.
type DesignWeights struct {
	IntentCoverage int `json:"intent_coverage"`
	Reliability    int `json:"reliability"`
	BestPractice   int `json:"best_practice"`
	RiskCompliance int `json:"risk_compliance"`
	RunCost        int `json:"run_cost"`
	HumanEffort    int `json:"human_effort"`
}

// DesignCriterionScore is the score of one criterion.
type DesignCriterionScore struct {
	Criterion     string   `json:"criterion"`
	Weight        int      `json:"weight"`
	Points        int      `json:"points"`         // 0..10000
	Score         float64  `json:"score"`          // Points / 10000
	WeightedScore float64  `json:"weighted_score"` // Weight × Points / 1 000 000
	Measured      string   `json:"measured"`
	Notes         []string `json:"notes"` // never nil
}

// DesignScore is the weighted design score of one spec variant.
type DesignScore struct {
	SchemaVersion           int                    `json:"schema_version"`
	SpecID                  string                 `json:"spec_id"`
	Total                   float64                `json:"total"` // 0..1
	Weights                 DesignWeights          `json:"weights"`
	Criteria                []DesignCriterionScore `json:"criteria"`
	CostKnown               bool                   `json:"cost_known"`
	MonthlyCostUSD          float64                `json:"monthly_cost_usd"`
	ApprovalsKnown          bool                   `json:"approvals_known"`
	ApprovalsPerWeek        float64                `json:"approvals_per_week"`
	OneTimeApprovals        int                    `json:"one_time_approvals"`
	UncoveredCriteria       []string               `json:"uncovered_criteria"`        // never nil
	UnimplementedMustClaims []string               `json:"unimplemented_must_claims"` // never nil
	UngatedExternalWrites   []string               `json:"ungated_external_writes"`   // never nil
}
