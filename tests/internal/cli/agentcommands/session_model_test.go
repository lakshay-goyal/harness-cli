package agentcommands_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	agentcommands "harness_cli/internal/cli/agentcommands"
	"harness_cli/internal/types"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/agent"
)

// fakeAgentService records the prompts it gets and finishes every turn with turnError. Each turn adds to the
// session's TurnCount like the real service. A reflection asks reflectionQuestion through the prompter when it is
// set, then returns reflectionOutcome and reflectionError.
type fakeAgentService struct {
	prompts            []string
	turnError          error
	reflections        int
	reflectionOutcome  types.ReflectionOutcome
	reflectionError    error
	reflectionQuestion *sharedmodels.Question
	reflectionAnswer   sharedmodels.Answer
	compactRequests    []requests.CompactConversationRequest
	compactOutcome     types.CompactionOutcome
	compactError       error
}

func (service *fakeAgentService) CompactSession(_ context.Context, _ *types.Session, request requests.CompactConversationRequest) (types.CompactionOutcome, error) {
	service.compactRequests = append(service.compactRequests, request)
	return service.compactOutcome, service.compactError
}

func (service *fakeAgentService) NewSession(model string) *types.Session {
	return &types.Session{Model: model, ReasoningEffort: agent.DefaultReasoningEffort}
}

func (service *fakeAgentService) RunTurn(_ context.Context, session *types.Session, userPrompt string, _ types.Prompter, observer types.Observer) error {
	session.TurnCount++
	service.prompts = append(service.prompts, userPrompt)
	observer.TextDelta("answer")
	return service.turnError
}

func (service *fakeAgentService) ReflectOnSession(_ context.Context, session *types.Session, prompter types.Prompter) (types.ReflectionOutcome, error) {
	service.reflections++
	if service.reflectionQuestion != nil {
		answer, err := prompter.Ask(*service.reflectionQuestion)
		if err != nil {
			return types.ReflectionOutcome{}, err
		}
		service.reflectionAnswer = answer
	}
	session.ReflectedTurnCount = session.TurnCount
	return service.reflectionOutcome, service.reflectionError
}

func (service *fakeAgentService) ToolNames() []string {
	return []string{"project_status", "run_build"}
}

// fakeLoginService has a saved key when savedKey is not empty, and records the keys it was asked to save.
type fakeLoginService struct {
	savedKey        string
	loginCalls      []string
	loginModels     []string
	loginFrameworks []string
	loginError      error
}

func (service *fakeLoginService) Login(_ context.Context, request requests.LoginRequest) (sharedmodels.Credentials, error) {
	service.loginCalls = append(service.loginCalls, request.APIKey)
	service.loginModels = append(service.loginModels, request.Model)
	service.loginFrameworks = append(service.loginFrameworks, request.Framework)
	if service.loginError != nil {
		return sharedmodels.Credentials{}, service.loginError
	}
	return sharedmodels.Credentials{OpenRouterAPIKey: request.APIKey, Model: request.Model, Framework: request.Framework}, nil
}

func (service *fakeLoginService) SavedFramework() string {
	return intakemodels.FrameworkTypeScript
}

func (service *fakeLoginService) SavedAgentModel() string {
	return sharedmodels.DefaultAgentModel
}

func (service *fakeLoginService) SavedOpenRouterAPIKey() (string, error) {
	if service.savedKey == "" {
		return "", sharederrors.NewErrNotLoggedIn("/project")
	}
	return service.savedKey, nil
}

// newTestScreen builds the session screen on the fakes. cancelled counts how often a turn was cancelled.
func newTestScreen(agentService *fakeAgentService, loginService *fakeLoginService) (*agentcommands.SessionModel, *int) {
	cancelled := 0
	dependencies := types.SessionDependencies{
		AgentService: agentService,
		LoginService: loginService,
		Version:      "test",
		Folder:       "~/project",
		Model:        "claude-opus-5-5",
		NewTurnContext: func() (context.Context, context.CancelFunc) {
			turnContext, cancel := context.WithCancel(context.Background())
			return turnContext, func() { cancelled++; cancel() }
		},
	}
	model := agentcommands.NewSessionModel(dependencies, &agentcommands.MessageSender{})
	model.PendingOutput = nil
	return model, &cancelled
}

