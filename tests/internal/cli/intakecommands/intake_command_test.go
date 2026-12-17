package intakecommands_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	intakecommands "harness_cli/internal/cli/intakecommands"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
)

// intakeCommandTestGoal is the goal of the spec's output example (§4.8).
const intakeCommandTestGoal = "Post my content calendar to X three times a day"

// intakeCommandExpectedOutput is the exact §4.8 intake text for intakeCommandTestIntent.
const intakeCommandExpectedOutput = `intent draft saved to .forge/intent.yaml
goal: Post my content calendar to X three times a day
recipe: social/x-posting
autonomy: L1
regulated domain: finance (autonomy is limited to L1)
answered: autonomy, irreversible_actions, accounts, outputs
assumed (defaults): owner_timezone, inputs, failure_notify
assumptions: autonomy = L1; irreversible_actions = publish posts; accounts = my X account; owner_timezone = UTC (assumed); outputs = x.com/me; inputs = none (assumed); failure_notify = forge status (assumed)
success criteria:
  SC1 [deterministic] At most 3 posts are published per day
  SC2 [judge rubrics/tone.md] Each post matches the brand tone rubric
next: review .forge/intent.yaml, then run "forge intent sign"
`

// intakeCommandFakeService records what the commands pass and returns a scripted intent and error.
// With askQuestion set, RunIntake asks it once through the given prompter.
type intakeCommandFakeService struct {
	intent            *intakemodels.IntentContract
	err               error
	askQuestion       *sharedmodels.Question
	answers           []sharedmodels.Answer
	askError          error
	intakeRequests    []requests.IntakeRequest
	prompters         []types.Prompter
	signRequests      []requests.SignIntentRequest
	difficultySummary string
	difficultyError   error
}

// RunIntake records the request and prompter, optionally asks one question, and returns the script.
func (service *intakeCommandFakeService) RunIntake(ctx context.Context, request requests.IntakeRequest, prompter types.Prompter) (*intakemodels.IntentContract, error) {
	service.intakeRequests = append(service.intakeRequests, request)
	service.prompters = append(service.prompters, prompter)
	if service.askQuestion != nil {
		answer, err := prompter.Ask(*service.askQuestion)
		if err != nil {
			service.askError = err
			return nil, err
		}
		service.answers = append(service.answers, answer)
	}
	return service.intent, service.err
}

// SignIntent records the request and returns the script.
func (service *intakeCommandFakeService) SignIntent(ctx context.Context, request requests.SignIntentRequest) (*intakemodels.IntentContract, error) {
	service.signRequests = append(service.signRequests, request)
	return service.intent, service.err
}

// DifficultySummary returns the scripted summary and error.
func (service *intakeCommandFakeService) DifficultySummary() (string, error) {
	return service.difficultySummary, service.difficultyError
}

// intakeCommandTestIntent is the drafted intent of the §4.8 output example.
func intakeCommandTestIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		SchemaVersion:   intakemodels.CurrentIntentSchemaVersion,
		Goal:            intakeCommandTestGoal,
		RecipeID:        "social/x-posting",
		Autonomy:        intakemodels.AutonomyApproveEach,
		RegulatedDomain: sharedmodels.RegulatedDomainFinance,
		Assumptions: []intakemodels.Assumption{
			{Slot: "autonomy", Value: "L1"},
			{Slot: "irreversible_actions", Value: "publish posts"},
			{Slot: "accounts", Value: "my X account"},
			{Slot: "owner_timezone", Value: "UTC", Assumed: true},
			{Slot: "outputs", Value: "x.com/me"},
			{Slot: "inputs", Value: "none", Assumed: true},
			{Slot: "failure_notify", Value: "forge status", Assumed: true},
		},
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: "SC1", Text: "At most 3 posts are published per day", Check: intakemodels.CriterionCheckDeterministic},
			{ID: "SC2", Text: "Each post matches the brand tone rubric", Check: intakemodels.CriterionCheckJudge, Rubric: "rubrics/tone.md"},
		},
	}
}

