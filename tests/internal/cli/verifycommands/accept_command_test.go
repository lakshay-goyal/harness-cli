package verifycommands_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	verifycommands "harness_cli/internal/cli/verifycommands"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
)

// acceptCommandRunID is the run id of every accept command fixture.
const acceptCommandRunID = "run-20261130T000000-a1b2c3"

// acceptCommandApprovedText is the two result lines of §4.6 for acceptCommandApprovedResult.
const acceptCommandApprovedText = "Simulation run-20261130T000000-a1b2c3 accepted: 6 of 7 samples thumbs up (5 representative, 2 edge).\n" +
	"Labels saved to .forge/acceptance/labels.jsonl (session 2).\n"

// acceptCommandFakeService records what the command passes and returns a scripted result and error.
type acceptCommandFakeService struct {
	result    verifymodels.AcceptanceResult
	err       error
	runIDs    []string
	prompters []shared.Prompter
}

// CollectAcceptance records the run id and prompter and returns the script.
func (service *acceptCommandFakeService) CollectAcceptance(ctx context.Context, simulationRunID string, prompter shared.Prompter) (verifymodels.AcceptanceResult, error) {
	service.runIDs = append(service.runIDs, simulationRunID)
	service.prompters = append(service.prompters, prompter)
	return service.result, service.err
}

// acceptCommandApprovedResult is an approved result with 6 of 7 thumbs up in session 2.
func acceptCommandApprovedResult() verifymodels.AcceptanceResult {
	return verifymodels.AcceptanceResult{
		SimulationRunID: acceptCommandRunID, Session: 2, Decision: verifymodels.AcceptanceDecisionApproved,
		RepresentativeCount: 5, EdgeCount: 2, PassedCount: 6, FailedCount: 1, LabelsPath: verifymodels.AcceptanceLabelsFile,
	}
}

// acceptCommandWriteAnswerFile writes an answer file whose name has a space, and returns its path.
func acceptCommandWriteAnswerFile(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "my answers.json")
	if err := os.WriteFile(path, []byte(`{"schema_version":1,"answers":{"acceptance.decision":"yes"}}`), 0o600); err != nil {
		t.Fatalf("could not write the answer file: %v", err)
	}
	return path
}

// T31 (R27, E-A44): --answers hands an AnswerFilePrompter to the service, with the --run value.
func TestAcceptCommandUsesTheAnswerFilePrompterWithAnswersFlag(t *testing.T) {
	service := &acceptCommandFakeService{result: acceptCommandApprovedResult()}
	answerFile := acceptCommandWriteAnswerFile(t)

	result := clitest.RunCommand(t, verifycommands.NewAcceptCommand(service), "", "--answers", answerFile, "--run", acceptCommandRunID)

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if len(service.prompters) != 1 || service.runIDs[0] != acceptCommandRunID {
		t.Fatalf("expected one call with the run id, got %v", service.runIDs)
	}
	if _, isAnswerFile := service.prompters[0].(*prompteradapters.AnswerFilePrompter); !isAnswerFile {
		t.Errorf("expected an AnswerFilePrompter, got %T", service.prompters[0])
	}
}

