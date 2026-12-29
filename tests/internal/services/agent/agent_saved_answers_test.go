package agent_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/adapters/prompteradapters"
	agent "harness_cli/internal/services/agent"
	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// newTestSavedAnswerService keeps .forge/answers.json in memory.
func newTestSavedAnswerService() types.SavedAnswerService {
	repository := intakerepositories.NewSavedAnswersRepository(storage.NewMemoryFileStore())
	return intake.NewSavedAnswerService(repository, testutil.DiscardLogger(), testutil.FixedClock())
}

// newAskUserToolbox builds a toolbox whose ask_user reads and writes the given saved answers.
func newAskUserToolbox(t *testing.T, savedAnswers types.SavedAnswerService) *agent.Toolbox {
	t.Helper()
	return agent.NewToolbox(types.ToolboxDependencies{SavedAnswerService: savedAnswers, Logger: testutil.DiscardLogger()}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
}

func TestAskUserSavesTheAnswerToTheAnswersFile(t *testing.T) {
	savedAnswers := newTestSavedAnswerService()
	toolbox := newAskUserToolbox(t, savedAnswers)
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"every hour"}}

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"How often should it run?"}`}, prompter)

	if result.IsError || result.Text != "every hour" {
		t.Fatalf("result = %+v, want the answer", result)
	}
	saved, isSaved, err := savedAnswers.FindAnswerToQuestion("How often should it run?")
	if err != nil || !isSaved || strings.Join(saved.Values, ",") != "every hour" || saved.Slot != "" {
		t.Fatalf("saved = %+v (found %v, err %v), want the answer saved without a slot", saved, isSaved, err)
	}
}

func TestAskUserAnswersARepeatedQuestionFromTheAnswersFileWithoutAsking(t *testing.T) {
	savedAnswers := newTestSavedAnswerService()
	if err := savedAnswers.RememberAnswer(intakemodels.SavedAnswer{Question: "Which schedule should it use?", Values: []string{"every hour"}}); err != nil {
		t.Fatal(err)
	}
	toolbox := newAskUserToolbox(t, savedAnswers)
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"every 2 hours"}}

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"  which schedule   should it use?"}`}, prompter)

	if len(prompter.Questions) != 0 {
		t.Fatalf("questions = %+v, want none: the answer is saved", prompter.Questions)
	}
	if result.IsError || !strings.HasPrefix(result.Text, "every hour") || !strings.Contains(result.Text, "config.json") {
		t.Fatalf("result = %+v, want the saved answer and where it came from", result)
	}
}

func TestAskUserReportsABrokenAnswersFileAsAToolError(t *testing.T) {
	store := storage.NewMemoryFileStore()
	if err := store.WriteFile("answers.json", []byte("{")); err != nil {
		t.Fatal(err)
	}
	savedAnswers := intake.NewSavedAnswerService(intakerepositories.NewSavedAnswersRepository(store), testutil.DiscardLogger(), testutil.FixedClock())
	toolbox := newAskUserToolbox(t, savedAnswers)
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"yes"}}

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"Ready?"}`}, prompter)

	if !result.IsError || !strings.Contains(result.Text, "saved answers") || len(prompter.Questions) != 0 {
		t.Fatalf("result = %+v, questions = %d; want a saved-answers error before asking", result, len(prompter.Questions))
	}
}

// answersWriteFailingStore is a memory store whose writes of answers.json fail.
type answersWriteFailingStore struct {
	*storage.MemoryFileStore
}

func (store answersWriteFailingStore) WriteFile(relativePath string, data []byte) error {
	if relativePath == "answers.json" {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

func TestAskUserStillReturnsTheAnswerWhenSavingItFails(t *testing.T) {
	store := answersWriteFailingStore{MemoryFileStore: storage.NewMemoryFileStore()}
	savedAnswers := intake.NewSavedAnswerService(intakerepositories.NewSavedAnswersRepository(store), testutil.DiscardLogger(), testutil.FixedClock())
	toolbox := newAskUserToolbox(t, savedAnswers)
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"work"}}

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"Which inbox?"}`}, prompter)

	if result.IsError || result.Text != "work" {
		t.Fatalf("result = %+v, want the answer even though it could not be saved", result)
	}
}

