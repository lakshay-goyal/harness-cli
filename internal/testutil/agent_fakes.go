package testutil

import (
	"context"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/models/sharedmodels"
)

// ScriptedChatCall is one answer of FakeChatClient: the streamed pieces, then the response or an error.
type ScriptedChatCall struct {
	Deltas   []openrouteradapters.ChatDelta
	Response openrouteradapters.ChatResponse
	Err      error
}

// FakeChatClient answers model calls from a script, in order, and records every request it got.
// When the script runs out it answers with Fallback, so a test of a long loop needs only one entry.
type FakeChatClient struct {
	Script   []ScriptedChatCall
	Fallback *ScriptedChatCall
	Requests []openrouteradapters.ChatRequest
	// BeforeAnswer runs before each answer; a test uses it to cancel the context mid-turn.
	BeforeAnswer func(callIndex int)
}

// StreamChat records the request and plays the next scripted answer.
func (client *FakeChatClient) StreamChat(_ context.Context, request openrouteradapters.ChatRequest, onDelta func(openrouteradapters.ChatDelta)) (openrouteradapters.ChatResponse, error) {
	callIndex := len(client.Requests)
	client.Requests = append(client.Requests, copyChatRequest(request))
	if client.BeforeAnswer != nil {
		client.BeforeAnswer(callIndex)
	}
	call := client.nextCall(callIndex)
	for _, delta := range call.Deltas {
		onDelta(delta)
	}
	if call.Err != nil {
		return openrouteradapters.ChatResponse{}, call.Err
	}
	return call.Response, nil
}

// nextCall picks the scripted answer for this call.
func (client *FakeChatClient) nextCall(callIndex int) ScriptedChatCall {
	if callIndex < len(client.Script) {
		return client.Script[callIndex]
	}
	if client.Fallback != nil {
		return *client.Fallback
	}
	return ScriptedChatCall{Response: openrouteradapters.ChatResponse{Message: openrouteradapters.ChatMessage{Role: openrouteradapters.ChatRoleAssistant, Content: "done"}}}
}

// copyChatRequest copies the message list, because the agent keeps appending to the same slice.
func copyChatRequest(request openrouteradapters.ChatRequest) openrouteradapters.ChatRequest {
	messages := make([]openrouteradapters.ChatMessage, len(request.Messages))
	copy(messages, request.Messages)
	request.Messages = messages
	return request
}

// AssistantToolCall builds a model answer that calls one tool.
func AssistantToolCall(callID string, toolName string, arguments string) openrouteradapters.ChatResponse {
	return openrouteradapters.ChatResponse{Message: openrouteradapters.ChatMessage{
		Role: openrouteradapters.ChatRoleAssistant,
		ToolCalls: []openrouteradapters.ToolCall{{
			ID: callID, Type: "function",
			Function: openrouteradapters.ToolCallFunction{Name: toolName, Arguments: arguments},
		}},
	}}
}

// AssistantText builds a model answer with text only, which ends the turn.
func AssistantText(text string) openrouteradapters.ChatResponse {
	return openrouteradapters.ChatResponse{Message: openrouteradapters.ChatMessage{Role: openrouteradapters.ChatRoleAssistant, Content: text}}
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
