// Package agent is the forge agent (ADR 0009): a model on OpenRouter that runs the whole pipeline by calling one
// tool per phase service, shows its reasoning and tool calls, and stops when it needs the user.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Fixed settings of the agent loop.
const (
	// MaxAgentStepsPerTurn bounds how many model calls one prompt may cause before Forge asks "Continue?".
	MaxAgentStepsPerTurn = 25
	// ContinueQuestionID is the id of the 25-step Continue? question.
	ContinueQuestionID = "agent.continue"
	// ContinueQuestionText is the exact question asked at 25 steps.
	ContinueQuestionText = "Continue?"
	// DefaultReasoningEffort is how hard the model thinks at the default number 3 (medium); /effort can still change it.
	DefaultReasoningEffort = "medium"
	// InterruptedToolResult is the result of a tool call that never ran because the user pressed Esc.
	InterruptedToolResult = "not run: the user interrupted the agent"
	// StoppedToolResult replaces the error of a tool that was running when the person pressed Esc. The tool's own error
	// can tell the model to run a paid step again, which is not what the person wants.
	StoppedToolResult = "stopped: the person pressed Esc while this ran; finished parts are saved"
	// InterruptedTurnNote and FailedAnswerNote end the text of an answer that stopped early, so the model knows what
	// the person saw and that it was not all.
	InterruptedTurnNote = "[Stopped here: the person interrupted this turn. Their next message says how to go on.]"
	FailedAnswerNote    = "[Stopped here: the call to the model failed before this answer was complete.]"
	// CutAnswerToolResult is the result of every tool call of an answer that was cut: its arguments may be cut too.
	CutAnswerToolResult = "not run: your answer was cut at the output limit, so the arguments may not be complete. Send this call again, shorter"
	// CutAnswerInstruction asks the model to go on after an answer that was cut.
	CutAnswerInstruction = GoOnInstructionStart + " your last answer was cut at the output limit. Go on exactly where it stopped and do not repeat it.]"
	// EmptyAnswerInstruction asks the model to go on after an answer without text and without a tool call.
	EmptyAnswerInstruction = GoOnInstructionStart + " your last answer was empty. Think less, and then answer the person or call the next tool.]"
	// GoOnInstructionStart starts the two instructions above. They are user messages, but the person did not write them.
	GoOnInstructionStart = "[Message from Forge, not from the person:"
	// emptyToolArguments replaces arguments that are not valid JSON, because a provider may refuse to read them back.
	emptyToolArguments = "{}"
	// maxSameToolErrorsInARow is how many times in a row one tool may return the same error in a turn before Forge
	// refuses the same call again. A different error, or a call with different arguments, shows the model changed
	// something, so it may run.
	maxSameToolErrorsInARow = 2
	// maxToolFailuresInARow is how many errors in a row, whatever their text, one tool may return in a turn before
	// Forge refuses it, so a model cannot loop for ever on errors that keep changing.
	maxToolFailuresInARow = 4
	// repeatedFailureToolResult is the result of a call refused after the same error twice; %s is the tool name.
	repeatedFailureToolResult = "not run: %s failed twice in a row in this turn with the same error and the same arguments. Do not repeat the same call. Change what the error names: call it again with different arguments (for run_design, pass guidance that avoids the problem), fix the input with another tool, or, when only the person can decide, ask them with ask_user and 2 to 4 options. Decide small things yourself"
	// tooManyFailuresToolResult is the result of a call refused after maxToolFailuresInARow errors; %s is the tool
	// name and %d the number of errors.
	tooManyFailuresToolResult = "not run: %s failed %d times in a row in this turn; stop calling it, explain the failures to the person in plain words and ask them with ask_user and 2 to 4 options how to go on"
	// chatTaskCardOpen is the OPEN line of the task card in the chat. It must not read like a gap in the request: two models
	// searched whole turns for "a missing value" that did not exist.
	chatTaskCardOpen = "nothing; a stage tool asks the person itself when it needs an answer"
	// missingAnswerToolResult is the result of a call refused because the call before it needed an answer nobody can give in
	// this run; %s is the tool name.
	missingAnswerToolResult = "not run: %s stopped at a question that nobody can answer in this run, and it would stop there again. Do not try to get around it. End your turn: say in plain words which question is open, by its id when it has one, and that the person can answer it in the forge chat or, for a question with an id, in the answer file"
	// defaultContextWindowTokens is used when the dependencies give no context window.
	defaultContextWindowTokens = 128000
	// sessionIDTimeFormat turns the session's start time into its id.
	sessionIDTimeFormat = "20060102T150405.000Z"
	// IdleWaitID is the question id of the waiting_for_user event for the time at the empty prompt.
	IdleWaitID = "agent.prompt"
	// maxChatToolErrorLength bounds the error text in a chat_tool event.
	maxChatToolErrorLength = 2000
	// StoppedOutcomePrefix starts the outcome of an episode whose turn ended with an error.
	StoppedOutcomePrefix = "stopped: "
)

// AgentServiceImpl is the default AgentService implementation.
type AgentServiceImpl struct {
	dependencies types.AgentDependencies
	// waitBeforeRetry waits before a model call is tried again. It returns false when the context ended first.
	waitBeforeRetry func(ctx context.Context, wait time.Duration) bool
	// idleSince is when the last work ended, so when the wait at the empty prompt began; zero before the first prompt.
	idleSince time.Time
	// lastPromptedSessionID is the session of the newest prompt. A chat that goes on has turns from an earlier process, so
	// the number of turns does not say which one is the first here.
	lastPromptedSessionID string
	// loweredWindows holds, by model id, a smaller context window Forge learned from a refused conversation.
	loweredWindows map[string]int
}

