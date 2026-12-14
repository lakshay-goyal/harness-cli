package agentcommands

import (
	"context"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/types"
)

// slashCommandHelp lists the slash commands and keys.
const slashCommandHelp = `Commands
  /help              show this help
  /login             save your OpenRouter API key for this project
  /model [id]        show or change the model (for example anthropic/claude-sonnet-5.5)
  /effort [level]    show or change how hard the model thinks: low, medium, high or off
  /tools             list the tools the agent can call
  /cost              show the tokens and cost of this session
  /memory            show what Forge remembers (global and this project)
  /memory remember <global|project> <fact|procedure> <name>: <description>
  /memory forget <global|project> <fact|procedure> <name>
  /memory reflect    propose memory changes from this conversation now
  /compact [focus]   shrink the conversation: lossless steps, then a summary (focus: what to keep in detail)
  /compact lossless  only the lossless steps: no model call, nothing lost
  /clear             start a new conversation (offers to save what it learned first)
  /exit              leave Forge (offers to save what it learned first)

Keys
  enter              send            ctrl+j / alt+enter   new line
  esc                interrupt       ↑ / ↓                earlier prompts
  ctrl+c             clear, or press twice to leave`

// allowedEfforts are the reasoning levels /effort accepts.
var allowedEfforts = []string{"low", "medium", "high", "off"}

// handleKey routes a key press: to the open question, the login box, or the prompt box.
func (model *SessionModel) handleKey(key tea.KeyMsg) tea.Cmd {
	model.FooterNotice = ""
	if model.Question != nil {
		return model.handleQuestionKey(key)
	}
	if model.LoginInput != nil {
		return model.handleLoginKey(key)
	}
	switch key.String() {
	case "ctrl+c":
		return model.handleControlC()
	case "ctrl+d":
		if model.Input.Value() == "" {
			return model.quit()
		}
	case "esc":
		model.interruptTurn()
		return nil
	case "enter":
		return model.submitPrompt()
	case "up", "down":
		if model.Input.LineCount() <= 1 {
			model.recallHistory(key.String())
			return nil
		}
	}
	var command tea.Cmd
	model.Input, command = model.Input.Update(key)
	return command
}

// handleQuestionKey answers the open question, or interrupts the turn on Esc.
func (model *SessionModel) handleQuestionKey(key tea.KeyMsg) tea.Cmd {
	if key.String() == "esc" || key.String() == "ctrl+c" {
		model.interruptTurn()
		model.closeQuestion()
		return nil
	}
	reply, command := model.Question.handleKey(key)
	if reply == nil {
		return command
	}
	model.Print(model.styles.dim.Render(resultIndent + model.Question.summary(reply.Answer)))
	model.Question.reply <- *reply
	model.Question = nil
	return nil
}

// handleControlC interrupts a running turn, clears typed text, or leaves when pressed twice.
func (model *SessionModel) handleControlC() tea.Cmd {
	if model.Busy {
		model.interruptTurn()
		return nil
	}
	if model.Input.Value() != "" {
		model.Input.Reset()
		return nil
	}
	if time.Since(model.exitArmedAt) < exitConfirmWindow {
		return model.quit()
	}
	model.exitArmedAt = time.Now()
	model.FooterNotice = "Press Ctrl-C again to exit"
	return nil
}

// quit leaves the session: it cancels a running turn, so its tools stop and an open question is released, and lets
// Update quit once everything queued for the scrollback is printed. When the conversation taught Forge something
// new and no turn runs, it first runs the end-of-session reflection, then quits.
func (model *SessionModel) quit() tea.Cmd {
	if !model.Busy && model.reflectionIsDue() {
		return model.startReflection(AfterReflectionQuit)
	}
	model.interruptTurn()
	model.closeQuestion()
	model.closeLoginInput()
	model.QuitAfterPrinted = true
	return nil
}

// interruptTurn cancels the running turn; the agent then reports ErrAgentTurnCancelled.
func (model *SessionModel) interruptTurn() {
	if model.Busy && model.CancelTurn != nil {
		model.CancelTurn()
	}
}

