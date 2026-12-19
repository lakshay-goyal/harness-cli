package benchmodels

import "time"

// CurrentABResultSchemaVersion is the schema_version of ab_result.json.
const CurrentABResultSchemaVersion = 1

// ABResultFileName is the result file inside ab/<run-id>/.
const ABResultFileName = "ab_result.json"

// Arms of an A/B run.
const (
	ABArmBaseline  = "baseline"
	ABArmCandidate = "candidate"
)

// Verdicts of an A/B run.
const (
	ABVerdictShip        = "ship"
	ABVerdictMustNotShip = "must_not_ship"
	ABVerdictNoHeadline  = "no_headline"
	ABVerdictCancelled   = "cancelled"
	ABVerdictAblated     = "ablated" // the candidate ran with an ablation; never a ship verdict (S75)
)

// ABArmStatusNotRun marks an arm that never started because the run was cancelled.
const ABArmStatusNotRun = "not_run"

// Metric comparison statuses.
const (
	ABComparisonImproved    = "improved"
	ABComparisonUnchanged   = "unchanged"
	ABComparisonRegressed   = "regressed"
	ABComparisonNotCompared = "not_compared"
)

// Metric directions.
const (
	MetricDirectionHigherIsBetter = "higher_is_better"
	MetricDirectionLowerIsBetter  = "lower_is_better"
)

// ABResult is the saved outcome of one paired A/B run (PRD §11.3).
type ABResult struct {
	SchemaVersion       int                 `json:"schema_version"`
	RunID               string              `json:"run_id"`
	ResultPath          string              `json:"result_path"` // slash path of this file relative to the project folder
	StartedAt           time.Time           `json:"started_at"`
	FinishedAt          time.Time           `json:"finished_at"`
	Baseline            ABArm               `json:"baseline"`
	Candidate           ABArm               `json:"candidate"`
	Ablation            string              `json:"ablation,omitempty"` // applied to the candidate arm only (S75)
	TaskDirectory       string              `json:"task_directory"`     // "" = embedded tasks
	Filter              string              `json:"filter"`             // S67 rule
	OutputDirectory     string              `json:"output_directory"`   // relative to the project folder, e.g. ".forge-bench"
	TaskTimeoutSeconds  int                 `json:"task_timeout_seconds"`
	Workers             int                 `json:"workers"`
	Repetitions         int                 `json:"repetitions,omitempty"`
	Models              []string            `json:"models,omitempty"`
	MaxCostUSD          *float64            `json:"max_cost_usd,omitempty"`
	BaselineFirstCount  int                 `json:"baseline_first_count"`
	CandidateFirstCount int                 `json:"candidate_first_count"`
	Pairs               []ABPair            `json:"pairs"`    // never nil, sorted by Index
	Verdict             string              `json:"verdict"`  // one of the ABVerdict constants
	Reasons             []string            `json:"reasons"`  // never nil
	Headline            *ABHeadline         `json:"headline"` // nil (JSON null) unless every arm completed and both arms were scored
	TenComparison       *BenchCompareResult `json:"ten_comparison,omitempty"`
}

// ABArm is one Forge build under test.
type ABArm struct {
	BinaryPath string `json:"binary_path"` // absolute
	Version    string `json:"version"`     // first line of `<binary> version`, at most 200 bytes
}

// ABPair is one task run by both arms.
type ABPair struct {
	Index     int      `json:"index"`
	TaskID    string   `json:"task_id"`
	FirstArm  string   `json:"first_arm"` // ABArmBaseline or ABArmCandidate
	Baseline  ABArmRun `json:"baseline"`
	Candidate ABArmRun `json:"candidate"`
}

// ABArmRun is what one arm did on one task.
type ABArmRun struct {
	Order       int    `json:"order"`  // 1 = ran first in the pair, 2 = second
	Status      string `json:"status"` // completed | error_infra | not_run
	InfraReason string `json:"infra_reason,omitempty"`
	BenchRunID  string `json:"bench_run_id,omitempty"` // S67 run id of this arm's one-task run
	TaskFolder  string `json:"task_folder,omitempty"`  // S67 task folder, slash path relative to the project folder
}

// ABHeadline holds the metric comparison, published only when no pair is blocked.
type ABHeadline struct {
	Baseline    ScorecardHeadline    `json:"baseline"`    // S66 headline over the baseline arm's task rows
	Candidate   ScorecardHeadline    `json:"candidate"`   // same for the candidate arm
	Comparisons []ABMetricComparison `json:"comparisons"` // ship-rule table order
}

// ABMetricComparison compares one scorecard metric between the arms.
type ABMetricComparison struct {
	Name               string  `json:"name"`
	Direction          string  `json:"direction"`
	BaselineAvailable  bool    `json:"baseline_available"`
	BaselineValue      float64 `json:"baseline_value"`
	CandidateAvailable bool    `json:"candidate_available"`
	CandidateValue     float64 `json:"candidate_value"`
	Status             string  `json:"status"`
	Reason             string  `json:"reason,omitempty"`
}

// BenchCompareRow is one before/after row of the ten-request comparison table.
type BenchCompareRow struct {
	Name   string `json:"name"`
	Before string `json:"before"`
	After  string `json:"after"`
	Status string `json:"status"` // improved | unchanged | regressed | not_compared
	Reason string `json:"reason,omitempty"`
}

// BenchCompareResult is the ten-request before/after comparison and its acceptance verdict.
type BenchCompareResult struct {
	Verdict           string            `json:"verdict"` // ship | must_not_ship
	Reasons           []string          `json:"reasons"`
	Rows              []BenchCompareRow `json:"rows"`
	BaselinePassRate  float64           `json:"baseline_pass_rate"`
	CandidatePassRate float64           `json:"candidate_pass_rate"`
}