// NewAgentService builds the agent. Missing optional dependencies get safe defaults.
func NewAgentService(dependencies types.AgentDependencies) types.AgentService {
	return NewAgentServiceWithRetryWait(dependencies, waitUnlessCancelled)
}

// NewAgentServiceWithRetryWait is NewAgentService with another way to wait before a model call is tried again, so a
// test can see the waits without waiting.
func NewAgentServiceWithRetryWait(dependencies types.AgentDependencies, waitBeforeRetry func(ctx context.Context, wait time.Duration) bool) types.AgentService {
	if dependencies.Memory == nil {
		dependencies.Memory = noMemoryService{}
	}
	if dependencies.ContextWindowTokens <= 0 {
		dependencies.ContextWindowTokens = defaultContextWindowTokens
	}
	if dependencies.CurrentTime == nil {
		dependencies.CurrentTime = time.Now
	}
	return &AgentServiceImpl{dependencies: dependencies, waitBeforeRetry: waitBeforeRetry, loweredWindows: map[string]int{}}
}

// NewSession starts a conversation that holds only the system prompt: the fixed instructions, then the memory
// block (the person's preferences, the project's facts and procedures, recent episodes and the project index).
func (service *AgentServiceImpl) NewSession(model string) *types.Session {
	systemPrompt := assets.AgentSystemPrompt
	memoryContext := service.dependencies.Memory.SessionContext()
	if memoryContext != "" {
		systemPrompt += "\n\n" + memoryContext
	}
	systemMessage := types.ChatMessage{Role: openrouteradapters.ChatRoleSystem, Content: systemPrompt}
	number := shared.ThinkingNumberForPhaseService(service.dependencies.PhaseService)
	effort := DefaultReasoningEffort
	if computed := shared.ChatEffortForNumber(number); computed != "" {
		effort = computed
	}
	startedAt := service.dependencies.CurrentTime().UTC()
	return &types.Session{
		ID:               startedAt.Format(sessionIDTimeFormat),
		StartedAt:        startedAt,
		Model:            model,
		ReasoningEffort:  effort,
		DifficultyNumber: number,
		Messages:         []types.ChatMessage{systemMessage},
	}
}

// ToolNames lists the tools the agent can call.
func (service *AgentServiceImpl) ToolNames() []string {
	return service.dependencies.Tools.Names()
}

// RunTurn is one prompt of the user: the agent thinks, calls tools one by one and answers. What happened is saved
// as one episode of the project's memory, also when the turn stops with an error.
func (service *AgentServiceImpl) RunTurn(ctx context.Context, session *types.Session, userPrompt string, prompter types.Prompter, observer types.Observer) error {
	// 1. Check the prompt before anything is sent.
	if err := guardUserPrompt(userPrompt); err != nil {
		return err
	}
	if err := service.guardPromptHoldsNoKey(userPrompt); err != nil {
		return err
	}
	prompter = service.configuredPrompter(prompter)
	service.reportIdleTime()
	defer service.startIdleTime()

	// 2. Add the prompt to the conversation, with the task card first when a signed intent exists, and save it before
	// anything can take long.
	session.TurnCount++
	session.LastPrompt = userPrompt
	if session.Title == "" {
		session.Title = userPrompt
	}
	promptForModel := userPrompt
	if card := service.taskCardFor("chat_agent: answer the person's request with the project tools", userPrompt); card != "" {
		promptForModel = shared.PrependTaskCard(card, userPrompt)
	}
	session.Messages = append(session.Messages, types.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: promptForModel})
	service.saveChat(session)

	// 3. The first turn of a session in this process downloads the model price list when it is old.
	if service.lastPromptedSessionID != session.ID {
		service.lastPromptedSessionID = session.ID
		service.refreshOldModelPrices(ctx)
	}

	// 4. Run the agent loop until it answers.
	record := &types.TurnRecord{}
	err := service.runAgentLoop(ctx, session, prompter, observer, record)

	// 5. Save the turn as an episode: the prompt, the tools used and how it ended.
	service.dependencies.Memory.RecordEpisode(agentmodels.Episode{
		SessionID: session.ID, Kind: agentmodels.EpisodeKindTurn, Prompt: userPrompt,
		ToolsUsed: record.ToolsUsed, Outcome: turnOutcome(record.FinalAnswer, err),
	})
	// 6. Save the chat once more, also after an error or a cancel.
	service.saveChat(session)
	return err
}

// saveChat saves the conversation as it is now, so a kill of Forge loses at most the step that was running.
func (service *AgentServiceImpl) saveChat(session *types.Session) {
	if service.dependencies.Chats != nil {
		service.dependencies.Chats.SaveChat(session)
	}
}

// refreshOldModelPrices downloads the model price list when it is older than a week. A failure is only a warning: the
// old list stays in use.
func (service *AgentServiceImpl) refreshOldModelPrices(ctx context.Context) {
	if service.dependencies.ModelPrices == nil {
		return
	}
	if err := service.dependencies.ModelPrices.RefreshModelPricesIfStale(ctx); err != nil {
		service.dependencies.Logger.Warn("refreshing the model price list failed; the old list stays in use", "error", err)
	}
}

