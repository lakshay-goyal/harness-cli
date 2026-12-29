package agentcommands

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Timings and sizes of the session screen.
const (
	spinnerInterval      = 120 * time.Millisecond
	exitConfirmWindow    = 2 * time.Second
	maxLiveSubEvents     = 5
	maxLiveReasoningRows = 6
	maxInputRows         = 8
	// typingPause is how long the prompt box must be quiet before a new question takes keys at once, and how long
	// the question ignores keys otherwise.
	typingPause      = time.Second
	inputPlaceholder = `Try "every morning, email me a digest of new Hacker News posts about Go"`
	// setupRepairQuestionID is the question that offers the npm ci repair of the helper.
	setupRepairQuestionID = "setup.repair_helper"
)

// Messages the screen sends to itself.
type (
	setupRepairFinishedMessage struct {
		Err        error
		WasStopped bool // the person pressed Esc, so Err is no failure
	}
)

// SessionModel is the whole state of the session screen. Only Update changes it.
type SessionModel struct {
	Dependencies types.SessionDependencies
	styles       sessionStyles
	Sender       *MessageSender
	Session      *types.Session
	Input        textarea.Model
	width        int
	height       int // rows of the terminal; 0 until the first window size message
	LoggedIn     bool
	// SetupReady is false while a required setup item is missing. SetupItems is the last check result.
	SetupReady bool
	SetupItems []types.SetupCheckItem

	Busy          bool
	turnStartedAt time.Time
	clock         func() time.Time
	heartbeat     types.Heartbeat
	phase         string
	label         string
	CancelTurn    context.CancelFunc
	spinnerFrame  int
	reasoning     strings.Builder
	streamedText  strings.Builder // the part of the answer that is not in the scrollback yet
	runningTool   *types.ToolCall
	subEvents     []string
	Usage         types.SessionUsage // the chat alone, as its agent counts it
	phaseUsage    phaseUsage         // the agent runs and Codex calls of the phases this conversation ran
	// answerHasBullet is true while an answer streams and its first piece, which got the bullet, is already printed.
	answerHasBullet bool
	usageKnown      bool // a model call of the chat reported usage; before that the total cost is unknown

	// lastTypedAt is when a key last went to the prompt box while Forge worked. A question that opens right after it
	// ignores keys for a moment, so a key meant for the box does not answer it.
	lastTypedAt time.Time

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
	historyDraft     string // the person's own text while an earlier prompt is in the box
	exitArmedAt      time.Time
	FooterNotice     string
	PendingOutput    []string
	printInFlight    bool
	paragraphIsOpen  bool // the paragraph printed last goes on, so its next piece follows without an empty row
	QuitAfterPrinted bool

	// turnEnded is closed when the goroutine of the last turn or helper install ended (ADR 0005, amendment 2026-12-17). It
	// is nil during a reflection and a compaction.
	turnEnded <-chan struct{}
}

// NewSessionModel builds the screen and queues the welcome header.
func NewSessionModel(dependencies types.SessionDependencies, sender *MessageSender) *SessionModel {
	clock := dependencies.CurrentTime
	if clock == nil {
		clock = time.Now
	}
	model := &SessionModel{
		Dependencies: dependencies,
		styles:       newSessionStyles(),
		Sender:       sender,
		Input:        newPromptInput(),
		width:        80,
		clock:        clock,
		heartbeat:    shared.NewHeartbeat(clock),
		SetupReady:   true,
	}
	if dependencies.ContinuedSession != nil {
		model.showSession(dependencies.ContinuedSession)
	} else {
		model.showSession(dependencies.AgentService.NewSession(dependencies.Model))
	}
	_, keyError := dependencies.LoginService.SavedOpenRouterAPIKey()
	model.LoggedIn = keyError == nil
	model.Print(renderWelcome(model.styles, dependencies.Version, model.Session.Model, dependencies.Folder, model.LoggedIn, codexReviewsEnabled(dependencies.CodexInstalled, dependencies.ProcessRunner)))
	if framework, isFrameworkFixed := dependencies.LoginService.FixedFramework(); isFrameworkFixed {
		model.Print(renderNotice(model.styles, SanitizeScreenText(shared.FrameworkLoginLine(framework))))
	}
	if dependencies.ContinuedSession != nil {
		model.printLastExchange()
	}
	if dependencies.SetupCheckService != nil {
		model.showSetupCheck(true)
	}
	return model
}

