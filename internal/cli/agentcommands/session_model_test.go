package agentcommands

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/services/shared"
)

// fakeAgentService records the prompts it gets and finishes every turn with turnError. Each turn adds to the
// session's TurnCount like the real service. A reflection asks reflectionQuestion through the prompter when it is
// set, then returns reflectionOutcome and reflectionError.
type fakeAgentService struct {
	prompts            []string
	turnError          error
	reflections        int
	reflectionOutcome  agent.ReflectionOutcome
	reflectionError    error
	reflectionQuestion *sharedmodels.Question
	reflectionAnswer   sharedmodels.Answer
	compactRequests    []requests.CompactConversationRequest
	compactOutcome     agent.CompactionOutcome
	compactError       error
}

func (service *fakeAgentService) CompactSession(_ context.Context, _ *agent.Session, request requests.CompactConversationRequest) (agent.CompactionOutcome, error) {
	service.compactRequests = append(service.compactRequests, request)
	return service.compactOutcome, service.compactError
}

func (service *fakeAgentService) NewSession(model string) *agent.Session {
	return &agent.Session{Model: model, ReasoningEffort: agent.DefaultReasoningEffort}
}

func (service *fakeAgentService) RunTurn(_ context.Context, session *agent.Session, userPrompt string, _ shared.Prompter, observer agent.Observer) error {
	session.TurnCount++
	service.prompts = append(service.prompts, userPrompt)
	observer.TextDelta("answer")
	return service.turnError
}

func (service *fakeAgentService) ReflectOnSession(_ context.Context, session *agent.Session, prompter shared.Prompter) (agent.ReflectionOutcome, error) {
	service.reflections++
	if service.reflectionQuestion != nil {
		answer, err := prompter.Ask(*service.reflectionQuestion)
		if err != nil {
			return agent.ReflectionOutcome{}, err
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
func newTestScreen(agentService *fakeAgentService, loginService *fakeLoginService) (*sessionModel, *int) {
	cancelled := 0
	dependencies := sessionDependencies{
		agentService: agentService,
		loginService: loginService,
		version:      "test",
		folder:       "~/project",
		model:        "claude-opus-5-5",
		newTurnContext: func() (context.Context, context.CancelFunc) {
			turnContext, cancel := context.WithCancel(context.Background())
			return turnContext, func() { cancelled++; cancel() }
		},
	}
	model := newSessionModel(dependencies, &messageSender{})
	model.pendingOutput = nil
	return model, &cancelled
}

// typeText types text into the screen and presses Enter.
func typeText(model *sessionModel, text string) tea.Cmd {
	model.route(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)})
	command := model.route(tea.KeyMsg{Type: tea.KeyEnter})
	return command
}

// printed is everything the screen queued for the scrollback. Tests drive route, not Update, so the queue is
// not flushed into print commands.
func printed(model *sessionModel) string {
	return strings.Join(model.pendingOutput, "\n")
}

// runTurnCommand finds and runs the command that runs the agent's turn, and returns its message.
func runTurnCommand(t *testing.T, model *sessionModel) tea.Msg {
	t.Helper()
	turnContext, cancel := model.dependencies.newTurnContext()
	defer cancel()
	prompt := model.history[len(model.history)-1]
	err := model.dependencies.agentService.RunTurn(turnContext, model.session, prompt, newScreenPrompter(turnContext, model.sender), screenObserver{sender: model.sender})
	return turnFinishedMessage{err: err}
}

func TestSessionStartsWithTheWelcomeHeader(t *testing.T) {
	dependencies := sessionDependencies{agentService: &fakeAgentService{}, loginService: &fakeLoginService{savedKey: "k"},
		version: "1.2.3", folder: "~/digest", model: "claude-opus-5-5"}

	model := newSessionModel(dependencies, &messageSender{})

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
	model.pendingOutput = nil

	typeText(model, "build me a digest")

	if model.busy || !strings.Contains(printed(model), "/login") {
		t.Fatalf("busy = %v, printed = %q; want no turn and a /login hint", model.busy, printed(model))
	}
}

func TestPromptStartsATurnAndShowsThePromptInTheScrollback(t *testing.T) {
	agentService := &fakeAgentService{}
	model, _ := newTestScreen(agentService, &fakeLoginService{savedKey: "k"})

	command := typeText(model, "build me a digest")

	if !model.busy || command == nil {
		t.Fatalf("busy = %v, command = %v; want a running turn", model.busy, command)
	}
	if !strings.Contains(printed(model), "build me a digest") || model.input.Value() != "" {
		t.Fatalf("printed = %q, input = %q; want the prompt in the scrollback and an empty box", printed(model), model.input.Value())
	}
	model.route(runTurnCommand(t, model))
	if model.busy || len(agentService.prompts) != 1 {
		t.Fatalf("busy = %v, prompts = %v; want one finished turn", model.busy, agentService.prompts)
	}
}

func TestPromptWhileBusyIsKeptAndNotSent(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "first")

	typeText(model, "second")

	if model.input.Value() != "second" || !strings.Contains(model.footerNotice, "esc") {
		t.Fatalf("input = %q, notice = %q; want the text kept and an esc hint", model.input.Value(), model.footerNotice)
	}
}

