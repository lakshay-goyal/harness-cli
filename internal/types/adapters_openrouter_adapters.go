package types

import (
	"context"
	"encoding/json"
)

// KeyCheckResult is what OpenRouter said about a key.
type KeyCheckResult struct {
	// Accepted is true when OpenRouter knows the key (HTTP 200).
	Accepted bool
	// StatusCode is the HTTP status OpenRouter answered with.
	StatusCode int
}

// ChatClient streams one chat completion from OpenRouter, with tool calls and the model's reasoning.
type ChatClient interface {
	// StreamChat sends the conversation and calls onDelta for every piece of reasoning or text as it arrives.
	// It returns the whole assistant message once the model stops.
	StreamChat(ctx context.Context, request ChatRequest, onDelta func(ChatDelta)) (ChatResponse, error)
}

// KeyChecker asks OpenRouter whether an API key is valid.
type KeyChecker interface {
	// CheckKey returns Accepted false for a key OpenRouter refuses (401 or 403). Any other failure (no network,
	// a timeout, another status) is an error: the key's validity is then unknown.
	CheckKey(ctx context.Context, apiKey string) (KeyCheckResult, error)
}

// ChatMessage is one message of the conversation, in the chat API's shape.
type ChatMessage struct {
	Role             string          `json:"role"`
	Content          string          `json:"content"`
	ToolCalls        []ChatToolCall  `json:"tool_calls,omitempty"`
	ToolCallID       string          `json:"tool_call_id,omitempty"`
	ReasoningDetails json.RawMessage `json:"reasoning_details,omitempty"`
}

// ChatToolCall is one call the model asks for.
type ChatToolCall struct {
	ID       string           `json:"id"`
	Type     string           `json:"type"`
	Function ToolCallFunction `json:"function"`
}

// ToolCallFunction is the name of the called tool and its arguments as JSON text.
type ToolCallFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolDefinition describes one tool the model may call.
type ToolDefinition struct {
	Type     string                 `json:"type"`
	Function ToolFunctionDefinition `json:"function"`
}

// ToolFunctionDefinition is a tool's name, what it does, and the JSON Schema of its arguments.
type ToolFunctionDefinition struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ChatRequest is one call: the model, the conversation, the tools and how hard the model should think.
type ChatRequest struct {
	Model           string
	Messages        []ChatMessage
	Tools           []ToolDefinition
	ReasoningEffort string // "" turns reasoning off; otherwise low, medium or high
}

// ChatDelta is one streamed piece: reasoning text or answer text.
type ChatDelta struct {
	ReasoningText string
	ContentText   string
}

// ChatUsage is what one call used.
type ChatUsage struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	CostUSD          float64 `json:"cost"`
}

// ChatResponse is the finished assistant message and why the model stopped.
type ChatResponse struct {
	Message      ChatMessage
	FinishReason string
	Usage        ChatUsage
}
