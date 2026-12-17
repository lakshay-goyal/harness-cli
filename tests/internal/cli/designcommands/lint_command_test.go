package designcommands_test

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	designcommands "harness_cli/internal/cli/designcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/dtos/designdtos"
	"harness_cli/internal/mappers/designmappers"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
)

// fakeSpecLintService returns a fixed report and error and remembers every path it was asked to lint.
type fakeSpecLintService struct {
	report         designmodels.LintReport
	err            error
	requestedPaths []string
}

// LintSpec remembers the path and returns the fixed report and error.
func (service *fakeSpecLintService) LintSpec(specPath string) (designmodels.LintReport, error) {
	service.requestedPaths = append(service.requestedPaths, specPath)
	return service.report, service.err
}

// lintCommandLinkWarning is the x-posting warning of spec §4: DraftPost requires only text.
var lintCommandLinkWarning = designmodels.LintFinding{
	RuleID: "L0-02", Severity: designmodels.LintSeverityWarning, NodeID: "publish", Path: "nodes[4].in.link",
	Message: "input link of publish binds draft.out.link, which DraftPost does not require and has no default; publish may receive no value; mark the binding optional with a trailing ? (for example draft.out.link?) or add a default",
}

// lintCommandPassingReport is a passing report with one warning and two rules.
func lintCommandPassingReport() designmodels.LintReport {
	return designmodels.LintReport{SpecPath: "spec.yaml", RulesRun: 2, Passed: true, Findings: []designmodels.LintFinding{lintCommandLinkWarning}}
}

// lintCommandFailingReport is the §4 report of lint_l0_01_unreachable.yaml: two errors and one warning.
func lintCommandFailingReport() designmodels.LintReport {
	return designmodels.LintReport{SpecPath: "spec.yaml", RulesRun: 2, Passed: false, Findings: []designmodels.LintFinding{
		{RuleID: "L0-01", Severity: designmodels.LintSeverityError, NodeID: "archive", Path: "nodes[6]",
			Message: "archive has no edges, so it is not connected to the workflow"},
		{RuleID: "L0-02", Severity: designmodels.LintSeverityError, NodeID: "archive", Path: "nodes[6].in.row",
			Message: "input row of archive binds next_post, but next_post is not upstream of archive (no edge path)"},
		lintCommandLinkWarning,
	}}
}

// lintCommandFailedError is the error the service returns with lintCommandFailingReport.
func lintCommandFailedError() error {
	return &designerrors.ErrLintFailed{SpecPath: "spec.yaml", ErrorCount: 2}
}

// T25 (R20, E29): a passing report prints the header and the warning, exits 0, lints spec.yaml by default, and prints the same twice.
func TestLintCommandPrintsAPassingReportAndExitsZero(t *testing.T) {
	lintService := &fakeSpecLintService{report: lintCommandPassingReport()}
	expectedText := "Lint spec.yaml: PASS · 0 errors · 1 warning · 2 rules\n" +
		"warning L0-02 nodes[4].in.link: input link of publish binds draft.out.link, which DraftPost does not require and has no default; publish may receive no value; mark the binding optional with a trailing ? (for example draft.out.link?) or add a default\n"

	firstResult := clitest.RunCommand(t, designcommands.NewLintCommand(lintService), "")
	secondResult := clitest.RunCommand(t, designcommands.NewLintCommand(lintService), "")

	if firstResult.ExitCode != sharederrors.ExitCodeSuccess || firstResult.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", firstResult.ExitCode, firstResult.Stderr)
	}
	if firstResult.Stdout != expectedText {
		t.Errorf("expected:\n%s\ngot:\n%s", expectedText, firstResult.Stdout)
	}
	if secondResult.Stdout != firstResult.Stdout {
		t.Error("expected the same text on every run")
	}
	if !reflect.DeepEqual(lintService.requestedPaths, []string{"spec.yaml", "spec.yaml"}) {
		t.Errorf("expected the default path spec.yaml, got %v", lintService.requestedPaths)
	}
}