func TestAskUserNeverSavesTheAnswerToAQuestionAboutACredential(t *testing.T) {
	savedAnswers := newTestSavedAnswerService()
	toolbox := newAskUserToolbox(t, savedAnswers)
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"sk-123"}}

	toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"What is your API key?"}`}, prompter)

	loaded, err := savedAnswers.LoadSavedAnswers()
	if err != nil || len(loaded.Answers) != 0 {
		t.Fatalf("saved = %+v (err %v), want nothing saved", loaded, err)
	}
}

// SI-1: a harmless question answered with a key is not saved either, and the key does not go to the model.
func TestAskUserNeverSavesOrReturnsAnAnswerThatIsAKey(t *testing.T) {
	savedAnswers := newTestSavedAnswerService()
	toolbox := newAskUserToolbox(t, savedAnswers)
	fakeKey := "xoxb-" + "1234567890-abcdefghijkl"
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{fakeKey}}

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"Which channel should it use?"}`}, prompter)

	if result.IsError || result.Text != agent.KeyTypedAsAnswerResult {
		t.Fatalf("result = %+v, want the fixed text without the key", result)
	}
	loaded, err := savedAnswers.LoadSavedAnswers()
	if err != nil || len(loaded.Answers) != 0 {
		t.Fatalf("saved = %+v (err %v), want nothing saved", loaded, err)
	}
}

func TestAskUserAsksAgainWhenTheModelAsksAgain(t *testing.T) {
	testCases := []struct {
		name      string
		arguments string
	}{
		{"the user wants to change the answer", `{"question":"Which inbox?","ask_again":true}`},
		{"the user wants to change the answer to a question with options", `{"question":"Which inbox?","options":["home","personal"],"ask_again":true}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			savedAnswers := newTestSavedAnswerService()
			if err := savedAnswers.RememberAnswer(intakemodels.SavedAnswer{Question: "Which inbox?", Values: []string{"work"}}); err != nil {
				t.Fatal(err)
			}
			toolbox := newAskUserToolbox(t, savedAnswers)
			prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"home"}}

			result := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: testCase.arguments}, prompter)

			if len(prompter.Questions) != 1 || result.Text != "home" {
				t.Fatalf("questions = %d, result = %+v; want the question asked again", len(prompter.Questions), result)
			}
			saved, _, _ := savedAnswers.FindAnswerToQuestion("Which inbox?")
			if saved.Values[0] != "home" {
				t.Fatalf("saved = %+v, want the new answer", saved)
			}
		})
	}
}

// 013 X-3: a new answer that holds a key is not saved, but the answer it replaces must not come back either.
func TestAskUserForgetsTheReplacedAnswerWhenTheNewOneHoldsAKey(t *testing.T) {
	savedAnswers := newTestSavedAnswerService()
	if err := savedAnswers.RememberAnswer(intakemodels.SavedAnswer{Question: "Where to send it?", Values: []string{"old inbox"}}); err != nil {
		t.Fatal(err)
	}
	toolbox := newAskUserToolbox(t, savedAnswers)
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"new channel " + "xoxb-" + "1234567890-abcdefghijkl"}}
	toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"Where to send it?","ask_again":true}`}, prompter)

	toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"Where to send it?"}`}, prompter)

	if len(prompter.Questions) != 2 {
		t.Errorf("questions = %d, want the question asked again", len(prompter.Questions))
	}
	if saved, isFound, _ := savedAnswers.FindAnswerToQuestion("Where to send it?"); isFound {
		t.Errorf("saved = %+v, want no saved answer", saved)
	}
}

func TestStartProjectRefusesChangedAnswersWhenAnAnswerFileDecides(t *testing.T) {
	toolbox := newAskUserToolbox(t, newTestSavedAnswerService())
	answerFile := filepath.Join(t.TempDir(), "answers.json")
	if err := os.WriteFile(answerFile, []byte(`{"schema_version":1,"answers":{"schedule":"daily"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	prompter, err := prompteradapters.NewAnswerFilePrompter(answerFile)
	if err != nil {
		t.Fatal(err)
	}

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "start_project", Arguments: `{"goal":"draft one mail","forget_answers":["schedule"]}`}, prompter)

	if !result.IsError || !strings.Contains(result.Text, answerFile) {
		t.Fatalf("result = %+v, want a refusal that names the answer file", result)
	}
}

