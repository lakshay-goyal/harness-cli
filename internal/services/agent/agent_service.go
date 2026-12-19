// Package agent is the forge agent (ADR 0009): a model on OpenRouter that runs the whole pipeline by calling one
// tool per phase service, shows its reasoning and tool calls, and stops when it needs the user.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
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
	// defaultContextWindowTokens is used when the dependencies give no context window.
	defaultContextWindowTokens = 128000
	// sessionIDTimeFormat turns the session's start time into its id.
	sessionIDTimeFormat = "20060102T150405.000Z"
	// StoppedOutcomePrefix starts the outcome of an episode whose turn ended with an error.
	StoppedOutcomePrefix = "stopped: "
)

// AgentServiceImpl is the default AgentService implementation.
type AgentServiceImpl struct {
	dependencies types.AgentDependencies
}

// NewAgentService builds the agent. Missing optional dependencies get safe defaults.
func NewAgentService(dependencies types.AgentDependencies) types.AgentService {
	if dependencies.Memory == nil {
		dependencies.Memory = noMemoryService{}
	}
	if dependencies.ContextWindowTokens <= 0 {
		dependencies.ContextWindowTokens = defaultContextWindowTokens
	}
	if dependencies.CurrentTime == nil {
		dependencies.CurrentTime = time.Now
	}
	return &AgentServiceImpl{dependencies: dependencies}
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
	return &types.Session{
		ID:               service.dependencies.CurrentTime().UTC().Format(sessionIDTimeFormat),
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
	prompter = service.configuredPrompter(prompter)

	// 2. Add the prompt to the conversation, with the task card first when a signed intent exists.
	session.TurnCount++
	promptForModel := userPrompt
	if card := service.taskCardFor("chat_agent: answer the person's request with the project tools", userPrompt); card != "" {
		promptForModel = shared.PrependTaskCard(card, userPrompt)
	}
	session.Messages = append(session.Messages, types.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: promptForModel})

	// 3. The first turn of a session downloads the model price list when it is old.
	if session.TurnCount == 1 {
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
	return err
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

// addCallToSessionUsage adds one model call to the session's totals.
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

// runAgentLoop calls the model, runs the tools it picks, and repeats until it answers without a tool call. Before
// each call it keeps the conversation inside the context window. The failure records start empty every turn, so
// the person's new message lets a refused tool run again.
func (service *AgentServiceImpl) runAgentLoop(ctx context.Context, session *types.Session, prompter types.Prompter, observer types.Observer, record *types.TurnRecord) error {
	failedCallsByTool := map[string]toolFailureRecord{}
	stepsInSegment := 0
	for {
		service.ManageContext(ctx, session, record)
		response, err := service.callModel(ctx, session, observer)
		if err != nil {
			return err
		}
		session.Messages = append(session.Messages, response.Message)
		if len(response.Message.ToolCalls) == 0 {
			record.FinalAnswer = response.Message.Content
			return nil
		}
		record.ToolsUsed = addToolNames(record.ToolsUsed, response.Message.ToolCalls)
		service.runToolCalls(ctx, session, response.Message.ToolCalls, prompter, observer, failedCallsByTool)
		if ctx.Err() != nil {
			return agenterrors.NewErrAgentTurnCancelled()
		}
		stepsInSegment++
		if stepsInSegment < MaxAgentStepsPerTurn {
			continue
		}
		continueTurn, err := service.askContinueAfterSteps(prompter)
		if err != nil {
			return err
		}
		if !continueTurn {
			record.FinalAnswer = LastAssistantText(session)
			return nil
		}
		stepsInSegment = 0
	}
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

// callModel streams one model call and adds its usage to the session. When the provider refuses the saved
// reasoning blocks, it retries once without reasoning, because a conversation must never get stuck on them.
func (service *AgentServiceImpl) callModel(ctx context.Context, session *types.Session, observer types.Observer) (types.ChatResponse, error) {
	onDelta := func(delta types.ChatDelta) {
		if delta.ReasoningText != "" {
			observer.ReasoningDelta(delta.ReasoningText)
		}
		if delta.ContentText != "" {
			observer.TextDelta(delta.ContentText)
		}
	}
	response, err := service.streamChatWithRetries(ctx, session, onDelta)
	if err != nil && isReasoningRefusal(err) && session.ReasoningEffort != "" {
		service.dependencies.Logger.Warn("model refused the reasoning blocks; retrying without reasoning", "error", err)
		dropReasoningDetails(session)
		session.ReasoningEffort = ""
		response, err = service.streamChatWithRetries(ctx, session, onDelta)
	}
	if err != nil {
		return types.ChatResponse{}, service.modelCallError(ctx, session.Model, err)
	}
	addCallToSessionUsage(session, response.Usage)
	session.LastPromptTokens = response.Usage.PromptTokens
	observer.ModelCallFinished(session)
	return response, nil
}

// streamChatWithRetries makes the model call and, when it fails for a moment (a timeout, a dropped connection,
// HTTP 429 or 5xx) before anything streamed, tries again after a short wait, at most len(transientRetryWaits) times,
// so a network hiccup never ends the person's session. A call that streamed text is never repeated.
func (service *AgentServiceImpl) streamChatWithRetries(ctx context.Context, session *types.Session, onDelta func(types.ChatDelta)) (types.ChatResponse, error) {
	streamed := false
	trackingDelta := func(delta types.ChatDelta) {
		streamed = true
		onDelta(delta)
	}
	for attempt := 0; ; attempt++ {
		response, err := service.streamChatWithEvent(ctx, service.chatRequest(session), trackingDelta)
		if err == nil || streamed || attempt >= len(transientRetryWaits) || !isTransientModelError(err) {
			return response, err
		}
		service.dependencies.Logger.Warn("the model call failed for a moment; trying again", "attempt", attempt+1, "error", err)
		if !waitUnlessCancelled(ctx, transientRetryWaits[attempt]) {
			return response, err
		}
	}
}

// streamChatWithEvent makes one StreamChat call, measures how long reasoning streamed, and reports the call as
// exactly one model_call event with its level and measured or unknown values. The call's events go to the run sink.
func (service *AgentServiceImpl) streamChatWithEvent(ctx context.Context, request types.ChatRequest,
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
			Role: types.ModelRoleChat, Provider: eventadapters.ModelProviderOpenRouter, RequestedModel: request.Model,
			Usage: usage, Duration: service.dependencies.CurrentTime().Sub(startedAt), Err: err, ThinkingLevel: level,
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

// callHelperModel asks the chat model for one helper text, such as a summary, adds its usage to the session and reports
// the call as one model_call event with the given role. A helper call always uses level off (form task).
func (service *AgentServiceImpl) callHelperModel(ctx context.Context, session *types.Session, request types.ChatRequest, role string) (types.ChatResponse, error) {
	request.ReasoningEffort = ""
	startedAt := service.dependencies.CurrentTime()
	response, err := service.dependencies.ChatClient.StreamChat(ctx, request, func(types.ChatDelta) {})
	if err == nil {
		addCallToSessionUsage(session, response.Usage)
	}
	if service.dependencies.EventSink != nil {
		usage := usageOfChatCall(response.Usage, err)
		usage.ThinkingTokens = response.Usage.ThinkingTokens
		usage.ThinkingTokensKnown = response.Usage.ThinkingTokensKnown
		eventadapters.EmitModelCall(service.dependencies.EventSink, service.dependencies.EventRunID(), eventadapters.ModelCall{
			Role: role, Provider: eventadapters.ModelProviderOpenRouter, RequestedModel: request.Model,
			Usage: usage, Duration: service.dependencies.CurrentTime().Sub(startedAt), Err: err, ThinkingLevel: "off",
		})
	}
	return response, err
}

// usageOfChatCall turns the usage of one chat call into the usage of an event. The cost of a failed call is unknown.
func usageOfChatCall(chatUsage types.ChatUsage, callError error) types.Usage {
	usage := types.Usage{InputTokens: chatUsage.PromptTokens, OutputTokens: chatUsage.CompletionTokens,
		CostUSD: chatUsage.CostUSD, CostSource: types.CostSourceOpenRouterCost}
	if callError != nil || chatUsage.CostIsUnknown {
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
				"changing requirements silently, other frameworks and files outside the project", "a missing value",
				"the answer or tool call the task asks for")
		}
	}
	return shared.BuildTaskCard(shared.TaskCardInput{
		Task: task, Framework: shared.FrameworkForTaskCard(nil, framework), Request: requestText,
		NotPartOfThisTask: "changing requirements silently, other frameworks and files outside the project",
		Open:              "a missing value", Return: "the answer or tool call the task asks for",
	})
}

// modelCallError turns a failed call into the error the user sees: cancelled when they pressed Esc, the
// not-logged-in error unchanged, and ErrCallingModel for everything else.
func (service *AgentServiceImpl) modelCallError(ctx context.Context, model string, err error) error {
	if ctx.Err() != nil {
		return agenterrors.NewErrAgentTurnCancelled()
	}
	var codedError types.ExitCoder
	if errors.As(err, &codedError) {
		return err
	}
	service.dependencies.Logger.Error("agent model call failed", "model", model, "error", err)
	return agenterrors.NewErrCallingModel(model, err)
}

// runToolCalls runs every tool call of one model answer in order and adds one result per call, so the next model
// call always sees a result for each call it made (the chat API requires that), even after Esc or a refusal.
// failedCallsByTool holds, per tool name, the errors in a row that tool returned in this turn.
func (service *AgentServiceImpl) runToolCalls(ctx context.Context, session *types.Session, toolCalls []types.ChatToolCall,
	prompter types.Prompter, observer types.Observer, failedCallsByTool map[string]toolFailureRecord) {
	for _, toolCall := range toolCalls {
		call := types.ToolCall{ID: toolCall.ID, Name: toolCall.Function.Name, Arguments: toolCall.Function.Arguments}
		result := types.ToolResult{Text: InterruptedToolResult, IsError: true}
		if ctx.Err() == nil {
			result = service.runOneToolCall(ctx, call, prompter, observer, failedCallsByTool)
		}
		session.Messages = append(session.Messages, types.ChatMessage{
			Role:       openrouteradapters.ChatRoleTool,
			ToolCallID: toolCall.ID,
			Content:    result.Text,
		})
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
		refusal := types.ToolResult{Text: toolRefusalText(call.Name, failures), IsError: true}
		observer.ToolFinished(call, refusal)
		return refusal
	}
	result := service.dependencies.Tools.Run(ctx, call, prompter)
	failedCallsByTool[call.Name] = recordToolResult(failures, call.Arguments, result)
	observer.ToolFinished(call, result)
	return result
}

// toolFailureRecord is what one turn remembers about the latest errors in a row of one tool.
type toolFailureRecord struct {
	failuresInARow  int    // errors in a row, whatever their text
	sameErrorInARow int    // errors in a row whose text equals lastErrorText
	lastErrorText   string // the text of the latest error, trimmed
	lastArguments   string // the arguments of the latest failed call, trimmed
}

// recordToolResult returns the tool's failure record after one more result. A success clears the record. An error
// adds one failure, and continues the same-error streak only when its text equals the last error: a different
// error (for example fewer problems left) shows the model is making progress, so it starts a new streak.
func recordToolResult(failures toolFailureRecord, arguments string, result types.ToolResult) toolFailureRecord {
	if !result.IsError {
		return toolFailureRecord{}
	}
	errorText := strings.TrimSpace(result.Text)
	failures.lastArguments = canonicalArguments(arguments)
	failures.failuresInARow++
	if failures.sameErrorInARow > 0 && errorText == failures.lastErrorText {
		failures.sameErrorInARow++
	} else {
		failures.sameErrorInARow = 1
	}
	failures.lastErrorText = errorText
	return failures
}

// toolRefusalText says why a call was refused: the same error twice in a row, or too many errors in a row.
func toolRefusalText(toolName string, failures toolFailureRecord) string {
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