// recallHistory puts an earlier prompt in the box.
func (model *SessionModel) recallHistory(direction string) {
	if len(model.History) == 0 {
		return
	}
	if direction == "up" && model.historyIndex > 0 {
		model.historyIndex--
	}
	if direction == "down" && model.historyIndex < len(model.History) {
		model.historyIndex++
	}
	if model.historyIndex == len(model.History) {
		model.Input.Reset()
		return
	}
	model.Input.SetValue(model.History[model.historyIndex])
}

// submitPrompt sends the typed text: a slash command runs here, anything else starts a turn.
func (model *SessionModel) submitPrompt() tea.Cmd {
	prompt := strings.TrimSpace(model.Input.Value())
	if prompt == "" {
		return nil
	}
	if model.Busy {
		model.FooterNotice = "Forge is still working · press esc to interrupt"
		return nil
	}
	model.Input.Reset()
	model.History = append(model.History, prompt)
	model.historyIndex = len(model.History)
	if strings.HasPrefix(prompt, "/") {
		return model.runSlashCommand(prompt)
	}
	model.Print(renderUserPrompt(model.styles, prompt, model.width))
	if !model.LoggedIn {
		model.Print(renderErrorLine(model.styles, "Not logged in. Type /login to save your OpenRouter API key."))
		return nil
	}
	return model.startTurn(prompt)
}

// startTurn runs one agent turn on its own goroutine (a Bubble Tea command) and starts the spinner.
func (model *SessionModel) startTurn(prompt string) tea.Cmd {
	turnContext, cancel := model.Dependencies.NewTurnContext()
	model.Busy = true
	model.turnStartedAt = time.Now()
	model.CancelTurn = cancel
	agentService := model.Dependencies.AgentService
	session := model.Session
	prompter := NewScreenPrompter(turnContext, model.Sender)
	observer := ScreenObserver{Sender: model.Sender}
	runTurn := func() tea.Msg {
		err := agentService.RunTurn(turnContext, session, prompt, prompter, observer)
		return types.TurnFinishedMessage{Err: err}
	}
	return tea.Batch(runTurn, spinnerTick())
}

// runSlashCommand runs one of the commands listed in slashCommandHelp.
func (model *SessionModel) runSlashCommand(line string) tea.Cmd {
	fields := strings.Fields(line)
	argument := ""
	if len(fields) > 1 {
		argument = fields[1]
	}
	model.Print(model.styles.dim.Render(GlyphPrompt + " " + SanitizeScreenText(echoedCommandLine(fields))))
	switch fields[0] {
	case "/help", "/?":
		model.Print(renderNotice(model.styles, slashCommandHelp))
	case "/exit", "/quit":
		return model.quit()
	case "/login":
		model.openLoginInput()
	case "/memory":
		return model.runMemoryCommand(strings.TrimSpace(strings.TrimPrefix(line, fields[0])))
	case "/compact":
		return model.runCompactCommand(strings.TrimSpace(strings.TrimPrefix(line, fields[0])))
	case "/clear":
		if model.reflectionIsDue() {
			return model.startReflection(afterReflectionClear)
		}
		model.clearConversation()
	default:
		model.runSettingCommand(fields[0], argument)
	}
	return nil
}

// echoedCommandLine is the slash command as it is shown in the scrollback. For /memory remember only the first
// words are shown: the name and description may hold a secret that memory is about to refuse, and the scrollback
// must never keep one (like the /login key).
func echoedCommandLine(fields []string) string {
	isRemember := len(fields) > 1 && fields[0] == "/memory" && fields[1] == memorySubcommandRemember
	if isRemember && len(fields) > memoryAddressFieldCount+1 {
		return strings.Join(fields[:memoryAddressFieldCount+1], " ") + " …"
	}
	return strings.Join(fields, " ")
}

