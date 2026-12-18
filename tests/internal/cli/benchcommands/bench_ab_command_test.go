package benchcommands_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	benchcommands "harness_cli/internal/cli/benchcommands"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/benchdtos"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/requests"
)

// benchABCommandRunID is the run id of the A/B command fixtures.
const benchABCommandRunID = "run-20261128T090000-a1b2c3"

// benchABCommandResultPath is the result path of the A/B command fixtures.
const benchABCommandResultPath = ".forge-bench/ab/run-20261128T090000-a1b2c3/ab_result.json"

// benchABCommandFakeService is a BenchABService that returns a fixed result and error and remembers the requests.
type benchABCommandFakeService struct {
	result   *benchmodels.ABResult
	err      error
	requests []requests.BenchABRequest
}

// RunAB remembers the request and returns the fixed answer.
func (service *benchABCommandFakeService) RunAB(ctx context.Context, request requests.BenchABRequest) (*benchmodels.ABResult, error) {
	service.requests = append(service.requests, request)
	return service.result, service.err
}

// benchABCommandComparison is one available metric comparison.
func benchABCommandComparison(name string, direction string, baselineValue float64, candidateValue float64, status string) benchmodels.ABMetricComparison {
	return benchmodels.ABMetricComparison{
		Name: name, Direction: direction, BaselineAvailable: true, BaselineValue: baselineValue,
		CandidateAvailable: true, CandidateValue: candidateValue, Status: status,
	}
}

// benchABCommandShipResult is the §4.7 ship example: two pairs and two compared metrics.
func benchABCommandShipResult() *benchmodels.ABResult {
	return &benchmodels.ABResult{
		SchemaVersion: benchmodels.CurrentABResultSchemaVersion, RunID: benchABCommandRunID, ResultPath: benchABCommandResultPath,
		Baseline:        benchmodels.ABArm{BinaryPath: "/opt/forge-0.9.0/forge", Version: "forge 0.9.0"},
		Candidate:       benchmodels.ABArm{BinaryPath: "/work/bin/forge", Version: "forge 0.10.0-dev"},
		OutputDirectory: ".forge-bench", TaskTimeoutSeconds: 1800, Workers: 1, BaselineFirstCount: 1, CandidateFirstCount: 1,
		Pairs: []benchmodels.ABPair{
			{Index: 0, TaskID: "email-outreach", FirstArm: benchmodels.ABArmBaseline,
				Baseline: benchmodels.ABArmRun{Order: 1, Status: "completed"}, Candidate: benchmodels.ABArmRun{Order: 2, Status: "completed"}},
			{Index: 1, TaskID: "job-search", FirstArm: benchmodels.ABArmCandidate,
				Baseline: benchmodels.ABArmRun{Order: 2, Status: "completed"}, Candidate: benchmodels.ABArmRun{Order: 1, Status: "completed"}},
		},
		Verdict: benchmodels.ABVerdictShip,
		Reasons: []string{},
		Headline: &benchmodels.ABHeadline{Comparisons: []benchmodels.ABMetricComparison{
			benchABCommandComparison("false_pass_rate", benchmodels.MetricDirectionLowerIsBetter, 0, 0, benchmodels.ABComparisonUnchanged),
			benchABCommandComparison("verified_rate", benchmodels.MetricDirectionHigherIsBetter, 0.5, 1, benchmodels.ABComparisonImproved),
		}},
	}
}

// benchABCommandMustNotShipResult is the ship example with verified_rate regressed.
func benchABCommandMustNotShipResult() *benchmodels.ABResult {
	result := benchABCommandShipResult()
	result.Verdict = benchmodels.ABVerdictMustNotShip
	result.Reasons = []string{"verified_rate regressed: 0.5000 -> 0.0000"}
	result.Headline.Comparisons[1] = benchABCommandComparison("verified_rate", benchmodels.MetricDirectionHigherIsBetter, 0.5, 0, benchmodels.ABComparisonRegressed)
	result.Headline.Comparisons[1].Reason = result.Reasons[0]
	return result
}

