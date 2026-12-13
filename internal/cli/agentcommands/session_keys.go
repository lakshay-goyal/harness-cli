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
	"harness_cli/internal/services/agent"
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
func (model *sessionModel) handleKey(key tea.KeyMsg) tea.Cmd {
	model.footerNotice = ""
	if model.question != nil {
		return model.handleQuestionKey(key)
	}
	if model.loginInput != nil {
		return model.handleLoginKey(key)
	}
	switch key.String() {
	case "ctrl+c":
		return model.handleControlC()
	case "ctrl+d":
		if model.input.Value() == "" {
			return model.quit()
		}
	case "esc":
		model.interruptTurn()
		return nil
	case "enter":
		return model.submitPrompt()
	case "up", "down":
		if model.input.LineCount() <= 1 {
			model.recallHistory(key.String())
			return nil
		}
	}
	var command tea.Cmd
	model.input, command = model.input.Update(key)
	return command
}

// handleQuestionKey answers the open question, or interrupts the turn on Esc.
func (model *sessionModel) handleQuestionKey(key tea.KeyMsg) tea.Cmd {
	if key.String() == "esc" || key.String() == "ctrl+c" {
		model.interruptTurn()
		model.closeQuestion()
		return nil
	}
	reply, command := model.question.handleKey(key)
	if reply == nil {
		return command
	}
	model.print(model.styles.dim.Render(resultIndent + model.question.summary(reply.answer)))
	model.question.reply <- *reply
	model.question = nil
	return nil
}

// handleControlC interrupts a running turn, clears typed text, or leaves when pressed twice.
func (model *sessionModel) handleControlC() tea.Cmd {
	if model.busy {
		model.interruptTurn()
		return nil
	}
	if model.input.Value() != "" {
		model.input.Reset()
		return nil
	}
	if time.Since(model.exitArmedAt) < exitConfirmWindow {
		return model.quit()
	}
	model.exitArmedAt = time.Now()
	model.footerNotice = "Press Ctrl-C again to exit"
	return nil
}

// quit leaves the session: it cancels a running turn, so its tools stop and an open question is released, and lets
// Update quit once everything queued for the scrollback is printed. When the conversation taught Forge something
// new and no turn runs, it first runs the end-of-session reflection, then quits.
func (model *sessionModel) quit() tea.Cmd {
	if !model.busy && model.reflectionIsDue() {
		return model.startReflection(afterReflectionQuit)
	}
	model.interruptTurn()
	model.closeQuestion()
	model.closeLoginInput()
	model.quitAfterPrinted = true
	return nil
}

// interruptTurn cancels the running turn; the agent then reports ErrAgentTurnCancelled.
func (model *sessionModel) interruptTurn() {
	if model.busy && model.cancelTurn != nil {
		model.cancelTurn()
	}
}

// recallHistory puts an earlier prompt in the box.
func (model *sessionModel) recallHistory(direction string) {
	if len(model.history) == 0 {
		return
	}
	if direction == "up" && model.historyIndex > 0 {
		model.historyIndex--
	}
	if direction == "down" && model.historyIndex < len(model.history) {
		model.historyIndex++
	}
	if model.historyIndex == len(model.history) {
		model.input.Reset()
		return
	}
	model.input.SetValue(model.history[model.historyIndex])
}

// submitPrompt sends the typed text: a slash command runs here, anything else starts a turn.
func (model *sessionModel) submitPrompt() tea.Cmd {
	prompt := strings.TrimSpace(model.input.Value())
	if prompt == "" {
		return nil
	}
	if model.busy {
		model.footerNotice = "Forge is still working · press esc to interrupt"
		return nil
	}
	model.input.Reset()
	model.history = append(model.history, prompt)
	model.historyIndex = len(model.history)
	if strings.HasPrefix(prompt, "/") {
		return model.runSlashCommand(prompt)
	}
	model.print(renderUserPrompt(model.styles, prompt, model.width))
	if !model.loggedIn {
		model.print(renderErrorLine(model.styles, "Not logged in. Type /login to save your OpenRouter API key."))
		return nil
	}
	return model.startTurn(prompt)
}