// runSettingCommand runs the commands that show or change the session's settings: /model, /effort, /tools and
// /cost.
func (model *SessionModel) runSettingCommand(command string, argument string) {
	switch command {
	case "/model":
		model.changeModel(argument)
	case "/effort":
		model.changeEffort(argument)
	case "/tools":
		model.Print(renderNotice(model.styles, "Tools: "+strings.Join(model.Dependencies.AgentService.ToolNames(), ", ")))
	case "/cost", "/status":
		model.Print(renderNotice(model.styles, usageSummary(model.Session.Model, model.Usage)))
	default:
		model.Print(renderErrorLine(model.styles, "Unknown command "+command+". Type /help for the list."))
	}
}

// clearConversation starts a new session, which loads memory again.
func (model *SessionModel) clearConversation() {
	model.Session = model.Dependencies.AgentService.NewSession(model.Session.Model)
	model.Usage = types.SessionUsage{}
	model.Print(renderNotice(model.styles, "Started a new conversation. The project's files are unchanged."))
}

// changeModel shows the model, or switches the session to another one.
func (model *SessionModel) changeModel(modelID string) {
	if modelID == "" {
		model.Print(renderNotice(model.styles, "Model: "+model.Session.Model))
		return
	}
	model.Session.Model = modelID
	model.Print(renderNotice(model.styles, "Model set to "+modelID))
}

// changeEffort shows or sets how hard the model thinks.
func (model *SessionModel) changeEffort(level string) {
	if level == "" {
		model.Print(renderNotice(model.styles, "Effort: "+effortLabel(model.Session.ReasoningEffort)))
		return
	}
	for _, allowed := range allowedEfforts {
		if level != allowed {
			continue
		}
		model.Session.ReasoningEffort = level
		if level == "off" {
			model.Session.ReasoningEffort = ""
		}
		model.Print(renderNotice(model.styles, "Effort set to "+level))
		return
	}
	model.Print(renderErrorLine(model.styles, "Effort must be one of: "+strings.Join(allowedEfforts, ", ")))
}

// The steps of the /login box, in the order it asks them.
const (
	LoginStepKey = iota
	loginStepModel
	loginStepFramework
)

// openLoginInput shows a masked box for the OpenRouter key. The key never reaches the scrollback.
func (model *SessionModel) openLoginInput() {
	loginInput := textinput.New()
	loginInput.Prompt = "OpenRouter API key: "
	loginInput.EchoMode = textinput.EchoPassword
	loginInput.EchoCharacter = '•'
	loginInput.Placeholder = "sk-or-…  (from https://openrouter.ai/settings/keys)"
	loginInput.Focus()
	model.LoginStep = LoginStepKey
	model.LoginKey = ""
	model.LoginModel = ""
	model.LoginInput = &loginInput
}

// openLoginModelInput shows the second login box: the model, filled with the session's model so Enter keeps it.
func (model *SessionModel) openLoginModelInput(apiKey string) {
	modelInput := textinput.New()
	modelInput.Prompt = "Model: "
	modelInput.Placeholder = sharedmodels.DefaultAgentModel
	modelInput.SetValue(model.Session.Model)
	modelInput.CursorEnd()
	modelInput.Focus()
	model.LoginStep = loginStepModel
	model.LoginKey = apiKey
	model.LoginInput = &modelInput
}

// openLoginFrameworkInput shows the third login box: the framework Forge builds workflows with, filled with the
// saved one so Enter keeps it. Intake still asks per project; this is only its default answer.
func (model *SessionModel) openLoginFrameworkInput(modelID string) {
	frameworkInput := textinput.New()
	frameworkInput.Prompt = "Framework: "
	frameworkInput.Placeholder = strings.Join(intakemodels.FrameworkOptions(), " · ")
	frameworkInput.SetValue(model.Dependencies.LoginService.SavedFramework())
	frameworkInput.CursorEnd()
	frameworkInput.Focus()
	model.LoginStep = loginStepFramework
	model.LoginModel = modelID
	model.LoginInput = &frameworkInput
}