// benchABCommandExpectedShipSummary is the §4.7 text summary of the ship example.
const benchABCommandExpectedShipSummary = `A/B run run-20261128T090000-a1b2c3: 2 pairs (baseline first in 1, candidate first in 1)
baseline:  /opt/forge-0.9.0/forge (forge 0.9.0)
candidate: /work/bin/forge (forge 0.10.0-dev)
pair  task            first      baseline     candidate
0     email-outreach  baseline   completed    completed
1     job-search      candidate  completed    completed
metric                     baseline  candidate  status
false_pass_rate            0.0000    0.0000     unchanged
verified_rate              0.5000    1.0000     improved
Verdict: ship
Result: .forge-bench/ab/run-20261128T090000-a1b2c3/ab_result.json
`

// T26 (R19, §4.7, D01, N54): a ship run prints the §4.7 summary and exits 0; the flags and their defaults
// reach the request; an unavailable value prints n/a.
func TestBenchABCommandPrintsSummaryAndExitsZeroOnShip(t *testing.T) {
	t.Run("prints the example summary with default flags", func(t *testing.T) {
		fakeService := &benchABCommandFakeService{result: benchABCommandShipResult()}

		result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", "--baseline", "/opt/forge-0.9.0/forge", "--candidate", "/work/bin/forge")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
			t.Fatalf("expected exit 0 and no error output, got %d and %q", result.ExitCode, result.Stderr)
		}
		if result.Stdout != benchABCommandExpectedShipSummary {
			t.Errorf("expected:\n%s\ngot:\n%s", benchABCommandExpectedShipSummary, result.Stdout)
		}
		expectedRequest := requests.BenchABRequest{
			BaselineBinary: "/opt/forge-0.9.0/forge", CandidateBinary: "/work/bin/forge",
			OutputDirectory: ".forge-bench", TaskTimeout: 30 * time.Minute, Workers: 1, Repetitions: 1,
		}
		if len(fakeService.requests) != 1 || fakeService.requests[0] != expectedRequest {
			t.Errorf("expected one request %+v, got %+v", expectedRequest, fakeService.requests)
		}
	})
	t.Run("every flag reaches the request", func(t *testing.T) {
		fakeService := &benchABCommandFakeService{result: benchABCommandShipResult()}

		result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "",
			"--baseline", "forge", "--candidate", "./bin/forge", "--tasks", "my tasks", "--filter", "email,job_search",
			"--out", "bench out", "--task-timeout", "10m", "--workers", "3", "--repetitions", "3", "--models", "a,b", "--max-cost", "2.5")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected exit 0, got %d (%s)", result.ExitCode, result.Stderr)
		}
		maxCost := 2.5
		expectedRequest := requests.BenchABRequest{
			BaselineBinary: "forge", CandidateBinary: "./bin/forge", TaskDirectory: "my tasks", Filter: "email,job_search",
			OutputDirectory: "bench out", TaskTimeout: 10 * time.Minute, Workers: 3,
			Repetitions: 3, Models: "a,b", MaxCostUSD: &maxCost,
		}
		if len(fakeService.requests) != 1 || !reflect.DeepEqual(fakeService.requests[0], expectedRequest) {
			t.Errorf("expected one request %+v, got %+v", expectedRequest, fakeService.requests)
		}
	})
	t.Run("an unavailable value prints n/a", func(t *testing.T) {
		shipResult := benchABCommandShipResult()
		shipResult.Headline.Comparisons[0].BaselineAvailable = false
		shipResult.Headline.Comparisons[0].CandidateAvailable = false
		shipResult.Headline.Comparisons[0].Status = benchmodels.ABComparisonNotCompared
		fakeService := &benchABCommandFakeService{result: shipResult}

		result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", "--baseline", "a", "--candidate", "b")

		falsePassLine := ""
		for _, line := range strings.Split(result.Stdout, "\n") {
			if strings.HasPrefix(line, "false_pass_rate ") {
				falsePassLine = line
			}
		}
		if strings.Count(falsePassLine, "n/a") != 2 || !strings.Contains(falsePassLine, "not_compared") {
			t.Errorf("expected the false_pass_rate line to show n/a twice and not_compared, got %q in:\n%s", falsePassLine, result.Stdout)
		}
	})
}