// typeText types text into the screen and presses Enter.
func typeText(model *agentcommands.SessionModel, text string) tea.Cmd {
	model.Route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
	command := model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	return command
}

// printed is everything the screen queued for the scrollback. Tests drive route, not Update, so the queue is
// not flushed into print commands.
func printed(model *agentcommands.SessionModel) string {
	return strings.Join(model.PendingOutput, "\n")
}

// runTurnCommand finds and runs the command that runs the agent's turn, and returns its message.
func runTurnCommand(t *testing.T, model *agentcommands.SessionModel) tea.Msg {
	t.Helper()
	turnContext, cancel := model.Dependencies.NewTurnContext()
	defer cancel()
	prompt := model.History[len(model.History)-1]
	err := model.Dependencies.AgentService.RunTurn(turnContext, model.Session, prompt, agentcommands.NewScreenPrompter(turnContext, model.Sender), agentcommands.ScreenObserver{Sender: model.Sender})
	return types.TurnFinishedMessage{Err: err}
}

func TestSessionStartsWithTheWelcomeHeader(t *testing.T) {
	dependencies := types.SessionDependencies{AgentService: &fakeAgentService{}, LoginService: &fakeLoginService{savedKey: "k"},
		Version: "1.2.3", Folder: "~/digest", Model: "claude-opus-5-5"}

	model := agentcommands.NewSessionModel(dependencies, &agentcommands.MessageSender{})

	header := printed(model)
	for _, want := range []string{"Forge", "1.2.3", "claude-opus-5-5", "~/digest"} {
		if !strings.Contains(header, want) {
			t.Fatalf("header = %q, want %q in it", header, want)
		}
	}
}

func TestPromptWithoutLoginTellsTheUserToLogInAndStartsNoTurn(t *testing.T) {
	agentService := &fakeAgentService{}
	model, _ := newTestScreen(agentService, &fakeLoginService{})
	model.PendingOutput = nil

	typeText(model, "build me a digest")

	if model.Busy || !strings.Contains(printed(model), "/login") {
		t.Fatalf("busy = %v, printed = %q; want no turn and a /login hint", model.Busy, printed(model))
	}
}

func TestPromptStartsATurnAndShowsThePromptInTheScrollback(t *testing.T) {
	agentService := &fakeAgentService{}
	model, _ := newTestScreen(agentService, &fakeLoginService{savedKey: "k"})

	command := typeText(model, "build me a digest")

	if !model.Busy || command == nil {
		t.Fatalf("busy = %v, command = %v; want a running turn", model.Busy, command)
	}
	if !strings.Contains(printed(model), "build me a digest") || model.Input.Value() != "" {
		t.Fatalf("printed = %q, input = %q; want the prompt in the scrollback and an empty box", printed(model), model.Input.Value())
	}
	model.Route(runTurnCommand(t, model))
	if model.Busy || len(agentService.prompts) != 1 {
		t.Fatalf("busy = %v, prompts = %v; want one finished turn", model.Busy, agentService.prompts)
	}
}

func TestPromptWhileBusyIsKeptAndNotSent(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "first")

	typeText(model, "second")

	if model.Input.Value() != "second" || !strings.Contains(model.FooterNotice, "esc") {
		t.Fatalf("input = %q, notice = %q; want the text kept and an esc hint", model.Input.Value(), model.FooterNotice)
	}
}

func TestEscInterruptsTheRunningTurn(t *testing.T) {
	model, cancelled := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "go")

	model.Route(tea.KeyMsg{Type: tea.KeyEsc})
	model.Route(types.TurnFinishedMessage{Err: agenterrors.NewErrAgentTurnCancelled()})

	if *cancelled == 0 || model.Busy || !strings.Contains(printed(model), "Interrupted") {
		t.Fatalf("cancelled = %d, busy = %v, printed = %q", *cancelled, model.Busy, printed(model))
	}
}

