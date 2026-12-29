package agent_test

import (
	"context"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/testutil"
)

// startProjectIntentService holds one contract in memory, signed or not.
type startProjectIntentService struct {
	types.IntentService
	intent *intakemodels.IntentContract
}

func (service *startProjectIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	copied := *service.intent
	return &copied, nil
}

func (service *startProjectIntentService) DescribeIntent() (intakemodels.IntentDescription, error) {
	intent, err := service.GetIntent()
	return intakemodels.IntentDescription{Intent: intent, ContentHash: startProjectSignedHash, SignatureMatches: intent.Signature != nil}, err
}

// startProjectSignedHash is the content hash of the signed contract in these tests.
const startProjectSignedHash = "abc123"

// startProjectIntakeService answers RunIntake like the intake service does for a signed contract: without a change it
// refuses with ErrIntentAlreadySigned, with a change it removes the signature and returns the new draft. runError,
// when set, is returned instead; failAfterReopen removes the signature first, like a run that failed after reopening.
type startProjectIntakeService struct {
	types.IntakeService
	intentService   *startProjectIntentService
	runError        error
	failAfterReopen bool
	requests        []requests.IntakeRequest
}

func (service *startProjectIntakeService) RunIntake(_ context.Context, request requests.IntakeRequest, _ types.Prompter) (*intakemodels.IntentContract, error) {
	service.requests = append(service.requests, request)
	if service.failAfterReopen {
		service.intentService.intent.Signature = nil
	}
	if service.runError != nil {
		return nil, service.runError
	}
	isChange := len(request.ChangeAnswers) > 0 || len(request.ForgetAnswers) > 0
	if service.intentService.intent.Signature != nil && !isChange {
		return nil, intakeerrors.NewErrIntentAlreadySigned("/work/.forge/intent.yaml")
	}
	service.intentService.intent.Signature = nil
	return service.intentService.GetIntent()
}

// newStartProjectToolbox builds a toolbox for an existing project whose contract is signed or not.
func newStartProjectToolbox(t *testing.T, isSigned bool) (*agent.Toolbox, *startProjectIntakeService) {
	t.Helper()
	intent := testutil.NewXPostingIntent()
	if isSigned {
		intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", ContentHash: "signed-hash"}
	}
	intentService := &startProjectIntentService{intent: intent}
	intakeService := &startProjectIntakeService{intentService: intentService}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		PhaseService:  runningPhaseService{},
		IntentService: intentService,
		IntakeService: intakeService,
		Logger:        testutil.DiscardLogger(),
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	return toolbox, intakeService
}

// startProjectCall builds a start_project call with the arguments.
func startProjectCall(arguments string) types.ToolCall {
	return types.ToolCall{ID: "call", Name: "start_project", Arguments: arguments}
}

