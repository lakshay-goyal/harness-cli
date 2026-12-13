package agentcommands

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/services/shared"
)

// Timings and sizes of the session screen.
const (
	spinnerInterval      = 120 * time.Millisecond
	exitConfirmWindow    = 2 * time.Second
	maxLiveSubEvents     = 5
	maxLiveReasoningRows = 6
	maxInputRows         = 8
	inputPlaceholder     = `Try "every morning, email me a digest of new Hacker News posts about Go"`
)

// sessionDependencies are what the session screen calls. newTurnContext gives each turn a context the user can
// cancel with Esc, under the command's own context.
type sessionDependencies struct {
	agentService   agent.AgentService
	loginService   shared.LoginService
	version        string
	folder         string
	model          string
	newTurnContext func() (context.Context, context.CancelFunc)
	memoryService  agent.MemoryService // nil: /memory says memory is off
	reflectOnExit  bool
}

// Messages the screen sends to itself.
type (
	spinnerTickMessage struct{}
	printDoneMessage   struct{}
)

// sessionModel is the whole state of the session screen. Only Update changes it.
type sessionModel struct {
	dependencies sessionDependencies
	styles       sessionStyles
	sender       *messageSender
	session      *agent.Session
	input        textarea.Model
	width        int
	loggedIn     bool

	busy          bool
	turnStartedAt time.Time
	cancelTurn    context.CancelFunc
	spinnerFrame  int
	reasoning     strings.Builder
	streamedText  strings.Builder
	runningTool   *agent.ToolCall
	subEvents     []string
	usage         agent.SessionUsage

	question   *questionPanel
	loginInput *textinput.Model
	// loginStep is which box /login shows: the key, the model or the framework (loginStepKey …).
	loginStep int
	// loginKey holds the typed key while the login box asks for the model and the framework.
	loginKey string
	// loginModel holds the typed model while the login box asks for the framework.
	loginModel string

	// pendingModel is a model saved by /login while a turn or reflection ran; it is switched to when that ends.
	pendingModel string

	history          []string
	historyIndex     int
	exitArmedAt      time.Time
	footerNotice     string
	pendingOutput    []string
	printInFlight    bool
	quitAfterPrinted bool
}

// newSessionModel builds the screen and queues the welcome header.
func newSessionModel(dependencies sessionDependencies, sender *messageSender) *sessionModel {
	model := &sessionModel{
		dependencies: dependencies,
		styles:       newSessionStyles(),
		sender:       sender,
		session:      dependencies.agentService.NewSession(dependencies.model),
		input:        newPromptInput(),
		width:        80,
	}
	_, keyError := dependencies.loginService.SavedOpenRouterAPIKey()
	model.loggedIn = keyError == nil
	model.print(renderWelcome(model.styles, dependencies.version, dependencies.model, dependencies.folder, model.loggedIn))
	return model
}

// newPromptInput builds the prompt box: "❯ " on the first line, Enter sends, Ctrl-J or Alt-Enter adds a line.
func newPromptInput() textarea.Model {
	input := textarea.New()
	input.Placeholder = inputPlaceholder
	input.ShowLineNumbers = false
	input.CharLimit = 0
	input.SetHeight(1)
	input.MaxHeight = maxInputRows
	input.SetPromptFunc(2, func(lineIndex int) string {
		if lineIndex == 0 {
			return glyphPrompt + " "
		}
		return "  "
	})
	input.FocusedStyle.CursorLine = input.FocusedStyle.Base
	input.FocusedStyle.Placeholder = newSessionStyles().faint
	input.KeyMap.InsertNewline.SetKeys("ctrl+j", "alt+enter")
	input.Focus()
	return input
}

// Init prints the header and starts the cursor blinking.
func (model *sessionModel) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, model.flushOutput())
}

// Update handles one message and then prints whatever it queued for the scrollback.
func (model *sessionModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	command := model.route(message)
	if model.quitAfterPrinted && !model.printInFlight && len(model.pendingOutput) == 0 {
		return model, tea.Quit
	}
	return model, tea.Batch(command, model.flushOutput())
}

// route sends each kind of message to its handler.
func (model *sessionModel) route(message tea.Msg) tea.Cmd {
	switch typed := message.(type) {
	case tea.WindowSizeMsg:
		model.width = typed.Width
		model.input.SetWidth(safeWidth(typed.Width - 2))
		return nil
	case tea.KeyMsg:
		return model.handleKey(typed)
	case spinnerTickMessage:
		return model.handleSpinnerTick()
	case printDoneMessage:
		model.printInFlight = false
		return nil
	case turnFinishedMessage:
		return model.handleTurnFinished(typed.err)
	case loginFinishedMessage:
		return model.handleLoginFinished(typed)
	case reflectionFinishedMessage:
		return model.handleReflectionFinished(typed)
	case compactionFinishedMessage:
		return model.handleCompactionFinished(typed)
	default:
		return model.routeAgentMessage(message)
	}
}

