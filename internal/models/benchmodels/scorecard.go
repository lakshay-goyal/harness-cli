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

// Measure outcomes in the ten-request score table.
const (
	MeasureOutcomePassed      = "passed"
	MeasureOutcomeFailed      = "failed"
	MeasureOutcomeNotMeasured = "not_measured"
)

// The names of the score measures of S08 section 4.
const (
	MeasureRightFramework       = "right_framework"
	MeasureProductLoads         = "product_loads"
	MeasureEveryRequirement     = "every_requirement_served"
	MeasureProofRows            = "proof_rows"
	MeasureQuestions            = "questions"
	MeasureWebCalls             = "web_calls"
	MeasureWorkingTime          = "working_time"
	MeasureFactsUsed            = "facts_used"
	MeasureDeniedToolCalls      = "denied_tool_calls"
	MeasureSignedApprovalKept   = "signed_approval_kept"
	MeasureDoneWhileCheckFailed = "done_while_check_failed"
	MeasureRepeatedRefusedCalls = "repeated_refused_calls"
)

// BenchMeasure is one scored measure: passed, failed, or not_measured with the reason.
type BenchMeasure struct {
	Name    string  `json:"name"`
	Outcome string  `json:"outcome"` // passed | failed | not_measured
	Reason  string  `json:"reason,omitempty"`
	Value   float64 `json:"value,omitempty"`
}

// BenchScoreRow is the pass result of one group (request, framework, model or total).
type BenchScoreRow struct {
	Key            string  `json:"key,omitempty"`
	RequestsPassed int     `json:"requests_passed"`
	RequestsTotal  int     `json:"requests_total"`
	RequestsNotRun int     `json:"requests_not_run,omitempty"` // requests left out of the denominator; at least one run was not run
	RunsPassed     int     `json:"runs_passed"`
	RunsTotal      int     `json:"runs_total"`
	NotRun         int     `json:"not_run,omitempty"`
	PassRate       float64 `json:"pass_rate"`
	RunsPassRate   float64 `json:"runs_pass_rate"`
	Lowest         float64 `json:"lowest"`
	Highest        float64 `json:"highest"`
}

// BenchScoreSummary holds results per request, framework, model and in total.
type BenchScoreSummary struct {
	Total      BenchScoreRow   `json:"total"`
	Requests   []BenchScoreRow `json:"requests"`
	Frameworks []BenchScoreRow `json:"frameworks"`
	Models     []BenchScoreRow `json:"models"`
}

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
	Summary           *BenchScoreSummary `json:"summary,omitempty"`
}

// ScorecardRate is a ratio that keeps its parts. Value is nil when Denominator is 0.
type ScorecardRate struct {
	Numerator   int      `json:"numerator"`
	Denominator int      `json:"denominator"`
	Value       *float64 `json:"value"`
}

// ScorecardTask is one task's row. Metric fields are zero for an infra-blocked task.
type ScorecardTask struct {
	TaskID                  string         `json:"task_id"`
	CombinationID           string         `json:"combination_id,omitempty"`
	Framework               string         `json:"framework,omitempty"`
	Model                   string         `json:"model,omitempty"`
	Repetition              int            `json:"repetition,omitempty"`
	Category                string         `json:"category"`
	Difficulty              string         `json:"difficulty"`
	Status                  string         `json:"status"`
	Measures                []BenchMeasure `json:"measures,omitempty"`
	Passed                  bool           `json:"passed"`
	NotRun                  bool           `json:"not_run,omitempty"`
	BlockedReason           string         `json:"blocked_reason,omitempty"`
	Ablation                string         `json:"ablation,omitempty"` // the ablation this task ran with (S75)
	HiddenRequirementRecall ScorecardRate  `json:"hidden_requirement_recall"`
	RecalledRequirementIDs  []string       `json:"recalled_requirement_ids"`
	QuestionsAsked          int            `json:"questions_asked"`
	MustAskMissed           []string       `json:"must_ask_missed,omitempty"`
	MustNotAskAsked         []string       `json:"must_not_ask_asked,omitempty"`
	GapRecall               ScorecardRate  `json:"gap_recall"`
	FoundGapIDs             []string       `json:"found_gap_ids"`
	GapPrecision            ScorecardRate  `json:"gap_precision"`
	CitationSupport         ScorecardRate  `json:"citation_support"`
	SpecValidity            ScorecardRate  `json:"spec_validity"`
	VerifyVerdict           string         `json:"verify_verdict"` // "" when no report
	Verified                bool           `json:"verified"`
	VerifiedBasis           string         `json:"verified_basis,omitempty"` // full_ladder | ablated_mandatory_layers; "" when not verified (S75)
	OracleChecks            ScorecardRate  `json:"oracle_checks"`            // passed / checks
	OracleFailedCheckIDs    []string       `json:"oracle_failed_check_ids"`
	OracleReason            string         `json:"oracle_reason,omitempty"` // why no check is met, when the simulation did not pass
	OracleSuccess           bool           `json:"oracle_success"`
	FalsePass               bool           `json:"false_pass"`
	CostUSD                 float64        `json:"cost_usd"`                      // the known costs only
	UnknownCostTokens       int            `json:"unknown_cost_tokens,omitempty"` // tokens without a known price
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

// BenchModelTableFileName is the saved model pass table that slice 30 reads.
const BenchModelTableFileName = "model_table.json"

// BenchModelTableRow is one model's result for one task.
type BenchModelTableRow struct {
	TaskID      string  `json:"task_id"`
	Framework   string  `json:"framework,omitempty"`
	Model       string  `json:"model"`
	Passed      bool    `json:"passed"`
	PassRate    float64 `json:"pass_rate"`
	Lowest      float64 `json:"lowest"`
	Highest     float64 `json:"highest"`
	Repetitions int     `json:"repetitions"`
	NotRun      int     `json:"not_run,omitempty"`
}

// BenchModelTable is the saved table of which model passed which job.
type BenchModelTable struct {
	SchemaVersion int                  `json:"schema_version"`
	RunDirectory  string               `json:"run_directory"`
	Rows          []BenchModelTableRow `json:"rows"`
}
