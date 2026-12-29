package agentcommands_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/spf13/cobra"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/cli/clitest"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// fakeChatService remembers what the screen asked for. A saved session is copied, because the screen goes on with it.
type fakeChatService struct {
	summaries       []types.ChatSummary
	chatToContinue  *types.Session
	continueError   error
	continuedIDs    []string
	keptFreshModel  bool
	savedSessions   []types.Session
	hasOpenChat     bool
	closedChatCount int
}

func (service *fakeChatService) SaveChat(session *types.Session) {
	service.savedSessions = append(service.savedSessions, *session)
}

func (service *fakeChatService) ListChats() ([]types.ChatSummary, error) {
	return service.summaries, nil
}

func (service *fakeChatService) ContinueChat(chatID string, _ *types.Session, keepFreshModel bool) (*types.Session, error) {
	service.continuedIDs = append(service.continuedIDs, chatID)
	service.keptFreshModel = keepFreshModel
	return service.chatToContinue, service.continueError
}

func (service *fakeChatService) CloseChat() bool {
	service.closedChatCount++
	return service.hasOpenChat
}

func (service *fakeChatService) SavedChatIDs() []string { return nil }

// oldChat is a saved chat with one exchange that cost $0.50 and a build of $3.00.
func oldChat() *types.Session {
	return &types.Session{
		ID: "old-chat-id", Title: "make a digest", LastPrompt: "at seven", Model: "deepseek/deepseek-r1", ReasoningEffort: "high", TurnCount: 1,
		Usage: types.SessionUsage{PromptTokens: 100, CompletionTokens: 20, CostUSD: 0.5, PhaseCosts: []types.PhaseCost{{Phase: "build", CostUSD: 3}}},
		Messages: []types.ChatMessage{{Role: "system"}, {Role: "user", Content: "TASK CARD at seven"},
			{Role: "assistant", Content: "The digest goes out at seven." + strings.Repeat(" more", 400)}},
	}
}

// newChatScreen is newTestScreen with saved chats. continued is the chat of --continue, or nil.
func newChatScreen(chats *fakeChatService, continued *types.Session) *agentcommands.SessionModel {
	return agentcommands.NewSessionModel(types.SessionDependencies{
		AgentService: &fakeAgentService{}, LoginService: &fakeLoginService{savedKey: "k"}, Version: "test", Folder: "~/project",
		Model: "claude-opus-5-5", NewTurnContext: newTurnContextForTest(), ChatService: chats, ContinuedSession: continued,
	}, &agentcommands.MessageSender{})
}

func TestContinuedScreenShowsTheLastExchangeAndTheCostSoFar(t *testing.T) {
	model := newChatScreen(&fakeChatService{}, oldChat())

	output := printed(model)
	for _, want := range []string{"deepseek/deepseek-r1", "effort high", "at seven", "The digest goes out at seven.", "…"} {
		if !strings.Contains(output, want) {
			t.Errorf("screen = %q, want %q in it", output, want)
		}
	}
	if strings.Contains(output, "claude-opus-5-5") || strings.Contains(output, "TASK CARD") || strings.Count(output, " more") > 200 {
		t.Errorf("screen = %q; want the saved model, the prompt as typed and a short answer", output)
	}
	if cost := lastPrinted(model, "/cost"); !strings.Contains(cost, "$3.50") {
		t.Errorf("/cost = %q, want the $3.50 of before", cost)
	}
}

func TestContinuedScreenSaysWhenForgeStoppedBeforeAnAnswer(t *testing.T) {
	stoppedChat := oldChat()
	stoppedChat.Messages = stoppedChat.Messages[:2]

	model := newChatScreen(&fakeChatService{}, stoppedChat)

	if !strings.Contains(printed(model), "stopped before it answered") {
		t.Errorf("screen = %q", printed(model))
	}
}

func TestResumeListsTheChatsAndGoesOnWithThePickedOne(t *testing.T) {
	changedAt := time.Date(2026, 12, 22, 14, 5, 0, 0, time.Local)
	chats := &fakeChatService{chatToContinue: oldChat(), summaries: []types.ChatSummary{
		{ID: "new-chat-id", Title: "a newer chat", ChangedAt: changedAt, MessageCount: 1},
		{ID: "old-chat-id", Title: "make a digest", ChangedAt: changedAt, MessageCount: 12},
	}}
	model := newChatScreen(chats, nil)

	typeText(model, "/resume")
	question := model.View()
	model.Route(tea.KeyMsg{Type: tea.KeyDown})
	model.PendingOutput = nil
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	for _, want := range []string{"a newer chat", "1 message", "make a digest", "2026-12-22 14:05", "12 messages"} {
		if !strings.Contains(question, want) {
			t.Errorf("list = %q, want %q in it", question, want)
		}
	}
	if fmt.Sprint(chats.continuedIDs) != "[old-chat-id]" || model.Session.ID != "old-chat-id" || model.Question != nil {
		t.Errorf("continued = %v, session = %q", chats.continuedIDs, model.Session.ID)
	}
	if strings.Contains(printed(model), "old-chat-id") || !strings.Contains(printed(model), "at seven") {
		t.Errorf("printed = %q; want the last exchange and no id", printed(model))
	}
}