// routeAgentMessage handles what the agent's goroutine reports while a turn runs.
func (model *sessionModel) routeAgentMessage(message tea.Msg) tea.Cmd {
	switch typed := message.(type) {
	case reasoningDeltaMessage:
		model.reasoning.WriteString(typed.text)
	case textDeltaMessage:
		model.commitReasoning()
		model.streamedText.WriteString(typed.text)
	case modelCallFinishedMessage:
		model.commitStreams()
		model.usage = typed.usage
	case toolStartedMessage:
		model.commitStreams()
		call := typed.call
		model.runningTool = &call
		model.subEvents = nil
	case toolFinishedMessage:
		model.handleToolFinished(typed.call, typed.result)
	case subEventMessage:
		model.addSubEvent(typed.line)
	case questionMessage:
		model.commitStreams()
		model.question = newQuestionPanel(typed.question, typed.reply, model.width)
	default:
		return model.forwardToInput(message)
	}
	return nil
}

// forwardToInput lets the prompt box handle its own blink messages.
func (model *sessionModel) forwardToInput(message tea.Msg) tea.Cmd {
	var command tea.Cmd
	model.input, command = model.input.Update(message)
	return command
}

// handleSpinnerTick turns the star while a turn runs.
func (model *sessionModel) handleSpinnerTick() tea.Cmd {
	if !model.busy {
		return nil
	}
	model.spinnerFrame++
	return spinnerTick()
}

// spinnerTick schedules the next turn of the star.
func spinnerTick() tea.Cmd {
	return tea.Tick(spinnerInterval, func(time.Time) tea.Msg { return spinnerTickMessage{} })
}

// handleToolFinished keeps the call and its result in the scrollback with a green or red bullet.
func (model *sessionModel) handleToolFinished(call agent.ToolCall, result agent.ToolResult) {
	bullet := model.styles.bulletDone
	if result.IsError {
		bullet = model.styles.bulletError
	}
	model.print(renderToolCall(model.styles, call, bullet) + "\n" + renderToolResult(model.styles, result, model.width))
	model.runningTool = nil
	model.subEvents = nil
}

// addSubEvent keeps the last few progress lines of the running tool.
func (model *sessionModel) addSubEvent(line string) {
	if model.runningTool == nil {
		return
	}
	model.subEvents = append(model.subEvents, line)
	if len(model.subEvents) > maxLiveSubEvents {
		model.subEvents = model.subEvents[len(model.subEvents)-maxLiveSubEvents:]
	}
}

// handleTurnFinished ends the turn: it keeps what was streamed, closes an open question and reports how it ended.
func (model *sessionModel) handleTurnFinished(err error) tea.Cmd {
	model.commitStreams()
	model.busy = false
	model.switchToPendingModel()
	model.runningTool = nil
	model.subEvents = nil
	model.closeQuestion()
	if model.cancelTurn != nil {
		model.cancelTurn()
		model.cancelTurn = nil
	}
	var cancelledError *agenterrors.ErrAgentTurnCancelled
	var notLoggedInError *sharederrors.ErrNotLoggedIn
	switch {
	case err == nil:
	case errors.As(err, &cancelledError):
		model.print(model.styles.errorText.Render(resultIndent + "Interrupted · What should Forge do instead?"))
	case errors.As(err, &notLoggedInError):
		model.loggedIn = false
		model.print(renderErrorLine(model.styles, "Not logged in. Type /login to save your OpenRouter API key."))
	default:
		model.print(renderErrorLine(model.styles, err.Error()))
	}
	return nil
}

// switchToPendingModel switches the session to the model /login saved while the session was busy.
func (model *sessionModel) switchToPendingModel() {
	if model.pendingModel == "" {
		return
	}
	model.session.Model = model.pendingModel
	model.pendingModel = ""
}

// closeQuestion answers an open question with "input closed", so the waiting service goroutine can return.
func (model *sessionModel) closeQuestion() {
	if model.question == nil {
		return
	}
	model.question.reply <- questionReply{err: sharederrors.NewErrPromptInputClosed(model.question.question.ID)}
	model.question = nil
}

// commitStreams moves the streamed reasoning and text into the scrollback.
func (model *sessionModel) commitStreams() {
	model.commitReasoning()
	if model.streamedText.Len() > 0 {
		model.print(renderAssistantText(model.styles, model.streamedText.String(), model.width))
		model.streamedText.Reset()
	}
}

// commitReasoning moves the streamed reasoning into the scrollback.
func (model *sessionModel) commitReasoning() {
	if model.reasoning.Len() == 0 {
		return
	}
	model.print(renderReasoning(model.styles, model.reasoning.String(), model.width))
	model.reasoning.Reset()
}

// print queues a block for the scrollback. Blank blocks are dropped.
func (model *sessionModel) print(block string) {
	if strings.TrimSpace(block) == "" {
		return
	}
	model.pendingOutput = append(model.pendingOutput, block)
}

// flushOutput prints the queued blocks above the live area. One print runs at a time and tells the screen when it
// is done, because Bubble Tea runs commands in parallel and two prints could otherwise swap places.
func (model *sessionModel) flushOutput() tea.Cmd {
	if model.printInFlight || len(model.pendingOutput) == 0 {
		return nil
	}
	text := strings.Join(model.pendingOutput, "\n\n") + "\n"
	model.pendingOutput = nil
	model.printInFlight = true
	return tea.Sequence(tea.Println(text), func() tea.Msg { return printDoneMessage{} })
}
