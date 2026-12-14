package monitorcommands_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	monitorcommands "harness_cli/internal/cli/monitorcommands"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/monitordtos"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/monitormodels"
)

// monitorCommandExpectedText is the §4.6 text output, byte for byte.
const monitorCommandExpectedText = `monitors for spec 9f2c41aa07be (live, 20 runs since deploy)
  success_rate  ok       0.95 (19/20)                        >= 0.95
  latency       ok       p95 41s                             <= 4m0s
  llm_cost      warn     $12.40 of $15.00 (projected $16.10)  <= $15.00
  judge_drift   ok       0.90 vs baseline 0.92               drop <= 0.10
  auth          tripped  unauthorized at 2026-11-28T13:00:00Z  a success after the last auth failure
regression fixtures captured:
  regressions/run-20261128T130000-a1b2c3.json
alerts written: 2
`

// monitorCommandFakeService is a MonitorService that returns a fixed report and error and records its calls.
type monitorCommandFakeService struct {
	report   monitormodels.MonitorReport
	err      error
	calls    int
	contexts []context.Context
}

// CheckMonitors records the call and returns the fixed answer.
func (service *monitorCommandFakeService) CheckMonitors(ctx context.Context) (monitormodels.MonitorReport, error) {
	service.calls++
	service.contexts = append(service.contexts, ctx)
	return service.report, service.err
}

// monitorCommandReport is the §4.6 example report.
func monitorCommandReport() monitormodels.MonitorReport {
	return monitormodels.MonitorReport{
		SpecHash:         "9f2c41aa07be5d3e1c0b8a7f6e5d4c3b2a1908f7e6d5c4b3a29180f7e6d5c4b3",
		DeploymentStatus: deploymodels.DeploymentStatusLive,
		CheckedAt:        time.Date(2026, 11, 28, 13, 5, 0, 0, time.UTC),
		RunsSinceDeploy:  20,
		Checks: []monitormodels.MonitorCheck{
			{Name: monitormodels.MonitorCheckSuccessRate, Status: monitormodels.MonitorStatusOK, Value: "0.95 (19/20)", Threshold: ">= 0.95", Message: "19 of 20 runs succeeded", Source: "default (D04)"},
			{Name: monitormodels.MonitorCheckLatency, Status: monitormodels.MonitorStatusOK, Value: "p95 41s", Threshold: "<= 4m0s", Message: "p95 below the limit", Source: "deploy run timeout"},
			{Name: monitormodels.MonitorCheckLLMCost, Status: monitormodels.MonitorStatusWarn, Value: "$12.40 of $15.00 (projected $16.10)", Threshold: "<= $15.00", Message: "projected above the budget", Source: "intent.budget.llm_usd_per_month"},
			{Name: monitormodels.MonitorCheckJudgeDrift, Status: monitormodels.MonitorStatusOK, Value: "0.90 vs baseline 0.92", Threshold: "drop <= 0.10", Message: "drop 0.02", Source: "verify report 2026-11-27T10:00:00Z"},
			{Name: monitormodels.MonitorCheckAuth, Status: monitormodels.MonitorStatusTripped, Value: "unauthorized at 2026-11-28T13:00:00Z", Threshold: "a success after the last auth failure", Message: "credentials stopped working", Source: "run error codes"},
		},
		NewRegressionFixtures: []string{"regressions/run-20261128T130000-a1b2c3.json"},
		AlertsWritten:         2,
		Notes:                 []string{},
	}
}

