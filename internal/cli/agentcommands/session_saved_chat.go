package agentcommands

import (
	"fmt"
	"io"
	"slices"
	"time"

	"github.com/spf13/cobra"

	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/program"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/types"
)

const (
	// resumeChatQuestionID is the question of /resume. The screen asks it itself, so no service waits for the answer.
	resumeChatQuestionID = "session.resume_chat"
	// maxShownAnswerLength cuts the last answer that is shown again when a chat goes on.
	maxShownAnswerLength = 600
	// maxChatChoiceLength cuts the title of a chat in the list of /resume.
	maxChatChoiceLength = 70
	chatTimeFormat      = "2006-01-02 15:04"
)

// continuedSession opens the newest saved chat for --continue, and returns nil without the flag. The saved model stays,
// unless the person named another one with --model.
func continuedSession(command *cobra.Command, services types.SessionServices, model string) (*types.Session, error) {
	goesOn, err := command.Flags().GetBool(continueFlagName)
	if err != nil {
		return nil, sharederrors.NewErrInvalidInput("--"+continueFlagName, err.Error())
	}
	if !goesOn {
		return nil, nil
	}
	if services.ChatService == nil {
		return nil, agenterrors.NewErrNoSavedChat()
	}
	return services.ChatService.ContinueChat("", services.AgentService.NewSession(model), command.Flags().Changed(modelFlagName))
}

// openResumeQuestion shows the saved chats of this project, the newest first.
func (model *SessionModel) openResumeQuestion() {
	if model.Dependencies.ChatService == nil {
		model.PrintNotice("Forge does not save chats here.")
		return
	}
	chats, err := model.Dependencies.ChatService.ListChats()
	if err != nil {
		model.PrintError(err.Error())
		return
	}
	if len(chats) == 0 {
		model.PrintNotice("There is no other saved chat in this project. Forge saves a chat from its first prompt on.")
		return
	}
	model.Question = newQuestionPanel(resumeQuestion(chats), make(chan types.QuestionReply, 1), model.width)
}

// resumeQuestion is the question that lists the chats. The answer is the id of the chat.
func resumeQuestion(chats []types.ChatSummary) sharedmodels.Question {
	question := sharedmodels.Question{
		ID: resumeChatQuestionID, Text: "Which chat do you want to go on with?", Kind: sharedmodels.QuestionKindSingleChoice,
		Why: "The chat you are in now stays saved. Press esc to stay in it.",
	}
	for _, chat := range chats {
		question.Options = append(question.Options, sharedmodels.QuestionOption{
			Value: chat.ID, Label: truncateText(chat.Title, maxChatChoiceLength),
			Description: chat.ChangedAt.Local().Format(chatTimeFormat) + " · " + countOfMessages(chat.MessageCount),
		})
	}
	return question
}

// countOfMessages writes "1 message" or "12 messages".
func countOfMessages(count int) string {
	if count == 1 {
		return "1 message"
	}
	return fmt.Sprintf("%d messages", count)
}

// resumeChat leaves the chat on screen and goes on with the picked one. When that fails, the person stays where they are.
func (model *SessionModel) resumeChat(chatID string) {
	model.saveChat()
	freshSession := model.Dependencies.AgentService.NewSession(model.Session.Model)
	session, err := model.Dependencies.ChatService.ContinueChat(chatID, freshSession, false)
	if err != nil {
		model.PrintError(err.Error())
		return
	}
	model.showSession(session)
	model.printLastExchange()
}

// showSession puts another chat on screen, with what it used so far.
func (model *SessionModel) showSession(session *types.Session) {
	model.Session = session
	model.Usage = session.Usage
	model.usageKnown = session.Usage.PromptTokens > 0 || session.Usage.HasUnknownCost
	model.phaseUsage = newPhaseUsage(session.Usage)
}

// printLastExchange shows where the chat stopped: its newest prompt and the start of the answer to it.
func (model *SessionModel) printLastExchange() {
	model.PrintNotice(fmt.Sprintf("Going on with this chat · %s · effort %s", model.Session.Model, effortLabel(model.Session.ReasoningEffort)))
	model.Print(renderUserPrompt(model.styles, model.Session.LastPrompt, model.width))
	lastAnswer := agent.LastAnswer(model.Session)
	if lastAnswer == "" {
		model.PrintNotice("Forge stopped before it answered this. Type \"continue\" to go on.")
		return
	}
	shownAnswer := []rune(lastAnswer)
	if len(shownAnswer) > maxShownAnswerLength {
		shownAnswer = append(shownAnswer[:maxShownAnswerLength], '…')
	}
	model.Print(renderAnswerPiece(model.styles, string(shownAnswer), model.width, true))
}