// startIdleTime notes that the work ended and Forge waits at the empty prompt from now on.
func (service *AgentServiceImpl) startIdleTime() {
	service.idleSince = service.dependencies.CurrentTime()
}

// reportIdleTime reports the time since the last work ended as a wait for the person, so it does not count as working
// time (shared.SplitRunTime). It is one event with only the end of the wait.
func (service *AgentServiceImpl) reportIdleTime() {
	if service.dependencies.EventSink == nil || service.idleSince.IsZero() {
		return
	}
	waited := service.dependencies.CurrentTime().Sub(service.idleSince)
	if waited <= 0 {
		return
	}
	eventadapters.EmitBestEffort(service.dependencies.EventSink, service.dependencies.EventRunID(), eventadapters.EventTypeWaitingForUser,
		types.WaitingForUserData{QuestionID: IdleWaitID, State: eventadapters.WaitingStateEnded,
			Result: eventadapters.WaitResultAnswered, WaitedMS: waited.Milliseconds()})
}

// addCallToSessionUsage adds one model call to the session's totals. The usage of a call that never got an answer is
// empty, so it adds nothing.
func addCallToSessionUsage(session *types.Session, callUsage types.ChatUsage) {
	session.Usage.PromptTokens += callUsage.PromptTokens
	session.Usage.CompletionTokens += callUsage.CompletionTokens
	session.Usage.CostUSD += callUsage.CostUSD
	session.Usage.UnknownCostTokens += callUsage.UnknownCostTokens
	session.Usage.HasUnknownCost = session.Usage.HasUnknownCost || callUsage.CostIsUnknown
}

// configuredPrompter wraps the prompter so the time every question waits for the person is in the events, and every
// stage question and answer is recorded in .forge/config.json.
func (service *AgentServiceImpl) configuredPrompter(prompter types.Prompter) types.Prompter {
	if service.dependencies.EventSink != nil {
		prompter = prompteradapters.NewWaitingEventPrompter(prompter, service.dependencies.EventSink,
			service.dependencies.EventRunID, service.dependencies.CurrentTime)
	}
	return shared.NewConfigPrompter(prompter, service.dependencies.ConfigService, service.dependencies.Logger)
}

// runAgentLoop calls the model, runs the tools it picks, and repeats until it answers without a tool call. An answer that
// was cut or empty is not the end: the model is asked to go on, once per turn. The failure records start empty every
// turn, so the person's new message lets a refused tool run again.
func (service *AgentServiceImpl) runAgentLoop(ctx context.Context, session *types.Session, prompter types.Prompter, observer types.Observer, record *types.TurnRecord) error {
	failedCallsByTool := map[string]toolFailureRecord{}
	wasAskedToGoOn := false
	wasShortened := false
	stepsTaken := 0
	for {
		// 1. Call the model.
		response, err := service.callModelThatFits(ctx, session, observer, record, &wasShortened)
		if err != nil {
			return err
		}
		response.Message = giveRepeatedCallsNewIDs(session.Messages, response.Message)
		// 2. Do what the answer needs.
		switch endingOfAnswer(response) {
		case answerIsComplete:
			session.Messages = append(session.Messages, response.Message)
			record.FinalAnswer = response.Message.Content
			return nil
		case answerCallsTools:
			session.Messages = append(session.Messages, withValidArguments(response.Message))
			record.ToolsUsed = addToolNames(record.ToolsUsed, response.Message.ToolCalls)
			service.saveChat(session)
			service.runToolCalls(ctx, session, response.Message.ToolCalls, prompter, observer, failedCallsByTool)
		case answerHasCutToolCalls:
			service.refuseCutToolCalls(session, response.Message, observer)
			service.saveChat(session)
		case answerIsIncomplete:
			keepAnswerText(session, response.Message)
			if wasAskedToGoOn {
				return service.incompleteAnswerError(response)
			}
			wasAskedToGoOn = true
			askModelToGoOn(session, response.Message)
			service.saveChat(session)
		}
		// 3. Count the step, and stop when the person cancelled or does not want more steps.
		stepsTaken++
		continueTurn, err := service.mayTakeAnotherStep(ctx, session, stepsTaken, prompter)
		if err != nil {
			return err
		}
		if !continueTurn {
			record.FinalAnswer = LastAssistantText(session)
			return nil
		}
	}
}

// callModelThatFits keeps the conversation inside the context window and calls the model. When the model still refuses it
// as too long, Forge shortens it and asks again, once per turn; wasShortened remembers that for the whole turn.
func (service *AgentServiceImpl) callModelThatFits(ctx context.Context, session *types.Session, observer types.Observer,
	record *types.TurnRecord, wasShortened *bool) (types.ChatResponse, error) {
	service.ManageContext(ctx, session, record)
	response, err := service.callModel(ctx, session, observer)
	if !isTooLongRefusal(err) || *wasShortened {
		return response, err
	}
	*wasShortened = true
	return service.shortenAndCallAgain(ctx, session, observer, record, err)
}

