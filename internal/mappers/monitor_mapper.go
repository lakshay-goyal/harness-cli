package mappers

import (
	"time"

	"harness_cli/internal/dtos"
	"harness_cli/internal/models"
)

// ToMonitorReportDTO shows a monitor report. CheckedAt is RFC 3339 UTC, nil lists become empty lists, and
// Tripped is true when any check tripped.
func ToMonitorReportDTO(report models.MonitorReport) dtos.MonitorReportDTO {
	checkDTOs := []dtos.MonitorCheckDTO{}
	tripped := false
	for _, check := range report.Checks {
		checkDTOs = append(checkDTOs, toMonitorCheckDTO(check))
		if check.Status == models.MonitorStatusTripped {
			tripped = true
		}
	}
	return dtos.MonitorReportDTO{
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
func toMonitorCheckDTO(check models.MonitorCheck) dtos.MonitorCheckDTO {
	return dtos.MonitorCheckDTO{
		Name:      check.Name,
		Status:    check.Status,
		Value:     check.Value,
		Threshold: check.Threshold,
		Message:   check.Message,
		Source:    check.Source,
	}
}
