package monitormappers_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	monitormappers "harness_cli/internal/mappers/monitormappers"

	"harness_cli/internal/dtos/monitordtos"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
)

// monitorMapperReport is a report with one tripped check, one fixture and one note, checked at 10:00 in +01:00.
func monitorMapperReport() monitormodels.MonitorReport {
	return monitormodels.MonitorReport{
		SpecHash:         "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3",
		DeploymentStatus: deploymodels.DeploymentStatusLive,
		CheckedAt:        time.Date(2026, 11, 28, 10, 0, 0, 0, time.FixedZone("CET", 60*60)),
		RunsSinceDeploy:  20,
		Checks: []monitormodels.MonitorCheck{
			{Name: monitormodels.MonitorCheckSuccessRate, Status: monitormodels.MonitorStatusOK, Value: "0.95 (19/20)", Threshold: ">= 0.95", Message: "19 of 20 runs succeeded", Source: "default (D04)"},
			{Name: monitormodels.MonitorCheckAuth, Status: monitormodels.MonitorStatusTripped, Value: "unauthorized at 2026-11-28T13:00:00Z", Threshold: "a success after the last auth failure", Message: "credentials stopped working", Source: "run error codes"},
		},
		NewRegressionFixtures: []string{"regressions/run-20261128T130000-a1b2c3.json"},
		AlertsWritten:         2,
		Notes:                 []string{"5 more failed runs will be captured on the next check"},
	}
}

// T19 (R21, §4.6; finder EC59): every field is copied, CheckedAt is RFC 3339 UTC, Tripped is true only when a check
// tripped, and nil slices print as [] rather than null.
func TestToMonitorReportDTOMapsChecksAndTripped(t *testing.T) {
	t.Run("fields and tripped", func(t *testing.T) {
		reportDTO := monitormappers.ToMonitorReportDTO(monitorMapperReport())

		expected := monitordtos.MonitorReportDTO{
			SpecHash:         "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3",
			DeploymentStatus: "live",
			CheckedAt:        "2026-11-28T09:00:00Z",
			RunsSinceDeploy:  20,
			Checks: []monitordtos.MonitorCheckDTO{
				{Name: "success_rate", Status: "ok", Value: "0.95 (19/20)", Threshold: ">= 0.95", Message: "19 of 20 runs succeeded", Source: "default (D04)"},
				{Name: "auth", Status: "tripped", Value: "unauthorized at 2026-11-28T13:00:00Z", Threshold: "a success after the last auth failure", Message: "credentials stopped working", Source: "run error codes"},
			},
			NewRegressionFixtures: []string{"regressions/run-20261128T130000-a1b2c3.json"},
			AlertsWritten:         2,
			Notes:                 []string{"5 more failed runs will be captured on the next check"},
			Tripped:               true,
		}
		if !reflect.DeepEqual(reportDTO, expected) {
			t.Errorf("expected %+v, got %+v", expected, reportDTO)
		}
	})

	t.Run("warn and unknown are not tripped", func(t *testing.T) {
		report := monitorMapperReport()
		report.Checks[0].Status = monitormodels.MonitorStatusWarn
		report.Checks[1].Status = monitormodels.MonitorStatusUnknown

		reportDTO := monitormappers.ToMonitorReportDTO(report)

		if reportDTO.Tripped {
			t.Error("expected Tripped false when no check tripped")
		}
	})

	t.Run("nil slices print as empty lists", func(t *testing.T) {
		reportDTO := monitormappers.ToMonitorReportDTO(monitormodels.MonitorReport{CheckedAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)})

		data, err := json.Marshal(reportDTO)

		if err != nil {
			t.Fatalf("marshal: %v", err)
		}
		for _, expectedPart := range []string{`"checks":[]`, `"new_regression_fixtures":[]`, `"notes":[]`, `"tripped":false`} {
			if !strings.Contains(string(data), expectedPart) {
				t.Errorf("expected %s in %s", expectedPart, data)
			}
		}
	})
}