func TestStreamedReasoningTextAndToolsLandInTheScrollbackInOrder(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "go")
	model.PendingOutput = nil
	call := types.ToolCall{ID: "c1", Name: "run_build", Arguments: "{}"}

	model.Route(types.ReasoningDeltaMessage{Text: "I should build."})
	liveView := model.View()
	model.Route(types.ToolStartedMessage{Call: call})
	model.Route(types.SubEventMessage{Line: "writing node fetch_posts"})
	runningView := model.View()
	model.Route(types.ToolFinishedMessage{Call: call, Result: types.ToolResult{Text: "built 3 nodes"}})

	if !strings.Contains(liveView, "I should build.") || !strings.Contains(runningView, "writing node fetch_posts") {
		t.Fatalf("live view = %q, running view = %q", liveView, runningView)
	}
	output := printed(model)
	reasoningAt := strings.Index(output, "I should build.")
	resultAt := strings.Index(output, "built 3 nodes")
	if reasoningAt < 0 || resultAt < reasoningAt || !strings.Contains(output, "Run build") {
		t.Fatalf("printed = %q; want the reasoning, then the tool call and its result", output)
	}
}

func TestQuestionPanelAnswersTheWaitingToolWithTheChosenOption(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	reply := make(chan types.QuestionReply, 1)
	question := sharedmodels.Question{ID: "inbox", Text: "Which inbox?", Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{{Value: "work"}, {Value: "home"}}}

	model.Route(types.QuestionMessage{Question: question, Reply: reply})
	shownView := model.View()
	model.Route(tea.KeyMsg{Type: tea.KeyDown})
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if !strings.Contains(shownView, "Which inbox?") || answered.Err != nil || strings.Join(answered.Answer.Values, ",") != "home" {
		t.Fatalf("view = %q, answer = %+v", shownView, answered)
	}
	if model.Question != nil {
		t.Fatal("the question panel stayed open after the answer")
	}
}

func TestTurnEndingWhileAQuestionIsOpenClosesItWithInputClosed(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	reply := make(chan types.QuestionReply, 1)
	model.Route(types.QuestionMessage{Question: sharedmodels.Question{ID: "q", Text: "Name?"}, Reply: reply})

	model.Route(types.TurnFinishedMessage{})

	answered := <-reply
	var inputClosed *sharederrors.ErrPromptInputClosed
	if !errors.As(answered.Err, &inputClosed) || model.Question != nil {
		t.Fatalf("reply = %+v, want ErrPromptInputClosed and no open panel", answered)
	}
}

func TestScreenPrompterGivesUpWhenTheTurnEnds(t *testing.T) {
	turnContext, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := agentcommands.NewScreenPrompter(turnContext, &agentcommands.MessageSender{}).Ask(sharedmodels.Question{ID: "q"})

	var inputClosed *sharederrors.ErrPromptInputClosed
	if !errors.As(err, &inputClosed) {
		t.Fatalf("Ask() error = %v, want ErrPromptInputClosed", err)
	}
}

