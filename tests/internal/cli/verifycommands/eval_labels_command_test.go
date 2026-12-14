package verifycommands_test

import (
	"context"
	"strings"
	"testing"

	verifycommands "harness_cli/internal/cli/verifycommands"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/testutil"
)

// evalLabelsCommandSimulationRunID is the simulation run every skip of the command tests names.
const evalLabelsCommandSimulationRunID = "run-20261130T000000-a1b2c3"

// evalLabelsCommandExpectedText is the exact §4.7 output for evalLabelsCommandExampleResult.
const evalLabelsCommandExpectedText = `eval labels: 7 labels read, 7 used · 2 added (1 held out) · 1 updated · 1 unchanged · 3 skipped
  draft: evals/draft/cases.jsonl +1 visible, 0 visible updated, +1 held out, 1 held out updated
  skipped run-20261130T000000-a1b2c3 S06: no_output
  skipped run-20261130T000000-a1b2c3 S07: duplicate_input
  skipped run-20261130T000000-a1b2c3 S02: superseded
`

// evalLabelsCommandFakeService counts calls and returns a scripted result and error.
type evalLabelsCommandFakeService struct {
	result   verifymodels.LabelEvalCaseResult
	err      error
	calls    int
	contexts []context.Context
}

// ExtendEvalSets records the call and returns the script.
func (service *evalLabelsCommandFakeService) ExtendEvalSets(ctx context.Context) (verifymodels.LabelEvalCaseResult, error) {
	service.calls++
	service.contexts = append(service.contexts, ctx)
	return service.result, service.err
}

// evalLabelsCommandExampleResult is the result behind the §4.7 example output.
func evalLabelsCommandExampleResult() verifymodels.LabelEvalCaseResult {
	return verifymodels.LabelEvalCaseResult{
		LabelsRead:   7,
		LabelsUsed:   7,
		Added:        2,
		AddedHeldOut: 1,
		Updated:      1,
		Unchanged:    1,
		Skipped: []verifymodels.LabelEvalCaseSkip{
			{SimulationRunID: evalLabelsCommandSimulationRunID, SampleID: "S06", Reason: verifymodels.LabelSkipNoOutput},
			{SimulationRunID: evalLabelsCommandSimulationRunID, SampleID: "S07", Reason: verifymodels.LabelSkipDuplicateInput},
			{SimulationRunID: evalLabelsCommandSimulationRunID, SampleID: "S02", Reason: verifymodels.LabelSkipSuperseded},
		},
		Nodes: []verifymodels.LabelEvalCaseNodeChange{
			{NodeID: "draft", VisiblePath: "evals/draft/cases.jsonl", VisibleAdded: 1, VisibleUpdated: 0, HeldOutAdded: 1, HeldOutUpdated: 1},
		},
	}
}

// T34 (R29): `forge eval labels` calls the service once and prints the exact §4.7 lines: counts, node ids,
// paths, run ids, sample ids and skip reasons only.
func TestEvalLabelsCommandPrintsCountsNodeLinesAndSkips(t *testing.T) {
	service := &evalLabelsCommandFakeService{result: evalLabelsCommandExampleResult()}

	result := clitest.RunCommand(t, verifycommands.NewEvalCommand(service), "", "labels")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if result.Stdout != evalLabelsCommandExpectedText {
		t.Errorf("unexpected output:\n%s\nwant:\n%s", result.Stdout, evalLabelsCommandExpectedText)
	}
	if service.calls != 1 || service.contexts[0] == nil {
		t.Errorf("expected one service call with the command context, got %d", service.calls)
	}
	if strings.Contains(result.Stdout, "acceptance-") {
		t.Error("expected no case id in the output")
	}
}

// T35 (R30; E01): with no labels the command prints the one "nothing to add" line and exits 0.
func TestEvalLabelsCommandWithoutLabelsPrintsNothingToAdd(t *testing.T) {
	service := &evalLabelsCommandFakeService{}

	result := clitest.RunCommand(t, verifycommands.NewEvalLabelsCommand(service), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected exit 0, got %d (%s)", result.ExitCode, result.Stderr)
	}
	if result.Stdout != "eval labels: no acceptance labels; nothing to add\n" {
		t.Errorf("unexpected output %q", result.Stdout)
	}
}

// T36 (R31): a service error prints nothing to stdout, is printed once and keeps its exit code.
func TestEvalLabelsCommandReturnsServiceErrorsWithTheirExitCode(t *testing.T) {
	testCases := []struct {
		name             string
		err              error
		expectedExitCode int
	}{
		{name: "a corrupt eval set", err: verifyerrors.NewErrEvalSetCorrupt("tests/evals/draft.jsonl", 4, "not JSON"), expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "cancelled", err: &verifyerrors.ErrLabelEvalCasesCancelled{Err: context.Canceled}, expectedExitCode: sharederrors.ExitCodeCancelled},
		{name: "no spec", err: designerrors.NewErrSpecNotFound("spec.yaml"), expectedExitCode: sharederrors.ExitCodeNotFound},
		{name: "a failed save", err: &verifyerrors.ErrSavingLabelEvalCases{NodeID: "draft", Err: testutil.ErrDiskFull}, expectedExitCode: sharederrors.ExitCodeInternalError},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &evalLabelsCommandFakeService{result: evalLabelsCommandExampleResult(), err: testCase.err}

			result := clitest.RunCommand(t, verifycommands.NewEvalLabelsCommand(service), "")

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d", testCase.expectedExitCode, result.ExitCode)
			}
			if result.Stdout != "" {
				t.Errorf("expected nothing on stdout, got %q", result.Stdout)
			}
			if strings.Count(result.Stderr, "Error:") != 1 {
				t.Errorf("expected the error printed once, got %q", result.Stderr)
			}
		})
	}
}

// T37 (R31; finder E05): a positional argument or an unknown flag is refused with exit 2 before the service runs.
func TestEvalLabelsCommandRefusesArguments(t *testing.T) {
	testCases := []struct {
		name      string
		arguments []string
	}{
		{name: "a positional argument", arguments: []string{"labels", "extra"}},
		{name: "an unknown --json flag", arguments: []string{"labels", "--json"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &evalLabelsCommandFakeService{result: evalLabelsCommandExampleResult()}

			result := clitest.RunCommand(t, verifycommands.NewEvalCommand(service), "", testCase.arguments...)

			if result.ExitCode != sharederrors.ExitCodeInvalidInput || service.calls != 0 {
				t.Errorf("expected exit 2 and no service call, got exit %d and %d calls", result.ExitCode, service.calls)
			}
			if strings.Contains(result.Stdout, "eval labels:") {
				t.Errorf("expected no result output, got %q", result.Stdout)
			}
		})
	}
}

// T41 (§4.7; finder E06): `forge eval` without a sub-command shows its help, lists labels and exits 0.
func TestEvalCommandWithoutSubcommandPrintsHelp(t *testing.T) {
	service := &evalLabelsCommandFakeService{}

	result := clitest.RunCommand(t, verifycommands.NewEvalCommand(service), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess || service.calls != 0 {
		t.Errorf("expected exit 0 and no service call, got exit %d and %d calls", result.ExitCode, service.calls)
	}
	if !strings.Contains(result.Stdout, "labels") {
		t.Errorf("expected the help to list labels, got %q", result.Stdout)
	}
}