// giveRepeatedCallsNewIDs returns the answer with a new id for every tool call whose id the conversation already holds. A
// provider that sends no ids gets call_0 in every answer. Forge finds the tool of a result by its id, and a provider can
// refuse a conversation with a repeated one.
func giveRepeatedCallsNewIDs(messages []types.ChatMessage, answer types.ChatMessage) types.ChatMessage {
	usedIDs := slices.Collect(maps.Keys(toolNamesByCallID(messages)))
	nextNumber := len(usedIDs)
	finalIDs := map[string]string{}                   // the id from the provider → the id the first call with it has now
	answer.ToolCalls = slices.Clone(answer.ToolCalls) // a copy, so the answer of the chat client stays as it is
	for index := range answer.ToolCalls {
		toolCall := &answer.ToolCalls[index]
		providerID := toolCall.ID
		for slices.Contains(usedIDs, toolCall.ID) {
			toolCall.ID = "call_" + strconv.Itoa(nextNumber)
			nextNumber++
		}
		usedIDs = append(usedIDs, toolCall.ID)
		if _, found := finalIDs[providerID]; !found {
			finalIDs[providerID] = toolCall.ID
		}
	}
	answer.ReasoningDetails = renameReasoningBlocks(answer.ReasoningDetails, finalIDs)
	return answer
}

// renameReasoningBlocks gives a reasoning block that names a renamed tool call the new id too, because a provider can use
// the id to link the block to its call. Every other field stays as it is. Without such a block, or when the blocks are not a
// list Forge can read, it returns them unchanged.
func renameReasoningBlocks(reasoningDetails json.RawMessage, finalIDs map[string]string) json.RawMessage {
	var blocks []map[string]json.RawMessage
	if err := json.Unmarshal(reasoningDetails, &blocks); err != nil {
		return reasoningDetails
	}
	wasRenamed := false
	for _, block := range blocks {
		var blockID string
		if err := json.Unmarshal(block["id"], &blockID); err != nil {
			continue // a block without an id names no call
		}
		finalID, namesACall := finalIDs[blockID]
		if namesACall && finalID != blockID {
			block["id"] = json.RawMessage(strconv.Quote(finalID)) // finalID is call_<number>, so it needs no escaping
			wasRenamed = true
		}
	}
	if !wasRenamed {
		return reasoningDetails
	}
	encoded, err := json.Marshal(blocks)
	if err != nil {
		return reasoningDetails
	}
	return encoded
}

// refuseCutToolCalls keeps the calls of a cut answer in the conversation without running one, and tells the model to
// send each of them again.
func (service *AgentServiceImpl) refuseCutToolCalls(session *types.Session, message types.ChatMessage, observer types.Observer) {
	service.dependencies.Logger.Warn("the model's answer was cut; its tool calls were not run", "tool_calls", len(message.ToolCalls))
	message = withValidArguments(message)
	session.Messages = append(session.Messages, message)
	for _, toolCall := range message.ToolCalls {
		call := types.ToolCall{ID: toolCall.ID, Name: toolCall.Function.Name, Arguments: toolCall.Function.Arguments}
		observer.ToolStarted(call)
		result := types.ToolResult{Text: CutAnswerToolResult, IsError: true}
		observer.ToolFinished(call, result)
		service.emitChatTool(session, call, result, 0)
		session.Messages = append(session.Messages, types.ChatMessage{
			Role: openrouteradapters.ChatRoleTool, ToolCallID: call.ID, Content: CutAnswerToolResult,
		})
	}
}

// withValidArguments returns the message as the conversation keeps it: arguments that are not valid JSON become {}. The
// message itself stays as it is, so a tool can still report what is wrong with its arguments.
func withValidArguments(message types.ChatMessage) types.ChatMessage {
	message.ToolCalls = append([]types.ChatToolCall{}, message.ToolCalls...)
	for index := range message.ToolCalls {
		if !json.Valid([]byte(message.ToolCalls[index].Function.Arguments)) {
			message.ToolCalls[index].Function.Arguments = emptyToolArguments
		}
	}
	return message
}

// keepAnswerText keeps the text of an incomplete answer in the conversation. An answer without text is left out,
// because some providers refuse an empty assistant message.
func keepAnswerText(session *types.Session, message types.ChatMessage) {
	if strings.TrimSpace(message.Content) != "" {
		session.Messages = append(session.Messages, message)
	}
}

// askModelToGoOn adds Forge's instruction to go on. It is not a turn of the person, so TurnCount stays the same.
func askModelToGoOn(session *types.Session, message types.ChatMessage) {
	instruction := CutAnswerInstruction
	if strings.TrimSpace(message.Content) == "" {
		instruction = EmptyAnswerInstruction
	}
	session.Messages = append(session.Messages, types.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: instruction})
}

// incompleteAnswerError logs and returns the error of the second incomplete answer of a turn.
func (service *AgentServiceImpl) incompleteAnswerError(response types.ChatResponse) error {
	service.dependencies.Logger.Error("the model's answer was incomplete twice in one turn", "finish_reason", response.FinishReason)
	return agenterrors.NewErrAgentAnswerIncomplete(response.FinishReason == finishReasonLength)
}

// mayTakeAnotherStep reports whether the turn may go on. A cancelled turn may not. At every MaxAgentStepsPerTurn steps
// the person decides.
func (service *AgentServiceImpl) mayTakeAnotherStep(ctx context.Context, session *types.Session, stepsTaken int, prompter types.Prompter) (bool, error) {
	if ctx.Err() != nil {
		keepStoppedAnswer(session, "", true)
		return false, agenterrors.NewErrAgentTurnCancelled()
	}
	if stepsTaken%MaxAgentStepsPerTurn != 0 {
		return true, nil
	}
	mayContinue, err := service.askContinueAfterSteps(prompter)
	if err != nil && ctx.Err() != nil { // the person pressed Esc at the question
		keepStoppedAnswer(session, "", true)
		return false, agenterrors.NewErrAgentTurnCancelled()
	}
	return mayContinue, err
}

