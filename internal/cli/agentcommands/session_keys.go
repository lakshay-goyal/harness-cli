package agentcommands

import (
	"context"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/commands"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// handleKey routes a key press: to the open question, the login box, or the prompt box.
func (model *SessionModel) handleKey(key tea.KeyMsg) tea.Cmd {
	model.FooterNotice = ""
	if model.Question != nil {
		return model.handleQuestionKey(key)
	}
	if model.LoginInput != nil {
		return model.handleLoginKey(key)
	}
	return model.handlePromptKey(key)
}

// handlePromptKey sends, clears, recalls or types in the prompt box, interrupts a running turn, or leaves.
func (model *SessionModel) handlePromptKey(key tea.KeyMsg) tea.Cmd {
	if model.Busy {
		model.lastTypedAt = model.clock()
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
	case "up", keyDown:
		if model.Input.LineCount() <= 1 || model.showsHistoryEntry() {
			model.recallHistory(key.String())
			return nil
		}
	}
	return model.updatePromptBox(key)
}

// handleQuestionKey answers the open question, or interrupts the turn on Esc. Other keys are dropped for a
// moment when the question opened in the middle of typing.
func (model *SessionModel) handleQuestionKey(key tea.KeyMsg) tea.Cmd {
	if key.String() == "esc" || key.String() == "ctrl+c" {
		model.interruptTurn()
		model.closeQuestion()
		return nil
	}
	if model.clock().Before(model.Question.ignoresKeysUntil) {
		return nil
	}
	reply, nextCommand := model.Question.handleKey(key)
	if reply == nil {
		return nextCommand
	}
	if model.Question.question.ID == resumeChatQuestionID {
		model.Question = nil
		model.resumeChat(reply.Answer.Values[0])
		return nil
	}
	model.Print(model.styles.dim.Render(resultIndent + model.Question.summary(reply.Answer)))
	question := model.Question.question
	replyChannel := model.Question.reply
	model.Question = nil
	if question.ID == setupRepairQuestionID {
		if isConfirmYes(reply.Answer) {
			return model.startSetupRepair()
		}
		model.Print(renderNotice(model.styles, "No changes made."))
		return nil
	}
	replyChannel <- *reply
	return nil
}

// isConfirmYes reports whether the answer to a confirm question is yes.
func isConfirmYes(answer sharedmodels.Answer) bool {
	return len(answer.Values) == 1 && answer.Values[0] == sharedmodels.ConfirmAnswerYes
}

// handleControlC interrupts a running turn, clears typed text, or leaves when pressed twice.
func (model *SessionModel) handleControlC() tea.Cmd {
	if model.Busy {
		model.interruptTurn()
		return nil
	}
	if model.Input.Value() != "" {
		model.setPromptText("")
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

// WaitForInterruptedTurn cancels a turn that still runs after the screen closed and waits until it ended, at most for
// the limit. A tool then has the time to write how its phase ended to the event log. It reports whether nothing works on
// the session any more. That is not known for a reflection or a compaction, which have no turnEnded.
func (model *SessionModel) WaitForInterruptedTurn(limit time.Duration) bool {
	if !model.Busy {
		return true
	}
	if model.turnEnded == nil {
		return false
	}
	model.interruptTurn()
	select {
	case <-model.turnEnded:
		return true
	case <-time.After(limit):
		return false
	}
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
	model.setPromptText("")
	model.History = append(model.History, prompt)
	model.historyIndex = len(model.History)
	model.historyDraft = ""
	if strings.HasPrefix(prompt, "/") {
		return model.runSlashCommand(prompt)
	}
	model.Print(renderUserPrompt(model.styles, prompt, model.width))
	if model.Dependencies.SetupCheckService != nil && !model.SetupReady {
		model.Print(renderNotice(model.styles, sharedcommands.FormatSetupCheck(model.SetupItems)))
		return nil
	}
	if !model.LoggedIn {
		model.Print(renderErrorLine(model.styles, "Not logged in. Type /login to save your OpenRouter API key."))
		return nil
	}
	return model.startTurn(prompt)
}

// startTurn runs one agent turn on its own goroutine (a Bubble Tea command) and starts the spinner.
func (model *SessionModel) startTurn(prompt string) tea.Cmd {
	turnContext, cancel := model.Dependencies.NewTurnContext()
	model.beginWork()
	model.CancelTurn = cancel
	agentService := model.Dependencies.AgentService
	session := model.Session
	prompter := NewScreenPrompter(turnContext, model.Sender)
	observer := ScreenObserver{Sender: model.Sender}
	turnEnded := make(chan struct{})
	model.turnEnded = turnEnded
	runTurn := func() tea.Msg {
		defer close(turnEnded)
		err := agentService.RunTurn(turnContext, session, prompt, prompter, observer)
		return types.TurnFinishedMessage{Err: err}
	}
	return tea.Batch(runTurn, spinnerTick())
}

// runSlashCommand runs one of the commands in the command folder's registry, or reports an unknown one.
func (model *SessionModel) runSlashCommand(line string) tea.Cmd {
	fields := strings.Fields(line)
	arguments := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
	model.Print(model.styles.dim.Render(GlyphPrompt + " " + SanitizeScreenText(commands.EchoedLine(fields))))
	slashCommand, found := commands.Lookup(fields[0])
	if !found {
		model.Print(renderErrorLine(model.styles, "Unknown command "+fields[0]+". Type /help for the list."))
		return nil
	}
	result := slashCommand.Run(model, arguments)
	switch result.Action {
	case commands.ActionNone:
		return nil
	case commands.ActionQuit:
		return model.quit()
	case commands.ActionReflection:
		return model.startReflection(result.ReflectionNext)
	case commands.ActionCompaction:
		return model.BeginCompaction(result.Compaction)
	case commands.ActionResume:
		model.openResumeQuestion()
	}
	return nil
}

// PrintNotice queues a short dim notice, such as the answer to a slash commands.
func (model *SessionModel) PrintNotice(message string) {
	model.Print(renderNotice(model.styles, message))
}

// PrintError queues an error line under a red bullet.
func (model *SessionModel) PrintError(message string) {
	model.Print(renderErrorLine(model.styles, message))
}

// SessionState returns the conversation the screen is showing.
func (model *SessionModel) SessionState() *types.Session { return model.Session }

// SessionUsage returns what the session used so far, with the agent runs and the Codex calls of its phases.
func (model *SessionModel) SessionUsage() types.SessionUsage {
	return model.phaseUsage.addedTo(model.Usage)
}

// IsLoggedIn reports whether the project has an OpenRouter key.
func (model *SessionModel) IsLoggedIn() bool { return model.LoggedIn }

// ToolNames lists the agent tools.
func (model *SessionModel) ToolNames() []string { return model.Dependencies.AgentService.ToolNames() }

// MemoryService returns the memory service, or nil when memory is off.
func (model *SessionModel) MemoryService() types.MemoryService {
	return model.Dependencies.MemoryService
}

// ReflectionIsDue reports whether leaving or /clear should reflect first.
func (model *SessionModel) ReflectionIsDue() bool { return model.reflectionIsDue() }

// ClearConversation starts a new session, which loads memory again.
func (model *SessionModel) ClearConversation() { model.clearConversation() }

// Quit leaves the session.
func (model *SessionModel) Quit() tea.Cmd { return model.quit() }

// OpenLogin shows the masked login box.
func (model *SessionModel) OpenLogin() { model.openLoginInput() }

// BeginCompaction starts the compaction the /compact command validated.
func (model *SessionModel) BeginCompaction(request requests.CompactConversationRequest) tea.Cmd {
	compactionContext, cancel := model.Dependencies.NewTurnContext()
	model.beginWork()
	model.turnEnded = nil
	model.CancelTurn = cancel
	model.Print(renderNotice(model.styles, "Compacting the conversation… (esc to stop)"))
	agentService := model.Dependencies.AgentService
	session := model.Session
	compact := func() tea.Msg {
		outcome, err := agentService.CompactSession(compactionContext, session, request)
		return types.CompactionFinishedMessage{Outcome: outcome, Err: err}
	}
	return tea.Batch(compact, spinnerTick())
}

// clearConversation starts a new session, which loads memory again. The old chat stays saved.
func (model *SessionModel) clearConversation() {
	wasSaved := model.closeChat()
	model.showSession(model.Dependencies.AgentService.NewSession(model.Session.Model))
	model.Print(renderNotice(model.styles, "Started a new conversation. The project's files are unchanged."))
	if wasSaved {
		model.PrintNotice("Type /resume to go back to the old one.")
	}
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

// openLoginFrameworkInput shows the third login box of a project's first login: the framework Forge builds workflows
// with, filled with the default. The answer is saved in .forge/config.json and is fixed from then on.
func (model *SessionModel) openLoginFrameworkInput(modelID string) {
	frameworkInput := textinput.New()
	frameworkInput.Prompt = "Framework: "
	frameworkInput.Placeholder = strings.Join(intakemodels.FrameworkOptions(), " · ")
	frameworkInput.SetValue(model.Dependencies.LoginService.SavedFramework())
	frameworkInput.CursorEnd()
	frameworkInput.Focus()
	model.Print(renderNotice(model.styles, shared.FrameworkBecomesFixedLine))
	model.LoginStep = loginStepFramework
	model.LoginModel = modelID
	model.LoginInput = &frameworkInput
}

// handleLoginKey types into the login box. Enter on the key asks for the model, Enter on the model asks for the
// framework when the project has none yet, and the last Enter checks the key and saves. Esc cancels any step.
func (model *SessionModel) handleLoginKey(key tea.KeyMsg) tea.Cmd {
	switch key.String() {
	case "esc", "ctrl+c":
		model.closeLoginInput()
		model.Print(renderNotice(model.styles, "Login cancelled."))
		return nil
	case "enter":
		return model.advanceLogin(strings.TrimSpace(model.LoginInput.Value()))
	}
	updatedInput, nextCommand := updateLineBox(*model.LoginInput, key)
	model.LoginInput = &updatedInput
	return nextCommand
}

// advanceLogin takes the typed value of the current step and opens the next box, or saves after the last one. The
// model is the last step when the project's framework is already fixed.
func (model *SessionModel) advanceLogin(typedValue string) tea.Cmd {
	if model.LoginStep == LoginStepKey {
		model.openLoginModelInput(typedValue)
		return nil
	}
	if model.LoginStep == loginStepFramework {
		return model.finishLoginInput(model.LoginKey, model.LoginModel, strings.ToLower(typedValue))
	}
	if _, isFrameworkFixed := model.Dependencies.LoginService.FixedFramework(); isFrameworkFixed || model.Dependencies.LoginService.FrameworkSettledAtSigning() {
		return model.finishLoginInput(model.LoginKey, typedValue, "")
	}
	model.openLoginFrameworkInput(typedValue)
	return nil
}

// finishLoginInput closes the login box and saves what was typed.
func (model *SessionModel) finishLoginInput(apiKey string, modelID string, framework string) tea.Cmd {
	model.closeLoginInput()
	return model.saveLogin(apiKey, modelID, framework)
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
	_, wasFrameworkFixed := loginService.FixedFramework()
	turnContext, cancel := model.Dependencies.NewTurnContext()
	return func() tea.Msg {
		defer cancel()
		credentials, err := loginService.Login(turnContext, request)
		return types.LoginFinishedMessage{MaskedKey: maskAPIKey(apiKey), Model: credentials.Model, Framework: credentials.Framework,
			WasFrameworkFixed: wasFrameworkFixed, Err: err}
	}
}

const keyDown = "down"

// loginKeyPurposeLine explains what the saved OpenRouter key is for.
const loginKeyPurposeLine = "Forge uses this key for its own work and for the AI steps of your workflow."

// handleLoginFinished reports the login, with the saved framework, and switches the session to the saved model.
func (model *SessionModel) handleLoginFinished(message types.LoginFinishedMessage) {
	if message.Err != nil {
		model.Print(renderErrorLine(model.styles, message.Err.Error()))
		return
	}
	model.LoggedIn = true
	loggedInModel := model.switchToLoginModel(message.Model)
	frameworkText := " · framework " + SanitizeScreenText(message.Framework)
	if message.Framework == "" {
		frameworkText = " · " + shared.FrameworkSettledAtSigningLine
	}
	model.Print(model.styles.bulletDone.Render(glyphBullet) + " Logged in to OpenRouter with key " + message.MaskedKey +
		" · model " + SanitizeScreenText(loggedInModel) + frameworkText)
	model.Print(renderNotice(model.styles, loginKeyPurposeLine))
	model.PrintNotice(model.ModelNotice(loggedInModel)) // blank, and then not printed, when the model is fine
	if message.WasFrameworkFixed {
		fixedFramework, _ := model.Dependencies.LoginService.FixedFramework()
		model.Print(renderNotice(model.styles, sharederrors.FrameworkFixedMessage(fixedFramework, intakemodels.FrameworkOptions())))
	}
	if model.Dependencies.SetupCheckService != nil {
		model.RunSetupCheck()
	}
}

// switchToLoginModel switches the session to the model that /login saved and returns the model the session uses. A
// running turn or reflection reads the session's model on its own goroutine, so then the switch waits until it ends.
func (model *SessionModel) switchToLoginModel(savedModel string) string {
	if savedModel == "" {
		return model.Session.Model
	}
	if model.Busy {
		model.pendingModel = savedModel
		return savedModel
	}
	model.Session.Model = savedModel
	return savedModel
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
	return commands.EffortLabel(effort)
}

// newTurnContextFrom makes each turn's cancellable context under the command's context.
func newTurnContextFrom(parent context.Context) func() (context.Context, context.CancelFunc) {
	return func() (context.Context, context.CancelFunc) {
		return context.WithCancel(parent)
	}
}