func TestAskUserReusesASavedAnswerThatIsStillAnOption(t *testing.T) {
	savedAnswers := newTestSavedAnswerService()
	if err := savedAnswers.RememberAnswer(intakemodels.SavedAnswer{Question: "Which inbox?", Values: []string{"work"}}); err != nil {
		t.Fatal(err)
	}
	toolbox := newAskUserToolbox(t, savedAnswers)
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"home"}}

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"Which inbox?","options":["work","home"]}`}, prompter)

	if len(prompter.Questions) != 0 || !strings.HasPrefix(result.Text, "work") {
		t.Fatalf("questions = %d, result = %+v; want the saved option reused", len(prompter.Questions), result)
	}
}

func TestStartProjectRefusesABlankSlotToForgetBeforeCreatingTheProject(t *testing.T) {
	toolbox := newAskUserToolbox(t, newTestSavedAnswerService())

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "start_project", Arguments: `{"goal":"draft one mail","forget_answers":[" "]}`}, &testutil.FakeQuestionPrompter{})

	if !result.IsError || !strings.Contains(result.Text, "forget_answers") {
		t.Fatalf("result = %+v, want the blank slot refused (the toolbox has no project service, so creating one would panic)", result)
	}
}

func TestStartProjectRefusesABlankChangedAnswerBeforeCreatingTheProject(t *testing.T) {
	toolbox := newAskUserToolbox(t, newTestSavedAnswerService())

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "start_project", Arguments: `{"goal":"draft one mail","change_answers":[{"slot":"schedule","answer":" "}]}`}, &testutil.FakeQuestionPrompter{})

	if !result.IsError || !strings.Contains(result.Text, "change_answers.answer") {
		t.Fatalf("result = %+v, want the blank answer refused (the toolbox has no project service, so creating one would panic)", result)
	}
}

func TestAskUserWithOptionsListsThemAndAlsoTakesATypedAnswer(t *testing.T) {
	toolbox := newAskUserToolbox(t, newTestSavedAnswerService())
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"my shared inbox"}}

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"Which inbox?","options":["work","home"]}`}, prompter)

	if len(prompter.Questions) != 1 {
		t.Fatalf("questions = %d, want one", len(prompter.Questions))
	}
	asked := prompter.Questions[0]
	if asked.Kind != sharedmodels.QuestionKindSingleChoice || !asked.AllowOther || len(asked.Options) != 2 {
		t.Errorf("question = %+v, want the two options and a box for the person's own answer", asked)
	}
	if !strings.HasPrefix(result.Text, "my shared inbox") {
		t.Errorf("result = %+v, want the typed answer returned", result)
	}
}