// askContinueAfterSteps asks "Continue?" at the step limit. Without a person it stops with exit code 7 as before.
func (service *AgentServiceImpl) askContinueAfterSteps(prompter types.Prompter) (bool, error) {
	if !prompteradapters.AsksPerson(prompter) {
		service.dependencies.Logger.Warn("agent turn reached the step limit", "max_steps", MaxAgentStepsPerTurn)
		return false, agenterrors.NewErrTooManyAgentSteps(MaxAgentStepsPerTurn)
	}
	question := sharedmodels.Question{
		ID: ContinueQuestionID, Kind: sharedmodels.QuestionKindConfirm, Text: ContinueQuestionText,
		Why:     "Forge took 25 steps. Continue for 25 more, or answer with what is done.",
		Default: sharedmodels.ConfirmAnswerNo, Recommended: sharedmodels.ConfirmAnswerNo,
	}
	answer, err := prompter.Ask(question)
	if err != nil {
		service.dependencies.Logger.Warn("agent Continue? question failed; stopping at the step limit", "error", err)
		return false, agenterrors.NewErrTooManyAgentSteps(MaxAgentStepsPerTurn)
	}
	if len(answer.Values) > 0 && answer.Values[0] == sharedmodels.ConfirmAnswerYes {
		return true, nil
	}
	return false, nil
}

// LastAssistantText returns the last assistant text of the session, or an empty line when it had none.
func LastAssistantText(session *types.Session) string {
	for index := len(session.Messages) - 1; index >= 0; index-- {
		message := session.Messages[index]
		if message.Role == openrouteradapters.ChatRoleAssistant && strings.TrimSpace(message.Content) != "" {
			return message.Content
		}
	}
	return ""
}

// addToolNames adds the names of the called tools that are not in the list yet, in the order first called.
func addToolNames(toolNames []string, toolCalls []types.ChatToolCall) []string {
	for _, toolCall := range toolCalls {
		if !containsText(toolNames, toolCall.Function.Name) {
			toolNames = append(toolNames, toolCall.Function.Name)
		}
	}
	return toolNames
}

// turnOutcome is the episode's outcome: the final answer, or why the turn stopped.
func turnOutcome(finalAnswer string, err error) string {
	if err != nil {
		return StoppedOutcomePrefix + err.Error()
	}
	return finalAnswer
}

// callModel streams one model call. When the provider refuses the saved reasoning blocks, it retries once without
// reasoning, because a conversation must never get stuck on them. The text of an answer that stops early stays in the
// conversation. An answer the provider stopped (a content filter, a failure on its side) is an error. The text of a
// filtered answer is left out, so the next call does not send it to the provider again.
func (service *AgentServiceImpl) callModel(ctx context.Context, session *types.Session, observer types.Observer) (types.ChatResponse, error) {
	var shownText strings.Builder
	onDelta := func(delta types.ChatDelta) {
		if delta.ReasoningText != "" {
			observer.ReasoningDelta(delta.ReasoningText)
		}
		if delta.ContentText != "" {
			shownText.WriteString(delta.ContentText)
			observer.TextDelta(delta.ContentText)
		}
	}
	response, err := service.callChatWithRetries(ctx, session, types.ModelRoleChat, service.chatRequest(session), onDelta)
	if err != nil && !isTooLongRefusal(err) && isReasoningRefusal(err) && session.ReasoningEffort != "" {
		service.dependencies.Logger.Warn("model refused the reasoning blocks; retrying without reasoning", "error", err)
		dropReasoningDetails(session)
		session.ReasoningEffort = ""
		response, err = service.callChatWithRetries(ctx, session, types.ModelRoleChat, service.chatRequest(session), onDelta)
	}
	if err != nil {
		observer.ModelCallFinished(session) // a failed call can have cost money too
		keepStoppedAnswer(session, shownText.String(), ctx.Err() != nil)
		return types.ChatResponse{}, service.modelCallError(ctx, session.Model, err)
	}
	session.LastPromptTokens = response.Usage.PromptTokens
	observer.ModelCallFinished(session)
	if err := service.guardProviderDidNotStopAnswer(response); err != nil {
		if response.FinishReason != finishReasonContentFilter {
			keepStoppedAnswer(session, shownText.String(), false)
		}
		return types.ChatResponse{}, err
	}
	return response, nil
}

// keepStoppedAnswer adds what the person saw of an answer that stopped early to the conversation, with a note that says
// why it stopped, so the model knows what the person means by "not that one". Reasoning and half tool calls are left
// out. Without any text only an interruption gets a note.
func keepStoppedAnswer(session *types.Session, shownText string, wasInterrupted bool) {
	shownText = strings.TrimSpace(shownText)
	if shownText == "" && !wasInterrupted {
		return
	}
	note := FailedAnswerNote
	if wasInterrupted {
		note = InterruptedTurnNote
	}
	content := strings.TrimSpace(shownText + "\n\n" + note)
	session.Messages = append(session.Messages, types.ChatMessage{Role: openrouteradapters.ChatRoleAssistant, Content: content})
}