// writeIntakeAnswerFile writes an answer file into a fresh temporary folder and returns its path.
func writeIntakeAnswerFile(t *testing.T, fileName string, content string) string {
	t.Helper()
	answerFilePath := filepath.Join(t.TempDir(), fileName)
	if err := os.WriteFile(answerFilePath, []byte(content), 0o600); err != nil {
		t.Fatalf("could not write the answer file: %v", err)
	}
	return answerFilePath
}

// T41 (R02, §4.8): the command prints the exact draft summary and passes the goal and --use-defaults.
func TestIntakeCommandPrintsDraftSummary(t *testing.T) {
	t.Run("full summary", func(t *testing.T) {
		fakeService := &intakeCommandFakeService{intent: intakeCommandTestIntent()}

		result := clitest.RunCommand(t, intakecommands.NewIntakeCommand(fakeService), "", intakeCommandTestGoal, "--use-defaults")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		if result.Stdout != intakeCommandExpectedOutput {
			t.Errorf("unexpected output:\n%s\nwant:\n%s", result.Stdout, intakeCommandExpectedOutput)
		}
		if len(fakeService.intakeRequests) != 1 {
			t.Fatalf("expected RunIntake once, got %d", len(fakeService.intakeRequests))
		}
		request := fakeService.intakeRequests[0]
		if request.Goal != intakeCommandTestGoal || !request.UseDefaults || request.AnswersPath != "" || request.AnswersFlagGiven {
			t.Errorf("unexpected request %+v", request)
		}
		if _, isTerminal := fakeService.prompters[0].(*sharedcommands.TerminalPrompter); !isTerminal {
			t.Errorf("expected the terminal prompter without --answers, got %T", fakeService.prompters[0])
		}
	})

	t.Run("no recipe, no regulated domain, empty lists", func(t *testing.T) {
		fakeService := &intakeCommandFakeService{intent: &intakemodels.IntentContract{Goal: "post to X", Autonomy: intakemodels.AutonomyDraftOnly}}

		result := clitest.RunCommand(t, intakecommands.NewIntakeCommand(fakeService), "", "post to X")

		if result.ExitCode != sharederrors.ExitCodeSuccess {
			t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
		}
		for _, expectedLine := range []string{"recipe: none\n", "autonomy: L0\n", "answered: -\n", "assumed (defaults): -\n"} {
			if !strings.Contains(result.Stdout, expectedLine) {
				t.Errorf("expected the line %q in %q", expectedLine, result.Stdout)
			}
		}
		if strings.Contains(result.Stdout, "regulated domain") {
			t.Errorf("expected no regulated line, got %q", result.Stdout)
		}
		if len(fakeService.intakeRequests) != 1 || fakeService.intakeRequests[0].UseDefaults {
			t.Errorf("expected one RunIntake with UseDefaults false, got %+v", fakeService.intakeRequests)
		}
	})
}

// T42 (R01, R02, E01, E03, E04, E05, E-08, E-10): bad arguments and answer flags never reach the service.
func TestIntakeCommandRejectsBadArgsAndAnswerFiles(t *testing.T) {
	missingAnswerFile := filepath.Join(t.TempDir(), "missing.json")
	testCases := []struct {
		name             string
		arguments        []string
		expectedExitCode int
		expectedStderr   string
	}{
		{name: "no argument", arguments: []string{}, expectedExitCode: sharederrors.ExitCodeInternalError},
		{name: "two arguments", arguments: []string{"post", "to X"}, expectedExitCode: sharederrors.ExitCodeInternalError},
		{name: "blank goal", arguments: []string{"   "}, expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedStderr: "invalid goal"},
		{name: "blank answers flag", arguments: []string{"post to X", "--answers", ""}, expectedExitCode: sharederrors.ExitCodeInvalidInput, expectedStderr: "invalid answers"},
		{name: "missing answers file", arguments: []string{"post to X", "--answers", missingAnswerFile}, expectedExitCode: sharederrors.ExitCodeNotFound},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fakeService := &intakeCommandFakeService{intent: intakeCommandTestIntent()}

			result := clitest.RunCommand(t, intakecommands.NewIntakeCommand(fakeService), "", testCase.arguments...)

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (stderr %q)", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if !strings.Contains(result.Stderr, testCase.expectedStderr) {
				t.Errorf("expected stderr to contain %q, got %q", testCase.expectedStderr, result.Stderr)
			}
			if len(fakeService.intakeRequests) != 0 {
				t.Errorf("expected the service never called, got %d calls", len(fakeService.intakeRequests))
			}
		})
	}
}

