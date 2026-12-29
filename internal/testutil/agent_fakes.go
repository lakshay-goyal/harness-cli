package testutil

import (
	"context"
	"fmt"
	"net/http"
	"slices"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// ScriptedChatCall is one answer of FakeChatClient: the streamed pieces, then the response or an error. With an error
// only the usage and the id of the response are returned, like the real client does.
type ScriptedChatCall struct {
	Deltas   []types.ChatDelta
	Response types.ChatResponse
	Err      error
}

// FakeChatClient answers model calls from a script, in order, and records every request it got.
// When the script runs out it answers with Fallback, so a test of a long loop needs only one entry.
// Without a Fallback the call then fails.
type FakeChatClient struct {
	Script   []ScriptedChatCall
	Fallback *ScriptedChatCall
	Requests []types.ChatRequest
	// BeforeAnswer runs before each answer; a test uses it to cancel the context mid-turn.
	BeforeAnswer func(callIndex int)
}

// StreamChat records the request, refuses a conversation a real provider would refuse, and plays the next scripted answer.
func (client *FakeChatClient) StreamChat(_ context.Context, request types.ChatRequest, onDelta func(types.ChatDelta)) (types.ChatResponse, error) {
	callIndex := len(client.Requests)
	client.Requests = append(client.Requests, copyChatRequest(request))
	if err := refuseBrokenConversation(request.Messages); err != nil {
		return types.ChatResponse{}, err
	}
	if client.BeforeAnswer != nil {
		client.BeforeAnswer(callIndex)
	}
	call := client.nextCall(callIndex)
	for _, delta := range call.Deltas {
		onDelta(delta)
	}
	if call.Err != nil {
		return types.ChatResponse{Usage: call.Response.Usage, GenerationID: call.Response.GenerationID}, call.Err
	}
	return call.Response, nil
}

// refuseBrokenConversation returns the first problem of a conversation as the HTTP 400 of a provider, or nil. Every tool
// call needs its own id and exactly one result, before the next message that is not a result.
func refuseBrokenConversation(messages []types.ChatMessage) error {
	usedCallIDs := map[string]bool{}
	openCallIDs := []string{} // the calls that wait for their result
	for index, message := range messages {
		if message.Role == openrouteradapters.ChatRoleTool {
			position := slices.Index(openCallIDs, message.ToolCallID)
			if position < 0 {
				return newBrokenConversationError(index, "the tool result %q answers no open tool call of the assistant message before it", message.ToolCallID)
			}
			openCallIDs = slices.Delete(openCallIDs, position, position+1)
			continue
		}
		if len(openCallIDs) > 0 {
			return newBrokenConversationError(index, "tool call %q has no result before this message", openCallIDs[0])
		}
		for _, toolCall := range message.ToolCalls {
			if usedCallIDs[toolCall.ID] {
				return newBrokenConversationError(index, "the tool call id %q is used more than once", toolCall.ID)
			}
			usedCallIDs[toolCall.ID] = true
			openCallIDs = append(openCallIDs, toolCall.ID)
		}
	}
	if len(openCallIDs) > 0 {
		return newBrokenConversationError(len(messages)-1, "tool call %q has no result before the end of the conversation", openCallIDs[0])
	}
	return nil
}

// newBrokenConversationError names the message and the rule it breaks. ruleFormat has one %q, for the call id.
func newBrokenConversationError(messageIndex int, ruleFormat string, callID string) error {
	body := fmt.Sprintf("messages[%d]: "+ruleFormat, messageIndex, callID)
	return &openrouteradapters.ChatStatusError{StatusCode: http.StatusBadRequest, Body: body}
}

// nextCall picks the scripted answer for this call. Without one the call fails: the agent made more model calls
// than the test expected.
func (client *FakeChatClient) nextCall(callIndex int) ScriptedChatCall {
	if callIndex < len(client.Script) {
		return client.Script[callIndex]
	}
	if client.Fallback != nil {
		return *client.Fallback
	}
	return ScriptedChatCall{Err: fmt.Errorf("the script of the fake chat model has no answer for model call %d", callIndex+1)}
}

// copyChatRequest copies the message list, because the agent keeps appending to the same slice.
func copyChatRequest(request types.ChatRequest) types.ChatRequest {
	messages := make([]types.ChatMessage, len(request.Messages))
	copy(messages, request.Messages)
	request.Messages = messages
	return request
}

// AssistantToolCall builds a model answer that calls one tool.
func AssistantToolCall(callID string, toolName string, arguments string) types.ChatResponse {
	return types.ChatResponse{Message: types.ChatMessage{
		Role: openrouteradapters.ChatRoleAssistant,
		ToolCalls: []types.ChatToolCall{{
			ID: callID, Type: "function",
			Function: types.ToolCallFunction{Name: toolName, Arguments: arguments},
		}},
	}}
}

// AssistantText builds a model answer with text only, which ends the turn.
func AssistantText(text string) types.ChatResponse {
	return types.ChatResponse{Message: types.ChatMessage{Role: openrouteradapters.ChatRoleAssistant, Content: text}}
}

// FakeQuestionPrompter answers every question with the same values and records the questions.
type FakeQuestionPrompter struct {
	AnswerValues []string
	Err          error
	Questions    []sharedmodels.Question
}

// Ask records the question and gives the scripted answer.
func (prompter *FakeQuestionPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.Questions = append(prompter.Questions, question)
	if prompter.Err != nil {
		return sharedmodels.Answer{}, prompter.Err
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: prompter.AnswerValues}, nil
}
