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
}

// ScorecardRateDTO is a rate with its parts; Value is nil for n/a.
type ScorecardRateDTO struct {
	Numerator   int
	Denominator int
	Value       *float64
}

// ScorecardTaskDTO is one printed task row.
type ScorecardTaskDTO struct {
	TaskID, Status, BlockedReason, OracleReason                            string
	Recall, GapRecall, GapPrecision, Citations, SpecValidity, OracleChecks ScorecardRateDTO
	QuestionsAsked                                                         int
	Verified, OracleSuccess, FalsePass, WithinLatencyTarget                bool
	OracleFailedCheckIDs                                                   []string
	CostUSD, WallMinutes                                                   float64 // WallMinutes = WallSeconds / 60
}

// ScorecardHeadlineDTO is the printed headline.
type ScorecardHeadlineDTO struct {
	HiddenRequirementRecall, QuestionEfficiency, GapRecall, GapPrecision, CitationSupportRate ScorecardRateDTO
	SpecValidityRate, VerifiedRate, OracleSuccessRate, FalsePassRate, LatencyTargetMetRate    ScorecardRateDTO
	TotalCostUSD, MeanCostUSD, MeanWallMinutes, MaxWallMinutes                                float64
}
