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

// SessionDependencies are what the session screen calls. newTurnContext gives each turn a context the user can
// cancel with Esc, under the command's own context.
type SessionDependencies struct {
	AgentService   agent.AgentService
	LoginService   shared.LoginService
	Version        string
	Folder         string
	Model          string
	NewTurnContext func() (context.Context, context.CancelFunc)
	MemoryService  agent.MemoryService // nil: /memory says memory is off
	ReflectOnExit  bool
}

// Messages the screen sends to itself.
type (
	spinnerTickMessage struct{}
	// PrintDoneMessage tells the screen the queued output has been printed.
	PrintDoneMessage struct{}
)

// SessionModel is the whole state of the session screen. Only Update changes it.
type SessionModel struct {
	Dependencies SessionDependencies
	styles       sessionStyles
	Sender       *MessageSender
	Session      *agent.Session
	Input        textarea.Model
	width        int
	LoggedIn     bool

	Busy          bool
	turnStartedAt time.Time
	CancelTurn    context.CancelFunc
	spinnerFrame  int
	reasoning     strings.Builder
	streamedText  strings.Builder
	runningTool   *agent.ToolCall
	subEvents     []string
	Usage         agent.SessionUsage

	Question   *questionPanel
	LoginInput *textinput.Model
	// loginStep is which box /login shows: the key, the model or the framework (loginStepKey …).
	LoginStep int
	// loginKey holds the typed key while the login box asks for the model and the framework.
	LoginKey string
	// loginModel holds the typed model while the login box asks for the framework.
	LoginModel string

	// pendingModel is a model saved by /login while a turn or reflection ran; it is switched to when that ends.
	pendingModel string

	History          []string
	historyIndex     int
	exitArmedAt      time.Time
	FooterNotice     string
	PendingOutput    []string
	printInFlight    bool
	QuitAfterPrinted bool
}

// NewSessionModel builds the screen and queues the welcome header.
func NewSessionModel(dependencies SessionDependencies, sender *MessageSender) *SessionModel {
	model := &SessionModel{
		Dependencies: dependencies,
		styles:       newSessionStyles(),
		Sender:       sender,
		Session:      dependencies.AgentService.NewSession(dependencies.Model),
		Input:        newPromptInput(),
		width:        80,
	}
	_, keyError := dependencies.LoginService.SavedOpenRouterAPIKey()
	model.LoggedIn = keyError == nil
	model.Print(renderWelcome(model.styles, dependencies.Version, dependencies.Model, dependencies.Folder, model.LoggedIn))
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
			return GlyphPrompt + " "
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
func (model *SessionModel) Init() tea.Cmd {
	return tea.Batch(textarea.Blink, model.flushOutput())
}

// Update handles one message and then prints whatever it queued for the scrollback.
func (model *SessionModel) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	command := model.Route(message)
	if model.QuitAfterPrinted && !model.printInFlight && len(model.PendingOutput) == 0 {
		return model, tea.Quit
	}
	return model, tea.Batch(command, model.flushOutput())
}

// Route sends each kind of message to its handler.
func (model *SessionModel) Route(message tea.Msg) tea.Cmd {
	switch typed := message.(type) {
	case tea.WindowSizeMsg:
		model.width = typed.Width
		model.Input.SetWidth(safeWidth(typed.Width - 2))
		return nil
	case tea.KeyMsg:
		return model.handleKey(typed)
	case spinnerTickMessage:
		return model.handleSpinnerTick()
	case PrintDoneMessage:
		model.printInFlight = false
		return nil
	case TurnFinishedMessage:
		return model.handleTurnFinished(typed.Err)
	case LoginFinishedMessage:
		return model.handleLoginFinished(typed)
	case ReflectionFinishedMessage:
		return model.handleReflectionFinished(typed)
	case CompactionFinishedMessage:
		return model.handleCompactionFinished(typed)
	default:
		return model.routeAgentMessage(message)
	}
}

// routeAgentMessage handles what the agent's goroutine reports while a turn runs.
func (model *SessionModel) routeAgentMessage(message tea.Msg) tea.Cmd {
	switch typed := message.(type) {
	case ReasoningDeltaMessage:
		model.reasoning.WriteString(typed.Text)
	case textDeltaMessage:
		model.commitReasoning()
		model.streamedText.WriteString(typed.Text)
	case ModelCallFinishedMessage:
		model.commitStreams()
		model.Usage = typed.Usage
	case ToolStartedMessage:
		model.commitStreams()
		call := typed.Call
		model.runningTool = &call
		model.subEvents = nil
	case ToolFinishedMessage:
		model.handleToolFinished(typed.Call, typed.Result)
	case SubEventMessage:
		model.addSubEvent(typed.Line)
	case QuestionMessage:
		model.commitStreams()
		model.Question = newQuestionPanel(typed.Question, typed.Reply, model.width)
	default:
		return model.forwardToInput(message)
	}
	return nil
}