func TestSlashCommandsChangeTheSession(t *testing.T) {
	testCases := []struct {
		name  string
		line  string
		check func(model *agentcommands.SessionModel) bool
	}{
		{name: "effort low", line: "/effort low", check: func(model *agentcommands.SessionModel) bool { return model.Session.ReasoningEffort == "low" }},
		{name: "effort off", line: "/effort off", check: func(model *agentcommands.SessionModel) bool { return model.Session.ReasoningEffort == "" }},
		{name: "bad effort", line: "/effort extreme", check: func(model *agentcommands.SessionModel) bool {
			return model.Session.ReasoningEffort == agent.DefaultReasoningEffort && strings.Contains(printed(model), "must be one of")
		}},
		{name: "model", line: "/model anthropic/claude-sonnet-5.5", check: func(model *agentcommands.SessionModel) bool {
			return model.Session.Model == "anthropic/claude-sonnet-5.5"
		}},
		{name: "model with a chat variant", line: "/model deepseek/deepseek-r1:free", check: func(model *agentcommands.SessionModel) bool {
			return model.Session.Model == "deepseek/deepseek-r1:free"
		}},
		{name: "batch model is refused and the model is kept", line: "/model z-ai/glm-5.3-flash:batch", check: func(model *agentcommands.SessionModel) bool {
			return model.Session.Model != "z-ai/glm-5.3-flash:batch" &&
				strings.Contains(printed(model), "does not serve this variant for chat") &&
				strings.Contains(printed(model), "use z-ai/glm-5.3-flash instead")
		}},
		{name: "tools", line: "/tools", check: func(model *agentcommands.SessionModel) bool { return strings.Contains(printed(model), "run_build") }},
		{name: "help", line: "/help", check: func(model *agentcommands.SessionModel) bool { return strings.Contains(printed(model), "/effort") }},
		{name: "unknown", line: "/deploy", check: func(model *agentcommands.SessionModel) bool {
			return strings.Contains(printed(model), "Unknown command /deploy")
		}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			agentService := &fakeAgentService{}
			model, _ := newTestScreen(agentService, &fakeLoginService{savedKey: "k"})

			typeText(model, testCase.line)

			if !testCase.check(model) || len(agentService.prompts) != 0 {
				t.Fatalf("after %q: session = %+v, printed = %q", testCase.line, model.Session, printed(model))
			}
		})
	}
}

func TestClearStartsANewConversation(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	previousSession := model.Session
	model.Usage = types.SessionUsage{CostUSD: 1}

	typeText(model, "/clear")

	if model.Session == previousSession || model.Usage.CostUSD != 0 {
		t.Fatal("/clear kept the old conversation")
	}
}

func TestLoginBoxSavesTheKeyWithoutPrintingIt(t *testing.T) {
	loginService := &fakeLoginService{}
	model, _ := newTestScreen(&fakeAgentService{}, loginService)
	secretKey := "sk-or-v1-0123456789abcdef"

	typeText(model, "/login")
	maskedView := model.View()
	typeText(model, secretKey)
	modelView := model.View()
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	frameworkView := model.View()
	command := model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	model.Route(command())

	if len(loginService.loginCalls) != 1 || loginService.loginCalls[0] != secretKey || !model.LoggedIn {
		t.Fatalf("login calls = %d, logged in = %v", len(loginService.loginCalls), model.LoggedIn)
	}
	if loginService.loginModels[0] != "claude-opus-5-5" {
		t.Errorf("login model = %q, want the session's model kept by Enter", loginService.loginModels[0])
	}
	if loginService.loginFrameworks[0] != "typescript" {
		t.Errorf("login framework = %q, want the saved framework kept by Enter", loginService.loginFrameworks[0])
	}
	for _, screen := range []string{printed(model), model.View(), maskedView, modelView, frameworkView} {
		if strings.Contains(screen, secretKey) {
			t.Fatal("the API key reached the screen")
		}
	}
}

func TestLoginBoxSavesATypedModelAndSwitchesTheSessionToIt(t *testing.T) {
	loginService := &fakeLoginService{}
	model, _ := newTestScreen(&fakeAgentService{}, loginService)

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	model.LoginInput.SetValue("")
	typeText(model, "deepseek/deepseek-r1")
	command := model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	model.Route(command())

	if loginService.loginModels[0] != "deepseek/deepseek-r1" || model.Session.Model != "deepseek/deepseek-r1" {
		t.Fatalf("saved model = %q, session model = %q", loginService.loginModels[0], model.Session.Model)
	}
	if !strings.Contains(printed(model), "model deepseek/deepseek-r1") {
		t.Errorf("printed = %q, want the model confirmed", printed(model))
	}
}

func TestLoginBoxRefusesABadModelWithoutCallingOpenRouter(t *testing.T) {
	loginService := &fakeLoginService{}
	model, _ := newTestScreen(&fakeAgentService{}, loginService)

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	model.LoginInput.SetValue("")
	typeText(model, "deep seek")
	command := model.Route(tea.KeyMsg{Type: tea.KeyEnter})

	if command != nil || len(loginService.loginCalls) != 0 || model.LoggedIn {
		t.Fatalf("login calls = %v, logged in = %v; want a refusal before OpenRouter", loginService.loginCalls, model.LoggedIn)
	}
}

