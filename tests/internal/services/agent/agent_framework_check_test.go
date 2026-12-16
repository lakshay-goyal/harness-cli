package agent_test

import (
	"context"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/testutil"
)

// newFrameworkCheckToolbox builds a toolbox whose services are missing: a tool that passes the check would panic.
func newFrameworkCheckToolbox(t *testing.T, changeService types.FrameworkChangeService) *agent.Toolbox {
	t.Helper()
	return agent.NewToolbox(types.ToolboxDependencies{
		FrameworkChangeService: changeService,
		IntentService:          &frameworkSignIntentService{},
		Logger:                 testutil.DiscardLogger(),
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
}

// frameworkSignIntentService returns one unsigned contract.
type frameworkSignIntentService struct{ types.IntentService }

func (service *frameworkSignIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	return testutil.NewXPostingIntent(), nil
}

// refusingPrompter answers no and keeps the questions.
type refusingPrompter struct{ questions []sharedmodels.Question }

func (prompter *refusingPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{sharedmodels.ConfirmAnswerNo}}, nil
}

// T6: every stage tool asks the person in the chat first, and does nothing when the framework does not match.
func TestStageToolsCheckTheFrameworkWithThePersonFirst(t *testing.T) {
	stageTools := []string{"run_research", "decide_gaps", "run_design", "run_build", "run_verify", "run_simulation", "collect_acceptance"}
	for _, toolName := range stageTools {
		t.Run(toolName, func(t *testing.T) {
			changeService := &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")}
			toolbox := newFrameworkCheckToolbox(t, changeService)
			prompter := &refusingPrompter{}

			result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: toolName}, prompter)

			if !result.IsError || !strings.Contains(result.Text, sharederrors.NewErrFrameworkMismatch("n8n", "crewai").Error()) {
				t.Errorf("result = %+v, want the mismatch error", result)
			}
			if len(changeService.Prompters) != 1 || changeService.Prompters[0] != types.Prompter(prompter) {
				t.Errorf("checked with %v, want once with the chat's prompter", changeService.Prompters)
			}
		})
	}
}

// A tool that only reads works while the framework does not match.
func TestReadingToolsAreNotStoppedByTheFrameworkCheck(t *testing.T) {
	changeService := &testutil.FakeFrameworkChangeService{CheckError: sharederrors.NewErrFrameworkMismatch("n8n", "crewai")}
	toolbox := newFrameworkCheckToolbox(t, changeService)

	result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "list_project_files"}, &refusingPrompter{})

	if result.IsError || len(changeService.Prompters) != 0 {
		t.Errorf("result = %+v, checks = %d; want a listing and no check", result, len(changeService.Prompters))
	}
}

// The sign question in the chat shows the framework the signature fixes.
func TestSignIntentShowsTheFramework(t *testing.T) {
	toolbox := newFrameworkCheckToolbox(t, &testutil.FakeFrameworkChangeService{SignFramework: "python"})
	prompter := &refusingPrompter{}

	toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "sign_intent"}, prompter)

	if len(prompter.questions) != 1 || !strings.Contains(prompter.questions[0].Why, "Framework: python (from your login)") {
		t.Errorf("questions = %+v, want the framework line in the sign question", prompter.questions)
	}
}