// forwardToInput lets the prompt box handle its own blink messages.
func (model *SessionModel) forwardToInput(message tea.Msg) tea.Cmd {
	var command tea.Cmd
	model.Input, command = model.Input.Update(message)
	return command
}

// handleSpinnerTick turns the star while a turn runs.
func (model *SessionModel) handleSpinnerTick() tea.Cmd {
	if !model.Busy {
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
func (model *SessionModel) handleToolFinished(call agent.ToolCall, result agent.ToolResult) {
	bullet := model.styles.bulletDone
	if result.IsError {
		bullet = model.styles.bulletError
	}
	model.Print(renderToolCall(model.styles, call, bullet) + "\n" + renderToolResult(model.styles, result, model.width))
	model.runningTool = nil
	model.subEvents = nil
}

// addSubEvent keeps the last few progress lines of the running tool.
func (model *SessionModel) addSubEvent(line string) {
	if model.runningTool == nil {
		return
	}
	model.subEvents = append(model.subEvents, line)
	if len(model.subEvents) > maxLiveSubEvents {
		model.subEvents = model.subEvents[len(model.subEvents)-maxLiveSubEvents:]
	}
}

// handleTurnFinished ends the turn: it keeps what was streamed, closes an open question and reports how it ended.
func (model *SessionModel) handleTurnFinished(err error) tea.Cmd {
	model.commitStreams()
	model.Busy = false
	model.switchToPendingModel()
	model.runningTool = nil
	model.subEvents = nil
	model.closeQuestion()
	if model.CancelTurn != nil {
		model.CancelTurn()
		model.CancelTurn = nil
	}
	var cancelledError *agenterrors.ErrAgentTurnCancelled
	var notLoggedInError *sharederrors.ErrNotLoggedIn
	switch {
	case err == nil:
	case errors.As(err, &cancelledError):
		model.Print(model.styles.errorText.Render(resultIndent + "Interrupted · What should Forge do instead?"))
	case errors.As(err, &notLoggedInError):
		model.LoggedIn = false
		model.Print(renderErrorLine(model.styles, "Not logged in. Type /login to save your OpenRouter API key."))
	default:
		model.Print(renderErrorLine(model.styles, err.Error()))
	}
	return nil
}

// switchToPendingModel switches the session to the model /login saved while the session was busy.
func (model *SessionModel) switchToPendingModel() {
	if model.pendingModel == "" {
		return
	}
	model.Session.Model = model.pendingModel
	model.pendingModel = ""
}

// closeQuestion answers an open question with "input closed", so the waiting service goroutine can return.
func (model *SessionModel) closeQuestion() {
	if model.Question == nil {
		return
	}
	model.Question.reply <- QuestionReply{Err: sharederrors.NewErrPromptInputClosed(model.Question.question.ID)}
	model.Question = nil
}

// commitStreams moves the streamed reasoning and text into the scrollback.
func (model *SessionModel) commitStreams() {
	model.commitReasoning()
	if model.streamedText.Len() > 0 {
		model.Print(renderAssistantText(model.styles, model.streamedText.String(), model.width))
		model.streamedText.Reset()
	}
}

// commitReasoning moves the streamed reasoning into the scrollback.
func (model *SessionModel) commitReasoning() {
	if model.reasoning.Len() == 0 {
		return
	}
	model.Print(renderReasoning(model.styles, model.reasoning.String(), model.width))
	model.reasoning.Reset()
}

// Print queues a block for the scrollback. Blank blocks are dropped.
func (model *SessionModel) Print(block string) {
	if strings.TrimSpace(block) == "" {
		return
	}
	model.PendingOutput = append(model.PendingOutput, block)
}

// flushOutput prints the queued blocks above the live area. One print runs at a time and tells the screen when it
// is done, because Bubble Tea runs commands in parallel and two prints could otherwise swap places.
func (model *SessionModel) flushOutput() tea.Cmd {
	if model.printInFlight || len(model.PendingOutput) == 0 {
		return nil
	}
	text := strings.Join(model.PendingOutput, "\n\n") + "\n"
	model.PendingOutput = nil
	model.printInFlight = true
	return tea.Sequence(tea.Println(text), func() tea.Msg { return PrintDoneMessage{} })
}