// T32 (R27): without --answers the service gets the terminal prompter and a blank run id.
func TestAcceptCommandUsesTheTerminalPrompterWithoutAnswers(t *testing.T) {
	service := &acceptCommandFakeService{result: acceptCommandApprovedResult()}

	result := clitest.RunCommand(t, verifycommands.NewAcceptCommand(service), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess || len(service.prompters) != 1 {
		t.Fatalf("expected one successful call, got exit %d and %d calls", result.ExitCode, len(service.prompters))
	}
	if _, isTerminal := service.prompters[0].(*sharedcommands.TerminalPrompter); !isTerminal {
		t.Errorf("expected the terminal prompter, got %T", service.prompters[0])
	}
	if service.runIDs[0] != "" {
		t.Errorf("expected a blank run id, got %q", service.runIDs[0])
	}
}

// T33 (R28, E-A45): the two result lines, exactly, on stdout.
func TestAcceptCommandPrintsTheResultLines(t *testing.T) {
	service := &acceptCommandFakeService{result: acceptCommandApprovedResult()}

	result := clitest.RunCommand(t, verifycommands.NewAcceptCommand(service), "")

	if result.ExitCode != sharederrors.ExitCodeSuccess || result.Stderr != "" {
		t.Errorf("expected success and no stderr, got exit %d and %q", result.ExitCode, result.Stderr)
	}
	if result.Stdout != acceptCommandApprovedText {
		t.Errorf("expected\n%q\ngot\n%q", acceptCommandApprovedText, result.Stdout)
	}
}

// T66 (E-A47): zero representatives or zero edges still print both lines.
func TestAcceptCommandPrintsZeroCounts(t *testing.T) {
	service := &acceptCommandFakeService{result: verifymodels.AcceptanceResult{
		SimulationRunID: acceptCommandRunID, Session: 1, Decision: verifymodels.AcceptanceDecisionApproved,
		RepresentativeCount: 0, EdgeCount: 1, PassedCount: 1, FailedCount: 0, LabelsPath: verifymodels.AcceptanceLabelsFile,
	}}

	result := clitest.RunCommand(t, verifycommands.NewAcceptCommand(service), "")

	wantText := "Simulation run-20261130T000000-a1b2c3 accepted: 1 of 1 samples thumbs up (0 representative, 1 edge).\n" +
		"Labels saved to .forge/acceptance/labels.jsonl (session 1).\n"
	if result.Stdout != wantText {
		t.Errorf("expected\n%q\ngot\n%q", wantText, result.Stdout)
	}
}

// T34 (R25, R28, E-A46): a rejection prints the rejected line to stdout, the error once to stderr, and exits 7.
func TestAcceptCommandPrintsResultAndExitsSevenWhenRejected(t *testing.T) {
	rejectedResult := acceptCommandApprovedResult()
	rejectedResult.Decision = verifymodels.AcceptanceDecisionRejected
	service := &acceptCommandFakeService{result: rejectedResult, err: verifyerrors.NewErrSimulationRejected(acceptCommandRunID, 6, 7)}

	result := clitest.RunCommand(t, verifycommands.NewAcceptCommand(service), "")

	if result.ExitCode != sharederrors.ExitCodeBlocked {
		t.Errorf("expected exit %d, got %d", sharederrors.ExitCodeBlocked, result.ExitCode)
	}
	if !strings.Contains(result.Stdout, "Simulation "+acceptCommandRunID+" rejected: 6 of 7 samples thumbs up") ||
		!strings.Contains(result.Stdout, "Labels saved to .forge/acceptance/labels.jsonl (session 2).") {
		t.Errorf("expected the rejected lines on stdout, got %q", result.Stdout)
	}
	if strings.Contains(result.Stdout, "accepted") || strings.Count(result.Stderr, "Error: ") != 1 || !strings.Contains(result.Stderr, "was not accepted") {
		t.Errorf("expected the error once on stderr and no \"accepted\", got stdout %q stderr %q", result.Stdout, result.Stderr)
	}
}

// T65 (E-A46): any other error prints no result lines, even when the service returned a result value.
func TestAcceptCommandPrintsNoResultLinesForOtherErrors(t *testing.T) {
	service := &acceptCommandFakeService{err: verifyerrors.NewErrNoSimulationRun()}

	result := clitest.RunCommand(t, verifycommands.NewAcceptCommand(service), "")

	if result.ExitCode != sharederrors.ExitCodeNotFound || result.Stdout != "" {
		t.Errorf("expected exit %d and empty stdout, got exit %d and %q", sharederrors.ExitCodeNotFound, result.ExitCode, result.Stdout)
	}
	if strings.Count(result.Stderr, "Error: ") != 1 {
		t.Errorf("expected the error once on stderr, got %q", result.Stderr)
	}
}

// T35 (R29): a missing answer file exits 3 and the service is not called.
func TestAcceptCommandWithMissingAnswerFileExitsNotFound(t *testing.T) {
	service := &acceptCommandFakeService{result: acceptCommandApprovedResult()}
	missingFile := filepath.Join(t.TempDir(), "nope.json")

	result := clitest.RunCommand(t, verifycommands.NewAcceptCommand(service), "", "--answers", missingFile)

	if result.ExitCode != sharederrors.ExitCodeNotFound || len(service.prompters) != 0 {
		t.Errorf("expected exit 3 and no service call, got exit %d and %d calls", result.ExitCode, len(service.prompters))
	}
}

// T64 (E-A43): extra arguments, unknown flags, a blank --answers and a folder as --answers never reach the service.
func TestAcceptCommandRefusesBadArgumentsAndAnswerPaths(t *testing.T) {
	testCases := []struct {
		name      string
		arguments []string
	}{
		{name: "extra argument", arguments: []string{"extra"}},
		{name: "unknown flag", arguments: []string{"--nope"}},
		{name: "blank answers path", arguments: []string{"--answers", ""}},
		{name: "folder as answers path", arguments: []string{"--answers", t.TempDir()}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := &acceptCommandFakeService{result: acceptCommandApprovedResult()}

			result := clitest.RunCommand(t, verifycommands.NewAcceptCommand(service), "", testCase.arguments...)

			if result.ExitCode == sharederrors.ExitCodeSuccess || len(service.prompters) != 0 {
				t.Errorf("expected a failure without a service call, got exit %d and %d calls", result.ExitCode, len(service.prompters))
			}
		})
	}
}