// refreshSetupCheck runs the setup check now and remembers whether everything is ready.
func (model *SessionModel) refreshSetupCheck() []types.SetupCheckItem {
	if model.Dependencies.SetupCheckService == nil {
		model.SetupReady = true
		return nil
	}
	ctx := context.Background()
	cancel := func() {}
	if model.Dependencies.NewTurnContext != nil {
		ctx, cancel = model.Dependencies.NewTurnContext()
	}
	defer cancel()
	items := model.Dependencies.SetupCheckService.Check(ctx)
	model.SetupItems = items
	model.SetupReady = shared.SetupCheckIsReady(items)
	return items
}

// RunSetupCheck reruns the setup check without a restart, prints the answer and offers the helper repair.
func (model *SessionModel) RunSetupCheck() {
	model.showSetupCheck(true)
}

// showSetupCheck refreshes the check, prints the ready line or full list and optionally offers the repair.
func (model *SessionModel) showSetupCheck(offerRepair bool) {
	items := model.refreshSetupCheck()
	if model.SetupReady {
		model.Print(renderNotice(model.styles, sharedcommands.SetupCheckReadyLine(items)))
		return
	}
	model.Print(renderNotice(model.styles, sharedcommands.FormatSetupCheck(items)))
	if offerRepair {
		model.offerSetupRepair()
	}
}

// offerSetupRepair asks yes or no before running npm ci for a missing helper SDK. It does not ask while Forge works:
// a login can end during a turn or an install, and a second install would take over the Esc key of that work.
func (model *SessionModel) offerSetupRepair() {
	if model.Busy || model.Question != nil || model.Dependencies.SetupCheckService == nil {
		return
	}
	if !sharedcommands.SetupCheckNeedsHelperRepair(model.SetupItems) || !model.Dependencies.SetupCheckService.CanRepairHelper() {
		return
	}
	model.Print(renderNotice(model.styles, sharedcommands.SetupCheckRepairPrompt))
	model.Question = newQuestionPanel(setupRepairQuestion(), make(chan types.QuestionReply, 1), model.width)
}

// setupRepairQuestion is the confirm question that asks before npm ci runs.
func setupRepairQuestion() sharedmodels.Question {
	return sharedmodels.Question{
		ID:      setupRepairQuestionID,
		Text:    "Install Forge's AI helper now?",
		Why:     "Forge runs npm ci in the helper folder with the pinned package-lock.json; nothing outside it changes.",
		Kind:    sharedmodels.QuestionKindConfirm,
		Default: sharedmodels.ConfirmAnswerNo,
	}
}

// startSetupRepair runs npm ci on its own goroutine, like a turn. It can take minutes, so the spinner turns and Esc
// stops it.
func (model *SessionModel) startSetupRepair() tea.Cmd {
	if model.Dependencies.SetupCheckService == nil {
		return nil
	}
	newRepairContext := model.Dependencies.NewTurnContext
	if newRepairContext == nil {
		newRepairContext = newTurnContextFrom(context.Background())
	}
	repairContext, cancel := newRepairContext()
	model.beginWork()
	model.CancelTurn = cancel
	model.Print(renderNotice(model.styles, "Installing Forge's AI helper… (esc to stop)"))
	service := model.Dependencies.SetupCheckService
	repairEnded := make(chan struct{})
	model.turnEnded = repairEnded
	repair := func() tea.Msg {
		defer close(repairEnded)
		err := service.RepairHelper(repairContext)
		return setupRepairFinishedMessage{Err: err, WasStopped: repairContext.Err() != nil}
	}
	return tea.Batch(repair, spinnerTick())
}

