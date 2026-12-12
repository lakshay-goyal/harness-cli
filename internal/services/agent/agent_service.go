// Package agent is the forge agent (ADR 0009): a model on OpenRouter that runs the whole pipeline by calling one
// tool per phase service, shows its reasoning and tool calls, and stops when it needs the user.
package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/services/shared"
)

// Fixed settings of the agent loop.
const (
	// MaxAgentStepsPerTurn bounds how many model calls one prompt may cause, so a confused model cannot loop for ever.
	MaxAgentStepsPerTurn = 80
	// DefaultReasoningEffort is how hard the model thinks before it answers or calls a tool.
	DefaultReasoningEffort = "high"
	// interruptedToolResult is the result of a tool call that never ran because the user pressed Esc.
	interruptedToolResult = "not run: the user interrupted the agent"
	// maxConsecutiveToolFailures is how many errors in a row one tool may return in a turn before Forge refuses it.
	maxConsecutiveToolFailures = 2
	// repeatedFailureToolResult is the result of a refused call; %s is the tool name.
	repeatedFailureToolResult = "not run: %s failed twice in a row in this turn; stop calling tools, explain both failures to the person and wait for their reply"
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
}

// Session is one conversation with the agent. It is not safe for concurrent use: one turn runs at a time.
type Session struct {
	Model           string
	ReasoningEffort string
	Messages        []openrouteradapters.ChatMessage
	Usage           SessionUsage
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

// AgentDependencies are the model client and the phase tools.
type AgentDependencies struct {
	ChatClient openrouteradapters.ChatClient
	Tools      *Toolbox
	Logger     *slog.Logger
}

type agentService struct {
	dependencies AgentDependencies
}

// NewAgentService builds the agent.
func NewAgentService(dependencies AgentDependencies) AgentService {
	return &agentService{dependencies: dependencies}
}

// NewSession starts a conversation that holds only the system prompt.
func (service *agentService) NewSession(model string) *Session {
	systemMessage := openrouteradapters.ChatMessage{Role: openrouteradapters.ChatRoleSystem, Content: assets.AgentSystemPrompt}
	return &Session{Model: model, ReasoningEffort: DefaultReasoningEffort, Messages: []openrouteradapters.ChatMessage{systemMessage}}
}

// ToolNames lists the tools the agent can call.
func (service *agentService) ToolNames() []string {
	return service.dependencies.Tools.Names()
}

// RunTurn is one prompt of the user: the agent thinks, calls tools one by one and answers.
func (service *agentService) RunTurn(ctx context.Context, session *Session, userPrompt string, prompter shared.Prompter, observer Observer) error {
	// 1. Check the prompt before anything is sent.
	if err := guardUserPrompt(userPrompt); err != nil {
		return err
	}

	// 2. Add the prompt to the conversation.
	session.Messages = append(session.Messages, openrouteradapters.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: userPrompt})

	// 3. Call the model, run the tools it picks, and repeat until it answers without a tool call. The failure
	// counts start at zero every turn, so the person's new message lets a refused tool run again.
	failedCallsByTool := map[string]int{}
	for step := 0; step < MaxAgentStepsPerTurn; step++ {
		response, err := service.callModel(ctx, session, observer)
		if err != nil {
			return err
		}
		session.Messages = append(session.Messages, response.Message)
		if len(response.Message.ToolCalls) == 0 {
			return nil
		}
		service.runToolCalls(ctx, session, response.Message.ToolCalls, prompter, observer, failedCallsByTool)
		if ctx.Err() != nil {
			return agenterrors.NewErrAgentTurnCancelled()
		}
	}

	// 4. The model kept calling tools: stop and let the user decide.
	service.dependencies.Logger.Warn("agent turn reached the step limit", "max_steps", MaxAgentStepsPerTurn)
	return agenterrors.NewErrTooManyAgentSteps(MaxAgentStepsPerTurn)
}

// callModel streams one model call and adds its usage to the session. When the provider refuses the saved
// reasoning blocks, it retries once without reasoning, because a conversation must never get stuck on them.
func (service *agentService) callModel(ctx context.Context, session *Session, observer Observer) (openrouteradapters.ChatResponse, error) {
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
	observer.ModelCallFinished(session)
	return response, nil
}

// chatRequest builds one model call from the session.
func (service *agentService) chatRequest(session *Session) openrouteradapters.ChatRequest {
	return openrouteradapters.ChatRequest{
		Model:           session.Model,
		Messages:        session.Messages,
		Tools:           service.dependencies.Tools.Definitions(),
		ReasoningEffort: session.ReasoningEffort,
	}
}

// modelCallError turns a failed call into the error the user sees: cancelled when they pressed Esc, the
// not-logged-in error unchanged, and ErrCallingModel for everything else.
func (service *agentService) modelCallError(ctx context.Context, model string, err error) error {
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
func (service *agentService) runToolCalls(ctx context.Context, session *Session, toolCalls []openrouteradapters.ToolCall,
	prompter shared.Prompter, observer Observer, failedCallsByTool map[string]int) {
	for _, toolCall := range toolCalls {
		call := ToolCall{ID: toolCall.ID, Name: toolCall.Function.Name, Arguments: toolCall.Function.Arguments}
		result := ToolResult{Text: interruptedToolResult, IsError: true}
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
func (service *agentService) runOneToolCall(ctx context.Context, call ToolCall, prompter shared.Prompter,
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