// T43 (R02): without --answers the service gets a terminal prompter that reads standard input.
func TestIntakeCommandUsesTerminalPrompterWithoutAnswersFlag(t *testing.T) {
	fakeService := &intakeCommandFakeService{
		intent: intakeCommandTestIntent(),
		askQuestion: &sharedmodels.Question{
			ID: "autonomy", Slot: "autonomy", Text: "How much may the workflow do without asking you?", Kind: sharedmodels.QuestionKindSingleChoice,
			Options: []sharedmodels.QuestionOption{{Value: "L0"}, {Value: "L1"}, {Value: "L2"}, {Value: "L3"}}, Default: "L1",
		},
	}

	result := clitest.RunCommand(t, intakecommands.NewIntakeCommand(fakeService), "L1\n", intakeCommandTestGoal)

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d, stderr %q, ask error %v", result.ExitCode, result.Stderr, fakeService.askError)
	}
	if len(fakeService.answers) != 1 || len(fakeService.answers[0].Values) != 1 || fakeService.answers[0].Values[0] != "L1" {
		t.Errorf("expected the answer L1 from standard input, got %+v", fakeService.answers)
	}
	if !strings.Contains(result.Stdout, "How much may the workflow do without asking you?") {
		t.Errorf("expected the question on standard output, got %q", result.Stdout)
	}
	if !strings.HasSuffix(result.Stdout, intakeCommandExpectedOutput) {
		t.Errorf("expected the summary after the question, got %q", result.Stdout)
	}
}

// T51 (R02, E-07): answer-file errors from the S19 constructor are returned unchanged; the service is not called.
func TestIntakeCommandReturnsAnswerFileErrorsUnchanged(t *testing.T) {
	testCases := []struct {
		name             string
		answerFilePath   func(t *testing.T) string
		expectedExitCode int
	}{
		{name: "not JSON", answerFilePath: func(t *testing.T) string {
			t.Helper()

			return writeIntakeAnswerFile(t, "answers.json", "this is not json")
		}, expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "unknown key", answerFilePath: func(t *testing.T) string {
			t.Helper()

			return writeIntakeAnswerFile(t, "answers.json", `{"schema_version":1,"answers":{},"extra":true}`)
		}, expectedExitCode: sharederrors.ExitCodeInvalidInput},
		{name: "a folder", answerFilePath: func(t *testing.T) string {
			t.Helper()

			return t.TempDir()
		}, expectedExitCode: sharederrors.ExitCodeInternalError},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fakeService := &intakeCommandFakeService{intent: intakeCommandTestIntent()}
			answerFilePath := testCase.answerFilePath(t)
			_, expectedError := prompteradapters.NewAnswerFilePrompter(answerFilePath)

			result := clitest.RunCommand(t, intakecommands.NewIntakeCommand(fakeService), "", "post to X", "--answers", answerFilePath)

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (stderr %q)", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if expectedError == nil || result.Stderr != "Error: "+expectedError.Error()+"\n" {
				t.Errorf("expected the S19 error printed unchanged (%v), got %q", expectedError, result.Stderr)
			}
			if len(fakeService.intakeRequests) != 0 {
				t.Errorf("expected the service never called")
			}
		})
	}
}

