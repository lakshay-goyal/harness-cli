package monitormappers

import (
	"fmt"
	"math"
	"time"

	"harness_cli/internal/dtos/monitordtos"
	"harness_cli/internal/models/monitormodels"
)

// noEligibleWorkflowsText is shown instead of a rate when no workflow is old enough to be counted.
const noEligibleWorkflowsText = "no eligible workflows yet"

// ToNorthStarDTO turns a measurement into what the user sees. Lists are never nil, so JSON shows [].
func ToNorthStarDTO(result *monitormodels.NorthStarResult) monitordtos.NorthStarDTO {
	workflowDTOs := []monitordtos.NorthStarWorkflowDTO{}
	for _, workflow := range result.Workflows {
		workflowDTOs = append(workflowDTOs, toNorthStarWorkflowDTO(workflow))
	}
	return monitordtos.NorthStarDTO{
		MeasuredAt:  formatNorthStarTime(&result.MeasuredAt),
		KeepDays:    result.KeepDays,
		Generated:   result.Generated,
		Eligible:    result.Eligible,
		Kept:        result.Kept,
		TooYoung:    result.TooYoung,
		NotDeployed: result.NotDeployed,
		Rate:        result.Rate,
		RateText:    FormatNorthStarRate(result),
		Workflows:   workflowDTOs,
	}
}

// FormatNorthStarRate writes the rate as a whole percent, for example "67% (2 of 3 eligible)".
func FormatNorthStarRate(result *monitormodels.NorthStarResult) string {
	if result.Rate == nil {
		return noEligibleWorkflowsText
	}
	percent := math.Round(*result.Rate * 100)
	return fmt.Sprintf("%.0f%% (%d of %d eligible)", percent, result.Kept, result.Eligible)
}

// toNorthStarWorkflowDTO copies one workflow with its times in UTC.
func toNorthStarWorkflowDTO(workflow monitormodels.NorthStarWorkflow) monitordtos.NorthStarWorkflowDTO {
	checkDTOs := []monitordtos.NorthStarCheckDTO{}
	for _, check := range workflow.Checks {
		checkDTOs = append(checkDTOs, monitordtos.NorthStarCheckDTO{Name: check.Name, Status: check.Status, Reason: check.Reason})
	}
	reasons := []string{}
	reasons = append(reasons, workflow.Reasons...)
	if len(checkDTOs) == 0 {
		checkDTOs = nil // omitted from JSON, as the spec's example shows
	}
	return monitordtos.NorthStarWorkflowDTO{
		Directory:  workflow.Directory,
		Name:       workflow.Name,
		Status:     workflow.Status,
		DeployedAt: formatNorthStarTime(workflow.DeployedAt),
		AgeDays:    workflow.AgeDays,
		EligibleAt: formatNorthStarTime(workflow.EligibleAt),
		Checks:     checkDTOs,
		Reasons:    reasons,
	}
}

// formatNorthStarTime prints a time as RFC 3339 in UTC, or "" when it is not set.
func formatNorthStarTime(moment *time.Time) string {
	if moment == nil {
		return ""
	}
	return moment.UTC().Format(time.RFC3339)
}