// T26 (R20, D09): error findings print the full report, then one error line, and exit 6.
func TestLintCommandWithErrorFindingsPrintsReportAndExitsSix(t *testing.T) {
	lintService := &fakeSpecLintService{report: lintCommandFailingReport(), err: lintCommandFailedError()}
	expectedText := "Lint spec.yaml: FAIL · 2 errors · 1 warning · 2 rules\n" +
		"error L0-01 nodes[6]: archive has no edges, so it is not connected to the workflow\n" +
		"error L0-02 nodes[6].in.row: input row of archive binds next_post, but next_post is not upstream of archive (no edge path)\n" +
		"warning L0-02 nodes[4].in.link: input link of publish binds draft.out.link, which DraftPost does not require and has no default; publish may receive no value; mark the binding optional with a trailing ? (for example draft.out.link?) or add a default\n"

	result := clitest.RunCommand(t, designcommands.NewLintCommand(lintService), "")

	if result.ExitCode != sharederrors.ExitCodeCheckFailed {
		t.Errorf("expected exit 6, got %d", result.ExitCode)
	}
	if result.Stdout != expectedText {
		t.Errorf("expected:\n%s\ngot:\n%s", expectedText, result.Stdout)
	}
	if result.Stderr != "Error: lint found 2 errors in spec.yaml\n" {
		t.Errorf("expected one error line, got %q", result.Stderr)
	}
}

// T26 (R20, testing.md): the command on the real service and the two real rules prints the §4 text example
// for lint_l0_01_unreachable.yaml, then one error line, and exits 6.
func TestLintCommandOnTheRealServicePrintsTheUnreachableReportAndExitsSix(t *testing.T) {
	fileStore := testutil.NewMemoryStoreWithSpec(t, "lint_l0_01_unreachable.yaml", "spec.yaml")
	lintService := design.NewSpecLintService(
		designrepositories.NewSpecRepository(fileStore),
		intakerepositories.NewIntentRepository(fileStore),
		researchrepositories.NewResearchRepository(fileStore),
		[]types.Rule{lintrules.NewDAGRule(), lintrules.NewBindingsRule()},
		testutil.FixedClock(),
		testutil.DiscardLogger(),
	)
	expectedText := "Lint spec.yaml: FAIL · 2 errors · 1 warning · 2 rules\n" +
		"error L0-01 nodes[6]: archive has no edges, so it is not connected to the workflow\n" +
		"error L0-02 nodes[6].in.row: input row of archive binds next_post, but next_post is not upstream of archive (no edge path)\n" +
		"warning L0-02 nodes[4].in.link: input link of publish binds draft.out.link, which DraftPost does not require and has no default; publish may receive no value; mark the binding optional with a trailing ? (for example draft.out.link?) or add a default\n"

	result := clitest.RunCommand(t, designcommands.NewLintCommand(lintService), "")

	if result.ExitCode != sharederrors.ExitCodeCheckFailed {
		t.Errorf("expected exit 6, got %d", result.ExitCode)
	}
	if result.Stdout != expectedText {
		t.Errorf("expected:\n%s\ngot:\n%s", expectedText, result.Stdout)
	}
	if result.Stderr != "Error: lint found 2 errors in spec.yaml\n" {
		t.Errorf("expected one error line, got %q", result.Stderr)
	}
}

// T27 (R20): --json prints the report DTO as indented JSON, for a failing and a passing report.
func TestLintCommandJSONOutputMatchesTheReport(t *testing.T) {
	testCases := []struct {
		name             string
		report           designmodels.LintReport
		err              error
		expectedExitCode int
	}{
		{name: "failing report", report: lintCommandFailingReport(), err: lintCommandFailedError(), expectedExitCode: sharederrors.ExitCodeCheckFailed},
		{name: "passing report", report: lintCommandPassingReport(), expectedExitCode: sharederrors.ExitCodeSuccess},
		{name: "passing report without findings", report: designmodels.LintReport{SpecPath: "spec.yaml", RulesRun: 2, Passed: true, Findings: []designmodels.LintFinding{}},
			expectedExitCode: sharederrors.ExitCodeSuccess},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			lintService := &fakeSpecLintService{report: testCase.report, err: testCase.err}
			expectedJSON, err := json.MarshalIndent(designmappers.ToLintReportDTO(testCase.report), "", "  ")
			if err != nil {
				t.Fatalf("could not encode the expected DTO: %v", err)
			}

			result := clitest.RunCommand(t, designcommands.NewLintCommand(lintService), "", "--json")

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (stderr %q)", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if strings.TrimRight(result.Stdout, "\n") != string(expectedJSON) {
				t.Errorf("expected:\n%s\ngot:\n%s", expectedJSON, result.Stdout)
			}
			var reportDTO designdtos.LintReportDTO
			if err := json.Unmarshal([]byte(result.Stdout), &reportDTO); err != nil {
				t.Fatalf("expected stdout to be one JSON report, got %v:\n%s", err, result.Stdout)
			}
			if reportDTO.Passed != testCase.report.Passed || reportDTO.RulesRun != 2 || len(reportDTO.Findings) != len(testCase.report.Findings) {
				t.Errorf("expected the DTO to match the report, got %+v", reportDTO)
			}
			if len(testCase.report.Findings) == 0 && !strings.Contains(result.Stdout, `"findings": []`) {
				t.Errorf("expected \"findings\": [] for an empty report, got\n%s", result.Stdout)
			}
		})
	}
}

