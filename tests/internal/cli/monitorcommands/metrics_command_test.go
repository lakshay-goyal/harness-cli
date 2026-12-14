package monitorcommands_test

import (
	"bytes"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	monitorcommands "harness_cli/internal/cli/monitorcommands"

	"harness_cli/internal/apperrors/monitorerrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/monitordtos"
	"harness_cli/internal/mappers/monitormappers"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/requests"
)

// metricsCommandDefaultFolder is the folder the tests give the command as FORGE_PROJECT_DIR.
const metricsCommandDefaultFolder = "/work/default-project"

// metricsCommandExpectedText is the section 4.4 text output, byte for byte.
const metricsCommandExpectedText = `North star: verified-and-kept rate (kept after 14 days) · measured 2026-11-28T09:00:00Z
Rate: 50% (1 of 2 eligible)
Generated 4 · eligible 2 · kept 1 · too young 1 · not deployed 1

x-poster (/work/x-poster): kept
  deployed 2026-10-01T08:00:00Z, 58 days ago
lead-gen (/work/lead-gen): not kept
  deployed 2026-10-20T08:00:00Z, 39 days ago
  - still_running: the latest finished run run-0042 failed
  - outputs_accepted: gate simulation_accepted was rejected
fresh (/work/fresh): too young, eligible from 2026-12-10T08:00:00Z
draft (/work/draft): not deployed (no deployment)
`

// metricsCommandFakeService returns a fixed result and error, and records every request it gets.
type metricsCommandFakeService struct {
	result   *monitormodels.NorthStarResult
	err      error
	requests []requests.NorthStarRequest
}

// MeasureNorthStar records the request and returns the fixed answer.
func (service *metricsCommandFakeService) MeasureNorthStar(request requests.NorthStarRequest) (*monitormodels.NorthStarResult, error) {
	service.requests = append(service.requests, request)
	return service.result, service.err
}

// metricsCommandTime builds a UTC time.
func metricsCommandTime(year int, month time.Month, day int, hour int) *time.Time {
	value := time.Date(year, month, day, hour, 0, 0, 0, time.UTC)
	return &value
}

// metricsCommandExampleResult is the section 4.4 example measurement.
func metricsCommandExampleResult() *monitormodels.NorthStarResult {
	rate := 0.5
	return &monitormodels.NorthStarResult{
		MeasuredAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), KeepDays: 14,
		Generated: 4, Eligible: 2, Kept: 1, TooYoung: 1, NotDeployed: 1, Rate: &rate,
		Workflows: []monitormodels.NorthStarWorkflow{
			{Directory: "/work/x-poster", Name: "x-poster", Status: monitormodels.NorthStarStatusKept, DeployedAt: metricsCommandTime(2026, 10, 1, 8), AgeDays: 58,
				Checks:  []monitormodels.NorthStarCheck{{Name: monitormodels.NorthStarCheckVerified, Status: monitormodels.NorthStarCheckPass, Reason: "verdict pass"}},
				Reasons: []string{}},
			{Directory: "/work/lead-gen", Name: "lead-gen", Status: monitormodels.NorthStarStatusNotKept, DeployedAt: metricsCommandTime(2026, 10, 20, 8), AgeDays: 39,
				Reasons: []string{"still_running: the latest finished run run-0042 failed", "outputs_accepted: gate simulation_accepted was rejected"}},
			{Directory: "/work/fresh", Name: "fresh", Status: monitormodels.NorthStarStatusTooYoung, DeployedAt: metricsCommandTime(2026, 11, 26, 8), EligibleAt: metricsCommandTime(2026, 12, 10, 8),
				Reasons: []string{"deployed less than 14 days ago"}},
			{Directory: "/work/draft", Name: "draft", Status: monitormodels.NorthStarStatusNotDeployed, Reasons: []string{"no deployment"}},
		},
	}
}

// metricsCommandNoEligibleResult has no rate: nothing is old enough yet.
func metricsCommandNoEligibleResult() *monitormodels.NorthStarResult {
	return &monitormodels.NorthStarResult{
		MeasuredAt: time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC), KeepDays: 14, Generated: 1, TooYoung: 1,
		Workflows: []monitormodels.NorthStarWorkflow{
			{Directory: "/work/fresh", Name: "fresh", Status: monitormodels.NorthStarStatusTooYoung, DeployedAt: metricsCommandTime(2026, 11, 26, 8), EligibleAt: metricsCommandTime(2026, 12, 10, 8), Reasons: []string{"too young"}},
		},
	}
}