// startTurn runs one agent turn on its own goroutine (a Bubble Tea command) and starts the spinner.
func (model *sessionModel) startTurn(prompt string) tea.Cmd {
	turnContext, cancel := model.dependencies.newTurnContext()
	model.busy = true
	model.turnStartedAt = time.Now()
	model.cancelTurn = cancel
	agentService := model.dependencies.agentService
	session := model.session
	prompter := newScreenPrompter(turnContext, model.sender)
	observer := screenObserver{sender: model.sender}
	runTurn := func() tea.Msg {
		err := agentService.RunTurn(turnContext, session, prompt, prompter, observer)
		return turnFinishedMessage{err: err}
	}
	return tea.Batch(runTurn, spinnerTick())
}

// runSlashCommand runs one of the commands listed in slashCommandHelp.
func (model *sessionModel) runSlashCommand(line string) tea.Cmd {
	fields := strings.Fields(line)
	argument := ""
	if len(fields) > 1 {
		argument = fields[1]
	}
	model.print(model.styles.dim.Render(glyphPrompt + " " + sanitizeScreenText(echoedCommandLine(fields))))
	switch fields[0] {
	case "/help", "/?":
		model.print(renderNotice(model.styles, slashCommandHelp))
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
func (model *sessionModel) runSettingCommand(command string, argument string) {
	switch command {
	case "/model":
		model.changeModel(argument)
	case "/effort":
		model.changeEffort(argument)
	case "/tools":
		model.print(renderNotice(model.styles, "Tools: "+strings.Join(model.dependencies.agentService.ToolNames(), ", ")))
	case "/cost", "/status":
		model.print(renderNotice(model.styles, usageSummary(model.session.Model, model.usage)))
	default:
		model.print(renderErrorLine(model.styles, "Unknown command "+command+". Type /help for the list."))
	}
}

// clearConversation starts a new session, which loads memory again.
func (model *sessionModel) clearConversation() {
	model.session = model.dependencies.agentService.NewSession(model.session.Model)
	model.usage = agent.SessionUsage{}
	model.print(renderNotice(model.styles, "Started a new conversation. The project's files are unchanged."))
}

// changeModel shows the model, or switches the session to another one.
func (model *sessionModel) changeModel(modelID string) {
	if modelID == "" {
		model.print(renderNotice(model.styles, "Model: "+model.session.Model))
		return
	}
	model.session.Model = modelID
	model.print(renderNotice(model.styles, "Model set to "+modelID))
}

// changeEffort shows or sets how hard the model thinks.
func (model *sessionModel) changeEffort(level string) {
	if level == "" {
		model.print(renderNotice(model.styles, "Effort: "+effortLabel(model.session.ReasoningEffort)))
		return
	}
	for _, allowed := range allowedEfforts {
		if level != allowed {
			continue
		}
		model.session.ReasoningEffort = level
		if level == "off" {
			model.session.ReasoningEffort = ""
		}
		model.print(renderNotice(model.styles, "Effort set to "+level))
		return
	}
	model.print(renderErrorLine(model.styles, "Effort must be one of: "+strings.Join(allowedEfforts, ", ")))
}

// The steps of the /login box, in the order it asks them.
const (
	loginStepKey = iota
	loginStepModel
	loginStepFramework
)

// openLoginInput shows a masked box for the OpenRouter key. The key never reaches the scrollback.
func (model *sessionModel) openLoginInput() {
	loginInput := textinput.New()
	loginInput.Prompt = "OpenRouter API key: "
	loginInput.EchoMode = textinput.EchoPassword
	loginInput.EchoCharacter = '•'
	loginInput.Placeholder = "sk-or-…  (from https://openrouter.ai/settings/keys)"
	loginInput.Focus()
	model.loginStep = loginStepKey
	model.loginKey = ""
	model.loginModel = ""
	model.loginInput = &loginInput
}

// openLoginModelInput shows the second login box: the model, filled with the session's model so Enter keeps it.
func (model *sessionModel) openLoginModelInput(apiKey string) {
	modelInput := textinput.New()
	modelInput.Prompt = "Model: "
	modelInput.Placeholder = sharedmodels.DefaultAgentModel
	modelInput.SetValue(model.session.Model)
	modelInput.CursorEnd()
	modelInput.Focus()
	model.loginStep = loginStepModel
	model.loginKey = apiKey
	model.loginInput = &modelInput
}

// openLoginFrameworkInput shows the third login box: the framework Forge builds workflows with, filled with the
// saved one so Enter keeps it. Intake still asks per project; this is only its default answer.
func (model *sessionModel) openLoginFrameworkInput(modelID string) {
	frameworkInput := textinput.New()
	frameworkInput.Prompt = "Framework: "
	frameworkInput.Placeholder = strings.Join(intakemodels.FrameworkOptions(), " · ")
	frameworkInput.SetValue(model.dependencies.loginService.SavedFramework())
	frameworkInput.CursorEnd()
	frameworkInput.Focus()
	model.loginStep = loginStepFramework
	model.loginModel = modelID
	model.loginInput = &frameworkInput
}

// handleLoginKey types into the login box. Enter on the key asks for the model, Enter on the model asks for the
// framework, and Enter on the framework checks the key and saves all three. Esc cancels any step.
func (model *sessionModel) handleLoginKey(key tea.KeyMsg) tea.Cmd {
	switch key.String() {
	case "esc", "ctrl+c":
		model.closeLoginInput()
		model.print(renderNotice(model.styles, "Login cancelled."))
		return nil
	case "enter":
		return model.advanceLogin(strings.TrimSpace(model.loginInput.Value()))
	}
	updatedInput, command := model.loginInput.Update(key)
	model.loginInput = &updatedInput
	return command
}

// advanceLogin takes the typed value of the current step and opens the next box, or saves after the last one.
func (model *sessionModel) advanceLogin(typedValue string) tea.Cmd {
	if model.loginStep == loginStepKey {
		model.openLoginModelInput(typedValue)
		return nil
	}
	if model.loginStep == loginStepModel {
		model.openLoginFrameworkInput(typedValue)
		return nil
	}
	apiKey := model.loginKey
	modelID := model.loginModel
	model.closeLoginInput()
	return model.saveLogin(apiKey, modelID, strings.ToLower(typedValue))
}

// closeLoginInput hides the login box and forgets the typed key and model.
func (model *sessionModel) closeLoginInput() {
	model.loginInput = nil
	model.loginStep = loginStepKey
	model.loginKey = ""
	model.loginModel = ""
}

// saveLogin checks the key with OpenRouter and saves it with the model and the framework, on a Bubble Tea command
// so the screen stays responsive.
func (model *sessionModel) saveLogin(apiKey string, modelID string, framework string) tea.Cmd {
	request := requests.LoginRequest{APIKey: apiKey, Model: modelID, Framework: framework}
	if err := request.Validate(); err != nil {
		model.print(renderErrorLine(model.styles, err.Error()))
		return nil
	}
	model.print(renderNotice(model.styles, "Checking the key with OpenRouter…"))
	loginService := model.dependencies.loginService
	turnContext, cancel := model.dependencies.newTurnContext()
	return func() tea.Msg {
		defer cancel()
		credentials, err := loginService.Login(turnContext, request)
		return loginFinishedMessage{maskedKey: maskAPIKey(apiKey), model: credentials.Model, framework: credentials.Framework, err: err}
	}
}

// handleLoginFinished reports the login, with the saved framework, and switches the session to the saved model.
func (model *sessionModel) handleLoginFinished(message loginFinishedMessage) tea.Cmd {
	if message.err != nil {
		model.print(renderErrorLine(model.styles, message.err.Error()))
		return nil
	}
	model.loggedIn = true
	if message.model != "" && model.busy {
		// The running turn or reflection reads the session's model on its own goroutine; switch once it ends.
		model.pendingModel = message.model
	}
	if message.model != "" && !model.busy {
		model.session.Model = message.model
	}
	loggedInModel := model.session.Model
	if message.model != "" {
		loggedInModel = message.model
	}
	model.print(model.styles.bulletDone.Render(glyphBullet) + " Logged in to OpenRouter with key " + message.maskedKey +
		" · model " + sanitizeScreenText(loggedInModel) + " · framework " + sanitizeScreenText(message.framework))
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
func usageSummary(modelID string, usage agent.SessionUsage) string {
	return "Model " + modelID + " · ↑ " + compactNumber(usage.PromptTokens) + " tokens in · ↓ " +
		compactNumber(usage.CompletionTokens) + " tokens out · " + formatCost(usage.CostUSD)
}

// newTurnContextFrom makes each turn's cancellable context under the command's context.
func newTurnContextFrom(parent context.Context) func() (context.Context, context.CancelFunc) {
	return func() (context.Context, context.CancelFunc) {
		return context.WithCancel(parent)
	}
}