func TestEscInterruptsTheRunningTurn(t *testing.T) {
	model, cancelled := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "go")

	model.route(tea.KeyMsg{Type: tea.KeyEsc})
	model.route(turnFinishedMessage{err: agenterrors.NewErrAgentTurnCancelled()})

	if *cancelled == 0 || model.busy || !strings.Contains(printed(model), "Interrupted") {
		t.Fatalf("cancelled = %d, busy = %v, printed = %q", *cancelled, model.busy, printed(model))
	}
}

func TestStreamedReasoningTextAndToolsLandInTheScrollbackInOrder(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "go")
	model.pendingOutput = nil
	call := agent.ToolCall{ID: "c1", Name: "run_build", Arguments: "{}"}

	model.route(reasoningDeltaMessage{text: "I should build."})
	liveView := model.View()
	model.route(toolStartedMessage{call: call})
	model.route(subEventMessage{line: "writing node fetch_posts"})
	runningView := model.View()
	model.route(toolFinishedMessage{call: call, result: agent.ToolResult{Text: "built 3 nodes"}})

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
	reply := make(chan questionReply, 1)
	question := sharedmodels.Question{ID: "inbox", Text: "Which inbox?", Kind: sharedmodels.QuestionKindSingleChoice,
		Options: []sharedmodels.QuestionOption{{Value: "work"}, {Value: "home"}}}

	model.route(questionMessage{question: question, reply: reply})
	shownView := model.View()
	model.route(tea.KeyMsg{Type: tea.KeyDown})
	model.route(tea.KeyMsg{Type: tea.KeyEnter})

	answered := <-reply
	if !strings.Contains(shownView, "Which inbox?") || answered.err != nil || strings.Join(answered.answer.Values, ",") != "home" {
		t.Fatalf("view = %q, answer = %+v", shownView, answered)
	}
	if model.question != nil {
		t.Fatal("the question panel stayed open after the answer")
	}
}

func TestTurnEndingWhileAQuestionIsOpenClosesItWithInputClosed(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	reply := make(chan questionReply, 1)
	model.route(questionMessage{question: sharedmodels.Question{ID: "q", Text: "Name?"}, reply: reply})

	model.route(turnFinishedMessage{})

	answered := <-reply
	var inputClosed *sharederrors.ErrPromptInputClosed
	if !errors.As(answered.err, &inputClosed) || model.question != nil {
		t.Fatalf("reply = %+v, want ErrPromptInputClosed and no open panel", answered)
	}
}

func TestScreenPrompterGivesUpWhenTheTurnEnds(t *testing.T) {
	turnContext, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := newScreenPrompter(turnContext, &messageSender{}).Ask(sharedmodels.Question{ID: "q"})

	var inputClosed *sharederrors.ErrPromptInputClosed
	if !errors.As(err, &inputClosed) {
		t.Fatalf("Ask() error = %v, want ErrPromptInputClosed", err)
	}
}

