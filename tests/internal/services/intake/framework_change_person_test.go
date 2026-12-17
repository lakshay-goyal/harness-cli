package intake_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// answersFilePrompter answers yes to everything, like an --answers file: no person reads the question.
type answersFilePrompter struct{ askCount int }

func (prompter *answersFilePrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.askCount++
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{sharedmodels.ConfirmAnswerYes}}, nil
}

// closedInputPrompter is a terminal whose input ended before anybody answered.
type closedInputPrompter struct{ beforeReturn func() }

func (prompter closedInputPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	if prompter.beforeReturn != nil {
		prompter.beforeReturn()
	}
	return sharedmodels.Answer{}, sharederrors.NewErrPromptInputClosed(question.ID)
}

func (prompter closedInputPrompter) AsksPerson() bool { return true }

// Only a person may agree to sign again: a yes from an answers file is never asked for, and nothing changes.
func TestAYesThatDoesNotComeFromAPersonSignsNothing(t *testing.T) {
	harness, _ := signedN8nProject(t)
	editFrameworkInConfig(t, harness, "crewai")
	intentBefore := harness.fileBytes(t, "intent.yaml")
	prompter := &answersFilePrompter{}

	err := newFrameworkChangeService(harness).CheckFrameworkBeforeStage(context.Background(), prompter)

	if errorCodeOf(err) != "framework_mismatch" {
		t.Fatalf("err = %v, want framework_mismatch", err)
	}
	requireExitCode(t, err, 6)
	if prompter.askCount != 0 || !bytes.Equal(intentBefore, harness.fileBytes(t, "intent.yaml")) {
		t.Errorf("asked %d times, intent changed = %v; want neither", prompter.askCount, !bytes.Equal(intentBefore, harness.fileBytes(t, "intent.yaml")))
	}
}

// An input that ends without an answer means nobody is there: the same exit 6 as a run without a person.
func TestAClosedInputCountsAsNoPerson(t *testing.T) {
	harness, _ := signedN8nProject(t)
	editFrameworkInConfig(t, harness, "crewai")

	err := newFrameworkChangeService(harness).CheckFrameworkBeforeStage(context.Background(), closedInputPrompter{})

	if errorCodeOf(err) != "framework_mismatch" {
		t.Fatalf("err = %v, want framework_mismatch", err)
	}
	requireExitCode(t, err, 6)
}

// A turn the person interrupts while the question is open stays an interrupted turn, not a "no person".
func TestAnInterruptedQuestionKeepsItsOwnError(t *testing.T) {
	harness, _ := signedN8nProject(t)
	editFrameworkInConfig(t, harness, "crewai")
	ctx, cancel := context.WithCancel(context.Background())

	err := newFrameworkChangeService(harness).CheckFrameworkBeforeStage(ctx, closedInputPrompter{beforeReturn: cancel})

	var closedError *sharederrors.ErrPromptInputClosed
	if !errors.As(err, &closedError) {
		t.Errorf("err = %v, want the prompter's own error", err)
	}
}

// M1: a signed contract whose target was deleted, with the slot answer and config.json both changed to python, is an
// edited contract. The signature check stops it, nobody is asked, and no stage starts.
func TestADeletedTargetWithMatchingNamesFailsTheSignatureCheck(t *testing.T) {
	harness, _ := signedN8nProject(t)
	edited := harness.savedIntent(t)
	edited.Target = nil
	edited.Assumptions[0].Value = "python"
	requireNoError(t, harness.intentRepository.SaveIntent(edited), "deleting the signed target")
	editFrameworkInConfig(t, harness, "python")
	prompter := &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerYes}

	err := newFrameworkChangeService(harness).CheckFrameworkBeforeStage(context.Background(), prompter)

	_, expectedError := harness.intentService.ValidateIntent()
	if expectedError == nil || err == nil || err.Error() != expectedError.Error() {
		t.Errorf("err = %v, want the signature error %v", err, expectedError)
	}
	if len(prompter.questions) != 0 {
		t.Errorf("asked %d questions, want none", len(prompter.questions))
	}
}

// M1: a genuine contract from before the target existed still matches its signature, so its stages go on.
func TestAGenuineOldContractPassesTheCheck(t *testing.T) {
	harness := newTestIntakeService(t, intakeTestOptions{withConfig: true})
	intent := intakeSignableIntent()
	intent.Assumptions[0].Value = "python"
	harness.saveSignedIntent(t, intent)
	editFrameworkInConfig(t, harness, "python")

	err := newFrameworkChangeService(harness).CheckFrameworkBeforeStage(context.Background(), nil)

	requireNoError(t, err, "CheckFrameworkBeforeStage")
}

// m8 (D38): with a signed contract and no framework in config.json, Forge goes on with the signed framework, saves it
// again and says so once, although the stage checks twice.
func TestAMissingConfigFrameworkIsWrittenBackFromTheSignedContract(t *testing.T) {
	configTexts := map[string]string{
		"missing file": "",
		"blank name":   `{"schema_version":1,"framework":"  ","answers":[],"decisions":[]}`,
	}
	for name, configText := range configTexts {
		t.Run(name, func(t *testing.T) {
			harness, _ := signedN8nProject(t)
			requireNoError(t, harness.memoryStore.DeleteFile("config.json"), "deleting config.json")
			if configText != "" {
				requireNoError(t, harness.memoryStore.WriteFile("config.json", []byte(configText)), "blanking the framework")
			}
			service := newFrameworkChangeService(harness)

			firstErr := service.CheckFrameworkBeforeStage(context.Background(), &frameworkChangePrompter{answer: sharedmodels.ConfirmAnswerNo})
			secondErr := service.CheckFrameworkBeforeStage(context.Background(), nil)

			requireNoError(t, firstErr, "the first check")
			requireNoError(t, secondErr, "the second check")
			if config := configProjectOf(t, harness); config.Framework != "n8n" {
				t.Errorf("config framework = %q, want n8n written back", config.Framework)
			}
			lines := frameworkNotices(t, harness.sink.Events)
			if len(lines) != 1 || !strings.Contains(lines[0], "n8n") || !strings.Contains(lines[0], ".forge/config.json") {
				t.Errorf("told the user %v, want one line about n8n and .forge/config.json", lines)
			}
		})
	}
}

// m8: an edited contract is refused before its framework is copied anywhere.
func TestAnEditedContractIsNeverWrittenBackToTheConfig(t *testing.T) {
	harness, _ := signedN8nProject(t)
	edited := harness.savedIntent(t)
	edited.Target.Framework = "crewai"
	requireNoError(t, harness.intentRepository.SaveIntent(edited), "editing the signed target")
	requireNoError(t, harness.memoryStore.DeleteFile("config.json"), "deleting config.json")

	err := newFrameworkChangeService(harness).CheckFrameworkBeforeStage(context.Background(), nil)

	if err == nil {
		t.Error("the edited contract passed the check")
	}
	if exists, _ := harness.memoryStore.FileExists("config.json"); exists {
		t.Error("config.json was written from an edited contract")
	}
}

// m6: for a contract that is signed and unchanged, the framework shown is the signed one, not the edited config.
func TestFrameworkToSignOfASignedContractIsTheSignedOne(t *testing.T) {
	harness, _ := signedN8nProject(t)
	editFrameworkInConfig(t, harness, "python")

	framework, _, err := newFrameworkChangeService(harness).FrameworkToSign(harness.savedIntent(t))

	requireNoError(t, err, "FrameworkToSign")
	if framework != "n8n" {
		t.Errorf("framework = %q, want n8n, the signed one", framework)
	}
}

var _ types.Prompter = (*answersFilePrompter)(nil)