func TestLoginBoxSavesATypedFrameworkAndConfirmsIt(t *testing.T) {
	loginService := &fakeLoginService{}
	model, _ := newTestScreen(&fakeAgentService{}, loginService)

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	model.LoginInput.SetValue("")
	command := typeText(model, "LangGraph")
	model.Route(command())

	if len(loginService.loginFrameworks) != 1 || loginService.loginFrameworks[0] != "langgraph" {
		t.Fatalf("saved frameworks = %v, want [langgraph]", loginService.loginFrameworks)
	}
	if !strings.Contains(printed(model), "framework langgraph") {
		t.Errorf("printed = %q, want the framework confirmed", printed(model))
	}
}

func TestLoginBoxRefusesAnUnknownFrameworkWithoutCallingOpenRouter(t *testing.T) {
	loginService := &fakeLoginService{}
	model, _ := newTestScreen(&fakeAgentService{}, loginService)

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	model.LoginInput.SetValue("")
	command := typeText(model, "cobol")

	if command != nil || len(loginService.loginCalls) != 0 || model.LoggedIn {
		t.Fatalf("login calls = %v, logged in = %v; want a refusal before OpenRouter", loginService.loginCalls, model.LoggedIn)
	}
	if !strings.Contains(printed(model), "must be one of") {
		t.Errorf("printed = %q, want the frameworks listed", printed(model))
	}
}

func TestLoginBoxEscOnTheFrameworkStepForgetsTheKeyAndModel(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{})

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	model.Route(tea.KeyMsg{Type: tea.KeyEsc})

	if model.LoginInput != nil || model.LoginKey != "" || model.LoginModel != "" || model.LoginStep != agentcommands.LoginStepKey {
		t.Fatalf("login box open = %v, kept key = %v, kept model = %q, step = %d",
			model.LoginInput != nil, model.LoginKey != "", model.LoginModel, model.LoginStep)
	}
}

func TestLoginBoxEscOnTheModelStepForgetsTheKey(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{})

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	model.Route(tea.KeyMsg{Type: tea.KeyEsc})

	if model.LoginInput != nil || model.LoginKey != "" {
		t.Fatalf("login box open = %v, kept key = %v", model.LoginInput != nil, model.LoginKey != "")
	}
}

func TestLoginBoxReportsARejectedKey(t *testing.T) {
	loginService := &fakeLoginService{loginError: sharederrors.NewErrInvalidInput("api_key", "OpenRouter refused the key")}
	model, _ := newTestScreen(&fakeAgentService{}, loginService)

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	command := model.Route(tea.KeyMsg{Type: tea.KeyEnter})
	model.Route(command())

	if model.LoggedIn || !strings.Contains(printed(model), "refused") {
		t.Fatalf("logged in = %v, printed = %q", model.LoggedIn, printed(model))
	}
}

func TestControlCTwiceQuitsAndOnceOnlyWarns(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})

	_, first := model.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	warning := model.FooterNotice
	_, second := model.Update(tea.KeyMsg{Type: tea.KeyCtrlC})

	if !strings.Contains(warning, "again") || !isQuit(second) || isQuit(first) {
		t.Fatalf("warning = %q, first quits = %v, second quits = %v", warning, isQuit(first), isQuit(second))
	}
}

func TestExitDuringATurnCancelsItReleasesTheQuestionAndQuitsAfterPrinting(t *testing.T) {
	model, cancelled := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "go")
	reply := make(chan types.QuestionReply, 1)
	model.Route(types.QuestionMessage{Question: sharedmodels.Question{ID: "q", Text: "Name?"}, Reply: reply})
	model.Print("the last answer")

	model.Route(tea.KeyMsg{Type: tea.KeyEsc})
	model.Route(tea.KeyMsg{Type: tea.KeyCtrlD})
	_, printing := model.Update(types.SubEventMessage{})
	_, afterPrint := model.Update(types.PrintDoneMessage{})

	answered := <-reply
	if *cancelled == 0 || answered.Err == nil {
		t.Fatalf("cancelled = %d, question reply = %+v; want the turn cancelled and the question released", *cancelled, answered)
	}
	if isQuit(printing) || !isQuit(afterPrint) {
		t.Fatalf("quit while printing = %v, quit after = %v; want quit only once the output is printed", isQuit(printing), isQuit(afterPrint))
	}
}