// T27 (R19, D06, N55): must_not_ship prints the summary with its reasons, then one Error: line, exit 6;
// no_headline prints no metric table.
func TestBenchABCommandPrintsSummaryThenErrorOnMustNotShip(t *testing.T) {
	t.Run("must not ship", func(t *testing.T) {
		fakeService := &benchABCommandFakeService{
			result: benchABCommandMustNotShipResult(),
			err:    bencherrors.NewErrCandidateMustNotShip(benchABCommandRunID, benchABCommandResultPath, []string{"verified_rate"}),
		}

		result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", "--baseline", "a", "--candidate", "b")

		if result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", result.ExitCode)
		}
		expectedEnd := "verified_rate              0.5000    0.0000     regressed\n" +
			"Verdict: must_not_ship\nReasons:\n- verified_rate regressed: 0.5000 -> 0.0000\n" +
			"Result: " + benchABCommandResultPath + "\n"
		if !strings.HasSuffix(result.Stdout, expectedEnd) {
			t.Errorf("expected the summary to end with:\n%s\ngot:\n%s", expectedEnd, result.Stdout)
		}
		if strings.Count(result.Stderr, "Error:") != 1 || !strings.Contains(result.Stderr, "candidate must not ship: 1 metric regressed (verified_rate)") {
			t.Errorf("expected one Error: line for must-not-ship, got %q", result.Stderr)
		}
	})
	t.Run("no headline", func(t *testing.T) {
		blockedResult := benchABCommandShipResult()
		blockedResult.Verdict = benchmodels.ABVerdictNoHeadline
		blockedResult.Headline = nil
		blockedResult.Pairs[1].Candidate = benchmodels.ABArmRun{Order: 1, Status: "error_infra", InfraReason: "dependency_unavailable"}
		blockedResult.Reasons = []string{"pair 1 (job-search) blocked: candidate error_infra: dependency_unavailable"}
		fakeService := &benchABCommandFakeService{
			result: blockedResult,
			err:    bencherrors.NewErrABNoHeadline(benchABCommandRunID, benchABCommandResultPath, []string{"job-search"}),
		}

		result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", "--baseline", "a", "--candidate", "b")

		if result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", result.ExitCode)
		}
		if strings.Contains(result.Stdout, "metric ") {
			t.Errorf("expected no metric table without a headline, got:\n%s", result.Stdout)
		}
		if !strings.Contains(result.Stdout, "1     job-search      candidate  completed    error_infra\n") {
			t.Errorf("expected the blocked pair row, got:\n%s", result.Stdout)
		}
		if !strings.Contains(result.Stdout, "Verdict: no_headline\nReasons:\n- pair 1 (job-search) blocked: candidate error_infra: dependency_unavailable\n") {
			t.Errorf("expected the verdict and the blocked-pair reason, got:\n%s", result.Stdout)
		}
		if strings.Count(result.Stderr, "Error:") != 1 || !strings.Contains(result.Stderr, "no headline: 1 pair blocked") {
			t.Errorf("expected one Error: line for no headline, got %q", result.Stderr)
		}
	})
}