// T28 (R20, E19): --file reaches the service unchanged.
func TestLintCommandPassesTheFileFlagToTheService(t *testing.T) {
	report := lintCommandPassingReport()
	report.SpecPath = "variants/a/spec.yaml"
	lintService := &fakeSpecLintService{report: report}

	result := clitest.RunCommand(t, designcommands.NewLintCommand(lintService), "", "--file", "variants/a/spec.yaml")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if !reflect.DeepEqual(lintService.requestedPaths, []string{"variants/a/spec.yaml"}) {
		t.Errorf("expected the --file path, got %v", lintService.requestedPaths)
	}
	if !strings.HasPrefix(result.Stdout, "Lint variants/a/spec.yaml: PASS") {
		t.Errorf("expected the header to name the linted path, got %q", result.Stdout)
	}
}

// T29 (R20, E18, E20, E23): when the service gives no report, stdout stays empty and only the error line is printed.
func TestLintCommandWithoutAReportPrintsOnlyTheError(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedExitCode int
	}{
		{name: "bad file path", err: sharederrors.NewErrInvalidInput("file", "must stay inside the .forge folder"), expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "no spec", err: &designerrors.ErrLintSpecNotFound{SpecPath: "spec.yaml"}, expectedExitCode: sharederrors.ExitCodeNotFound},
		{name: "load failure", err: &designerrors.ErrLoadingLintInput{Artifact: "spec.yaml", Cause: testutil.ErrDiskFull}, expectedExitCode: sharederrors.ExitCodeInternalError},
		{name: "malformed input", err: &designerrors.ErrLintInputMalformed{Artifact: "intent.yaml", Cause: testutil.ErrDiskFull}, expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "misconfigured rules", err: &designerrors.ErrLintRulesMisconfigured{Reason: "no rules were given"}, expectedExitCode: sharederrors.ExitCodeInternalError},
	}

	for _, testCase := range testCases {
		for _, arguments := range [][]string{{}, {"--json"}} {
			t.Run(testCase.name+" "+strings.Join(arguments, " "), func(t *testing.T) {
				lintService := &fakeSpecLintService{err: testCase.err}

				result := clitest.RunCommand(t, designcommands.NewLintCommand(lintService), "", arguments...)

				if result.ExitCode != testCase.expectedExitCode {
					t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, result.ExitCode)
				}
				if result.Stdout != "" {
					t.Errorf("expected no stdout, got %q", result.Stdout)
				}
				if result.Stderr != "Error: "+testCase.err.Error()+"\n" {
					t.Errorf("expected one error line for %q, got %q", testCase.err.Error(), result.Stderr)
				}
			})
		}
	}
}

// T38 (E40 of the edge-case list): extra arguments, unknown flags and a bad --json value fail before the service runs;
// an empty --file still reaches the service, whose guard refuses it (T15).
func TestLintCommandRejectsExtraArgumentsAndBadFlags(t *testing.T) {
	testCases := []struct {
		name      string
		arguments []string
	}{
		{name: "extra argument", arguments: []string{"extra"}},
		{name: "json flag is not a bool", arguments: []string{"--json=maybe"}},
		{name: "unknown flag", arguments: []string{"--yaml"}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			lintService := &fakeSpecLintService{report: lintCommandPassingReport()}

			result := clitest.RunCommand(t, designcommands.NewLintCommand(lintService), "", testCase.arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess {
				t.Errorf("expected a failure exit code, got 0")
			}
			if result.Stdout != "" || !strings.HasPrefix(result.Stderr, "Error: ") {
				t.Errorf("expected no stdout and an error line, got stdout %q stderr %q", result.Stdout, result.Stderr)
			}
			if len(lintService.requestedPaths) != 0 {
				t.Errorf("expected the service not to run, got %v", lintService.requestedPaths)
			}
		})
	}

	t.Run("empty file flag reaches the service", func(t *testing.T) {
		lintService := &fakeSpecLintService{err: sharederrors.NewErrInvalidInput("file", "must not be blank")}

		result := clitest.RunCommand(t, designcommands.NewLintCommand(lintService), "", "--file", "")

		if !reflect.DeepEqual(lintService.requestedPaths, []string{""}) {
			t.Errorf("expected the empty path passed on, got %v", lintService.requestedPaths)
		}
		if result.ExitCode != sharederrors.ExitCodeInvalidInput || result.Stdout != "" {
			t.Errorf("expected exit 2 and no stdout, got %d and %q", result.ExitCode, result.Stdout)
		}
	})
}