// callChatWithRetries makes the model call and, when it fails for a moment (isTransientModelError), waits and tries
// again, at most len(transientRetryWaits) times, so a network hiccup never ends the person's session. The usage of
// every try joins the session, because a failed try can cost money too. A try that sent only reasoning is made again too,
// and the person is told. Once the answer or a tool call began, the call is never repeated. onDelta is nil for a call
// nobody watches, such as a summary: it may be repeated also after text came in.
func (service *AgentServiceImpl) callChatWithRetries(ctx context.Context, session *types.Session, role string,
	request types.ChatRequest, onDelta func(types.ChatDelta)) (types.ChatResponse, error) {
	for attempt := 0; ; attempt++ {
		arrived := arrivedPieces{}
		response, err := service.streamChatWithEvent(ctx, role, request, arrived.wrap(onDelta))
		addCallToSessionUsage(session, response.Usage)
		if err == nil || arrived.answerBegan || !isTransientModelError(err) {
			return response, err
		}
		wait, mayTryAgain := nextRetryWait(attempt, err)
		if !mayTryAgain {
			return response, err
		}
		service.dependencies.Logger.Warn("the model call failed for a moment; trying again", "role", role, "attempt", attempt+1,
			"wait", wait, "error", err)
		if arrived.hasReasoning {
			service.tellPersonModelWasLost(wait)
		}
		if !service.waitBeforeRetry(ctx, wait) {
			return response, err
		}
	}
}

// streamChatWithEvent makes one StreamChat call, measures how long reasoning streamed, and reports the call as
// exactly one model_call event with its role, level and measured or unknown values. The event goes to the run sink.
func (service *AgentServiceImpl) streamChatWithEvent(ctx context.Context, role string, request types.ChatRequest,
	onDelta func(types.ChatDelta)) (types.ChatResponse, error) {
	startedAt := service.dependencies.CurrentTime()
	timing := reasoningTiming{currentTime: service.dependencies.CurrentTime}
	response, err := service.dependencies.ChatClient.StreamChat(ctx, request, timing.wrap(onDelta))
	usage := usageOfChatCall(response.Usage, err)
	usage = timing.apply(usage)
	usage.ThinkingTokensKnown = response.Usage.ThinkingTokensKnown
	usage.ThinkingTokens = response.Usage.ThinkingTokens
	if service.dependencies.EventSink != nil {
		level := request.ReasoningEffort
		if level == "" {
			level = "off"
		}
		eventadapters.EmitModelCall(service.dependencies.EventSink, service.dependencies.EventRunID(), eventadapters.ModelCall{
			Role: role, Provider: eventadapters.ModelProviderOpenRouter, RequestedModel: request.Model,
			Usage: usage, Duration: service.dependencies.CurrentTime().Sub(startedAt), Err: err, ThinkingLevel: level,
			FinishReason: response.FinishReason, GenerationID: response.GenerationID,
		})
	}
	return response, err
}

// reasoningTiming records when reasoning text streamed during one model call.
type reasoningTiming struct {
	currentTime func() time.Time
	start       time.Time
	end         time.Time
}

// wrap returns the delta callback that records reasoning timing before passing the delta on.
func (timing *reasoningTiming) wrap(onDelta func(types.ChatDelta)) func(types.ChatDelta) {
	return func(delta types.ChatDelta) {
		now := timing.currentTime()
		if delta.ReasoningText != "" {
			if timing.start.IsZero() {
				timing.start = now
			}
			if delta.ContentText != "" && timing.end.IsZero() {
				timing.end = now
			}
		} else if !timing.start.IsZero() && timing.end.IsZero() && delta.ContentText != "" {
			timing.end = now
		}
		onDelta(delta)
	}
}

// apply writes the measured reasoning duration into the usage when reasoning streamed.
func (timing *reasoningTiming) apply(usage types.Usage) types.Usage {
	if timing.start.IsZero() {
		return usage
	}
	end := timing.end
	if end.IsZero() {
		end = timing.currentTime()
	}
	elapsed := end.Sub(timing.start)
	if elapsed < 0 {
		elapsed = 0
	}
	usage.ThinkingMS = elapsed.Milliseconds()
	usage.ThinkingMSKnown = true
	return usage
}

// callHelperModel asks the chat model for one helper text, such as a summary, and reports every try as one model_call
// event with the given role. A helper call always uses level off (form task).
func (service *AgentServiceImpl) callHelperModel(ctx context.Context, session *types.Session, request types.ChatRequest, role string) (types.ChatResponse, error) {
	request.ReasoningEffort = ""
	return service.callChatWithRetries(ctx, session, role, request, nil)
}

// usageOfChatCall turns the usage of one chat call into the usage of an event. The cost of a failed call is unknown,
// unless OpenRouter named it before the call failed.
func usageOfChatCall(chatUsage types.ChatUsage, callError error) types.Usage {
	usage := types.Usage{InputTokens: chatUsage.PromptTokens, OutputTokens: chatUsage.CompletionTokens,
		CostUSD: chatUsage.CostUSD, CostSource: types.CostSourceOpenRouterCost}
	failedWithoutCost := callError != nil && chatUsage.CostUSD == 0
	if failedWithoutCost || chatUsage.CostIsUnknown {
		usage.CostUSD = 0
		usage.CostSource = types.CostSourceUnknown
	}
	return usage
}

