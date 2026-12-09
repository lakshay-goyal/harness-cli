package mappers

import (
	"harness_cli/internal/dtos"
	"harness_cli/internal/models"
)

// scorecardMapperSecondsPerMinute turns a wall time in seconds into minutes.
const scorecardMapperSecondsPerMinute = 60

// ToScorecardDTO copies a scorecard into its printed shape (counts scored and blocked rows; no I/O).
func ToScorecardDTO(scorecard *models.Scorecard) dtos.ScorecardDTO {
	scorecardDTO := dtos.ScorecardDTO{
		RunDirectory:      scorecard.RunDirectory,
		CitationCheck:     scorecard.CitationCheck,
		Tasks:             []dtos.ScorecardTaskDTO{},
		BlockedTaskIDs:    scorecard.BlockedTaskIDs,
		HeadlinePublished: scorecard.HeadlinePublished,
	}
	for _, task := range scorecard.Tasks {
		scorecardDTO.Tasks = append(scorecardDTO.Tasks, toScorecardTaskDTO(task))
		if task.Status == models.ScorecardTaskInfraBlocked {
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
func toScorecardTaskDTO(task models.ScorecardTask) dtos.ScorecardTaskDTO {
	return dtos.ScorecardTaskDTO{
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
		CostUSD:              task.CostUSD,
		WallMinutes:          task.WallSeconds / scorecardMapperSecondsPerMinute,
	}
}

// toScorecardHeadlineDTO copies the headline.
func toScorecardHeadlineDTO(headline models.ScorecardHeadline) dtos.ScorecardHeadlineDTO {
	return dtos.ScorecardHeadlineDTO{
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
		MeanWallMinutes:         headline.MeanWallMinutes,
		MaxWallMinutes:          headline.MaxWallMinutes,
	}
}

// toScorecardRateDTO copies one rate.
func toScorecardRateDTO(rate models.ScorecardRate) dtos.ScorecardRateDTO {
	return dtos.ScorecardRateDTO{Numerator: rate.Numerator, Denominator: rate.Denominator, Value: rate.Value}
}
