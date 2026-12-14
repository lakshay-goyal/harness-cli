package verifycommands_test

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	verifycommands "harness_cli/internal/cli/verifycommands"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/verifydtos"
	"harness_cli/internal/mappers/verifymappers"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/verify"
	"harness_cli/internal/testutil"
)

// verifyCommandSpecHash is the full spec hash of the command fixture report.
const verifyCommandSpecHash = "9f2c41aa07be5d3e9f2c41aa07be5d3e9f2c41aa07be5d3e9f2c41aa07be5d3e"

// verifyCommandContextKey marks the context the test gives the command.
type verifyCommandContextKey struct{}

// verifyCommandFakeService returns a fixed outcome and error and remembers every request and context.
type verifyCommandFakeService struct {
	outcome          verify.VerifyOutcome
	err              error
	receivedRequests []requests.VerifyRequest
	receivedMarks    []any
	verifyCalls      int
}

// Verify is not used by the command.
func (service *verifyCommandFakeService) Verify(ctx context.Context, request requests.VerifyRequest) (*verifymodels.VerifyReport, error) {
	service.verifyCalls++
	return service.outcome.Report, service.err
}

// RunVerification remembers the request and the context mark and returns the fixed answer.
func (service *verifyCommandFakeService) RunVerification(ctx context.Context, request requests.VerifyRequest) (verify.VerifyOutcome, error) {
	service.receivedRequests = append(service.receivedRequests, request)
	var mark any
	if ctx != nil {
		mark = ctx.Value(verifyCommandContextKey{})
	}
	service.receivedMarks = append(service.receivedMarks, mark)
	return service.outcome, service.err
}

// verifyCommandOutcome is the canonical S21 report with a full spec hash and an L3 run id.
func verifyCommandOutcome(gateRecorded bool) verify.VerifyOutcome {
	report := testutil.NewTestVerifyReport()
	report.SpecHash = verifyCommandSpecHash
	simulationLayer := report.Layers[verifymodels.LayerL3]
	simulationLayer.Simulation.RunID = "run-20261128T090000-a1b2c3"
	report.Layers[verifymodels.LayerL3] = simulationLayer
	return verify.VerifyOutcome{
		Report:         report,
		ReportPath:     "reports/verify-2026-11-28T09-00.json",
		HTMLReportPath: "reports/verify-2026-11-28T09-00.html",
		GateRecorded:   gateRecorded,
	}
}

// T25 (R24): flags become request fields, the context reaches the service, and the report is printed as text or JSON.
func TestVerifyCommandPassesFlagsAndPrintsTheReport(t *testing.T) {
	t.Run("flags", func(t *testing.T) {
		flagCases := []struct {
			arguments       []string
			expectedRequest requests.VerifyRequest
		}{
			{arguments: []string{}, expectedRequest: requests.VerifyRequest{}},
			{arguments: []string{"--layer", "L3", "--k", "5", "--full"}, expectedRequest: requests.VerifyRequest{TopLayer: "L3", K: 5, Full: true}},
			{arguments: []string{"--node", "fetch"}, expectedRequest: requests.VerifyRequest{NodeID: "fetch"}},
			{arguments: []string{"--layer", "L1", "--node", "fetch", "--json"}, expectedRequest: requests.VerifyRequest{TopLayer: "L1", NodeID: "fetch"}},
		}
		for _, flagCase := range flagCases {
			service := &verifyCommandFakeService{outcome: verifyCommandOutcome(true)}

			result := clitest.RunCommand(t, verifycommands.NewVerifyCommand(service), "", flagCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeSuccess {
				t.Fatalf("expected success for %v, got exit %d and %q", flagCase.arguments, result.ExitCode, result.Stderr)
			}
			if !reflect.DeepEqual(service.receivedRequests, []requests.VerifyRequest{flagCase.expectedRequest}) {
				t.Errorf("expected one request %+v for %v, got %+v", flagCase.expectedRequest, flagCase.arguments, service.receivedRequests)
			}
			if service.verifyCalls != 0 {
				t.Errorf("expected RunVerification only, got %d Verify calls", service.verifyCalls)
			}
		}
	})

	t.Run("context", func(t *testing.T) {
		service := &verifyCommandFakeService{outcome: verifyCommandOutcome(true)}
		command := verifycommands.NewVerifyCommand(service)
		command.SetContext(context.WithValue(context.Background(), verifyCommandContextKey{}, "from the test"))

		clitest.RunCommand(t, command, "")

		if len(service.receivedMarks) != 1 || service.receivedMarks[0] != "from the test" {
			t.Errorf("expected the command context passed to the service, got %v", service.receivedMarks)
		}
	})

	t.Run("text", func(t *testing.T) {
		service := &verifyCommandFakeService{outcome: verifyCommandOutcome(true)}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommand(service), "")

		lines := strings.Split(result.Stdout, "\n")
		if lines[0] != "verdict: pass_with_warnings (x-scheduled-posts, spec 9f2c41aa07be)" {
			t.Errorf("unexpected verdict line %q", lines[0])
		}
		expectedLines := []string{
			"  L0  pass  mandatory  14 rules",
			"  L1  pass  mandatory  3/3 nodes pass",
			"  L3  pass  mandatory  7d simulation run-20261128T090000-a1b2c3",
			"  L4  warn  mandatory  1/2 criteria pass",
			"problems:",
			"report: reports/verify-2026-11-28T09-00.json",
			"html:   reports/verify-2026-11-28T09-00.html",
			"gate verify_thresholds: approved",
		}
		for _, expectedLine := range expectedLines {
			if !verifyCommandHasLine(lines, expectedLine) {
				t.Errorf("expected the line %q in\n%s", expectedLine, result.Stdout)
			}
		}
		if !strings.Contains(result.Stdout, "L4 SC3") || !strings.Contains(result.Stdout, "2/12 drafts below voice rubric") {
			t.Errorf("expected the SC3 problem, got\n%s", result.Stdout)
		}
		if strings.Index(result.Stdout, "  L0  ") > strings.Index(result.Stdout, "  L4  ") {
			t.Errorf("expected layers in ladder order, got\n%s", result.Stdout)
		}
	})

	t.Run("gate not recorded", func(t *testing.T) {
		service := &verifyCommandFakeService{outcome: verifyCommandOutcome(false)}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommand(service), "", "--layer", "L1")

		if !verifyCommandHasLine(strings.Split(result.Stdout, "\n"), "gate verify_thresholds: not recorded") {
			t.Errorf("expected the not-recorded gate line, got\n%s", result.Stdout)
		}
	})

	t.Run("json", func(t *testing.T) {
		outcome := verifyCommandOutcome(true)
		service := &verifyCommandFakeService{outcome: outcome}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommand(service), "", "--json")

		var printed verifydtos.VerifyReportDTO
		if err := json.Unmarshal([]byte(result.Stdout), &printed); err != nil {
			t.Fatalf("expected JSON output, got %v:\n%s", err, result.Stdout)
		}
		expected := verifymappers.ToVerifyReportDTO(outcome.Report, outcome.ReportPath, outcome.HTMLReportPath, outcome.GateRecorded)
		if !reflect.DeepEqual(printed, expected) {
			t.Errorf("expected %+v, got %+v", expected, printed)
		}
		if !strings.Contains(result.Stdout, "\n  \"workflow\"") {
			t.Errorf("expected indented JSON, got\n%s", result.Stdout)
		}
	})
}

