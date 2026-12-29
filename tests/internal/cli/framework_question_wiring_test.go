package cli_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/app"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/cli"
	"harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/config"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/execution"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// frameworkQuestionText is how the question about a changed framework starts on the screen.
const frameworkQuestionText = "You changed the framework from n8n to crewai"

// newAppWithChangedFramework builds the real App on a project that is signed for n8n while config.json names crewai. The
// chat model is a server on 127.0.0.1 that calls run_research once and then answers.
func newAppWithChangedFramework(t *testing.T) *app.App {
	t.Helper()
	chatCalls := 0
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if !strings.HasSuffix(request.URL.Path, "/chat/completions") {
			http.NotFound(writer, request) // the model price list
			return
		}
		chatCalls++
		writer.Header().Set("Content-Type", "text/event-stream")
		delta, finishReason := `{"content":"done"}`, "stop"
		if chatCalls == 1 {
			delta = `{"tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"run_research","arguments":"{}"}}]}`
			finishReason = "tool_calls"
		}
		_, _ = fmt.Fprintf(writer, "data: {\"choices\":[{\"delta\":%s,\"finish_reason\":%q}]}\n\ndata: [DONE]\n\n", delta, finishReason)
	}))
	t.Cleanup(server.Close)
	t.Setenv(config.AgentAPIBaseURLEnvName, server.URL)
	t.Setenv(config.ModelPricesAPIBaseURLEnvName, server.URL)

	store := storage.NewMemoryFileStore()
	signContractForN8n(t, store)
	if err := store.WriteFile("config.json", []byte(`{"schema_version":1,"framework":"crewai","answers":[],"decisions":[]}`)); err != nil {
		t.Fatal(err)
	}
	if err := sharedrepositories.NewCredentialsRepository(storage.AsSecretFileStore(store)).SaveCredentials(testutil.LoggedInCredentials()); err != nil {
		t.Fatal(err)
	}
	application := newAppOnStore(t, store)
	// This test covers the framework question on the command path; setup is covered by the setup check tests.
	application.SetupCheckService = nil
	return application
}

// signContractForN8n saves a contract that the user signed for n8n.
func signContractForN8n(t *testing.T, store types.FileStore) {
	t.Helper()
	intentRepository := intakerepositories.NewIntentRepository(store)
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "n8n", Hosting: sharedmodels.HostingN8nSelfHosted}
	contentHash, err := intake.NewIntentService(intentRepository, testutil.DiscardLogger()).IntentHash(intent)
	if err != nil {
		t.Fatal(err)
	}
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: testutil.FixedTime, ContentHash: contentHash}
	if err := intentRepository.SaveIntent(intent); err != nil {
		t.Fatal(err)
	}
}

// silentTurnObserver is a screen that shows nothing.
type silentTurnObserver struct{}

func (silentTurnObserver) ReasoningDelta(string)                         {}
func (silentTurnObserver) TextDelta(string)                              {}
func (silentTurnObserver) ModelCallFinished(*types.Session)              {}
func (silentTurnObserver) ToolStarted(types.ToolCall)                    {}
func (silentTurnObserver) ToolFinished(types.ToolCall, types.ToolResult) {}

// frameworkQuestionsIn counts how often Forge waited for an answer to the framework question, from the event log.
func frameworkQuestionsIn(t *testing.T, application *app.App) int {
	t.Helper()
	events, err := application.EventLogService.ListEvents("")
	if err != nil {
		t.Fatal(err)
	}
	questionCount := 0
	for _, event := range events {
		isQuestion := strings.Contains(string(event.Data), `"question_id":"`+intake.FrameworkChangeQuestionID+`"`)
		if event.Type == eventadapters.EventTypeWaitingForUser && isQuestion && strings.Contains(string(event.Data), eventadapters.WaitingStateStarted) {
			questionCount++
		}
	}
	return questionCount
}