// T20 (R21, §4.6; finder EC57, EC58, EC60): forge monitor prints the §4.6 text or indented JSON whenever a report came
// back, then returns the service's error (a trip is exit 6 after the output); a load error prints nothing; arguments
// and unknown flags never reach the service.
func TestMonitorCommandPrintsReportAndReturnsTrippedError(t *testing.T) {
	t.Run("text, tripped", func(t *testing.T) {
		monitorService := &monitorCommandFakeService{report: monitorCommandReport(), err: monitorerrors.NewErrMonitorTripped([]string{monitormodels.MonitorCheckAuth})}

		result := clitest.RunCommand(t, monitorcommands.NewMonitorCommand(monitorService), "")

		if result.Stdout != monitorCommandExpectedText {
			t.Errorf("expected the §4.6 text:\n%s\ngot:\n%s", monitorCommandExpectedText, result.Stdout)
		}
		if result.ExitCode != sharederrors.ExitCodeCheckFailed || result.Stderr != "Error: monitor tripped: auth\n" {
			t.Errorf("expected exit 6 with the trip error, got %d and %q", result.ExitCode, result.Stderr)
		}
		if monitorService.calls != 1 || monitorService.contexts[0] == nil {
			t.Errorf("expected one call with the command context, got %d", monitorService.calls)
		}
	})

	t.Run("text, nothing tripped", func(t *testing.T) {
		report := monitorCommandReport()
		report.Checks[4].Status = monitormodels.MonitorStatusOK
		monitorService := &monitorCommandFakeService{report: report}

		result := clitest.RunCommand(t, monitorcommands.NewMonitorCommand(monitorService), "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || !strings.HasPrefix(result.Stdout, "monitors for spec 9f2c41aa07be (live, 20 runs since deploy)\n") {
			t.Errorf("expected exit 0 and the report, got %d and %q", result.ExitCode, result.Stdout)
		}
	})

	t.Run("an unknown check shows its message in the value column", func(t *testing.T) {
		report := monitorCommandReport()
		report.Checks[0] = monitormodels.MonitorCheck{Name: monitormodels.MonitorCheckSuccessRate, Status: monitormodels.MonitorStatusUnknown, Threshold: ">= 0.95", Message: "only 3 finished runs (need 5)", Source: "default (D04)"}
		monitorService := &monitorCommandFakeService{report: report}

		result := clitest.RunCommand(t, monitorcommands.NewMonitorCommand(monitorService), "")

		lines := strings.Split(result.Stdout, "\n")
		if len(lines) < 2 || !strings.HasPrefix(lines[1], "  success_rate  unknown  only 3 finished runs (need 5)") {
			t.Errorf("expected the unknown line to show its message, got %q", result.Stdout)
		}
	})

	jsonCases := []struct {
		name             string
		err              error
		expectedExitCode int
	}{
		{name: "json", expectedExitCode: sharederrors.ExitCodeSuccess},
		{name: "json, tripped", err: monitorerrors.NewErrMonitorTripped([]string{monitormodels.MonitorCheckAuth}), expectedExitCode: sharederrors.ExitCodeCheckFailed},
	}
	for _, testCase := range jsonCases {
		t.Run(testCase.name, func(t *testing.T) {
			monitorService := &monitorCommandFakeService{report: monitorCommandReport(), err: testCase.err}

			result := clitest.RunCommand(t, monitorcommands.NewMonitorCommand(monitorService), "", "--json")

			var reportDTO monitordtos.MonitorReportDTO
			if err := json.Unmarshal([]byte(result.Stdout), &reportDTO); err != nil {
				t.Fatalf("expected the DTO as JSON, got %v in %q", err, result.Stdout)
			}
			if !strings.Contains(result.Stdout, "\n  \"spec_hash\": ") {
				t.Errorf("expected indented JSON, got %q", result.Stdout)
			}
			if reportDTO.CheckedAt != "2026-11-28T13:05:00Z" || len(reportDTO.Checks) != 5 || !reportDTO.Tripped || reportDTO.AlertsWritten != 2 {
				t.Errorf("expected the mapped DTO, got %+v", reportDTO)
			}
			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, result.ExitCode)
			}
		})
	}

	t.Run("nothing deployed", func(t *testing.T) {
		monitorService := &monitorCommandFakeService{err: monitorerrors.NewErrNothingDeployed("")}

		result := clitest.RunCommand(t, monitorcommands.NewMonitorCommand(monitorService), "")

		if result.Stdout != "" || result.ExitCode != sharederrors.ExitCodeNotFound {
			t.Errorf("expected no output and exit 3, got %q and %d", result.Stdout, result.ExitCode)
		}
		if result.Stderr != "Error: nothing is deployed (run forge deploy first)\n" {
			t.Errorf("expected the §4.5 message once, got %q", result.Stderr)
		}
	})

	argumentCases := []struct {
		name             string
		arguments        []string
		expectedExitCode int
	}{
		{name: "extra argument", arguments: []string{"extra"}, expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "unknown flag", arguments: []string{"--watch"}},
	}
	for _, testCase := range argumentCases {
		t.Run(testCase.name, func(t *testing.T) {
			monitorService := &monitorCommandFakeService{report: monitorCommandReport()}

			result := clitest.RunCommand(t, monitorcommands.NewMonitorCommand(monitorService), "", testCase.arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess || result.Stdout != "" || monitorService.calls != 0 {
				t.Errorf("expected a failure with no output and no call, got exit %d, %q, %d calls", result.ExitCode, result.Stdout, monitorService.calls)
			}
			if testCase.expectedExitCode != 0 && result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, result.ExitCode)
			}
		})
	}
}