// syncSessionEffort updates the session effort when the saved difficulty number changed, unless /effort set it.
func (service *AgentServiceImpl) syncSessionEffort(session *types.Session) {
	if session == nil || service.dependencies.PhaseService == nil || session.ReasoningEffortSetByUser {
		return
	}
	number := shared.ThinkingNumberForPhaseService(service.dependencies.PhaseService)
	if session.DifficultyNumber == 0 {
		session.DifficultyNumber = number
		return
	}
	if number == session.DifficultyNumber {
		return
	}
	if session.ReasoningEffort != shared.ChatEffortForNumber(session.DifficultyNumber) {
		return
	}
	session.ReasoningEffort = shared.ChatEffortForNumber(number)
	session.DifficultyNumber = number
}

// chatRequest builds one model call from the session.
func (service *AgentServiceImpl) chatRequest(session *types.Session) types.ChatRequest {
	service.syncSessionEffort(session)
	return types.ChatRequest{
		Model:           session.Model,
		Messages:        session.Messages,
		Tools:           service.dependencies.Tools.Definitions(),
		ReasoningEffort: session.ReasoningEffort,
	}
}

// taskCardFor builds the task card of a chat prompt. A signed intent gives the request, answers and framework;
// without one the prompt text is R1 and the fixed login framework (or typescript) names the framework.
func (service *AgentServiceImpl) taskCardFor(task string, requestText string) string {
	framework := ""
	if service.dependencies.ConfigService != nil {
		if config, err := service.dependencies.ConfigService.LoadConfig(); err == nil && config != nil {
			framework = config.Framework
		}
	}
	if service.dependencies.IntentService != nil {
		if intent, err := service.dependencies.IntentService.GetIntent(); err == nil && intent != nil {
			return shared.BuildTaskCardForIntent(task, shared.FrameworkForTaskCard(intent, framework), intent,
				"changing requirements silently, other frameworks and files outside the project", chatTaskCardOpen,
				"the answer or tool call the task asks for")
		}
	}
	return shared.BuildTaskCard(shared.TaskCardInput{
		Task: task, Framework: shared.FrameworkForTaskCard(nil, framework), Request: requestText,
		NotPartOfThisTask: "changing requirements silently, other frameworks and files outside the project",
		Open:              chatTaskCardOpen, Return: "the answer or tool call the task asks for",
	})
}

// modelCallError turns a failed call into the error the user sees: cancelled when they pressed Esc, the
// not-logged-in error unchanged, ErrConversationTooLong, and ErrCallingModel with advice for everything else.
func (service *AgentServiceImpl) modelCallError(ctx context.Context, model string, err error) error {
	if ctx.Err() != nil {
		return agenterrors.NewErrAgentTurnCancelled()
	}
	var codedError types.ExitCoder
	if errors.As(err, &codedError) {
		return err
	}
	service.dependencies.Logger.Error("agent model call failed", "model", model, "error", err)
	if isTooLongRefusal(err) {
		return agenterrors.NewErrConversationTooLong(model, err)
	}
	return agenterrors.NewErrCallingModel(model, adviceForModelError(err), err)
}

// runToolCalls runs every tool call of one model answer in order and adds one result per call, so the next model
// call always sees a result for each call it made (the chat API requires that), even after Esc or a refusal.
// failedCallsByTool holds, per tool name, the errors in a row that tool returned in this turn.
func (service *AgentServiceImpl) runToolCalls(ctx context.Context, session *types.Session, toolCalls []types.ChatToolCall,
	prompter types.Prompter, observer types.Observer, failedCallsByTool map[string]toolFailureRecord) {
	for _, toolCall := range toolCalls {
		call := types.ToolCall{ID: toolCall.ID, Name: toolCall.Function.Name, Arguments: toolCall.Function.Arguments}
		result := types.ToolResult{Text: InterruptedToolResult, IsError: true}
		startedAt := service.dependencies.CurrentTime()
		if ctx.Err() == nil {
			result = service.runOneToolCall(ctx, call, prompter, observer, failedCallsByTool)
		}
		service.emitChatTool(session, call, result, service.dependencies.CurrentTime().Sub(startedAt))
		session.Messages = append(session.Messages, types.ChatMessage{
			Role:       openrouteradapters.ChatRoleTool,
			ToolCallID: toolCall.ID,
			Content:    result.Text,
		})
		service.saveChat(session)
	}
}

// runOneToolCall runs one call, or refuses it when the tool keeps failing, tells the observer and updates the
// tool's failure record. A refused call does not change the record; recordToolResult says how a result does.
func (service *AgentServiceImpl) runOneToolCall(ctx context.Context, call types.ToolCall, prompter types.Prompter,
	observer types.Observer, failedCallsByTool map[string]toolFailureRecord) types.ToolResult {
	observer.ToolStarted(call)
	failures := failedCallsByTool[call.Name]
	if !guardToolMayRunAgain(call.Name, failures, call.Arguments) {
		service.dependencies.Logger.Warn("agent tool refused after repeated failures", "tool", call.Name,
			"failures", failures.failuresInARow, "same_error_in_a_row", failures.sameErrorInARow)
		refusal := types.ToolResult{Text: toolRefusalText(call.Name, failures, call.Arguments), IsError: true}
		observer.ToolFinished(call, refusal)
		return refusal
	}
	result := service.dependencies.Tools.Run(ctx, call, prompter)
	if result.IsError && ctx.Err() != nil {
		result.Text = StoppedToolResult
	}
	failedCallsByTool[call.Name] = recordToolResult(call.Name, failures, call.Arguments, result)
	observer.ToolFinished(call, result)
	return result
}

