package types

import (
	"context"
	"encoding/json"
	"time"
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
	// StreamChat sends the conversation and calls onDelta for every piece of reasoning, text or a tool call as it
	// arrives. For a piece of a tool call it sets HasToolCallPiece, because the agent must not repeat a call that began one.
	// It returns the whole assistant message once the model stops. With an error, the response holds only what the call
	// used so far: an answer that began and broke may cost money, and a refused call costs nothing.
	StreamChat(ctx context.Context, request ChatRequest, onDelta func(ChatDelta)) (ChatResponse, error)
}

// KeyChecker asks OpenRouter whether an API key is valid.
type KeyChecker interface {
	// CheckKey returns Accepted false for a key OpenRouter refuses (401 or 403). Any other failure (no network,
	// a timeout, another status) is an error: the key's validity is then unknown.
	CheckKey(ctx context.Context, apiKey string) (KeyCheckResult, error)
}

// ModelPriceFetcher downloads the public model list of OpenRouter.
type ModelPriceFetcher interface {
	// FetchModelPrices returns every model of the list with its price, its context window and its tool support. A model
	// without a usable price has HasNoPrice set. It sends no key and no project data.
	FetchModelPrices(ctx context.Context) ([]ModelListPrice, error)
}

// GenerationCostReader asks OpenRouter what single calls to a model really cost.
type GenerationCostReader interface {
	// ReadGenerationCosts returns the cost of every call whose record exists, and waits for late ones until waitLimit. A
	// missing record is left out, never an error. It stops at once when ctx ends.
	ReadGenerationCosts(ctx context.Context, calls []HelperCall, waitLimit time.Duration) GenerationCostLookup
}

// GenerationCostLookup is what OpenRouter told about the calls of one run.
type GenerationCostLookup struct {
	Costs        []ReportedCost
	RanOutOfTime bool // the wait limit passed while a record was still missing
}

// The values of ModelListPrice.ToolSupport. A blank value means that the list does not say it.
const (
	ToolSupportYes = "yes"
	ToolSupportNo  = "no"
)

// ModelListPrice is what one model costs, in US dollars per million tokens, and which list says so. It also holds two
// facts of the same list: the model's context window and its tool support.
type ModelListPrice struct {
	Model                   string  `json:"model"`
	InputPerMillionUSD      float64 `json:"input_per_million_usd"`
	OutputPerMillionUSD     float64 `json:"output_per_million_usd"`
	CacheReadPerMillionUSD  float64 `json:"cache_read_per_million_usd"`
	CacheWritePerMillionUSD float64 `json:"cache_write_per_million_usd"`
	// WebSearchUSD is the fee of one web search with the model's own search, or 0 when the list names none.
	WebSearchUSD float64 `json:"web_search_usd,omitempty"`
	Source       string  `json:"source"` // CostSourceOpenRouterListPrice or CostSourceClaudeListPrice
	// HasNoPrice is true for a model the list names without a usable price, such as openrouter/auto. Every price is then 0.
	HasNoPrice bool `json:"has_no_price,omitempty"`
	// ContextWindowTokens is how many tokens fit in one call, or 0 when unknown (also in a list an older Forge saved).
	ContextWindowTokens int `json:"context_window_tokens,omitempty"`
	// ToolSupport is ToolSupportYes, ToolSupportNo or blank when unknown.
	ToolSupport string `json:"tool_support,omitempty"`
	// PricesAsOf is the date (like 2026-11-03) of the list this price came from. A lookup fills it; it is not saved.
	PricesAsOf string `json:"-"`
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

// ChatDelta is one streamed piece: reasoning text, answer text, or a sign that a piece of a tool call arrived.
type ChatDelta struct {
	ReasoningText    string
	ContentText      string
	HasToolCallPiece bool // the call itself is in the finished answer only, because half a call must not run
}

// ChatUsage is what one call used.
type ChatUsage struct {
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	CostUSD          float64 `json:"cost"`
	// UnknownCostTokens are the tokens of a call OpenRouter sent no cost for; 0 when the cost is known.
	UnknownCostTokens int  `json:"-"`
	CostIsUnknown     bool `json:"-"` // OpenRouter started to answer and sent no cost for the call
	// ThinkingTokens is the reasoning token count the provider reported; ThinkingTokensKnown says whether it reported one.
	ThinkingTokens      int  `json:"-"`
	ThinkingTokensKnown bool `json:"-"`
}

// ChatResponse is the finished assistant message and why the model stopped.
type ChatResponse struct {
	Message      ChatMessage
	FinishReason string
	Usage        ChatUsage
	GenerationID string // OpenRouter's id of the call; "" when the call never got an answer
}
