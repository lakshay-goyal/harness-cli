// Package agent is the forge agent (ADR 0009): a model on OpenRouter that runs the whole pipeline by calling one
// tool per phase service, shows its reasoning and tool calls, and stops when it needs the user.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/repositories/agentrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
)

// Fixed settings of the agent loop.
const (
	// MaxAgentStepsPerTurn bounds how many model calls one prompt may cause, so a confused model cannot loop for ever.
	MaxAgentStepsPerTurn = 80
	// DefaultReasoningEffort is how hard the model thinks before it answers or calls a tool.
	DefaultReasoningEffort = "high"
	// InterruptedToolResult is the result of a tool call that never ran because the user pressed Esc.
	InterruptedToolResult = "not run: the user interrupted the agent"
	// maxConsecutiveToolFailures is how many errors in a row one tool may return in a turn before Forge refuses it.
	maxConsecutiveToolFailures = 2
	// repeatedFailureToolResult is the result of a refused call; %s is the tool name.
	repeatedFailureToolResult = "not run: %s failed twice in a row in this turn; stop calling tools, explain both failures to the person and wait for their reply"
	// defaultContextWindowTokens is used when the dependencies give no context window.
	defaultContextWindowTokens = 128000
	// sessionIDTimeFormat turns the session's start time into its id.
	sessionIDTimeFormat = "20060102T150405.000Z"
	// StoppedOutcomePrefix starts the outcome of an episode whose turn ended with an error.
	StoppedOutcomePrefix = "stopped: "
)

// AgentService runs the interactive forge agent: it sends the conversation to the model, runs the tools the model
// picks and repeats until the model answers without calling a tool.
type AgentService interface {
	// NewSession starts an empty conversation with the system prompt and the given model.
	NewSession(model string) *Session
	// RunTurn adds the user's prompt to the session and runs the agent until it answers. Questions the phase
	// services ask go to prompter; reasoning, text and tool calls go to observer as they happen.
	RunTurn(ctx context.Context, session *Session, userPrompt string, prompter shared.Prompter, observer Observer) error
	// ToolNames lists the tools the agent can call, in the order the model sees them.
	ToolNames() []string
	// ReflectOnSession is the end-of-session reflection: one model call that reads the session and proposes memory
	// changes, which the person approves through the prompter before they are saved. It is skipped when there was
	// no new turn since the last reflection.
	ReflectOnSession(ctx context.Context, session *Session, prompter shared.Prompter) (ReflectionOutcome, error)
	// CompactSession compacts the conversation now (/compact): lossless steps first, then, unless the request
	// asks for lossless steps only, a summary of the older messages.
	CompactSession(ctx context.Context, session *Session, request requests.CompactConversationRequest) (CompactionOutcome, error)
}

// Session is one conversation with the agent. It is not safe for concurrent use: one turn runs at a time.
type Session struct {
	ID              string // the start time; episodes of this session carry it
	Model           string
	ReasoningEffort string
	Messages        []openrouteradapters.ChatMessage
	Usage           SessionUsage
	// LastPromptTokens is the prompt size the provider reported for the latest call; 0 after compaction.
	LastPromptTokens int
	// CompactionCount is how many times older messages were summarized to save context.
	CompactionCount int
	// TurnCount is how many prompts the person sent; ReflectedTurnCount is TurnCount at the last reflection.
	TurnCount          int
	ReflectedTurnCount int
}

// SessionUsage adds up what every model call of the session used.
type SessionUsage struct {
	PromptTokens     int
	CompletionTokens int
	CostUSD          float64
}

// ToolCall is one tool call the agent makes, as the observer sees it.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string // the JSON arguments as the model sent them
}

// ToolResult is what one tool call returned.
type ToolResult struct {
	Text    string
	IsError bool
}

// Observer receives what the agent does while a turn runs. The TUI and the print mode implement it.
type Observer interface {
	ReasoningDelta(text string)
	TextDelta(text string)
	ModelCallFinished(session *Session)
	ToolStarted(call ToolCall)
	ToolFinished(call ToolCall, result ToolResult)
}

// AgentDependencies are the model client, the phase tools, the memory and the context window.
type AgentDependencies struct {
	ChatClient openrouteradapters.ChatClient
	Tools      *Toolbox
	Logger     *slog.Logger
	// Memory loads the memory block of every new session and saves an episode after every turn; nil means none.
	Memory MemoryService
	// ContextWindowTokens is the model's context window; 0 means defaultContextWindowTokens.
	ContextWindowTokens int
	// CurrentTime is the clock of session ids; nil means time.Now.
	CurrentTime func() time.Time
	// SaveReflectionWithoutAsking makes the end-of-session reflection save its changes without asking the person
	// first (FORGE_AGENT_REFLECTION=auto). The default, false, asks.
	SaveReflectionWithoutAsking bool
	// ContextRepository saves big old tool results to .forge/context/ (lossless compaction); nil clears them instead.
	ContextRepository agentrepositories.ContextRepository
	// SecretScanner keeps a tool result that looks like it holds a secret from being written to disk; nil moves nothing.
	SecretScanner shared.SecretScanner
}

