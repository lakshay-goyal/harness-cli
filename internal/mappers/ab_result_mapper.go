package mappers

import (
	"harness_cli/internal/dtos"
	"harness_cli/internal/models"
)

// ToABResultDTO copies an A/B result into the DTO `forge bench ab` prints.
// Nil pairs and reasons become empty lists; a nil headline stays nil (JSON null).
func ToABResultDTO(result *models.ABResult) dtos.ABResultDTO {
	pairDTOs := []dtos.ABPairDTO{}
	for _, pair := range result.Pairs {
		pairDTOs = append(pairDTOs, toABPairDTO(pair))
	}
	reasons := []string{}
	reasons = append(reasons, result.Reasons...)

	return dtos.ABResultDTO{
		SchemaVersion:       result.SchemaVersion,
		RunID:               result.RunID,
		ResultPath:          result.ResultPath,
		StartedAt:           result.StartedAt,
		FinishedAt:          result.FinishedAt,
		Baseline:            toABArmDTO(result.Baseline),
		Candidate:           toABArmDTO(result.Candidate),
		Ablation:            result.Ablation,
		TaskDirectory:       result.TaskDirectory,
		Filter:              result.Filter,
		OutputDirectory:     result.OutputDirectory,
		TaskTimeoutSeconds:  result.TaskTimeoutSeconds,
		Workers:             result.Workers,
		BaselineFirstCount:  result.BaselineFirstCount,
		CandidateFirstCount: result.CandidateFirstCount,
		Pairs:               pairDTOs,
		Verdict:             result.Verdict,
		Reasons:             reasons,
		Headline:            toABHeadlineDTO(result.Headline),
	}
}

// toABArmDTO copies one arm.
func toABArmDTO(arm models.ABArm) dtos.ABArmDTO {
	return dtos.ABArmDTO{BinaryPath: arm.BinaryPath, Version: arm.Version}
}

// toABPairDTO copies one pair with both arm runs.
func toABPairDTO(pair models.ABPair) dtos.ABPairDTO {
	return dtos.ABPairDTO{
		Index:     pair.Index,
		TaskID:    pair.TaskID,
		FirstArm:  pair.FirstArm,
		Baseline:  toABArmRunDTO(pair.Baseline),
		Candidate: toABArmRunDTO(pair.Candidate),
	}
}

// toABArmRunDTO copies what one arm did on one task.
func toABArmRunDTO(armRun models.ABArmRun) dtos.ABArmRunDTO {
	return dtos.ABArmRunDTO{
		Order:       armRun.Order,
		Status:      armRun.Status,
		InfraReason: armRun.InfraReason,
		BenchRunID:  armRun.BenchRunID,
		TaskFolder:  armRun.TaskFolder,
	}
}

// toABHeadlineDTO copies both headlines and the comparisons; nil stays nil.
func toABHeadlineDTO(headline *models.ABHeadline) *dtos.ABHeadlineDTO {
	if headline == nil {
		return nil
	}
	comparisonDTOs := []dtos.ABMetricComparisonDTO{}
	for _, comparison := range headline.Comparisons {
		comparisonDTOs = append(comparisonDTOs, toABMetricComparisonDTO(comparison))
	}
	return &dtos.ABHeadlineDTO{
		Baseline:    toABScorecardHeadlineDTO(headline.Baseline),
		Candidate:   toABScorecardHeadlineDTO(headline.Candidate),
		Comparisons: comparisonDTOs,
	}
}

// toABMetricComparisonDTO copies one metric comparison.
func toABMetricComparisonDTO(comparison models.ABMetricComparison) dtos.ABMetricComparisonDTO {
	return dtos.ABMetricComparisonDTO{
		Name:               comparison.Name,
		Direction:          comparison.Direction,
		BaselineAvailable:  comparison.BaselineAvailable,
		BaselineValue:      comparison.BaselineValue,
		CandidateAvailable: comparison.CandidateAvailable,
		CandidateValue:     comparison.CandidateValue,
		Status:             comparison.Status,
		Reason:             comparison.Reason,
	}
}

// toABScorecardHeadlineDTO copies one arm's S66 headline.
func toABScorecardHeadlineDTO(headline models.ScorecardHeadline) dtos.ABScorecardHeadlineDTO {
	return dtos.ABScorecardHeadlineDTO{
		TasksScored:             headline.TasksScored,
		Ablation:                headline.Ablation,
		HiddenRequirementRecall: toABScorecardRateDTO(headline.HiddenRequirementRecall),
		QuestionEfficiency:      toABScorecardRateDTO(headline.QuestionEfficiency),
		GapRecall:               toABScorecardRateDTO(headline.GapRecall),
		GapPrecision:            toABScorecardRateDTO(headline.GapPrecision),
		CitationSupportRate:     toABScorecardRateDTO(headline.CitationSupportRate),
		SpecValidityRate:        toABScorecardRateDTO(headline.SpecValidityRate),
		VerifiedRate:            toABScorecardRateDTO(headline.VerifiedRate),
		OracleSuccessRate:       toABScorecardRateDTO(headline.OracleSuccessRate),
		FalsePassRate:           toABScorecardRateDTO(headline.FalsePassRate),
		TotalCostUSD:            headline.TotalCostUSD,
		MeanCostUSD:             headline.MeanCostUSD,
		MeanWallMinutes:         headline.MeanWallMinutes,
		MaxWallMinutes:          headline.MaxWallMinutes,
		LatencyTargetMetRate:    toABScorecardRateDTO(headline.LatencyTargetMetRate),
	}
}

// toABScorecardRateDTO copies one rate; a nil value stays nil.
func toABScorecardRateDTO(rate models.ScorecardRate) dtos.ABScorecardRateDTO {
	return dtos.ABScorecardRateDTO{Numerator: rate.Numerator, Denominator: rate.Denominator, Value: rate.Value}
}