// T28 (R20, E27, N52): --json prints the ABResultDTO as indented JSON instead of the text, with the same exit
// code; nil pairs and reasons print as [] and a missing headline as null.
func TestBenchABCommandWithJSONPrintsDTO(t *testing.T) {
	t.Run("must not ship as JSON (E27)", func(t *testing.T) {
		fakeService := &benchABCommandFakeService{
			result: benchABCommandMustNotShipResult(),
			err:    bencherrors.NewErrCandidateMustNotShip(benchABCommandRunID, benchABCommandResultPath, []string{"verified_rate"}),
		}

		result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", "--baseline", "a", "--candidate", "b", "--json")

		if result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", result.ExitCode)
		}
		var resultDTO benchdtos.ABResultDTO
		if err := json.Unmarshal([]byte(result.Stdout), &resultDTO); err != nil {
			t.Fatalf("expected stdout to be the JSON DTO, got %v:\n%s", err, result.Stdout)
		}
		if resultDTO.Verdict != benchmodels.ABVerdictMustNotShip || resultDTO.RunID != benchABCommandRunID || len(resultDTO.Pairs) != 2 {
			t.Errorf("expected the must-not-ship DTO, got %+v", resultDTO)
		}
		if !strings.Contains(result.Stdout, "\n  \"schema_version\": 1,") {
			t.Errorf("expected indented JSON, got:\n%s", result.Stdout)
		}
		if strings.Contains(result.Stdout, "Verdict:") {
			t.Errorf("expected no text summary with --json, got:\n%s", result.Stdout)
		}
		if strings.Count(result.Stderr, "Error:") != 1 || !strings.Contains(result.Stderr, "candidate must not ship") {
			t.Errorf("expected one Error: line, got %q", result.Stderr)
		}
	})
	t.Run("empty lists and a null headline", func(t *testing.T) {
		cancelledResult := benchABCommandShipResult()
		cancelledResult.Pairs = nil
		cancelledResult.Reasons = nil
		cancelledResult.Headline = nil
		cancelledResult.Verdict = benchmodels.ABVerdictCancelled
		fakeService := &benchABCommandFakeService{result: cancelledResult, err: bencherrors.NewErrBenchABCancelled(benchABCommandRunID, benchABCommandResultPath)}

		result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", "--baseline", "a", "--candidate", "b", "--json")

		if result.ExitCode != sharederrors.ExitCodeCancelled {
			t.Errorf("expected exit 10, got %d", result.ExitCode)
		}
		for _, expectedText := range []string{`"pairs": []`, `"reasons": []`, `"headline": null`} {
			if !strings.Contains(result.Stdout, expectedText) {
				t.Errorf("expected %s in:\n%s", expectedText, result.Stdout)
			}
		}
	})
}

// T29 (R01, E01, E02, N01): a missing, blank or bad flag value is refused with exit 2 before the service runs.
func TestBenchABCommandWithoutBaselineReturnsInvalidInput(t *testing.T) {
	testCases := []struct {
		name          string
		arguments     []string
		expectedError string
	}{
		{"baseline missing (E01)", []string{"--candidate", "b"}, "baseline: is required"},
		{"baseline only spaces", []string{"--baseline", "   ", "--candidate", "b"}, "baseline: is required"},
		{"candidate missing", []string{"--baseline", "a"}, "candidate: is required"},
		{"workers zero (E02)", []string{"--baseline", "a", "--candidate", "b", "--workers", "0"}, "workers: must be between 1 and 8"},
		{"workers nine (E02)", []string{"--baseline", "a", "--candidate", "b", "--workers", "9"}, "workers: must be between 1 and 8"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fakeService := &benchABCommandFakeService{result: benchABCommandShipResult()}

			result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d (%s)", result.ExitCode, result.Stderr)
			}
			if strings.Count(result.Stderr, "Error:") != 1 || !strings.Contains(result.Stderr, testCase.expectedError) {
				t.Errorf("expected one Error: line with %q, got %q", testCase.expectedError, result.Stderr)
			}
			if len(fakeService.requests) != 0 || result.Stdout != "" {
				t.Errorf("expected the service not to run and nothing printed, got %d calls and %q", len(fakeService.requests), result.Stdout)
			}
		})
	}
}