// T26 (R24, R21, D11; spec E01, E02): a bad verdict is printed and then returned; a bad flag value prints nothing.
func TestVerifyCommandPrintsTheReportAndReturnsTheVerdictError(t *testing.T) {
	t.Run("blocked", func(t *testing.T) {
		outcome := verifyCommandOutcome(false)
		outcome.Report.Verdict = verifymodels.VerdictBlocked
		service := &verifyCommandFakeService{outcome: outcome, err: verifyerrors.NewErrVerificationBlocked(outcome.ReportPath, []string{"L2"})}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommand(service), "")

		if result.ExitCode != sharederrors.ExitCodeBlocked {
			t.Fatalf("expected exit 7, got %d and %q", result.ExitCode, result.Stderr)
		}
		if !strings.HasPrefix(result.Stdout, "verdict: blocked (x-scheduled-posts, spec 9f2c41aa07be)") {
			t.Errorf("expected the report printed first, got\n%s", result.Stdout)
		}
		if !strings.Contains(result.Stderr, "verification is blocked") {
			t.Errorf("expected the error printed once, got %q", result.Stderr)
		}
	})

	badFlags := [][]string{
		{"--layer", "L9"},
		{"--layer", "l1"},
		{"--k", "21"},
		{"--node", "draft", "--layer", "L3"},
	}
	for _, arguments := range badFlags {
		t.Run(strings.Join(arguments, " "), func(t *testing.T) {
			service := &verifyCommandFakeService{outcome: verifyCommandOutcome(true)}

			result := clitest.RunCommand(t, verifycommands.NewVerifyCommand(service), "", arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d", result.ExitCode)
			}
			if result.Stdout != "" || len(service.receivedRequests) != 0 {
				t.Errorf("expected nothing printed and no service call, got %q and %+v", result.Stdout, service.receivedRequests)
			}
		})
	}
}

// T34 (R24, §4.7; finder E02, E45): a flag that does not parse is exit 2, and positional arguments are refused,
// both before the service is called.
func TestVerifyCommandRejectsUnparsableFlagsAndArguments(t *testing.T) {
	t.Run("--k abc", func(t *testing.T) {
		service := &verifyCommandFakeService{outcome: verifyCommandOutcome(true)}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommand(service), "", "--k", "abc")

		if result.ExitCode != sharederrors.ExitCodeInvalidInput {
			t.Errorf("expected exit 2, got %d (%q)", result.ExitCode, result.Stderr)
		}
		if result.Stdout != "" || len(service.receivedRequests) != 0 {
			t.Errorf("expected nothing printed and no service call")
		}
	})

	t.Run("extra argument", func(t *testing.T) {
		service := &verifyCommandFakeService{outcome: verifyCommandOutcome(true)}

		result := clitest.RunCommand(t, verifycommands.NewVerifyCommand(service), "", "extra")

		if result.ExitCode == sharederrors.ExitCodeSuccess {
			t.Errorf("expected a failure for a positional argument")
		}
		if result.Stdout != "" || len(service.receivedRequests) != 0 {
			t.Errorf("expected nothing printed and no service call")
		}
	})
}

// verifyCommandHasLine reports whether one of the lines equals the text.
func verifyCommandHasLine(lines []string, text string) bool {
	for _, line := range lines {
		if line == text {
			return true
		}
	}
	return false
}