// T24 (R01, R16): the text report matches section 4.4, and the request carries the folders in order.
func TestMetricsNorthStarPrintsTextReport(t *testing.T) {
	service := &metricsCommandFakeService{result: metricsCommandExampleResult()}
	command := monitorcommands.NewMetricsCommand(service, metricsCommandDefaultFolder)

	result := clitest.RunCommand(t, command, "", "north-star", "/work/x-poster", "/work/lead-gen")

	if result.ExitCode != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %q)", result.ExitCode, result.Stderr)
	}
	if result.Stdout != metricsCommandExpectedText {
		t.Errorf("text output differs.\nexpected:\n%s\ngot:\n%s", metricsCommandExpectedText, result.Stdout)
	}
	if len(service.requests) != 1 || !reflect.DeepEqual(service.requests[0].ProjectDirectories, []string{"/work/x-poster", "/work/lead-gen"}) {
		t.Errorf("expected one request with both folders in order, got %+v", service.requests)
	}
	if service.requests[0].JSON {
		t.Error("expected JSON to be false without --json")
	}
}

// T24 (R16, E09): a folder with spaces and non-ASCII letters is printed as it is, without quotes.
func TestMetricsNorthStarPrintsFolderNamesWithSpacesAndLettersAsTheyAre(t *testing.T) {
	result := metricsCommandNoEligibleResult()
	result.Workflows[0].Directory = "/work/mes projets/café été"
	result.Workflows[0].Name = "café"
	service := &metricsCommandFakeService{result: result}

	run := clitest.RunCommand(t, monitorcommands.NewMetricsCommand(service, metricsCommandDefaultFolder), "", "north-star", "/work/mes projets/café été")

	if run.ExitCode != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %q)", run.ExitCode, run.Stderr)
	}
	if !strings.Contains(run.Stdout, "café (/work/mes projets/café été): too young") {
		t.Errorf("expected the folder printed as given, got:\n%s", run.Stdout)
	}
}

// T24 (section 4.4): "forge metrics" alone prints the help of its sub-commands and exits 0.
func TestMetricsWithoutSubcommandPrintsHelp(t *testing.T) {
	service := &metricsCommandFakeService{result: metricsCommandExampleResult()}

	run := clitest.RunCommand(t, monitorcommands.NewMetricsCommand(service, metricsCommandDefaultFolder), "")

	if run.ExitCode != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %q)", run.ExitCode, run.Stderr)
	}
	if !strings.Contains(run.Stdout, "north-star") {
		t.Errorf("expected the help to list north-star, got:\n%s", run.Stdout)
	}
	if len(service.requests) != 0 {
		t.Errorf("expected the service not to be called, got %d calls", len(service.requests))
	}
}

// T25 (R17): --json prints the DTO as indented JSON that decodes back to the same facts.
func TestMetricsNorthStarJsonPrintsTheDTO(t *testing.T) {
	service := &metricsCommandFakeService{result: metricsCommandExampleResult()}

	run := clitest.RunCommand(t, monitorcommands.NewMetricsCommand(service, metricsCommandDefaultFolder), "", "north-star", "--json", "/work/x-poster")

	if run.ExitCode != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %q)", run.ExitCode, run.Stderr)
	}
	var printed monitordtos.NorthStarDTO
	if err := json.Unmarshal([]byte(run.Stdout), &printed); err != nil {
		t.Fatalf("expected valid JSON, got %v:\n%s", err, run.Stdout)
	}
	expected := monitormappers.ToNorthStarDTO(metricsCommandExampleResult())
	if !reflect.DeepEqual(printed, expected) {
		t.Errorf("expected the printed DTO to equal the mapped result,\nwant %+v\ngot  %+v", expected, printed)
	}
	if !strings.Contains(run.Stdout, "\n  \"") {
		t.Errorf("expected indented JSON, got:\n%s", run.Stdout)
	}
	if !service.requests[0].JSON {
		t.Error("expected the request to carry JSON true")
	}
}

// T25 (R15, E29): with no eligible workflow --json prints "rate": null.
func TestMetricsNorthStarJsonWithNoEligibleWorkflowPrintsNullRate(t *testing.T) {
	service := &metricsCommandFakeService{result: metricsCommandNoEligibleResult()}

	run := clitest.RunCommand(t, monitorcommands.NewMetricsCommand(service, metricsCommandDefaultFolder), "", "north-star", "--json")

	if run.ExitCode != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %q)", run.ExitCode, run.Stderr)
	}
	if !strings.Contains(run.Stdout, `"rate": null`) {
		t.Errorf("expected \"rate\": null, got:\n%s", run.Stdout)
	}
	if !strings.Contains(run.Stdout, "no eligible workflows yet") {
		t.Errorf("expected the rate text, got:\n%s", run.Stdout)
	}
}