// T37 (R19, N53): a service error with no result prints nothing on stdout and the error once.
func TestBenchABCommandWithErrorAndNoResultPrintsOnlyTheError(t *testing.T) {
	fakeService := &benchABCommandFakeService{
		err: bencherrors.NewErrBenchArmUnavailable(benchmodels.ABArmCandidate, "/work/bin/forge", "version exited 2", nil),
	}

	result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", "--baseline", "a", "--candidate", "/work/bin/forge")

	if result.ExitCode != sharederrors.ExitCodeDependencyUnavailable {
		t.Errorf("expected exit 9, got %d", result.ExitCode)
	}
	if result.Stdout != "" {
		t.Errorf("expected nothing on stdout, got %q", result.Stdout)
	}
	if strings.Count(result.Stderr, "Error:") != 1 || !strings.Contains(result.Stderr, `candidate binary "/work/bin/forge" cannot run: version exited 2`) {
		t.Errorf("expected one Error: line naming the candidate, got %q", result.Stderr)
	}
}

// T38 (R01, §4.7, N05, N07): a non-integer --workers or a positional argument is bad input (exit 2), and the
// service does not run.
func TestBenchABCommandWithBadWorkersValueOrArgumentsExitsInvalidInput(t *testing.T) {
	testCases := []struct {
		name      string
		arguments []string
	}{
		{"workers is not a number", []string{"--baseline", "a", "--candidate", "b", "--workers", "many"}},
		{"bad task timeout", []string{"--baseline", "a", "--candidate", "b", "--task-timeout", "soon"}},
		{"a positional argument", []string{"--baseline", "a", "--candidate", "b", "extra"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fakeService := &benchABCommandFakeService{result: benchABCommandShipResult()}

			result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d (%s)", result.ExitCode, result.Stderr)
			}
			if strings.Count(result.Stderr, "Error:") != 1 {
				t.Errorf("expected one Error: line, got %q", result.Stderr)
			}
			if len(fakeService.requests) != 0 {
				t.Errorf("expected the service not to run, got %d calls", len(fakeService.requests))
			}
		})
	}
}

// ablationBenchABCommandReason is the reason an l1-only A/B run puts first (S75 R29).
const ablationBenchABCommandReason = `candidate ran with ablation "l1-only"; an ablated candidate is never shipped`

// ablationBenchABCommandResult is the ship example run with --ablation l1-only, as S75 R29 labels it.
func ablationBenchABCommandResult() *benchmodels.ABResult {
	result := benchABCommandShipResult()
	result.Ablation = benchmodels.AblationL1Only
	result.Verdict = benchmodels.ABVerdictAblated
	result.Reasons = []string{ablationBenchABCommandReason}
	return result
}