func TestSlashCommandsChangeTheSession(t *testing.T) {
	testCases := []struct {
		name  string
		line  string
		check func(model *sessionModel) bool
	}{
		{name: "effort low", line: "/effort low", check: func(model *sessionModel) bool { return model.session.ReasoningEffort == "low" }},
		{name: "effort off", line: "/effort off", check: func(model *sessionModel) bool { return model.session.ReasoningEffort == "" }},
		{name: "bad effort", line: "/effort extreme", check: func(model *sessionModel) bool {
			return model.session.ReasoningEffort == agent.DefaultReasoningEffort && strings.Contains(printed(model), "must be one of")
		}},
		{name: "model", line: "/model anthropic/claude-sonnet-5.5", check: func(model *sessionModel) bool {
			return model.session.Model == "anthropic/claude-sonnet-5.5"
		}},
		{name: "tools", line: "/tools", check: func(model *sessionModel) bool { return strings.Contains(printed(model), "run_build") }},
		{name: "help", line: "/help", check: func(model *sessionModel) bool { return strings.Contains(printed(model), "/effort") }},
		{name: "unknown", line: "/deploy", check: func(model *sessionModel) bool { return strings.Contains(printed(model), "Unknown command /deploy") }},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			agentService := &fakeAgentService{}
			model, _ := newTestScreen(agentService, &fakeLoginService{savedKey: "k"})

			typeText(model, testCase.line)

			if !testCase.check(model) || len(agentService.prompts) != 0 {
				t.Fatalf("after %q: session = %+v, printed = %q", testCase.line, model.session, printed(model))
			}
		})
	}
}

func TestClearStartsANewConversation(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	previousSession := model.session
	model.usage = agent.SessionUsage{CostUSD: 1}

	typeText(model, "/clear")

	if model.session == previousSession || model.usage.CostUSD != 0 {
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
	model.route(tea.KeyMsg{Type: tea.KeyEnter})
	frameworkView := model.View()
	command := model.route(tea.KeyMsg{Type: tea.KeyEnter})
	model.route(command())

	if len(loginService.loginCalls) != 1 || loginService.loginCalls[0] != secretKey || !model.loggedIn {
		t.Fatalf("login calls = %d, logged in = %v", len(loginService.loginCalls), model.loggedIn)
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
	model.loginInput.SetValue("")
	typeText(model, "deepseek/deepseek-r1")
	command := model.route(tea.KeyMsg{Type: tea.KeyEnter})
	model.route(command())

	if loginService.loginModels[0] != "deepseek/deepseek-r1" || model.session.Model != "deepseek/deepseek-r1" {
		t.Fatalf("saved model = %q, session model = %q", loginService.loginModels[0], model.session.Model)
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
	model.loginInput.SetValue("")
	typeText(model, "deep seek")
	command := model.route(tea.KeyMsg{Type: tea.KeyEnter})

	if command != nil || len(loginService.loginCalls) != 0 || model.loggedIn {
		t.Fatalf("login calls = %v, logged in = %v; want a refusal before OpenRouter", loginService.loginCalls, model.loggedIn)
	}
}

func TestLoginBoxSavesATypedFrameworkAndConfirmsIt(t *testing.T) {
	loginService := &fakeLoginService{}
	model, _ := newTestScreen(&fakeAgentService{}, loginService)

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	model.route(tea.KeyMsg{Type: tea.KeyEnter})
	model.loginInput.SetValue("")
	command := typeText(model, "LangGraph")
	model.route(command())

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
	model.route(tea.KeyMsg{Type: tea.KeyEnter})
	model.loginInput.SetValue("")
	command := typeText(model, "cobol")

	if command != nil || len(loginService.loginCalls) != 0 || model.loggedIn {
		t.Fatalf("login calls = %v, logged in = %v; want a refusal before OpenRouter", loginService.loginCalls, model.loggedIn)
	}
	if !strings.Contains(printed(model), "must be one of") {
		t.Errorf("printed = %q, want the frameworks listed", printed(model))
	}
}

func TestLoginBoxEscOnTheFrameworkStepForgetsTheKeyAndModel(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{})

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	model.route(tea.KeyMsg{Type: tea.KeyEnter})
	model.route(tea.KeyMsg{Type: tea.KeyEsc})

	if model.loginInput != nil || model.loginKey != "" || model.loginModel != "" || model.loginStep != loginStepKey {
		t.Fatalf("login box open = %v, kept key = %v, kept model = %q, step = %d",
			model.loginInput != nil, model.loginKey != "", model.loginModel, model.loginStep)
	}
}

func TestLoginBoxEscOnTheModelStepForgetsTheKey(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{})

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	model.route(tea.KeyMsg{Type: tea.KeyEsc})

	if model.loginInput != nil || model.loginKey != "" {
		t.Fatalf("login box open = %v, kept key = %v", model.loginInput != nil, model.loginKey != "")
	}
}

func TestLoginBoxReportsARejectedKey(t *testing.T) {
	loginService := &fakeLoginService{loginError: sharederrors.NewErrInvalidInput("api_key", "OpenRouter refused the key")}
	model, _ := newTestScreen(&fakeAgentService{}, loginService)

	typeText(model, "/login")
	typeText(model, "sk-or-v1-0123456789abcdef")
	model.route(tea.KeyMsg{Type: tea.KeyEnter})
	command := model.route(tea.KeyMsg{Type: tea.KeyEnter})
	model.route(command())

	if model.loggedIn || !strings.Contains(printed(model), "refused") {
		t.Fatalf("logged in = %v, printed = %q", model.loggedIn, printed(model))
	}
}

func TestControlCTwiceQuitsAndOnceOnlyWarns(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})

	_, first := model.Update(tea.KeyMsg{Type: tea.KeyCtrlC})
	warning := model.footerNotice
	_, second := model.Update(tea.KeyMsg{Type: tea.KeyCtrlC})

	if !strings.Contains(warning, "again") || !isQuit(second) || isQuit(first) {
		t.Fatalf("warning = %q, first quits = %v, second quits = %v", warning, isQuit(first), isQuit(second))
	}
}