// saveChat saves the chat on screen with what its phases used, and the model and effort the person may have changed. It
// runs only while no turn does.
func (model *SessionModel) saveChat() {
	saveChatWithPhaseUsage(model.Dependencies.ChatService, model.Session, model.phaseUsage)
}

// LeaveChat ends the work on the chat after the screen closed and prints how to go on with it. When a goroutine still works
// on the chat after the limit, nothing here touches it; the system frees the lock when Forge ends. Another window can have
// a newer chat by the time the person goes on, so the line does not promise that --continue opens this one.
func (model *SessionModel) LeaveChat(output io.Writer, limit time.Duration) {
	if model.WaitForInterruptedTurn(limit) && model.closeChat() {
		fmt.Fprintln(output, "This chat is saved. /resume lists your chats, and this goes on with the newest one: "+program.Command("--"+continueFlagName))
	}
}

// closeChat saves the chat a last time and lets another window open it. It reports whether the person can go on with it.
func (model *SessionModel) closeChat() bool {
	if model.Dependencies.ChatService == nil {
		return false
	}
	model.saveChat()
	return model.Dependencies.ChatService.CloseChat()
}

// saveChatWithPhaseUsage saves the chat together with what its phases used, which only the caller counts.
func saveChatWithPhaseUsage(chatService types.ChatService, session *types.Session, used phaseUsage) {
	if chatService == nil {
		return
	}
	session.Usage = used.addedTo(session.Usage)
	chatService.SaveChat(session)
}

// phaseUsage counts what the phases of one chat used. The agent's own session knows only the calls of the chat.
type phaseUsage struct {
	costs       []types.PhaseCost // one entry per phase
	codexCalls  int
	codexTokens int
}

// newPhaseUsage goes on with what an earlier run of the chat counted.
func newPhaseUsage(savedUsage types.SessionUsage) phaseUsage {
	return phaseUsage{costs: slices.Clone(savedUsage.PhaseCosts), codexCalls: savedUsage.CodexCalls, codexTokens: savedUsage.CodexTokens}
}

// addedTo returns the usage of the chat with the usage of its phases. The list is a copy, because the counting goes on.
func (used *phaseUsage) addedTo(chatUsage types.SessionUsage) types.SessionUsage {
	chatUsage.PhaseCosts = slices.Clone(used.costs)
	chatUsage.CodexCalls = used.codexCalls
	chatUsage.CodexTokens = used.codexTokens
	return chatUsage
}

// addCodexCall counts one Codex call.
func (used *phaseUsage) addCodexCall(tokens int) {
	used.codexCalls++
	used.codexTokens += tokens
}

// addRun adds one finished agent run to the line of its phase.
func (used *phaseUsage) addRun(runCost types.PhaseCost) {
	for index, phaseCost := range used.costs {
		if phaseCost.Phase != runCost.Phase {
			continue
		}
		phaseCost.InputTokens += runCost.InputTokens
		phaseCost.OutputTokens += runCost.OutputTokens
		phaseCost.CostUSD += runCost.CostUSD
		phaseCost.UnknownCostTokens += runCost.UnknownCostTokens
		phaseCost.HasUnknownCost = phaseCost.HasUnknownCost || runCost.HasUnknownCost
		phaseCost.CostIsEstimate = phaseCost.CostIsEstimate || runCost.CostIsEstimate
		used.costs[index] = phaseCost
		return
	}
	used.costs = append(used.costs, runCost)
}

// addEvent counts the event when it is a finished agent run or a Codex call.
func (used *phaseUsage) addEvent(event types.Event) {
	if runCost, isFinishedRun := costOfFinishedRun(event); isFinishedRun {
		used.addRun(runCost)
	}
	if tokens, isCodexCall := codexTokensOf(event); isCodexCall {
		used.addCodexCall(tokens)
	}
}

// closePrintedChat saves the chat of `forge -p` with what its phases used, and closes it.
func (observer *printObserver) closePrintedChat(chatService types.ChatService, session *types.Session) {
	observer.mutex.Lock()
	defer observer.mutex.Unlock()
	saveChatWithPhaseUsage(chatService, session, observer.phaseUsage)
	if chatService != nil {
		chatService.CloseChat()
	}
}

// usageSince returns what the chat itself used after the usage of before. An unknown cost from before stays marked, because
// nobody can tell which part of it is new.
func usageSince(before types.SessionUsage, after types.SessionUsage) types.SessionUsage {
	after.PromptTokens -= before.PromptTokens
	after.CompletionTokens -= before.CompletionTokens
	after.CostUSD -= before.CostUSD
	after.UnknownCostTokens -= before.UnknownCostTokens
	return after
}
