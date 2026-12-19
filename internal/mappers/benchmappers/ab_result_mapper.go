package benchmappers

import (
	"harness_cli/internal/dtos/benchdtos"
	"harness_cli/internal/models/benchmodels"
)

// ToABResultDTO copies an A/B result into the DTO `forge bench ab` prints.
// Nil pairs and reasons become empty lists; a nil headline stays nil (JSON null).
func ToABResultDTO(result *benchmodels.ABResult) benchdtos.ABResultDTO {
	pairDTOs := []benchdtos.ABPairDTO{}
	for _, pair := range result.Pairs {
		pairDTOs = append(pairDTOs, toABPairDTO(pair))
	}
	reasons := []string{}
	reasons = append(reasons, result.Reasons...)

	return benchdtos.ABResultDTO{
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
		Repetitions:         result.Repetitions,
		Models:              result.Models,
		MaxCostUSD:          result.MaxCostUSD,
		BaselineFirstCount:  result.BaselineFirstCount,
		CandidateFirstCount: result.CandidateFirstCount,
		Pairs:               pairDTOs,
		Verdict:             result.Verdict,
		Reasons:             reasons,
		Headline:            toABHeadlineDTO(result.Headline),
		TenComparison:       toBenchCompareDTO(result.TenComparison),
	}
}

// toBenchCompareDTO copies the optional ten-request comparison.
func toBenchCompareDTO(comparison *benchmodels.BenchCompareResult) *benchdtos.BenchCompareDTO {
	if comparison == nil {
		return nil
	}
	rows := []benchdtos.BenchCompareRowDTO{}
	for _, row := range comparison.Rows {
		rows = append(rows, benchdtos.BenchCompareRowDTO{Name: row.Name, Before: row.Before, After: row.After, Status: row.Status, Reason: row.Reason})
	}
	reasons := append([]string{}, comparison.Reasons...)
	return &benchdtos.BenchCompareDTO{Verdict: comparison.Verdict, Reasons: reasons,
		BaselinePassRate: comparison.BaselinePassRate, CandidatePassRate: comparison.CandidatePassRate, Rows: rows}
}

// toABArmDTO copies one arm.
func toABArmDTO(arm benchmodels.ABArm) benchdtos.ABArmDTO {
	return benchdtos.ABArmDTO{BinaryPath: arm.BinaryPath, Version: arm.Version}
}

// toABPairDTO copies one pair with both arm runs.
func toABPairDTO(pair benchmodels.ABPair) benchdtos.ABPairDTO {
	return benchdtos.ABPairDTO{
		Index:     pair.Index,
		TaskID:    pair.TaskID,
		FirstArm:  pair.FirstArm,
		Baseline:  toABArmRunDTO(pair.Baseline),
		Candidate: toABArmRunDTO(pair.Candidate),
	}
}

// toABArmRunDTO copies what one arm did on one task.
func toABArmRunDTO(armRun benchmodels.ABArmRun) benchdtos.ABArmRunDTO {
	return benchdtos.ABArmRunDTO{
		Order:       armRun.Order,
		Status:      armRun.Status,
		InfraReason: armRun.InfraReason,
		BenchRunID:  armRun.BenchRunID,
		TaskFolder:  armRun.TaskFolder,
	}
}

// toABHeadlineDTO copies both headlines and the comparisons; nil stays nil.
func toABHeadlineDTO(headline *benchmodels.ABHeadline) *benchdtos.ABHeadlineDTO {
	if headline == nil {
		return nil
	}
	comparisonDTOs := []benchdtos.ABMetricComparisonDTO{}
	for _, comparison := range headline.Comparisons {
		comparisonDTOs = append(comparisonDTOs, toABMetricComparisonDTO(comparison))
	}
	return &benchdtos.ABHeadlineDTO{
		Baseline:    toABScorecardHeadlineDTO(headline.Baseline),
		Candidate:   toABScorecardHeadlineDTO(headline.Candidate),
		Comparisons: comparisonDTOs,
	}
}

// toABMetricComparisonDTO copies one metric comparison.
func toABMetricComparisonDTO(comparison benchmodels.ABMetricComparison) benchdtos.ABMetricComparisonDTO {
	return benchdtos.ABMetricComparisonDTO{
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
func toABScorecardHeadlineDTO(headline benchmodels.ScorecardHeadline) benchdtos.ABScorecardHeadlineDTO {
	return benchdtos.ABScorecardHeadlineDTO{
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
		UnknownCostTokens:       headline.UnknownCostTokens,
		HasUnknownCost:          headline.HasUnknownCost,
		CostIsEstimate:          headline.CostIsEstimate,
		LegacyCostUSD:           headline.LegacyCostUSD,
		MeanWallMinutes:         headline.MeanWallMinutes,
		MaxWallMinutes:          headline.MaxWallMinutes,
		LatencyTargetMetRate:    toABScorecardRateDTO(headline.LatencyTargetMetRate),
	}
}

// toABScorecardRateDTO copies one rate; a nil value stays nil.
func toABScorecardRateDTO(rate benchmodels.ScorecardRate) benchdtos.ABScorecardRateDTO {
	return benchdtos.ABScorecardRateDTO{Numerator: rate.Numerator, Denominator: rate.Denominator, Value: rate.Value}
}