// AgentServiceImpl is the default AgentService implementation.
type AgentServiceImpl struct {
	dependencies AgentDependencies
}

// NewAgentService builds the agent. Missing optional dependencies get safe defaults.
func NewAgentService(dependencies AgentDependencies) AgentService {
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
func (service *AgentServiceImpl) NewSession(model string) *Session {
	systemPrompt := assets.AgentSystemPrompt
	memoryContext := service.dependencies.Memory.SessionContext()
	if memoryContext != "" {
		systemPrompt += "\n\n" + memoryContext
	}
	systemMessage := openrouteradapters.ChatMessage{Role: openrouteradapters.ChatRoleSystem, Content: systemPrompt}
	return &Session{
		ID:              service.dependencies.CurrentTime().UTC().Format(sessionIDTimeFormat),
		Model:           model,
		ReasoningEffort: DefaultReasoningEffort,
		Messages:        []openrouteradapters.ChatMessage{systemMessage},
	}
}

// ToolNames lists the tools the agent can call.
func (service *AgentServiceImpl) ToolNames() []string {
	return service.dependencies.Tools.Names()
}

// RunTurn is one prompt of the user: the agent thinks, calls tools one by one and answers. What happened is saved
// as one episode of the project's memory, also when the turn stops with an error.
func (service *AgentServiceImpl) RunTurn(ctx context.Context, session *Session, userPrompt string, prompter shared.Prompter, observer Observer) error {
	// 1. Check the prompt before anything is sent.
	if err := guardUserPrompt(userPrompt); err != nil {
		return err
	}

	// 2. Add the prompt to the conversation.
	session.TurnCount++
	session.Messages = append(session.Messages, openrouteradapters.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: userPrompt})

	// 3. Run the agent loop until it answers.
	record := &TurnRecord{}
	err := service.runAgentLoop(ctx, session, prompter, observer, record)

	// 4. Save the turn as an episode: the prompt, the tools used and how it ended.
	service.dependencies.Memory.RecordEpisode(agentmodels.Episode{
		SessionID: session.ID, Kind: agentmodels.EpisodeKindTurn, Prompt: userPrompt,
		ToolsUsed: record.toolsUsed, Outcome: turnOutcome(record.finalAnswer, err),
	})
	return err
}

// TurnRecord collects what one turn did, for its episode.
type TurnRecord struct {
	toolsUsed        []string
	finalAnswer      string
	SummaryAttempted bool // the conversation is summarized at most once per turn
}

// runAgentLoop calls the model, runs the tools it picks, and repeats until it answers without a tool call. Before
// each call it keeps the conversation inside the context window. The failure counts start at zero every turn, so
// the person's new message lets a refused tool run again.
func (service *AgentServiceImpl) runAgentLoop(ctx context.Context, session *Session, prompter shared.Prompter, observer Observer, record *TurnRecord) error {
	failedCallsByTool := map[string]int{}
	for step := 0; step < MaxAgentStepsPerTurn; step++ {
		service.ManageContext(ctx, session, record)
		response, err := service.callModel(ctx, session, observer)
		if err != nil {
			return err
		}
		session.Messages = append(session.Messages, response.Message)
		if len(response.Message.ToolCalls) == 0 {
			record.finalAnswer = response.Message.Content
			return nil
		}
		record.toolsUsed = addToolNames(record.toolsUsed, response.Message.ToolCalls)
		service.runToolCalls(ctx, session, response.Message.ToolCalls, prompter, observer, failedCallsByTool)
		if ctx.Err() != nil {
			return agenterrors.NewErrAgentTurnCancelled()
		}
	}
	// The model kept calling tools: stop and let the user decide.
	service.dependencies.Logger.Warn("agent turn reached the step limit", "max_steps", MaxAgentStepsPerTurn)
	return agenterrors.NewErrTooManyAgentSteps(MaxAgentStepsPerTurn)
}

