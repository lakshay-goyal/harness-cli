package monitormappers

import (
	"harness_cli/internal/dtos/monitordtos"
	"harness_cli/internal/models/monitormodels"
)

// ToUpdateResultDTO maps the update result to its DTO. Lists are copied as they are (a missing list stays null in
// JSON, as S63 printed it), and a missing shadow run stays nil.
func ToUpdateResultDTO(result monitormodels.UpdateResult) monitordtos.UpdateResultDTO {
	return monitordtos.UpdateResultDTO{
		UpdateID:           result.UpdateID,
		Status:             result.Status,
		LiveVersion:        result.LiveVersion,
		CandidateVersion:   result.CandidateVersion,
		Bump:               result.Bump,
		ChangedNodeIDs:     result.ChangedNodeIDs,
		ScopedNodeIDs:      result.ScopedNodeIDs,
		ReportPath:         result.ReportPath,
		Shadow:             toShadowComparisonDTO(result.Shadow),
		CanaryRunsRequired: result.CanaryRunsRequired,
		GoodCanaryRuns:     result.GoodCanaryRuns,
		Cause:              result.Cause,
		Reasons:            result.Reasons,
		Warning:            result.Warning,
		SchemaNote:         result.SchemaNote,
		Warnings:           result.Warnings,
	}
}

// toShadowComparisonDTO maps one shadow run, or nil when none ran.
func toShadowComparisonDTO(shadow *monitormodels.ShadowComparison) *monitordtos.ShadowComparisonDTO {
	if shadow == nil {
		return nil
	}
	shadowDTO := &monitordtos.ShadowComparisonDTO{
		BaselineRunID:         shadow.BaselineRunID,
		CandidateRunID:        shadow.CandidateRunID,
		BaselineStatus:        shadow.BaselineStatus,
		CandidateStatus:       shadow.CandidateStatus,
		BaselineEffects:       shadow.BaselineEffects,
		CandidateEffects:      shadow.CandidateEffects,
		ExpectedDifferences:   shadow.ExpectedDifferences,
		UnexpectedDifferences: shadow.UnexpectedDifferences,
		Passed:                shadow.Passed,
	}
	if shadow.Differences == nil {
		return shadowDTO
	}
	shadowDTO.Differences = []monitordtos.ShadowDifferenceDTO{}
	for _, difference := range shadow.Differences {
		shadowDTO.Differences = append(shadowDTO.Differences, monitordtos.ShadowDifferenceDTO{
			At: difference.At, NodeID: difference.NodeID, Connector: difference.Connector, Operation: difference.Operation,
			BaselineCount: difference.BaselineCount, CandidateCount: difference.CandidateCount, Expected: difference.Expected,
		})
	}
	return shadowDTO
}