// /effort and /model work between two turns, so the chat is saved once more before the person leaves it.
func TestResumeSavesAnEffortThatChangedAfterTheLastTurn(t *testing.T) {
	leftChat := oldChat()
	leftChat.ID = "left-chat-id"
	chats := &fakeChatService{chatToContinue: oldChat(), summaries: []types.ChatSummary{{ID: "old-chat-id", Title: "make a digest"}}}
	model := newChatScreen(chats, leftChat)

	typeText(model, "/effort low")
	typeText(model, "/resume")
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	if model.Session.ID != "old-chat-id" || len(chats.savedSessions) == 0 {
		t.Fatalf("session = %q, saved = %d; want the picked chat and the other one saved", model.Session.ID, len(chats.savedSessions))
	}
	if saved := chats.savedSessions[len(chats.savedSessions)-1]; saved.ID != "left-chat-id" || saved.ReasoningEffort != "low" {
		t.Errorf("saved chat = %q with effort %q, want left-chat-id with low", saved.ID, saved.ReasoningEffort)
	}
}

func TestResumeStaysInTheChatWhenNothingIsPicked(t *testing.T) {
	chats := &fakeChatService{}
	model := newChatScreen(chats, nil)
	current := model.Session

	if output := lastPrinted(model, "/resume"); !strings.Contains(output, "no other saved chat") || model.Question != nil {
		t.Errorf("/resume without chats = %q", output)
	}
	chats.summaries = []types.ChatSummary{{ID: "old-chat-id", Title: "make a digest"}}
	typeText(model, "/resume")
	model.Route(tea.KeyMsg{Type: tea.KeyEsc})
	if model.Question != nil || len(chats.continuedIDs) != 0 {
		t.Errorf("esc went on with %v", chats.continuedIDs)
	}
	chats.continueError = agenterrors.NewErrChatInUse()
	typeText(model, "/resume")
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	if model.Session != current || !strings.Contains(printed(model), "another Forge window") || !strings.Contains(printed(model), "/resume in it") {
		t.Errorf("printed = %q; want the error with the way out and the same chat", printed(model))
	}
}

func TestClearClosesTheOldChatAndSaysHowToGoBack(t *testing.T) {
	chats := &fakeChatService{hasOpenChat: true}
	model := newChatScreen(chats, oldChat())

	output := lastPrinted(model, "/clear")

	if chats.closedChatCount != 1 || model.Session.ID == "old-chat-id" || !strings.Contains(output, "/resume") {
		t.Errorf("closed = %d, session = %q, printed = %q", chats.closedChatCount, model.Session.ID, output)
	}
	if cost := model.SessionUsage(); cost.CostUSD != 0 || len(cost.PhaseCosts) != 0 {
		t.Errorf("the new chat starts with %+v", cost)
	}
}

// The agent's session does not know what the phases cost, so the screen adds it when a turn ends.
func TestTheScreenSavesWhatThePhasesCost(t *testing.T) {
	chats := &fakeChatService{}
	model := newChatScreen(chats, oldChat())
	typeText(model, "build it")
	routeFinishedRun(t, model, "build", types.Usage{Model: "m", InputTokens: 10, OutputTokens: 1, CostUSD: 2, CostSource: types.CostSourceOpenRouterCost})
	routeEvent(t, model, eventadapters.EventTypeModelCall, types.ModelCallData{Provider: eventadapters.ModelProviderCodex, InputTokens: 7, OutputTokens: 3})

	model.Route(runTurnCommand(t, model))

	usage := chats.savedSessions[len(chats.savedSessions)-1].Usage
	if usage.CostUSD != 0.5 || len(usage.PhaseCosts) != 1 || usage.PhaseCosts[0].CostUSD != 5 || usage.CodexCalls != 1 || usage.CodexTokens != 10 {
		t.Errorf("saved usage = %+v; want the chat's $0.50, a build of $5.00 and one Codex call", usage)
	}
}

func TestLeavingPrintsHowToGoOnOnlyForASavedChat(t *testing.T) {
	savedOutput, emptyOutput := &bytes.Buffer{}, &bytes.Buffer{}

	newChatScreen(&fakeChatService{hasOpenChat: true}, nil).LeaveChat(savedOutput, time.Second)
	newChatScreen(&fakeChatService{}, nil).LeaveChat(emptyOutput, time.Second)

	if !strings.HasSuffix(strings.TrimSpace(savedOutput.String()), " --continue") || strings.Count(savedOutput.String(), "\n") != 1 ||
		!strings.Contains(savedOutput.String(), "newest") || !strings.Contains(savedOutput.String(), "/resume") {
		t.Errorf("printed = %q, want one line that names --continue for the newest chat and /resume for the others", savedOutput.String())
	}
	if emptyOutput.Len() != 0 {
		t.Errorf("printed = %q for a chat without a prompt", emptyOutput.String())
	}
}