// T25 (E09): JSON escapes what JSON needs and keeps non-ASCII letters readable after decoding.
func TestMetricsNorthStarJsonKeepsFolderNamesWithQuotesAndLetters(t *testing.T) {
	result := metricsCommandNoEligibleResult()
	result.Workflows[0].Directory = "/work/café \"quoted\" été"
	service := &metricsCommandFakeService{result: result}

	run := clitest.RunCommand(t, monitorcommands.NewMetricsCommand(service, metricsCommandDefaultFolder), "", "north-star", "--json", "x")

	var printed monitordtos.NorthStarDTO
	if err := json.Unmarshal(bytes.TrimSpace([]byte(run.Stdout)), &printed); err != nil {
		t.Fatalf("expected valid JSON, got %v:\n%s", err, run.Stdout)
	}
	if printed.Workflows[0].Directory != "/work/café \"quoted\" été" {
		t.Errorf("expected the folder to survive, got %q", printed.Workflows[0].Directory)
	}
}

// T26 (R01, E01): with no argument the service sees the default folder; with arguments it sees only them.
func TestMetricsNorthStarUsesDefaultFolderWhenNoArgument(t *testing.T) {
	service := &metricsCommandFakeService{result: metricsCommandNoEligibleResult()}

	withoutArguments := clitest.RunCommand(t, monitorcommands.NewMetricsCommand(service, metricsCommandDefaultFolder), "", "north-star")
	withArguments := clitest.RunCommand(t, monitorcommands.NewMetricsCommand(service, metricsCommandDefaultFolder), "", "north-star", "a", "b")

	if withoutArguments.ExitCode != 0 || withArguments.ExitCode != 0 {
		t.Fatalf("expected exit 0 twice, got %d and %d", withoutArguments.ExitCode, withArguments.ExitCode)
	}
	if len(service.requests) != 2 {
		t.Fatalf("expected two service calls, got %d", len(service.requests))
	}
	if !reflect.DeepEqual(service.requests[0].ProjectDirectories, []string{metricsCommandDefaultFolder}) {
		t.Errorf("expected the default folder, got %v", service.requests[0].ProjectDirectories)
	}
	if !reflect.DeepEqual(service.requests[1].ProjectDirectories, []string{"a", "b"}) {
		t.Errorf("expected only the given folders, got %v", service.requests[1].ProjectDirectories)
	}
}

// T27 (R02, R03, R18, E02): typed errors give exit 2, 3 and 1; a blank folder never reaches the service.
func TestMetricsNorthStarMapsErrorsToExitCodes(t *testing.T) {
	testCases := []struct {
		name             string
		arguments        []string
		defaultFolder    string
		serviceError     error
		expectedExitCode int
		expectedCalls    int
	}{
		{name: "blank folder", arguments: []string{"north-star", " "}, defaultFolder: metricsCommandDefaultFolder, expectedExitCode: 2, expectedCalls: 0},
		{name: "duplicate folders", arguments: []string{"north-star", "a", "./a/"}, defaultFolder: metricsCommandDefaultFolder, expectedExitCode: 2, expectedCalls: 0},
		{name: "blank default folder", arguments: []string{"north-star"}, defaultFolder: "", expectedExitCode: 2, expectedCalls: 0},
		{name: "folder without a project", arguments: []string{"north-star", "/nope"}, defaultFolder: metricsCommandDefaultFolder, serviceError: monitorerrors.NewErrNorthStarProjectNotFound("/nope"), expectedExitCode: 3, expectedCalls: 1},
		{name: "storage failure", arguments: []string{"north-star", "/x"}, defaultFolder: metricsCommandDefaultFolder, serviceError: monitorerrors.NewErrReadingNorthStarProject("/x", monitorerrors.NewErrNorthStarReadOnly("p")), expectedExitCode: 1, expectedCalls: 1},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &metricsCommandFakeService{err: testCase.serviceError}

			run := clitest.RunCommand(t, monitorcommands.NewMetricsCommand(service, testCase.defaultFolder), "", testCase.arguments...)

			if run.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (stderr: %q)", testCase.expectedExitCode, run.ExitCode, run.Stderr)
			}
			if len(service.requests) != testCase.expectedCalls {
				t.Errorf("expected %d service calls, got %d", testCase.expectedCalls, len(service.requests))
			}
			if run.Stdout != "" {
				t.Errorf("expected no output on an error, got %q", run.Stdout)
			}
		})
	}
}

// T27 (R18): a rate of 0% is still a measurement: exit 0.
func TestMetricsNorthStarWithZeroPercentRateExitsZero(t *testing.T) {
	rate := 0.0
	result := metricsCommandNoEligibleResult()
	result.Rate = &rate
	result.Eligible = 2
	result.TooYoung = 0
	result.Generated = 2
	service := &metricsCommandFakeService{result: result}

	run := clitest.RunCommand(t, monitorcommands.NewMetricsCommand(service, metricsCommandDefaultFolder), "", "north-star", "a", "b")

	if run.ExitCode != 0 {
		t.Fatalf("expected exit 0, got %d (stderr: %q)", run.ExitCode, run.Stderr)
	}
	if !strings.Contains(run.Stdout, "Rate: 0% (0 of 2 eligible)") {
		t.Errorf("expected the 0%% rate line, got:\n%s", run.Stdout)
	}
}