// T52 (R02, D05, E34, E-11): --use-defaults with --answers passes both, the path unchanged, and an answer-file prompter.
func TestIntakeCommandWithUseDefaultsAndAnswersPassesBoth(t *testing.T) {
	answerFilePath := writeIntakeAnswerFile(t, "my answers.json", `{"schema_version":1,"answers":{"accounts":"my X account"}}`)
	fakeService := &intakeCommandFakeService{intent: intakeCommandTestIntent()}

	result := clitest.RunCommand(t, intakecommands.NewIntakeCommand(fakeService), "", intakeCommandTestGoal, "--use-defaults", "--answers", answerFilePath)

	if result.ExitCode != sharederrors.ExitCodeSuccess {
		t.Fatalf("expected success, got exit %d and stderr %q", result.ExitCode, result.Stderr)
	}
	if len(fakeService.intakeRequests) != 1 {
		t.Fatalf("expected RunIntake once, got %d", len(fakeService.intakeRequests))
	}
	request := fakeService.intakeRequests[0]
	if request.AnswersPath != answerFilePath || !request.AnswersFlagGiven || !request.UseDefaults {
		t.Errorf("expected the path unchanged with both flags, got %+v", request)
	}
	if _, isAnswerFile := fakeService.prompters[0].(*prompteradapters.AnswerFilePrompter); !isAnswerFile {
		t.Errorf("expected an answer-file prompter, got %T", fakeService.prompters[0])
	}
	if result.Stdout != intakeCommandExpectedOutput {
		t.Errorf("unexpected output %q", result.Stdout)
	}
}

// T59 (R27, D10, E-25, decision): a saved but incomplete draft exits 5; the error is printed once and stdout stays empty.
func TestIntakeCommandDraftIncompleteReturnsExitFive(t *testing.T) {
	draftError := intakeerrors.NewErrIntakeDraftIncomplete("/work/.forge/intent.yaml", []string{"slot accounts: required and still open"})
	fakeService := &intakeCommandFakeService{intent: intakeCommandTestIntent(), err: draftError}

	result := clitest.RunCommand(t, intakecommands.NewIntakeCommand(fakeService), "", intakeCommandTestGoal)

	if result.ExitCode != sharederrors.ExitCodeGateNotPassed {
		t.Errorf("expected exit 5, got %d", result.ExitCode)
	}
	if result.Stderr != "Error: "+draftError.Error()+"\n" {
		t.Errorf("expected the draft error printed once, got %q", result.Stderr)
	}
	if result.Stdout != "" {
		t.Errorf("expected no summary on stdout, got %q", result.Stdout)
	}
}

// S09 T8 / F8: the command prints the service's difficulty summary and returns its error.
func TestIntakeCommandPrintsDifficultySummaryAndReturnsItsError(t *testing.T) {
	t.Run("summary printed", func(t *testing.T) {
		fakeService := &intakeCommandFakeService{intent: intakeCommandTestIntent(), difficultySummary: "Difficulty: 4 of 5 (hard)"}

		result := clitest.RunCommand(t, intakecommands.NewIntakeCommand(fakeService), "", intakeCommandTestGoal)

		if result.ExitCode != sharederrors.ExitCodeSuccess || !strings.HasSuffix(result.Stdout, intakeCommandExpectedOutput+"Difficulty: 4 of 5 (hard)\n") {
			t.Errorf("expected the difficulty summary after the draft, got exit %d stdout %q stderr %q", result.ExitCode, result.Stdout, result.Stderr)
		}
	})
	t.Run("error returned", func(t *testing.T) {
		summaryError := errors.New("state unavailable")
		fakeService := &intakeCommandFakeService{intent: intakeCommandTestIntent(), difficultyError: summaryError}

		result := clitest.RunCommand(t, intakecommands.NewIntakeCommand(fakeService), "", intakeCommandTestGoal)

		if result.ExitCode == sharederrors.ExitCodeSuccess || !strings.Contains(result.Stderr, summaryError.Error()) {
			t.Errorf("expected the summary error and a failure exit, got exit %d stderr %q", result.ExitCode, result.Stderr)
		}
	})
}