// emitChatTool reports one tool call as a chat_tool event. A good result is not in it, only its length. The secrets are
// removed before the error is cut, because half a key is not recognized any more.
func (service *AgentServiceImpl) emitChatTool(session *types.Session, call types.ToolCall, result types.ToolResult, duration time.Duration) {
	if service.dependencies.EventSink == nil {
		return
	}
	data := types.ChatToolData{
		SessionID: session.ID, Turn: session.TurnCount, ToolUseID: call.ID, Tool: call.Name,
		Arguments: service.argumentsForEvent(call.Arguments), IsError: result.IsError,
		ResultLength: len(result.Text), DurationMS: duration.Milliseconds(),
	}
	if result.IsError {
		data.Error = cutText(shared.RedactText(result.Text, service.dependencies.SecretScanner), maxChatToolErrorLength, "…")
	}
	eventadapters.EmitBestEffort(service.dependencies.EventSink, service.dependencies.EventRunID(), eventadapters.EventTypeChatTool, data)
}

// argumentsForEvent returns the arguments without secrets: as JSON, or as a text when they are not valid JSON.
func (service *AgentServiceImpl) argumentsForEvent(arguments string) json.RawMessage {
	redacted := shared.RedactText(arguments, service.dependencies.SecretScanner)
	if json.Valid([]byte(redacted)) {
		return json.RawMessage(redacted)
	}
	encoded, err := json.Marshal(redacted)
	if err != nil {
		return json.RawMessage(emptyToolArguments)
	}
	return encoded
}

// toolFailureRecord is what one turn remembers about the latest errors in a row of one tool.
type toolFailureRecord struct {
	failuresInARow  int    // errors in a row, whatever their text
	sameErrorInARow int    // errors in a row whose text equals lastErrorText
	lastErrorText   string // the text of the latest error, without its details, trimmed
	lastErrorCode   string // the code of the latest error, or "" when it has none
	lastArguments   string // the arguments of the latest failed call, trimmed
	// missingAnswers counts the calls that stopped at a question nobody can answer in this run. Other errors in between
	// do not clear it, because the question is still open.
	missingAnswers         int
	missingAnswerArguments string // the arguments of the latest of those calls
}

// recordToolResult returns the tool's failure record after one more result. A success clears the record. An error
// adds one failure, and continues the same-error streak only when its text equals the last error: a different
// error (for example fewer problems left) shows the model is making progress, so it starts a new streak. The details
// of a failed step are not compared, because they hold run ids, costs and paths that change every time. A design change
// that waits for a person's yes is no error, but it is kept too, so the same step does not stop there again.
func recordToolResult(toolName string, failures toolFailureRecord, arguments string, result types.ToolResult) toolFailureRecord {
	if !result.IsError && !waitsForAPersonsYes(toolName, result.ErrorCode) {
		return toolFailureRecord{}
	}
	errorText, _, _ := strings.Cut(result.Text, ToolFailureDetailsStart)
	errorText = strings.TrimSpace(errorText)
	failures.lastArguments = canonicalArguments(arguments)
	failures.failuresInARow++
	if failures.sameErrorInARow > 0 && errorText == failures.lastErrorText {
		failures.sameErrorInARow++
	} else {
		failures.sameErrorInARow = 1
	}
	failures.lastErrorText = errorText
	failures.lastErrorCode = result.ErrorCode
	if result.NeedsAnswer {
		failures.missingAnswers++
		failures.missingAnswerArguments = failures.lastArguments
	}
	return failures
}

// toolRefusalText says why a call was refused: a missing answer, the same error twice in a row, or too many errors in a
// row.
func toolRefusalText(toolName string, failures toolFailureRecord, arguments string) string {
	if stoppedForAMissingAnswer(toolName, failures, arguments) {
		return fmt.Sprintf(missingAnswerToolResult, toolName)
	}
	if failures.failuresInARow >= maxToolFailuresInARow {
		return fmt.Sprintf(tooManyFailuresToolResult, toolName, failures.failuresInARow)
	}
	return fmt.Sprintf(repeatedFailureToolResult, toolName)
}

// dropReasoningDetails removes the saved reasoning blocks from every message of the session.
func dropReasoningDetails(session *types.Session) {
	for index := range session.Messages {
		session.Messages[index].ReasoningDetails = json.RawMessage(nil)
	}
}

// noMemoryService is the memory of an agent built without one (tests, or a project without a .forge folder): it
// loads nothing and saves nothing.
type noMemoryService struct{}

func (noMemoryService) Remember(requests.RememberMemoryRequest) (bool, error) {
	return false, agenterrors.NewErrMemoryUnavailable(agenterrors.NoMemoryFolderReason)
}
func (noMemoryService) Forget(requests.ForgetMemoryRequest) error {
	return agenterrors.NewErrMemoryUnavailable(agenterrors.NoMemoryFolderReason)
}
func (noMemoryService) SessionContext() string            { return "" }
func (noMemoryService) RecordEpisode(agentmodels.Episode) {}
func (noMemoryService) CheckRemember(requests.RememberMemoryRequest) error {
	return agenterrors.NewErrMemoryUnavailable(agenterrors.NoMemoryFolderReason)
}
func (noMemoryService) MemoryOverview() types.MemoryOverview { return types.MemoryOverview{} }