// handleSetupRepairFinished reports the repair and runs the check again without a restart.
func (model *SessionModel) handleSetupRepairFinished(message setupRepairFinishedMessage) {
	model.endWork()
	model.switchToPendingModel()
	if model.CancelTurn != nil {
		model.CancelTurn()
		model.CancelTurn = nil
	}
	switch {
	case message.Err != nil && message.WasStopped:
		model.Print(renderNotice(model.styles, "Stopped installing Forge's AI helper."))
	case message.Err != nil:
		model.Print(renderErrorLine(model.styles, "Installing Forge's AI helper failed: "+message.Err.Error()))
	}
	model.showSetupCheck(false)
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

// Route handles one message. Every message can change the height of the screen, so the open question is checked last.
func (model *SessionModel) Route(message tea.Msg) tea.Cmd {
	command := model.routeMessage(message)
	model.keepQuestionOnScreen()
	return command
}

// routeMessage sends each kind of message to its handler.
func (model *SessionModel) routeMessage(message tea.Msg) tea.Cmd {
	switch typed := message.(type) {
	case tea.WindowSizeMsg:
		model.width = typed.Width
		model.height = typed.Height
		model.setPromptWidth(typed.Width)
		if model.Question != nil {
			model.Question.setWidth(typed.Width)
		}
		return nil
	case tea.KeyMsg:
		return model.handleKey(typed)
	case types.SessionTickMessage:
		return model.handleSpinnerTick()
	case types.AgentEventMessage:
		model.noteAgentEvent(typed.Event)
		return nil
	default:
		if model.routeLifecycleMessage(message) {
			return nil
		}
		return model.routeAgentMessage(message)
	}
}

// routeLifecycleMessage handles the messages that end a turn, login, reflection or setup repair.
func (model *SessionModel) routeLifecycleMessage(message tea.Msg) bool {
	switch typed := message.(type) {
	case types.PrintDoneMessage:
		model.printInFlight = false
		return true
	case types.TurnFinishedMessage:
		model.handleTurnFinished(typed.Err)
		return true
	case types.LoginFinishedMessage:
		model.handleLoginFinished(typed)
		return true
	case types.ReflectionFinishedMessage:
		model.handleReflectionFinished(typed)
		return true
	case types.CompactionFinishedMessage:
		model.handleCompactionFinished(typed)
		return true
	case setupRepairFinishedMessage:
		model.handleSetupRepairFinished(typed)
		return true
	default:
		return false
	}
}

// routeAgentMessage handles what the agent's goroutine reports while a turn runs.
func (model *SessionModel) routeAgentMessage(message tea.Msg) tea.Cmd {
	switch typed := message.(type) {
	case types.ReasoningDeltaMessage:
		model.heartbeat.NoteActivity()
		model.reasoning.WriteString(typed.Text)
	case types.TextDeltaMessage:
		model.heartbeat.NoteActivity()
		model.commitReasoning()
		model.streamedText.WriteString(typed.Text)
		model.printFinishedText()
	case types.ModelCallFinishedMessage:
		model.commitStreams()
		model.Usage = typed.Usage
		model.usageKnown = true
	case types.ToolStartedMessage:
		model.commitStreams()
		call := typed.Call
		model.runningTool = &call
		model.subEvents = nil
	case types.ToolFinishedMessage:
		model.handleToolFinished(typed.Call, typed.Result)
	case types.SubEventMessage:
		model.addSubEvent(typed.Line)
	case types.CodexCallMessage, types.PhaseCostMessage:
		model.countPhaseCall(typed)
	case types.NoticeMessage:
		model.commitStreams()
		model.Print(renderNotice(model.styles, SanitizeScreenText(typed.Text)))
	case types.QuestionMessage:
		model.commitStreams()
		model.openQuestion(typed)
	default:
		return model.updatePromptBox(message) // the box's own messages, such as a blink or a paste
	}
	return nil
}

// openQuestion shows a phase service's question. When the person was typing just before, the question ignores keys for
// a moment and says why.
func (model *SessionModel) openQuestion(message types.QuestionMessage) {
	model.Question = newQuestionPanel(message.Question, message.Reply, model.width)
	now := model.clock()
	if now.Sub(model.lastTypedAt) < typingPause {
		model.Question.ignoresKeysUntil = now.Add(typingPause)
		model.Question.Reason = openedWhileTypingReason
	}
}

// keepQuestionOnScreen prints the whole question to the scrollback when the screen is higher than the terminal, because
// Bubble Tea drops the first rows of a screen that does not fit. The panel is drawn short from then on.
func (model *SessionModel) keepQuestionOnScreen() {
	if model.Question == nil || model.Question.isPrintedAbove || model.height == 0 {
		return
	}
	if lipgloss.Height(model.View()) <= model.height {
		return
	}
	model.Print(model.Question.fullText(model.styles, model.width))
	model.Question.isPrintedAbove = true
}

// handleSpinnerTick turns the star while a turn runs and prints a heartbeat for every 15 silent seconds.
func (model *SessionModel) handleSpinnerTick() tea.Cmd {
	if !model.Busy {
		return nil
	}
	model.spinnerFrame++
	if beat, isDue := model.heartbeat.Due(); isDue {
		model.Print(renderNotice(model.styles, shared.HeartbeatText(beat)))
	}
	return spinnerTick()
}

// spinnerTick schedules the next turn of the star.
func spinnerTick() tea.Cmd {
	return tea.Tick(spinnerInterval, func(time.Time) tea.Msg { return types.SessionTickMessage{} })
}

// noteAgentEvent feeds one phase event into the heartbeat and keeps the phase and label of the status line.
func (model *SessionModel) noteAgentEvent(event types.Event) {
	model.heartbeat.NoteEvent(event)
	switch event.Type {
	case eventadapters.EventTypePhaseStarted:
		var started types.PhaseStartedData
		if json.Unmarshal(event.Data, &started) == nil && started.Phase != "" {
			model.phase = started.Phase
			model.label = started.Phase
		}
	case eventadapters.EventTypePhaseFinished:
		model.phase = ""
		model.label = ""
	case eventadapters.EventTypeProgress:
		var progress types.ProgressData
		if json.Unmarshal(event.Data, &progress) == nil && progress.Label != "" {
			model.label = progress.Label
		}
	}
}

// beginWork starts the clock, heartbeat and status line for a running turn or command.
func (model *SessionModel) beginWork() {
	model.Busy = true
	model.turnStartedAt = model.clock()
	model.phase = ""
	model.label = "working"
	model.heartbeat.Start(model.label)
}

// endWork stops the clock and heartbeat when a turn or command ends.
func (model *SessionModel) endWork() {
	model.Busy = false
	model.heartbeat.Stop()
}

// statusLineText is the live line of the running work: phase, label, seconds and total cost.
func (model *SessionModel) statusLineText() string {
	return shared.StatusLine(model.phase, model.label, shared.ElapsedSeconds(model.turnStartedAt, model.clock()), model.sessionCostParts())
}

// sessionCostParts is the total cost of the chat and its phases. It has an unknown part until a model call of the chat
// reported usage.
func (model *SessionModel) sessionCostParts() sharedmappers.CostParts {
	total := sharedmappers.ToTotalCostParts(model.SessionUsage())
	total.HasUnknown = total.HasUnknown || !model.usageKnown
	return total
}

// countPhaseCall counts a Codex call or an agent run of a phase.
func (model *SessionModel) countPhaseCall(message tea.Msg) {
	switch typed := message.(type) {
	case types.CodexCallMessage:
		model.phaseUsage.addCodexCall(typed.Tokens)
	case types.PhaseCostMessage:
		model.phaseUsage.addRun(typed.Cost)
	}
}

// elapsedSinceTurnStart is the turn's duration on the injected clock, never below zero.
func (model *SessionModel) elapsedSinceTurnStart() time.Duration {
	elapsed := model.clock().Sub(model.turnStartedAt)
	if elapsed < 0 {
		return 0
	}
	return elapsed
}

// handleToolFinished keeps the call and its result in the scrollback with a green or red bullet.
func (model *SessionModel) handleToolFinished(call types.ToolCall, result types.ToolResult) {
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
func (model *SessionModel) handleTurnFinished(err error) {
	model.commitStreams()
	model.endWork()
	model.switchToPendingModel()
	model.saveChat()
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
		model.Print(renderNotice(model.styles, "Details: /logs"))
	}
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
	model.Question.reply <- types.QuestionReply{Err: sharederrors.NewErrPromptInputClosed(model.Question.question.ID)}
	model.Question = nil
}

// commitStreams moves the streamed reasoning and text into the scrollback. The next text is a new answer.
func (model *SessionModel) commitStreams() {
	model.commitReasoning()
	model.printAnswerPiece(model.streamedText.String(), false)
	model.streamedText.Reset()
	model.answerHasBullet = false
}

// printFinishedText moves the finished paragraphs of the streaming answer into the scrollback, so a long answer can be
// read from its start. A paragraph that is too high for the terminal, such as a long list, moves up to its last line.
func (model *SessionModel) printFinishedText() {
	finished, rest := splitAtLastBlankLine(model.streamedText.String())
	paragraphGoesOn := false
	if strings.TrimSpace(finished) == "" && model.streamedTextIsTooHigh() {
		finished, rest = splitBeforeLastLine(model.streamedText.String())
		paragraphGoesOn = true
	}
	if strings.TrimSpace(finished) == "" {
		return
	}
	model.printAnswerPiece(finished, paragraphGoesOn)
	model.streamedText.Reset()
	model.streamedText.WriteString(rest)
}

// streamedTextIsTooHigh reports whether the screen is higher than the terminal and the streamed text can be split. The
// line breaks are looked for first, because drawing the screen is slow.
func (model *SessionModel) streamedTextIsTooHigh() bool {
	hasLineBreak := strings.Contains(model.streamedText.String(), "\n")
	return hasLineBreak && model.height > 0 && lipgloss.Height(model.View()) > model.height
}

// printAnswerPiece prints one piece of the answer; only the first one gets the bullet. A piece that continues the
// paragraph printed last follows right under it.
func (model *SessionModel) printAnswerPiece(text string, paragraphGoesOn bool) {
	piece := renderAnswerPiece(model.styles, text, model.width, !model.answerHasBullet)
	if piece == "" {
		return
	}
	lastBlock := len(model.PendingOutput) - 1
	if model.paragraphIsOpen && lastBlock >= 0 {
		model.PendingOutput[lastBlock] += "\n" + piece
	} else {
		model.PendingOutput = append(model.PendingOutput, piece)
	}
	model.answerHasBullet = true
	model.paragraphIsOpen = paragraphGoesOn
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
	if model.paragraphIsOpen && len(model.PendingOutput) == 0 {
		block = "\n" + block // the open paragraph was printed without an empty row under it
	}
	model.paragraphIsOpen = false
	model.PendingOutput = append(model.PendingOutput, block)
}

// flushOutput prints the queued blocks above the live area, with an empty row under each block. One print runs at a
// time and tells the screen when it is done, because Bubble Tea runs commands in parallel and two prints could
// otherwise swap places.
func (model *SessionModel) flushOutput() tea.Cmd {
	if model.printInFlight || len(model.PendingOutput) == 0 {
		return nil
	}
	text := strings.Join(model.PendingOutput, "\n\n")
	if !model.paragraphIsOpen {
		text += "\n"
	}
	model.PendingOutput = nil
	model.printInFlight = true
	return tea.Sequence(tea.Println(text), func() tea.Msg { return types.PrintDoneMessage{} })
}