func TestUpArrowRecallsTheLastPrompt(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "/tools")

	model.Route(tea.KeyMsg{Type: tea.KeyUp})

	if model.Input.Value() != "/tools" {
		t.Fatalf("input = %q, want the last prompt", model.Input.Value())
	}
}

func TestFooterShowsModelEffortAndCost(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	model.Route(tea.WindowSizeMsg{Width: 120, Height: 40})
	model.Route(types.ModelCallFinishedMessage{Usage: types.SessionUsage{CostUSD: 0.126}})

	view := model.View()

	for _, want := range []string{"claude-opus-5-5", agent.DefaultReasoningEffort, "$0.13", agentcommands.GlyphPrompt} {
		if !strings.Contains(view, want) {
			t.Fatalf("view = %q, want %q in it", view, want)
		}
	}
}

func TestSanitizeScreenTextDropsEscapeSequences(t *testing.T) {
	cleaned := agentcommands.SanitizeScreenText("ok\x1b]52;c;aGFjaw==\x07\x1b[2J\u202e\u2066 line\nnext\tcol")

	if strings.ContainsRune(cleaned, '\x1b') || strings.ContainsAny(cleaned, "\x07\u202e\u2066") || !strings.Contains(cleaned, "\nnext\tcol") {
		t.Fatalf("sanitizeScreenText() = %q", cleaned)
	}
}

// isQuit reports whether a command (possibly a batch) asks Bubble Tea to quit.
func isQuit(command tea.Cmd) bool {
	if command == nil {
		return false
	}
	message := command()
	if _, quits := message.(tea.QuitMsg); quits {
		return true
	}
	batch, isBatch := message.(tea.BatchMsg)
	if !isBatch {
		return false
	}
	for _, inner := range batch {
		if isQuit(inner) {
			return true
		}
	}
	return false
}

func TestToolNamesAndErrorsAreDrawnWithoutEscapeSequences(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "go")
	call := types.ToolCall{ID: "c1", Name: "evil\x1b]52;c;aGFjaw==\x07tool"}

	model.Route(types.ToolFinishedMessage{Call: call, Result: types.ToolResult{Text: "x", IsError: true}})
	model.Route(types.TurnFinishedMessage{Err: errors.New("bad gateway \x1b[2J")})

	if strings.Contains(printed(model), "\x1b]52") || strings.Contains(printed(model), "\x1b[2J") {
		t.Fatalf("printed = %q, want no escape sequences from the model or the server", printed(model))
	}
}

// A notice from Forge itself stays in the scrollback, with control characters removed.
func TestANoticeStaysOnScreen(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	model.PendingOutput = nil

	model.Route(types.NoticeMessage{Text: "Framework: crewai (from your login)\x1b[2J"})

	output := printed(model)
	if !strings.Contains(output, "Framework: crewai (from your login)") || strings.Contains(output, "\x1b[2J") {
		t.Errorf("printed = %q, want the notice without the escape sequence", output)
	}
}

// A turn that ends with an error says where the details are; a turn the person stopped does not.
func TestOnlyAFailedTurnPointsToTheLogs(t *testing.T) {
	testCases := []struct {
		name      string
		turnError error
		want      bool
	}{
		{name: "failed", turnError: errors.New("bad gateway"), want: true},
		{name: "finished", turnError: nil, want: false},
		{name: "interrupted", turnError: agenterrors.NewErrAgentTurnCancelled(), want: false},
		{name: "not logged in", turnError: sharederrors.NewErrNotLoggedIn("/project"), want: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
			typeText(model, "go")

			model.Route(types.TurnFinishedMessage{Err: testCase.turnError})

			if got := strings.Contains(printed(model), "Details: /logs"); got != testCase.want {
				t.Fatalf("printed = %q, points to /logs = %v, want %v", printed(model), got, testCase.want)
			}
		})
	}
}