func TestStartProjectWithAChangeOnASignedContractSaysItWasReopenedAndNamesSignIntent(t *testing.T) {
	testCases := []struct {
		name      string
		arguments string
	}{
		{"change_answers", `{"goal":"post to X every day","change_answers":[{"slot":"inputs","answer":"Hacker News front page (top 5 stories)"}]}`},
		{"forget_answers", `{"goal":"post to X every day","forget_answers":["inputs"]}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			toolbox, intakeService := newStartProjectToolbox(t, true)

			result := toolbox.Run(context.Background(), startProjectCall(testCase.arguments), &refusingPrompter{})

			if result.IsError {
				t.Fatalf("result = %+v, want the reopened draft, not an error", result)
			}
			for _, want := range []string{`"reopened": true`, "sign_intent", "no longer signed", ".forge/intent/previous/", `"goal"`} {
				if !strings.Contains(result.Text, want) {
					t.Errorf("result = %s, want it to contain %q", result.Text, want)
				}
			}
			if len(intakeService.requests) != 1 {
				t.Errorf("intake ran %d times, want once", len(intakeService.requests))
			}
		})
	}
}

func TestStartProjectWithoutChangesOnASignedContractReportsTheStatusInsteadOfAnError(t *testing.T) {
	toolbox, _ := newStartProjectToolbox(t, true)

	result := toolbox.Run(context.Background(), startProjectCall(`{"goal":"post to X every day"}`), &refusingPrompter{})

	if result.IsError {
		t.Fatalf("result = %+v, want the status, not an error", result)
	}
	for _, want := range []string{"signed; nothing to change", "change_answers", "sign_intent", `"project_exists": true`} {
		if !strings.Contains(result.Text, want) {
			t.Errorf("result = %s, want it to contain %q", result.Text, want)
		}
	}
}

func TestStartProjectOnAnUnsignedContractReturnsTheDraftWithoutAReopenNotice(t *testing.T) {
	toolbox, _ := newStartProjectToolbox(t, false)

	result := toolbox.Run(context.Background(), startProjectCall(`{"goal":"post to X every day","change_answers":[{"slot":"inputs","answer":"my RSS feed"}]}`), &refusingPrompter{})

	if result.IsError || strings.Contains(result.Text, "reopened") || !strings.Contains(result.Text, `"goal"`) {
		t.Errorf("result = %+v, want the plain draft", result)
	}
}

func TestStartProjectPassesTheIntakeRefusalsOnWithTheirNextStep(t *testing.T) {
	testCases := []struct {
		name     string
		runError error
		want     string
	}{
		{"deployed workflow", intakeerrors.NewErrIntentReopenBlockedByDeploy("/work/.forge/intent.yaml", "the deploy phase is passed"), "cannot be reopened"},
		{"reopened draft not signable yet", intakeerrors.NewErrReopenedIntakeDraftIncomplete("/work/.forge/intent.yaml", "/work/.forge/intent/previous/abc.yaml", []string{"success_criteria: none drafted"}), "sign_intent"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			toolbox, intakeService := newStartProjectToolbox(t, true)
			intakeService.runError = testCase.runError

			result := toolbox.Run(context.Background(), startProjectCall(`{"goal":"post to X every day","change_answers":[{"slot":"inputs","answer":"Hacker News"}]}`), &refusingPrompter{})

			if !result.IsError || !strings.Contains(result.Text, testCase.want) {
				t.Errorf("result = %+v, want an error containing %q", result, testCase.want)
			}
			if strings.Contains(result.Text, "forge intent sign") || strings.Contains(result.Text, "delete") {
				t.Errorf("result = %s, want no internal command and no file to delete", result.Text)
			}
		})
	}
}

func TestStartProjectDescriptionSaysAChangeReopensASignedContract(t *testing.T) {
	description := toolDescriptionByName(t, "start_project")

	for _, want := range []string{"reopen", "signed again with sign_intent", "stale"} {
		if !strings.Contains(description, want) {
			t.Errorf("start_project description = %q, want it to contain %q", description, want)
		}
	}
}

func TestStartProjectSaysTheContractWasReopenedWhenTheIntakeFailsAfterReopeningIt(t *testing.T) {
	toolbox, intakeService := newStartProjectToolbox(t, true)
	intakeService.runError = intakeerrors.NewErrIntakeCancelled(context.Canceled)
	intakeService.failAfterReopen = true

	result := toolbox.Run(context.Background(), startProjectCall(`{"goal":"post to X every day","change_answers":[{"slot":"inputs","answer":"Hacker News"}]}`), &refusingPrompter{})

	if !result.IsError {
		t.Fatalf("result = %+v, want the intake failure", result)
	}
	for _, want := range []string{"intake was cancelled", "reopened", "no longer signed", ".forge/intent/previous/" + startProjectSignedHash + ".yaml", "start_project again", "sign_intent"} {
		if !strings.Contains(result.Text, want) {
			t.Errorf("result = %s, want it to contain %q", result.Text, want)
		}
	}
}

// Feature 013: a reopened contract hides the code of the question nobody answered, so the result says it in its own field.
func TestStartProjectSaysAReopenedContractNeedsAnAnswer(t *testing.T) {
	toolbox, intakeService := newStartProjectToolbox(t, true)
	intakeService.runError = sharederrors.NewErrPromptInputClosed("schedule")
	intakeService.failAfterReopen = true

	result := toolbox.Run(context.Background(), startProjectCall(`{"goal":"post to X every day","change_answers":[{"slot":"inputs","answer":"Hacker News"}]}`), &refusingPrompter{})

	if !result.IsError || !result.NeedsAnswer || result.ErrorCode != "intent_reopen_unfinished" {
		t.Errorf("result = %+v, want an unfinished reopen that needs an answer", result)
	}
}

func TestStartProjectLeavesARefusalAloneWhenTheContractIsStillSigned(t *testing.T) {
	toolbox, intakeService := newStartProjectToolbox(t, true)
	intakeService.runError = intakeerrors.NewErrIntakeCancelled(context.Canceled)

	result := toolbox.Run(context.Background(), startProjectCall(`{"goal":"post to X every day","change_answers":[{"slot":"inputs","answer":"Hacker News"}]}`), &refusingPrompter{})

	if !result.IsError || strings.Contains(result.Text, "reopened") {
		t.Errorf("result = %+v, want the plain error: the contract is still signed", result)
	}
}
