package benchmodels

import (
	"time"

	"harness_cli/internal/models/sharedmodels"
)

// CurrentScorecardSchemaVersion is the version of a Scorecard.
const CurrentScorecardSchemaVersion = 1

// Task statuses on a scorecard.
const (
	ScorecardTaskScored       = "scored"
	ScorecardTaskInfraBlocked = "infra_blocked"
)

// Citation check modes.
const (
	ScorecardCitationCheckRun     = "run"
	ScorecardCitationCheckSkipped = "skipped"
)

// Scorecard is the result of scoring one ForgeBench run (PRD §11.2).
type Scorecard struct {
	SchemaVersion     int                `json:"schema_version"`
	RunDirectory      string             `json:"run_directory"`
	CreatedAt         time.Time          `json:"created_at"`
	CitationCheck     string             `json:"citation_check"`
	Ablation          string             `json:"ablation,omitempty"` // shared by every scored task; "mixed" when they differ (S75)
	Tasks             []ScorecardTask    `json:"tasks"`
	BlockedTaskIDs    []string           `json:"blocked_task_ids"`
	HeadlinePublished bool               `json:"headline_published"`
	Headline          *ScorecardHeadline `json:"headline"` // nil when withheld
}

// ScorecardRate is a ratio that keeps its parts. Value is nil when Denominator is 0.
type ScorecardRate struct {
	Numerator   int      `json:"numerator"`
	Denominator int      `json:"denominator"`
	Value       *float64 `json:"value"`
}

// ScorecardTask is one task's row. Metric fields are zero for an infra-blocked task.
type ScorecardTask struct {
	TaskID                  string        `json:"task_id"`
	Category                string        `json:"category"`
	Difficulty              string        `json:"difficulty"`
	Status                  string        `json:"status"`
	BlockedReason           string        `json:"blocked_reason,omitempty"`
	Ablation                string        `json:"ablation,omitempty"` // the ablation this task ran with (S75)
	HiddenRequirementRecall ScorecardRate `json:"hidden_requirement_recall"`
	RecalledRequirementIDs  []string      `json:"recalled_requirement_ids"`
	QuestionsAsked          int           `json:"questions_asked"`
	MustAskMissed           []string      `json:"must_ask_missed,omitempty"`
	MustNotAskAsked         []string      `json:"must_not_ask_asked,omitempty"`
	GapRecall               ScorecardRate `json:"gap_recall"`
	FoundGapIDs             []string      `json:"found_gap_ids"`
	GapPrecision            ScorecardRate `json:"gap_precision"`
	CitationSupport         ScorecardRate `json:"citation_support"`
	SpecValidity            ScorecardRate `json:"spec_validity"`
	VerifyVerdict           string        `json:"verify_verdict"` // "" when no report
	Verified                bool          `json:"verified"`
	VerifiedBasis           string        `json:"verified_basis,omitempty"` // full_ladder | ablated_mandatory_layers; "" when not verified (S75)
	OracleChecks            ScorecardRate `json:"oracle_checks"`            // passed / checks
	OracleFailedCheckIDs    []string      `json:"oracle_failed_check_ids"`
	OracleReason            string        `json:"oracle_reason,omitempty"` // why no check is met, when the simulation did not pass
	OracleSuccess           bool          `json:"oracle_success"`
	FalsePass               bool          `json:"false_pass"`
	CostUSD                 float64       `json:"cost_usd"`                      // the known costs only
	UnknownCostTokens       int           `json:"unknown_cost_tokens,omitempty"` // tokens without a known price
	sharedmodels.CostQuality
	LegacyCostUSD       float64 `json:"legacy_cost_usd,omitempty"` // recorded by an older Forge; not in CostUSD
	WallSeconds         float64 `json:"wall_seconds"`
	WithinLatencyTarget bool    `json:"within_latency_target"`
}

// ScorecardHeadline is the aggregate over scored tasks (micro averages).
type ScorecardHeadline struct {
	TasksScored             int           `json:"tasks_scored"`
	Ablation                string        `json:"ablation,omitempty"` // shared ablation of the scored tasks (S75)
	HiddenRequirementRecall ScorecardRate `json:"hidden_requirement_recall"`
	QuestionEfficiency      ScorecardRate `json:"question_efficiency"` // recalled / questions
	GapRecall               ScorecardRate `json:"gap_recall"`
	GapPrecision            ScorecardRate `json:"gap_precision"`
	CitationSupportRate     ScorecardRate `json:"citation_support_rate"`
	SpecValidityRate        ScorecardRate `json:"spec_validity_rate"`
	VerifiedRate            ScorecardRate `json:"verified_rate"`
	OracleSuccessRate       ScorecardRate `json:"oracle_success_rate"`
	FalsePassRate           ScorecardRate `json:"false_pass_rate"`
	TotalCostUSD            float64       `json:"total_cost_usd"`
	MeanCostUSD             float64       `json:"mean_cost_usd"`
	UnknownCostTokens       int           `json:"unknown_cost_tokens,omitempty"` // sum over the scored tasks
	sharedmodels.CostQuality
	LegacyCostUSD        float64       `json:"legacy_cost_usd,omitempty"` // sum over the scored tasks; not in TotalCostUSD
	MeanWallMinutes      float64       `json:"mean_wall_minutes"`
	MaxWallMinutes       float64       `json:"max_wall_minutes"`
	LatencyTargetMetRate ScorecardRate `json:"latency_target_met_rate"` // easy tasks only
}