// addToolNames adds the names of the called tools that are not in the list yet, in the order first called.
func addToolNames(toolNames []string, toolCalls []openrouteradapters.ToolCall) []string {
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
func (service *AgentServiceImpl) callModel(ctx context.Context, session *Session, observer Observer) (openrouteradapters.ChatResponse, error) {
	onDelta := func(delta openrouteradapters.ChatDelta) {
		if delta.ReasoningText != "" {
			observer.ReasoningDelta(delta.ReasoningText)
		}
		if delta.ContentText != "" {
			observer.TextDelta(delta.ContentText)
		}
	}
	response, err := service.dependencies.ChatClient.StreamChat(ctx, service.chatRequest(session), onDelta)
	if err != nil && isReasoningRefusal(err) && session.ReasoningEffort != "" {
		service.dependencies.Logger.Warn("model refused the reasoning blocks; retrying without reasoning", "error", err)
		dropReasoningDetails(session)
		session.ReasoningEffort = ""
		response, err = service.dependencies.ChatClient.StreamChat(ctx, service.chatRequest(session), onDelta)
	}
	if err != nil {
		return openrouteradapters.ChatResponse{}, service.modelCallError(ctx, session.Model, err)
	}
	session.Usage.PromptTokens += response.Usage.PromptTokens
	session.Usage.CompletionTokens += response.Usage.CompletionTokens
	session.Usage.CostUSD += response.Usage.CostUSD
	session.LastPromptTokens = response.Usage.PromptTokens
	observer.ModelCallFinished(session)
	return response, nil
}

// chatRequest builds one model call from the session.
func (service *AgentServiceImpl) chatRequest(session *Session) openrouteradapters.ChatRequest {
	return openrouteradapters.ChatRequest{
		Model:           session.Model,
		Messages:        session.Messages,
		Tools:           service.dependencies.Tools.Definitions(),
		ReasoningEffort: session.ReasoningEffort,
	}
}

// modelCallError turns a failed call into the error the user sees: cancelled when they pressed Esc, the
// not-logged-in error unchanged, and ErrCallingModel for everything else.
func (service *AgentServiceImpl) modelCallError(ctx context.Context, model string, err error) error {
	if ctx.Err() != nil {
		return agenterrors.NewErrAgentTurnCancelled()
	}
	var codedError sharederrors.ExitCoder
	if errors.As(err, &codedError) {
		return err
	}
	service.dependencies.Logger.Error("agent model call failed", "model", model, "error", err)
	return agenterrors.NewErrCallingModel(model, err)
}

// runToolCalls runs every tool call of one model answer in order and adds one result per call, so the next model
// call always sees a result for each call it made (the chat API requires that), even after Esc or a refusal.
// failedCallsByTool holds, per tool name, how many errors in a row that tool returned in this turn.
func (service *AgentServiceImpl) runToolCalls(ctx context.Context, session *Session, toolCalls []openrouteradapters.ToolCall,
	prompter shared.Prompter, observer Observer, failedCallsByTool map[string]int) {
	for _, toolCall := range toolCalls {
		call := ToolCall{ID: toolCall.ID, Name: toolCall.Function.Name, Arguments: toolCall.Function.Arguments}
		result := ToolResult{Text: InterruptedToolResult, IsError: true}
		if ctx.Err() == nil {
			result = service.runOneToolCall(ctx, call, prompter, observer, failedCallsByTool)
		}
		session.Messages = append(session.Messages, openrouteradapters.ChatMessage{
			Role:       openrouteradapters.ChatRoleTool,
			ToolCallID: toolCall.ID,
			Content:    result.Text,
		})
	}
}

// runOneToolCall runs one call, or refuses it after two failures in a row, tells the observer and updates the count.
// A refused call does not change the count; an error adds one and any other result sets it back to zero.
func (service *AgentServiceImpl) runOneToolCall(ctx context.Context, call ToolCall, prompter shared.Prompter,
	observer Observer, failedCallsByTool map[string]int) ToolResult {
	observer.ToolStarted(call)
	if !guardToolMayRunAgain(call.Name, failedCallsByTool) {
		service.dependencies.Logger.Warn("agent tool refused after repeated failures", "tool", call.Name, "failures", failedCallsByTool[call.Name])
		refusal := ToolResult{Text: fmt.Sprintf(repeatedFailureToolResult, call.Name), IsError: true}
		observer.ToolFinished(call, refusal)
		return refusal
	}
	result := service.dependencies.Tools.Run(ctx, call, prompter)
	if result.IsError {
		failedCallsByTool[call.Name]++
	} else {
		failedCallsByTool[call.Name] = 0
	}
	observer.ToolFinished(call, result)
	return result
}

// dropReasoningDetails removes the saved reasoning blocks from every message of the session.
func dropReasoningDetails(session *Session) {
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
func (noMemoryService) MemoryOverview() MemoryOverview { return MemoryOverview{} }