// A turn that does not stop still writes to its chat, so nothing else may touch it.
func TestLeavingDoesNotTouchAChatThatIsStillWorkedOn(t *testing.T) {
	chats := &fakeChatService{hasOpenChat: true}
	model := newChatScreen(chats, nil)
	typeText(model, "build it") // the turn's goroutine never starts, so it never ends either
	output := &bytes.Buffer{}

	model.LeaveChat(output, time.Millisecond)

	if chats.closedChatCount != 0 || len(chats.savedSessions) != 0 || output.Len() != 0 {
		t.Errorf("closed = %d, saved = %d, printed = %q", chats.closedChatCount, len(chats.savedSessions), output.String())
	}
}

// newChatPrintRoot is the root command of `forge -p` with saved chats.
func newChatPrintRoot(agentService types.AgentService, chats types.ChatService, events types.ObservedEventLogService) *cobra.Command {
	rootCommand := &cobra.Command{Use: "forge"}
	agentcommands.AttachSession(rootCommand, types.SessionServices{AgentService: agentService, LoginService: &fakeLoginService{savedKey: "k"},
		EventObserver: events, Model: "claude-opus-5-5", ProjectDirectory: "/project", ChatService: chats})
	return rootCommand
}

// spendingAgent is an agent whose turn costs $0.25 more, and one agent run of a phase costs $2.00.
type spendingAgent struct {
	printModeAgent
	usedSession *types.Session
}

func (service *spendingAgent) RunTurn(_ context.Context, session *types.Session, _ string, _ types.Prompter, _ types.Observer) error {
	service.usedSession = session
	session.Usage.CostUSD += 0.25
	event, err := eventadapters.NewEvent("run-1", eventadapters.EventTypeRunFinished,
		types.RunFinishedData{Usage: types.Usage{Model: "m", InputTokens: 1, OutputTokens: 1, CostUSD: 2, CostSource: types.CostSourceOpenRouterCost}})
	return errors.Join(err, service.events.Emit(event))
}

// --continue works with -p. The JSON has the cost of this run alone, and the chat goes on from its saved cost.
func TestPrintModeContinuesTheNewestChat(t *testing.T) {
	events := shared.NewObservedEventLogService(discardEventLog{}, shared.NewPassThroughEventRedactor())
	agentService := &spendingAgent{printModeAgent: printModeAgent{events: events}}
	chats := &fakeChatService{chatToContinue: oldChat()}

	result := clitest.RunCommand(t, newChatPrintRoot(agentService, chats, events), "", "--continue", "-p", "go on", "--json")

	if result.ExitCode != 0 || agentService.usedSession.ID != "old-chat-id" || len(chats.continuedIDs) != 1 || chats.continuedIDs[0] != "" || chats.keptFreshModel {
		t.Fatalf("exit = %d, continued = %v, stderr = %q", result.ExitCode, chats.continuedIDs, result.Stderr)
	}
	if printedResult := decodeOnlyJSON(t, result.Stdout); printedResult.Cost.Chat.KnownUSD != 0.25 {
		t.Errorf("cost of this run = %v, want 0.25", printedResult.Cost.Chat.KnownUSD)
	}
	saved := chats.savedSessions[len(chats.savedSessions)-1].Usage
	if saved.CostUSD != 0.75 || len(saved.PhaseCosts) != 2 || saved.PhaseCosts[1].CostUSD != 2 || chats.closedChatCount != 1 {
		t.Errorf("saved usage = %+v, closed = %d; want $0.75, the build of before and the new run", saved, chats.closedChatCount)
	}
}

func TestPrintModeContinueKeepsTheNamedModelAndReportsAMissingChat(t *testing.T) {
	events := shared.NewObservedEventLogService(discardEventLog{}, shared.NewPassThroughEventRedactor())
	chats := &fakeChatService{continueError: agenterrors.NewErrNoSavedChat()}
	agentService := &spendingAgent{printModeAgent: printModeAgent{events: events}}

	result := clitest.RunCommand(t, newChatPrintRoot(agentService, chats, events), "", "--continue", "--model", "openai/gpt-5", "-p", "go on", "--json")

	if result.ExitCode != sharederrors.ExitCodeNotFound || !chats.keptFreshModel || agentService.usedModel != "openai/gpt-5" {
		t.Errorf("exit = %d, kept the named model = %v (%q)", result.ExitCode, chats.keptFreshModel, agentService.usedModel)
	}
	if agentService.usedSession != nil || decodeOnlyJSON(t, result.Stdout).ExitCode != sharederrors.ExitCodeNotFound {
		t.Errorf("a turn ran without a chat, or the JSON hides the error: %s", result.Stdout)
	}
}