func TestAskUserWithoutOptionsStaysFreeText(t *testing.T) {
	toolbox := newAskUserToolbox(t, newTestSavedAnswerService())
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"Berlin"}}

	toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"Which city?"}`}, prompter)

	if len(prompter.Questions) != 1 || prompter.Questions[0].Kind != sharedmodels.QuestionKindFreeText || prompter.Questions[0].AllowOther {
		t.Errorf("questions = %+v, want one free-text question", prompter.Questions)
	}
}

func TestAskUserReusesASavedTypedAnswerThatIsNoneOfTodaysOptions(t *testing.T) {
	savedAnswers := newTestSavedAnswerService()
	if err := savedAnswers.RememberAnswer(intakemodels.SavedAnswer{Question: "Which inbox?", Values: []string{"my shared inbox"}}); err != nil {
		t.Fatal(err)
	}
	toolbox := newAskUserToolbox(t, savedAnswers)
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"home"}}

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"Which inbox?","options":["work","home"]}`}, prompter)

	if len(prompter.Questions) != 0 || !strings.HasPrefix(result.Text, "my shared inbox") {
		t.Fatalf("questions = %d, result = %+v; want the typed answer reused without asking again", len(prompter.Questions), result)
	}
}

// A key typed as an answer would go to the model provider with every later call, like a key in a prompt. An answer that
// only talks about a key, or a link with a random-looking id, passes.
func TestNoModelCallHoldsAKeyTypedAsAnAnswer(t *testing.T) {
	sheetLink := "https://docs.google.com/spreadsheets/d/1BxiMVs0XRA5nFMdKvBdBZjgmUUqptlbs74OgvE2upms/edit"
	testCases := []struct {
		name       string
		answer     string
		wantResult string
	}{
		{"a Slack token", "SLACK_BOT_TOKEN=xoxb-" + "123456789012-abcdefghijkl", agent.KeyTypedAsAnswerResult},
		{"a sheet link", sheetLink, sheetLink},
		{"the name of a variable", "token: SLACK_BOT_TOKEN", "token: SLACK_BOT_TOKEN"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			chatClient := &testutil.FakeChatClient{Script: []testutil.ScriptedChatCall{
				toolCallAnswer("call_1", "ask_user", `{"question":"Which channel or sheet?"}`), {Response: testutil.AssistantText("done")}}}
			service := agent.NewAgentService(types.AgentDependencies{ChatClient: chatClient, Tools: newAskUserToolbox(t, newTestSavedAnswerService()), Logger: testutil.DiscardLogger()})
			prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{testCase.answer}}

			err := service.RunTurn(context.Background(), service.NewSession("m"), "set it up", prompter, &recordingObserver{})

			if err != nil || len(chatClient.Requests) != 2 {
				t.Fatalf("error = %v, model calls = %d; want the question and the answer", err, len(chatClient.Requests))
			}
			if sent := lastRequestMessage(chatClient.Requests[1]).Content; sent != testCase.wantResult {
				t.Errorf("tool result sent to the model = %q, want %q", sent, testCase.wantResult)
			}
		})
	}
}

// An older Forge saved such an answer. It is not sent either: the person is asked again.
func TestAskUserAsksAgainInsteadOfReusingASavedKey(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := intakerepositories.NewSavedAnswersRepository(fileStore)
	saved := &intakemodels.SavedAnswers{SchemaVersion: intakemodels.CurrentSavedAnswersSchemaVersion,
		Answers: []intakemodels.SavedAnswer{{Question: "Which channel?", Values: []string{"xoxb-" + "123456789012-abcdefghijkl"}}}}
	if err := repository.SaveSavedAnswers(saved); err != nil {
		t.Fatal(err)
	}
	toolbox := newAskUserToolbox(t, intake.NewSavedAnswerService(repository, testutil.DiscardLogger(), testutil.FixedClock()))
	prompter := &testutil.FakeQuestionPrompter{AnswerValues: []string{"#news"}}

	result := toolbox.Run(context.Background(), types.ToolCall{Name: "ask_user", Arguments: `{"question":"Which channel?"}`}, prompter)

	if len(prompter.Questions) != 1 || result.Text != "#news" {
		t.Errorf("questions = %d, result = %q; want the question asked again", len(prompter.Questions), result.Text)
	}
}
