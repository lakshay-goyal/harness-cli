package agentmodels

import (
	"encoding/json"
	"time"
)

// ChatSchemaVersion is the version of a chat file this code writes and reads.
const ChatSchemaVersion = 1

// Chat is one saved conversation: .forge/chats/<id>.json. Its texts hold no secrets, and the system prompt is not in it,
// because a chat that goes on gets a new one with the memory of that day.
type Chat struct {
	SchemaVersion   int       `json:"schema_version"`
	ID              string    `json:"id"`
	StartedAt       time.Time `json:"started_at"`
	ChangedAt       time.Time `json:"changed_at"`
	Title           string    `json:"title"`       // the first prompt of the person, on one line
	LastPrompt      string    `json:"last_prompt"` // the newest prompt of the person, on one line
	Model           string    `json:"model"`
	ReasoningEffort string    `json:"reasoning_effort"`
	// ReasoningEffortSetByUser is true when the person chose the effort with /effort.
	ReasoningEffortSetByUser bool          `json:"reasoning_effort_set_by_user"`
	DifficultyNumber         int           `json:"difficulty_number"`
	TurnCount                int           `json:"turn_count"`
	ReflectedTurnCount       int           `json:"reflected_turn_count"`
	CompactionCount          int           `json:"compaction_count"`
	LastPromptTokens         int           `json:"last_prompt_tokens"`
	Usage                    ChatUsage     `json:"usage"`
	Messages                 []ChatMessage `json:"messages"`
}

// ChatMessage is one message of a saved conversation.
type ChatMessage struct {
	Role             string          `json:"role"` // "user", "assistant" or "tool"
	Content          string          `json:"content"`
	ToolCalls        []ChatToolCall  `json:"tool_calls,omitempty"`
	ToolCallID       string          `json:"tool_call_id,omitempty"`
	ReasoningDetails json.RawMessage `json:"reasoning_details,omitempty"`
}

// ChatToolCall is one tool call of the model.
type ChatToolCall struct {
	ID        string `json:"id"`
	Type      string `json:"type"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"` // JSON text
}

// ChatUsage is what the conversation used so far.
type ChatUsage struct {
	PromptTokens      int             `json:"prompt_tokens"`
	CompletionTokens  int             `json:"completion_tokens"`
	CostUSD           float64         `json:"cost_usd"`
	UnknownCostTokens int             `json:"unknown_cost_tokens"`
	HasUnknownCost    bool            `json:"has_unknown_cost"`
	CodexCalls        int             `json:"codex_calls"`
	CodexTokens       int             `json:"codex_tokens"`
	PhaseCosts        []ChatPhaseCost `json:"phase_costs,omitempty"`
}

// ChatPhaseCost is what the agent runs of one phase used during the conversation.
type ChatPhaseCost struct {
	Phase             string  `json:"phase"`
	InputTokens       int     `json:"input_tokens"`
	OutputTokens      int     `json:"output_tokens"`
	CostUSD           float64 `json:"cost_usd"`
	UnknownCostTokens int     `json:"unknown_cost_tokens"`
	HasUnknownCost    bool    `json:"has_unknown_cost"`
	CostIsEstimate    bool    `json:"cost_is_estimate"`
}
