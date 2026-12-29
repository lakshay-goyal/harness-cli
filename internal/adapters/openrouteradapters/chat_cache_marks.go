package openrouteradapters

import (
	"encoding/json"
	"strings"

	"harness_cli/internal/types"
)

// An Anthropic model reads the repeated start of a conversation at a much lower price, but only up to a mark in the
// request. Forge marks three places: the last tool, the system message and the newest message with text. The next call
// repeats everything up to that message, so only what is new costs the full price. Other models need no mark, or do
// not know it. The conversation itself never holds a mark; marks exist only in the body of a request.

// chatCacheMark tells Anthropic to keep everything up to here. The default lifetime is five minutes.
type chatCacheMark struct {
	Type string `json:"type"`
}

// cacheMarkEphemeral is the only kind of mark there is.
const cacheMarkEphemeral = "ephemeral"

// chatBodyTool is one tool in the request body.
type chatBodyTool struct {
	types.ToolDefinition
	CacheMark *chatCacheMark `json:"cache_control,omitempty"`
}

// chatBodyMessage is one message in the request body: the fields of types.ChatMessage, with a content that can be marked.
type chatBodyMessage struct {
	Role             string               `json:"role"`
	Content          chatBodyContent      `json:"content"`
	ToolCalls        []types.ChatToolCall `json:"tool_calls,omitempty"`
	ToolCallID       string               `json:"tool_call_id,omitempty"`
	ReasoningDetails json.RawMessage      `json:"reasoning_details,omitempty"`
}

// chatBodyContent is the text of a message. It is sent as a plain text, or as one marked part.
type chatBodyContent struct {
	text     string
	isMarked bool
}

// chatBodyTextPart is a text that carries a mark.
type chatBodyTextPart struct {
	Type      string        `json:"type"`
	Text      string        `json:"text"`
	CacheMark chatCacheMark `json:"cache_control"`
}

// MarshalJSON writes "text", or [{"type":"text","text":"text","cache_control":{"type":"ephemeral"}}] with a mark.
func (content chatBodyContent) MarshalJSON() ([]byte, error) {
	if !content.isMarked {
		return json.Marshal(content.text)
	}
	return json.Marshal([]chatBodyTextPart{{Type: "text", Text: content.text, CacheMark: chatCacheMark{Type: cacheMarkEphemeral}}})
}

// newChatBodyMessages copies the conversation into the shape of the request body, without marks.
func newChatBodyMessages(messages []types.ChatMessage) []chatBodyMessage {
	bodyMessages := make([]chatBodyMessage, 0, len(messages))
	for _, message := range messages {
		bodyMessages = append(bodyMessages, chatBodyMessage{
			Role: message.Role, Content: chatBodyContent{text: message.Content}, ToolCalls: message.ToolCalls,
			ToolCallID: message.ToolCallID, ReasoningDetails: message.ReasoningDetails,
		})
	}
	return bodyMessages
}

// newChatBodyTools copies the tools into the shape of the request body, without marks.
func newChatBodyTools(tools []types.ToolDefinition) []chatBodyTool {
	bodyTools := make([]chatBodyTool, 0, len(tools))
	for _, tool := range tools {
		bodyTools = append(bodyTools, chatBodyTool{ToolDefinition: tool})
	}
	return bodyTools
}

// addCacheMarks marks the last tool, the system message and the newest message with text. It does so only for an
// Anthropic model and only in a conversation. A call without tools, such as a summary, is sent once, and keeping
// it would cost more than it saves.
func addCacheMarks(body *chatRequestBody) {
	isAnthropicModel := strings.HasPrefix(body.Model, openRouterAnthropicOrg)
	if !isAnthropicModel || len(body.Tools) == 0 {
		return
	}
	body.Tools[len(body.Tools)-1].CacheMark = &chatCacheMark{Type: cacheMarkEphemeral}
	if len(body.Messages) > 0 && body.Messages[0].Role == ChatRoleSystem {
		markMessage(&body.Messages[0])
	}
	for index := len(body.Messages) - 1; index > 0; index-- {
		if markMessage(&body.Messages[index]) {
			return
		}
	}
}

// markMessage marks one message. Anthropic refuses a mark on an empty text, so such a message returns false.
func markMessage(message *chatBodyMessage) bool {
	if strings.TrimSpace(message.Content.text) == "" {
		return false
	}
	message.Content.isMarked = true
	return true
}
