package monitormappers

import (
	"time"

	"harness_cli/internal/dtos/monitordtos"
	"harness_cli/internal/models"
)

// ToMonitorReportDTO shows a monitor report. CheckedAt is RFC 3339 UTC, nil lists become empty lists, and
// Tripped is true when any check tripped.
func ToMonitorReportDTO(report models.MonitorReport) monitordtos.MonitorReportDTO {
	checkDTOs := []monitordtos.MonitorCheckDTO{}
	tripped := false
	for _, check := range report.Checks {
		checkDTOs = append(checkDTOs, toMonitorCheckDTO(check))
		if check.Status == models.MonitorStatusTripped {
			tripped = true
		}
	}
	return monitordtos.MonitorReportDTO{
		SpecHash:              report.SpecHash,
		DeploymentStatus:      report.DeploymentStatus,
		CheckedAt:             report.CheckedAt.UTC().Format(time.RFC3339),
		RunsSinceDeploy:       report.RunsSinceDeploy,
		Checks:                checkDTOs,
		NewRegressionFixtures: append([]string{}, report.NewRegressionFixtures...),
		AlertsWritten:         report.AlertsWritten,
		Notes:                 append([]string{}, report.Notes...),
		Tripped:               tripped,
	}
}

// toMonitorCheckDTO copies one check.
func toMonitorCheckDTO(check models.MonitorCheck) monitordtos.MonitorCheckDTO {
	return monitordtos.MonitorCheckDTO{
		Name:      check.Name,
		Status:    check.Status,
		Value:     check.Value,
		Threshold: check.Threshold,
		Message:   check.Message,
		Source:    check.Source,
	}
}