// handleLoginKey types into the login box. Enter on the key asks for the model, Enter on the model asks for the
// framework, and Enter on the framework checks the key and saves all three. Esc cancels any step.
func (model *SessionModel) handleLoginKey(key tea.KeyMsg) tea.Cmd {
	switch key.String() {
	case "esc", "ctrl+c":
		model.closeLoginInput()
		model.Print(renderNotice(model.styles, "Login cancelled."))
		return nil
	case "enter":
		return model.advanceLogin(strings.TrimSpace(model.LoginInput.Value()))
	}
	updatedInput, command := model.LoginInput.Update(key)
	model.LoginInput = &updatedInput
	return command
}

// advanceLogin takes the typed value of the current step and opens the next box, or saves after the last one.
func (model *SessionModel) advanceLogin(typedValue string) tea.Cmd {
	if model.LoginStep == LoginStepKey {
		model.openLoginModelInput(typedValue)
		return nil
	}
	if model.LoginStep == loginStepModel {
		model.openLoginFrameworkInput(typedValue)
		return nil
	}
	apiKey := model.LoginKey
	modelID := model.LoginModel
	model.closeLoginInput()
	return model.saveLogin(apiKey, modelID, strings.ToLower(typedValue))
}

// closeLoginInput hides the login box and forgets the typed key and model.
func (model *SessionModel) closeLoginInput() {
	model.LoginInput = nil
	model.LoginStep = LoginStepKey
	model.LoginKey = ""
	model.LoginModel = ""
}

// saveLogin checks the key with OpenRouter and saves it with the model and the framework, on a Bubble Tea command
// so the screen stays responsive.
func (model *SessionModel) saveLogin(apiKey string, modelID string, framework string) tea.Cmd {
	request := requests.LoginRequest{APIKey: apiKey, Model: modelID, Framework: framework}
	if err := request.Validate(); err != nil {
		model.Print(renderErrorLine(model.styles, err.Error()))
		return nil
	}
	model.Print(renderNotice(model.styles, "Checking the key with OpenRouter…"))
	loginService := model.Dependencies.LoginService
	turnContext, cancel := model.Dependencies.NewTurnContext()
	return func() tea.Msg {
		defer cancel()
		credentials, err := loginService.Login(turnContext, request)
		return types.LoginFinishedMessage{MaskedKey: maskAPIKey(apiKey), Model: credentials.Model, Framework: credentials.Framework, Err: err}
	}
}

// handleLoginFinished reports the login, with the saved framework, and switches the session to the saved model.
func (model *SessionModel) handleLoginFinished(message types.LoginFinishedMessage) tea.Cmd {
	if message.Err != nil {
		model.Print(renderErrorLine(model.styles, message.Err.Error()))
		return nil
	}
	model.LoggedIn = true
	if message.Model != "" && model.Busy {
		// The running turn or reflection reads the session's model on its own goroutine; switch once it ends.
		model.pendingModel = message.Model
	}
	if message.Model != "" && !model.Busy {
		model.Session.Model = message.Model
	}
	loggedInModel := model.Session.Model
	if message.Model != "" {
		loggedInModel = message.Model
	}
	model.Print(model.styles.bulletDone.Render(glyphBullet) + " Logged in to OpenRouter with key " + message.MaskedKey +
		" · model " + SanitizeScreenText(loggedInModel) + " · framework " + SanitizeScreenText(message.Framework))
	return nil
}

// maskAPIKey keeps only the first and last characters of a key.
func maskAPIKey(apiKey string) string {
	if len(apiKey) <= 10 {
		return "••••"
	}
	return apiKey[:6] + "…" + apiKey[len(apiKey)-4:]
}

// effortLabel shows "off" for an empty effort.
func effortLabel(effort string) string {
	if effort == "" {
		return "off"
	}
	return effort
}

// usageSummary describes what the session used.
func usageSummary(modelID string, usage types.SessionUsage) string {
	return "Model " + modelID + " · ↑ " + compactNumber(usage.PromptTokens) + " tokens in · ↓ " +
		compactNumber(usage.CompletionTokens) + " tokens out · " + formatCost(usage.CostUSD)
}

// newTurnContextFrom makes each turn's cancellable context under the command's context.
func newTurnContextFrom(parent context.Context) func() (context.Context, context.CancelFunc) {
	return func() (context.Context, context.CancelFunc) {
		return context.WithCancel(parent)
	}
}