func TestExitDuringATurnCancelsItReleasesTheQuestionAndQuitsAfterPrinting(t *testing.T) {
	model, cancelled := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "go")
	reply := make(chan questionReply, 1)
	model.route(questionMessage{question: sharedmodels.Question{ID: "q", Text: "Name?"}, reply: reply})
	model.print("the last answer")

	model.route(tea.KeyMsg{Type: tea.KeyEsc})
	model.route(tea.KeyMsg{Type: tea.KeyCtrlD})
	_, printing := model.Update(subEventMessage{})
	_, afterPrint := model.Update(printDoneMessage{})

	answered := <-reply
	if *cancelled == 0 || answered.err == nil {
		t.Fatalf("cancelled = %d, question reply = %+v; want the turn cancelled and the question released", *cancelled, answered)
	}
	if isQuit(printing) || !isQuit(afterPrint) {
		t.Fatalf("quit while printing = %v, quit after = %v; want quit only once the output is printed", isQuit(printing), isQuit(afterPrint))
	}
}

func TestUpArrowRecallsTheLastPrompt(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	typeText(model, "/tools")

	model.route(tea.KeyMsg{Type: tea.KeyUp})

	if model.input.Value() != "/tools" {
		t.Fatalf("input = %q, want the last prompt", model.input.Value())
	}
}

func TestFooterShowsModelEffortAndCost(t *testing.T) {
	model, _ := newTestScreen(&fakeAgentService{}, &fakeLoginService{savedKey: "k"})
	model.route(tea.WindowSizeMsg{Width: 120, Height: 40})
	model.route(modelCallFinishedMessage{usage: agent.SessionUsage{CostUSD: 0.126}})

	view := model.View()

	for _, want := range []string{"claude-opus-5-5", "high", "$0.13", glyphPrompt} {
		if !strings.Contains(view, want) {
			t.Fatalf("view = %q, want %q in it", view, want)
		}
	}
}

func TestSanitizeScreenTextDropsEscapeSequences(t *testing.T) {
	cleaned := sanitizeScreenText("ok\x1b]52;c;aGFjaw==\x07\x1b[2J line\nnext\tcol")

	if strings.ContainsRune(cleaned, '\x1b') || strings.ContainsRune(cleaned, '\x07') || !strings.Contains(cleaned, "\nnext\tcol") {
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
	call := agent.ToolCall{ID: "c1", Name: "evil\x1b]52;c;aGFjaw==\x07tool"}

	model.route(toolFinishedMessage{call: call, result: agent.ToolResult{Text: "x", IsError: true}})
	model.route(turnFinishedMessage{err: errors.New("bad gateway \x1b[2J")})

	if strings.Contains(printed(model), "\x1b]52") || strings.Contains(printed(model), "\x1b[2J") {
		t.Fatalf("printed = %q, want no escape sequences from the model or the server", printed(model))
	}
}
