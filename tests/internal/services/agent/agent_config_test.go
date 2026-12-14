package agent_test

import (
	"context"
	"strings"
	"testing"

	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

func TestAskUserSavesItsAnswerAndDecisionInConfigAndReusesItFromConfig(t *testing.T) {
	store := storage.NewMemoryFileStore()
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(store), testutil.DiscardLogger(), testutil.FixedClock())
	savedAnswers := intake.NewSavedAnswerServiceWithConfig(
		intakerepositories.NewSavedAnswersRepository(store), configService, testutil.DiscardLogger(), testutil.FixedClock())
	toolbox := agent.NewToolbox(types.ToolboxDependencies{SavedAnswerService: savedAnswers, ConfigService: configService, Logger: testutil.DiscardLogger()},
		types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	prompter := shared.NewConfigPrompter(&testutil.FakeQuestionPrompter{AnswerValues: []string{"every hour"}}, configService, testutil.DiscardLogger())

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"How often should it run?"}`}, prompter)

	if result.IsError || result.Text != "every hour" {
		t.Fatalf("result = %+v, want the answer", result)
	}
	config, err := configService.LoadConfig()
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if len(config.Answers) != 1 || config.Answers[0].Question != "How often should it run?" || config.Answers[0].Values[0] != "every hour" {
		t.Fatalf("config answers = %+v, want the ask_user answer", config.Answers)
	}
	if len(config.Decisions) != 1 || config.Decisions[0].Question != "How often should it run?" || config.Decisions[0].Values[0] != "every hour" {
		t.Fatalf("config decisions = %+v, want the ask_user question recorded", config.Decisions)
	}

	secondPrompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"never"}}
	secondResult := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"  how often should it run? "}`}, secondPrompter)
	if len(secondPrompter.Questions) != 0 || secondResult.IsError || !strings.HasPrefix(secondResult.Text, "every hour") {
		t.Fatalf("questions = %d result = %+v; want the saved config answer reused", len(secondPrompter.Questions), secondResult)
	}
}

func TestConfigPrompterRecordsARejectedAnswerOnlyWhenItWasGiven(t *testing.T) {
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger(), testutil.FixedClock())
	prompter := shared.NewConfigPrompter(&testutil.FakeQuestionPrompter{Err: context.Canceled, AnswerValues: []string{"yes"}}, configService, testutil.DiscardLogger())

	_, err := prompter.Ask(sharedmodels.Question{ID: "q", Text: "Ready?", Kind: sharedmodels.QuestionKindConfirm})

	if err == nil {
		t.Fatal("expected the prompter error")
	}
	config, loadErr := configService.LoadConfig()
	if loadErr != nil || len(config.Decisions) != 0 {
		t.Fatalf("decisions = %+v err = %v; want nothing recorded for an unanswered question", config.Decisions, loadErr)
	}
}