// D102 (B1): forge -p asks the person "Sign again for <framework>?" through everything that wraps the terminal.
func TestForgePrintModeAsksAboutAChangedFramework(t *testing.T) {
	application := newAppWithChangedFramework(t)
	rootCommand := cli.NewRootCommand(application)
	var standardOutput bytes.Buffer
	rootCommand.SetIn(strings.NewReader("no\n"))
	rootCommand.SetOut(&standardOutput)
	rootCommand.SetErr(io.Discard)
	rootCommand.SetArgs([]string{"-p", "research it"})

	err := rootCommand.Execute()

	if !strings.Contains(standardOutput.String(), frameworkQuestionText) {
		t.Errorf("expected the framework question, got\n%s", standardOutput.String())
	}
	// The no stops run_research, so the run is no success for a script (013 HE-2).
	var stageError *agenterrors.ErrStageNotFinished
	if !errors.As(err, &stageError) || stageError.Stage != "research" {
		t.Errorf("error = %v, want the research stage that did not finish", err)
	}
	if questions := frameworkQuestionsIn(t, application); questions != 1 {
		t.Errorf("expected one waiting_for_user event for the question, got %d", questions)
	}
}

// D102 (B1): the chat screen is asked too. The test leaves the turn as soon as Forge waits for the answer, like Esc.
func TestTheChatScreenIsAskedAboutAChangedFramework(t *testing.T) {
	application := newAppWithChangedFramework(t)
	ctx, pressEscape := context.WithTimeout(context.Background(), 20*time.Second)
	defer pressEscape()
	application.EventObserver.SetListener(func(event types.Event) {
		if event.Type == eventadapters.EventTypeWaitingForUser {
			pressEscape()
		}
	})
	screenPrompter := agentcommands.NewScreenPrompter(ctx, &agentcommands.MessageSender{})

	_ = application.AgentService.RunTurn(ctx, application.AgentService.NewSession("m"), "research it", screenPrompter, silentTurnObserver{})

	if questions := frameworkQuestionsIn(t, application); questions != 1 {
		t.Errorf("expected the chat to wait for the framework question once, got %d", questions)
	}
}

// D102 (B1): an answers file, a run on defaults and a headless run have no person. They say no without a question, also
// when the answers file holds a yes.
func TestARunWithoutAPersonIsNotAskedAboutAChangedFramework(t *testing.T) {
	answersPath := filepath.Join(t.TempDir(), "answers.json")
	answers := `{"schema_version":1,"answers":{"` + intake.FrameworkChangeQuestionID + `":"yes"}}`
	if err := os.WriteFile(answersPath, []byte(answers), 0o600); err != nil {
		t.Fatal(err)
	}
	answerFile, err := prompteradapters.NewAnswerFilePrompter(answersPath)
	if err != nil {
		t.Fatal(err)
	}
	prompters := map[string]types.Prompter{
		"answers file":                   answerFile,
		"defaults":                       execution.DefaultsOnlyPrompter{},
		"headless run on an answer file": &execution.HeadlessPrompter{Source: answerFile, EventSink: &testutil.RecordingEventSink{}, Clock: testutil.FixedClock()},
		"no prompter":                    nil,
	}
	for name, prompter := range prompters {
		t.Run(name, func(t *testing.T) {
			application := newAppWithChangedFramework(t)
			session := application.AgentService.NewSession("m")

			err := application.AgentService.RunTurn(context.Background(), session, "research it", prompter, silentTurnObserver{})

			if err != nil || frameworkQuestionsIn(t, application) != 0 {
				t.Errorf("expected no question without a person, got %v and %d questions", err, frameworkQuestionsIn(t, application))
			}
			toolResult := session.Messages[len(session.Messages)-2].Content
			if !strings.Contains(toolResult, "nothing was changed") {
				t.Errorf("expected the framework refusal as the tool result, got %q", toolResult)
			}
		})
	}
}
