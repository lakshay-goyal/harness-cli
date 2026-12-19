package sharedmodels

// CurrentRunSummarySchemaVersion is the version of runs/<run-id>/summary.json.
const CurrentRunSummarySchemaVersion = 1

// Run summary results (S08 section 3).
const (
	RunResultReady    = "ready"
	RunResultNeedsYou = "needs_you"
	RunResultFailed   = "failed"
)

// RunSummary is runs/<run-id>/summary.json: one page of numbers and the result of one run.
type RunSummary struct {
	SchemaVersion   int            `json:"schema_version"`
	RunID           string         `json:"run_id"`
	Target          string         `json:"target"`
	Complexity      int            `json:"complexity"`
	FrameworkChecks string         `json:"framework_checks"`
	Result          string         `json:"result"`
	MinutesWorking  float64        `json:"minutes_working"`
	MinutesWaiting  float64        `json:"minutes_waiting"`
	CostUSD         *float64       `json:"cost_usd"`
	CostSource      string         `json:"cost_source"`
	Tokens          RunTokenCounts `json:"tokens"`
	Questions       int            `json:"questions"`
	WebCalls        int            `json:"web_calls"`
	CallsByTool     map[string]int `json:"calls_by_tool"`
	RepeatsAvoided  int            `json:"repeats_avoided"`
	RefusedCalls    int            `json:"refused_calls"`
	AnswersByPlace  map[string]int `json:"answers_by_place"`
	FactsUsed       int            `json:"facts_used"`
	FactsKept       int            `json:"facts_kept"`
	DeniedCalls     int            `json:"denied_calls"`
	Repairs         int            `json:"repairs"`
	Proof           RunProofCounts `json:"proof"`
}

// RunTokenCounts is the token total of a run in summary.json.
type RunTokenCounts struct {
	Input  int `json:"input"`
	Output int `json:"output"`
	Cached int `json:"cached"`
}

// RunProofCounts is how many proof rows passed, failed and did not run.
type RunProofCounts struct {
	Passed int `json:"passed"`
	Failed int `json:"failed"`
	NotRun int `json:"not_run"`
}
