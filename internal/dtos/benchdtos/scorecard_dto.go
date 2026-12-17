package benchdtos

// ScorecardDTO is what forge bench score prints.
type ScorecardDTO struct {
	RunDirectory      string
	CitationCheck     string // run | skipped
	ScoredCount       int
	BlockedCount      int
	Tasks             []ScorecardTaskDTO
	BlockedTaskIDs    []string
	HeadlinePublished bool
	Headline          *ScorecardHeadlineDTO // nil when withheld
	Summary           *BenchScoreSummaryDTO
}

// BenchScoreSummaryDTO is the printed pass summary per request, framework, model and total.
type BenchScoreSummaryDTO struct {
	Total      BenchScoreRowDTO
	Requests   []BenchScoreRowDTO
	Frameworks []BenchScoreRowDTO
	Models     []BenchScoreRowDTO
}

// BenchScoreRowDTO is one pass row of the summary.
type BenchScoreRowDTO struct {
	Key            string
	RequestsPassed int
	RequestsTotal  int
	RequestsNotRun int
	RunsPassed     int
	RunsTotal      int
	NotRun         int
	PassRate       float64
	RunsPassRate   float64
	Lowest         float64
	Highest        float64
}

// BenchMeasureDTO is one printed measure outcome.
type BenchMeasureDTO struct {
	Name    string
	Outcome string
	Reason  string
	Value   float64
}

// ScorecardRateDTO is a rate with its parts; Value is nil for n/a.
type ScorecardRateDTO struct {
	Numerator   int
	Denominator int
	Value       *float64
}

// ScorecardTaskDTO is one printed task row.
type ScorecardTaskDTO struct {
	TaskID, CombinationID, Framework, Model, Status, BlockedReason, OracleReason string
	Repetition                                                                   int
	Measures                                                                     []BenchMeasureDTO
	Passed                                                                       bool
	Recall, GapRecall, GapPrecision, Citations, SpecValidity, OracleChecks       ScorecardRateDTO
	QuestionsAsked                                                               int
	Verified, OracleSuccess, FalsePass, WithinLatencyTarget                      bool
	OracleFailedCheckIDs                                                         []string
	UnknownCostTokens                                                            int     // tokens without a known price; not in CostUSD
	HasUnknownCost, CostIsEstimate                                               bool    // some run has an unknown cost; some cost comes from a price list
	LegacyCostUSD                                                                float64 // recorded by an older Forge; not in CostUSD
	CostUSD, WallMinutes                                                         float64 // WallMinutes = WallSeconds / 60
}

// ScorecardHeadlineDTO is the printed headline.
type ScorecardHeadlineDTO struct {
	HiddenRequirementRecall, QuestionEfficiency, GapRecall, GapPrecision, CitationSupportRate ScorecardRateDTO
	SpecValidityRate, VerifiedRate, OracleSuccessRate, FalsePassRate, LatencyTargetMetRate    ScorecardRateDTO
	UnknownCostTokens                                                                         int     // tokens without a known price; not in TotalCostUSD
	HasUnknownCost, CostIsEstimate                                                            bool    // some run has an unknown cost; some cost comes from a price list
	LegacyCostUSD                                                                             float64 // recorded by an older Forge; not in TotalCostUSD
	TotalCostUSD, MeanCostUSD, MeanWallMinutes, MaxWallMinutes                                float64
}