// T39 (S75 R32, R33, D12, E02, E03, E17): --ablation fills BenchABRequest.Ablation; an ablated result prints the
// "ablation:" line after "candidate:", "Verdict: ablated" and the ablation reason first, then the error once with
// exit 6; --json carries "ablation" and "verdict": "ablated"; an unknown value is exit 2 with no service call.
func TestBenchABCommandPrintsAblatedResult(t *testing.T) {
	ablatedError := bencherrors.NewErrAblatedCandidateNotShippable(benchABCommandRunID, benchABCommandResultPath, benchmodels.AblationL1Only, nil)

	t.Run("text summary", func(t *testing.T) {
		fakeService := &benchABCommandFakeService{result: ablationBenchABCommandResult(), err: ablatedError}

		result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", "--baseline", "/work/bin/forge", "--candidate", "/work/bin/forge", "--ablation", "l1-only")

		if result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", result.ExitCode)
		}
		expectedRequest := requests.BenchABRequest{
			BaselineBinary: "/work/bin/forge", CandidateBinary: "/work/bin/forge",
			OutputDirectory: ".forge-bench", TaskTimeout: 30 * time.Minute, Workers: 1, Ablation: "l1-only", Repetitions: 1,
		}
		if len(fakeService.requests) != 1 || fakeService.requests[0] != expectedRequest {
			t.Errorf("expected one request %+v, got %+v", expectedRequest, fakeService.requests)
		}
		expectedSummary := strings.Replace(benchABCommandExpectedShipSummary,
			"candidate: /work/bin/forge (forge 0.10.0-dev)\n",
			"candidate: /work/bin/forge (forge 0.10.0-dev)\nablation:  l1-only (candidate arm only)\n", 1)
		expectedSummary = strings.Replace(expectedSummary, "Verdict: ship\n",
			"Verdict: ablated\nReasons:\n- "+ablationBenchABCommandReason+"\n", 1)
		if result.Stdout != expectedSummary {
			t.Errorf("expected:\n%s\ngot:\n%s", expectedSummary, result.Stdout)
		}
		if strings.Count(result.Stderr, "Error:") != 1 || !strings.Contains(result.Stderr, `candidate ran with ablation "l1-only" and is never shipped`) {
			t.Errorf("expected one Error: line for the ablated candidate, got %q", result.Stderr)
		}
	})

	t.Run("json output (E17)", func(t *testing.T) {
		fakeService := &benchABCommandFakeService{result: ablationBenchABCommandResult(), err: ablatedError}

		result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", "--baseline", "a", "--candidate", "b", "--ablation", "l1-only", "--json")

		if result.ExitCode != sharederrors.ExitCodeCheckFailed {
			t.Errorf("expected exit 6, got %d", result.ExitCode)
		}
		var printed benchdtos.ABResultDTO
		if err := json.Unmarshal([]byte(result.Stdout), &printed); err != nil {
			t.Fatalf("expected the DTO as JSON on stdout, got %v:\n%s", err, result.Stdout)
		}
		if printed.Ablation != "l1-only" || printed.Verdict != "ablated" || len(printed.Reasons) != 1 || printed.Reasons[0] != ablationBenchABCommandReason {
			t.Errorf("expected ablation, verdict ablated and the reason, got %+v", printed)
		}
		if !strings.Contains(result.Stdout, `"ablation": "l1-only"`) || !strings.Contains(result.Stdout, `"verdict": "ablated"`) {
			t.Errorf("expected the ablation and verdict keys in:\n%s", result.Stdout)
		}
	})

	t.Run("a result without an ablation prints no ablation line (E03)", func(t *testing.T) {
		fakeService := &benchABCommandFakeService{result: benchABCommandShipResult()}

		result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", "--baseline", "a", "--candidate", "b", "--ablation", "")

		if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stdout != benchABCommandExpectedShipSummary {
			t.Errorf("expected the S70 summary unchanged, got exit %d:\n%s", result.ExitCode, result.Stdout)
		}
		if len(fakeService.requests) != 1 || fakeService.requests[0].Ablation != "" {
			t.Errorf("expected a blank ablation in the request, got %+v", fakeService.requests)
		}
	})

	refusedCases := []struct {
		name      string
		arguments []string
	}{
		{name: "unknown name (E02)", arguments: []string{"--baseline", "a", "--candidate", "b", "--ablation", "bogus"}},
		{name: "capitalised name", arguments: []string{"--baseline", "a", "--candidate", "b", "--ablation", "L1-Only"}},
		{name: "missing value (finder E04)", arguments: []string{"--baseline", "a", "--candidate", "b", "--ablation"}},
	}
	for _, testCase := range refusedCases {
		t.Run(testCase.name, func(t *testing.T) {
			fakeService := &benchABCommandFakeService{result: benchABCommandShipResult()}

			result := clitest.RunCommand(t, benchcommands.NewBenchABCommand(fakeService), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d (%s)", result.ExitCode, result.Stderr)
			}
			if strings.Count(result.Stderr, "Error:") != 1 || len(fakeService.requests) != 0 || result.Stdout != "" {
				t.Errorf("expected one Error: line, no service call and empty stdout, got %q, %d calls, %q", result.Stderr, len(fakeService.requests), result.Stdout)
			}
		})
	}

	t.Run("help names the closed list", func(t *testing.T) {
		command := benchcommands.NewBenchABCommand(&benchABCommandFakeService{})

		flag := command.Flags().Lookup("ablation")

		if flag == nil || flag.DefValue != "" || flag.Usage != "switch off one part of Forge for the candidate arm: no-research, l1-only" {
			t.Errorf("expected the --ablation flag with an empty default and the §4.9 help, got %+v", flag)
		}
	})
}
