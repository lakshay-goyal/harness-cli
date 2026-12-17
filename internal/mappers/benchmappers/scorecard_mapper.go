package benchmappers

import (
	"harness_cli/internal/dtos/benchdtos"
	"harness_cli/internal/models/benchmodels"
)

// scorecardMapperSecondsPerMinute turns a wall time in seconds into minutes.
const scorecardMapperSecondsPerMinute = 60

// ToScorecardDTO copies a scorecard into its printed shape (counts scored and blocked rows; no I/O).
func ToScorecardDTO(scorecard *benchmodels.Scorecard) benchdtos.ScorecardDTO {
	scorecardDTO := benchdtos.ScorecardDTO{
		RunDirectory:      scorecard.RunDirectory,
		CitationCheck:     scorecard.CitationCheck,
		Tasks:             []benchdtos.ScorecardTaskDTO{},
		BlockedTaskIDs:    scorecard.BlockedTaskIDs,
		HeadlinePublished: scorecard.HeadlinePublished,
	}
	for _, task := range scorecard.Tasks {
		scorecardDTO.Tasks = append(scorecardDTO.Tasks, toScorecardTaskDTO(task))
		if task.Status == benchmodels.ScorecardTaskInfraBlocked {
			scorecardDTO.BlockedCount++
		} else {
			scorecardDTO.ScoredCount++
		}
	}
	if scorecard.Headline != nil {
		headlineDTO := toScorecardHeadlineDTO(*scorecard.Headline)
		scorecardDTO.Headline = &headlineDTO
	}
	return scorecardDTO
}

// toScorecardTaskDTO copies one task row.
func toScorecardTaskDTO(task benchmodels.ScorecardTask) benchdtos.ScorecardTaskDTO {
	return benchdtos.ScorecardTaskDTO{
		TaskID:               task.TaskID,
		Status:               task.Status,
		BlockedReason:        task.BlockedReason,
		Recall:               toScorecardRateDTO(task.HiddenRequirementRecall),
		GapRecall:            toScorecardRateDTO(task.GapRecall),
		GapPrecision:         toScorecardRateDTO(task.GapPrecision),
		Citations:            toScorecardRateDTO(task.CitationSupport),
		SpecValidity:         toScorecardRateDTO(task.SpecValidity),
		OracleChecks:         toScorecardRateDTO(task.OracleChecks),
		QuestionsAsked:       task.QuestionsAsked,
		Verified:             task.Verified,
		OracleSuccess:        task.OracleSuccess,
		FalsePass:            task.FalsePass,
		WithinLatencyTarget:  task.WithinLatencyTarget,
		OracleFailedCheckIDs: task.OracleFailedCheckIDs,
		OracleReason:         task.OracleReason,
		CostUSD:              task.CostUSD,
		UnknownCostTokens:    task.UnknownCostTokens,
		HasUnknownCost:       task.HasUnknownCost,
		CostIsEstimate:       task.CostIsEstimate,
		LegacyCostUSD:        task.LegacyCostUSD,
		WallMinutes:          task.WallSeconds / scorecardMapperSecondsPerMinute,
	}
}

// toScorecardHeadlineDTO copies the headline.
func toScorecardHeadlineDTO(headline benchmodels.ScorecardHeadline) benchdtos.ScorecardHeadlineDTO {
	return benchdtos.ScorecardHeadlineDTO{
		HiddenRequirementRecall: toScorecardRateDTO(headline.HiddenRequirementRecall),
		QuestionEfficiency:      toScorecardRateDTO(headline.QuestionEfficiency),
		GapRecall:               toScorecardRateDTO(headline.GapRecall),
		GapPrecision:            toScorecardRateDTO(headline.GapPrecision),
		CitationSupportRate:     toScorecardRateDTO(headline.CitationSupportRate),
		SpecValidityRate:        toScorecardRateDTO(headline.SpecValidityRate),
		VerifiedRate:            toScorecardRateDTO(headline.VerifiedRate),
		OracleSuccessRate:       toScorecardRateDTO(headline.OracleSuccessRate),
		FalsePassRate:           toScorecardRateDTO(headline.FalsePassRate),
		LatencyTargetMetRate:    toScorecardRateDTO(headline.LatencyTargetMetRate),
		TotalCostUSD:            headline.TotalCostUSD,
		MeanCostUSD:             headline.MeanCostUSD,
		UnknownCostTokens:       headline.UnknownCostTokens,
		HasUnknownCost:          headline.HasUnknownCost,
		CostIsEstimate:          headline.CostIsEstimate,
		LegacyCostUSD:           headline.LegacyCostUSD,
		MeanWallMinutes:         headline.MeanWallMinutes,
		MaxWallMinutes:          headline.MaxWallMinutes,
	}
}

// toScorecardRateDTO copies one rate.
func toScorecardRateDTO(rate benchmodels.ScorecardRate) benchdtos.ScorecardRateDTO {
	return benchdtos.ScorecardRateDTO{Numerator: rate.Numerator, Denominator: rate.Denominator, Value: rate.Value}
}
