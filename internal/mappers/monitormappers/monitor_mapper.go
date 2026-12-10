package monitormappers

import (
	"time"

	"harness_cli/internal/dtos/monitordtos"
	"harness_cli/internal/models/monitormodels"
)

// ToMonitorReportDTO shows a monitor report. CheckedAt is RFC 3339 UTC, nil lists become empty lists, and
// Tripped is true when any check tripped.
func ToMonitorReportDTO(report monitormodels.MonitorReport) monitordtos.MonitorReportDTO {
	checkDTOs := []monitordtos.MonitorCheckDTO{}
	tripped := false
	for _, check := range report.Checks {
		checkDTOs = append(checkDTOs, toMonitorCheckDTO(check))
		if check.Status == monitormodels.MonitorStatusTripped {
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
func toMonitorCheckDTO(check monitormodels.MonitorCheck) monitordtos.MonitorCheckDTO {
	return monitordtos.MonitorCheckDTO{
		Name:      check.Name,
		Status:    check.Status,
		Value:     check.Value,
		Threshold: check.Threshold,
		Message:   check.Message,
		Source:    check.Source,
	}
}
