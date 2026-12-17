package benchdtos

import "time"

// ABResultDTO is what `forge bench ab` prints: the same fields and JSON names as ab_result.json.
type ABResultDTO struct {
	SchemaVersion       int              `json:"schema_version"`
	RunID               string           `json:"run_id"`
	ResultPath          string           `json:"result_path"`
	StartedAt           time.Time        `json:"started_at"`
	FinishedAt          time.Time        `json:"finished_at"`
	Baseline            ABArmDTO         `json:"baseline"`
	Candidate           ABArmDTO         `json:"candidate"`
	Ablation            string           `json:"ablation,omitempty"` // applied to the candidate arm only (S75)
	TaskDirectory       string           `json:"task_directory"`
	Filter              string           `json:"filter"`
	OutputDirectory     string           `json:"output_directory"`
	TaskTimeoutSeconds  int              `json:"task_timeout_seconds"`
	Workers             int              `json:"workers"`
	Repetitions         int              `json:"repetitions,omitempty"`
	Models              []string         `json:"models,omitempty"`
	MaxCostUSD          *float64         `json:"max_cost_usd,omitempty"`
	BaselineFirstCount  int              `json:"baseline_first_count"`
	CandidateFirstCount int              `json:"candidate_first_count"`
	Pairs               []ABPairDTO      `json:"pairs"`    // never nil
	Verdict             string           `json:"verdict"`  // ship | must_not_ship | no_headline | cancelled | ablated
	Reasons             []string         `json:"reasons"`  // never nil
	Headline            *ABHeadlineDTO   `json:"headline"` // nil (JSON null) when no headline is published
	TenComparison       *BenchCompareDTO `json:"ten_comparison,omitempty"`
}

// BenchCompareDTO prints the ten-request before/after table.
type BenchCompareDTO struct {
	Verdict           string               `json:"verdict"`
	Reasons           []string             `json:"reasons"`
	BaselinePassRate  float64              `json:"baseline_pass_rate"`
	CandidatePassRate float64              `json:"candidate_pass_rate"`
	Rows              []BenchCompareRowDTO `json:"rows"`
}

// BenchCompareRowDTO is one before/after row.
type BenchCompareRowDTO struct {
	Name   string `json:"name"`
	Before string `json:"before"`
	After  string `json:"after"`
	Status string `json:"status"`
	Reason string `json:"reason,omitempty"`
}

// ABArmDTO is one Forge build under test.
type ABArmDTO struct {
	BinaryPath string `json:"binary_path"`
	Version    string `json:"version"`
}

// ABPairDTO is one task run by both arms.
type ABPairDTO struct {
	Index     int         `json:"index"`
	TaskID    string      `json:"task_id"`
	FirstArm  string      `json:"first_arm"`
	Baseline  ABArmRunDTO `json:"baseline"`
	Candidate ABArmRunDTO `json:"candidate"`
}

// ABArmRunDTO is what one arm did on one task.
type ABArmRunDTO struct {
	Order       int    `json:"order"`
	Status      string `json:"status"`
	InfraReason string `json:"infra_reason,omitempty"`
	BenchRunID  string `json:"bench_run_id,omitempty"`
	TaskFolder  string `json:"task_folder,omitempty"`
}

// ABHeadlineDTO is the two arms' headlines and their metric comparison.
type ABHeadlineDTO struct {
	Baseline    ABScorecardHeadlineDTO  `json:"baseline"`
	Candidate   ABScorecardHeadlineDTO  `json:"candidate"`
	Comparisons []ABMetricComparisonDTO `json:"comparisons"`
}

// ABScorecardHeadlineDTO is one arm's S66 headline, with the JSON names of the scorecard.
type ABScorecardHeadlineDTO struct {
	TasksScored             int                `json:"tasks_scored"`
	Ablation                string             `json:"ablation,omitempty"` // shared ablation of the arm's scored tasks (S75)
	HiddenRequirementRecall ABScorecardRateDTO `json:"hidden_requirement_recall"`
	QuestionEfficiency      ABScorecardRateDTO `json:"question_efficiency"`
	GapRecall               ABScorecardRateDTO `json:"gap_recall"`
	GapPrecision            ABScorecardRateDTO `json:"gap_precision"`
	CitationSupportRate     ABScorecardRateDTO `json:"citation_support_rate"`
	SpecValidityRate        ABScorecardRateDTO `json:"spec_validity_rate"`
	VerifiedRate            ABScorecardRateDTO `json:"verified_rate"`
	OracleSuccessRate       ABScorecardRateDTO `json:"oracle_success_rate"`
	FalsePassRate           ABScorecardRateDTO `json:"false_pass_rate"`
	TotalCostUSD            float64            `json:"total_cost_usd"`
	MeanCostUSD             float64            `json:"mean_cost_usd"`
	UnknownCostTokens       int                `json:"unknown_cost_tokens,omitempty"`
	HasUnknownCost          bool               `json:"has_unknown_cost,omitempty"`
	CostIsEstimate          bool               `json:"cost_is_estimate,omitempty"`
	LegacyCostUSD           float64            `json:"legacy_cost_usd,omitempty"`
	MeanWallMinutes         float64            `json:"mean_wall_minutes"`
	MaxWallMinutes          float64            `json:"max_wall_minutes"`
	LatencyTargetMetRate    ABScorecardRateDTO `json:"latency_target_met_rate"`
}

// ABScorecardRateDTO is a rate with its parts; Value is nil (JSON null) when there is no denominator.
type ABScorecardRateDTO struct {
	Numerator   int      `json:"numerator"`
	Denominator int      `json:"denominator"`
	Value       *float64 `json:"value"`
}

// ABMetricComparisonDTO compares one scorecard metric between the arms.
type ABMetricComparisonDTO struct {
	Name               string  `json:"name"`
	Direction          string  `json:"direction"`
	BaselineAvailable  bool    `json:"baseline_available"`
	BaselineValue      float64 `json:"baseline_value"`
	CandidateAvailable bool    `json:"candidate_available"`
	CandidateValue     float64 `json:"candidate_value"`
	Status             string  `json:"status"`
	Reason             string  `json:"reason,omitempty"`
}
