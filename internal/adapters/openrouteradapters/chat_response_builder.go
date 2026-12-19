package openrouteradapters

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"

	"harness_cli/internal/types"
)

// chatReasoningDetail is one piece of the model's structured reasoning. Pieces with the same index belong to
// one reasoning block; the stream sends the text of a block in many pieces and its signature at the end.
type chatReasoningDetail struct {
	Type      string `json:"type,omitempty"`
	Text      string `json:"text,omitempty"`
	Summary   string `json:"summary,omitempty"`
	Data      string `json:"data,omitempty"`
	Signature string `json:"signature,omitempty"`
	ID        string `json:"id,omitempty"`
	Format    string `json:"format,omitempty"`
	Index     int    `json:"index"`
}

// chatResponseBuilder collects the streamed pieces of one assistant message.
type chatResponseBuilder struct {
	content          strings.Builder
	toolCalls        map[int]*types.ChatToolCall
	reasoningDetails map[int]*chatReasoningDetail
	finishReason     string
	usage            types.ChatUsage
}

func newChatResponseBuilder() *chatResponseBuilder {
	return &chatResponseBuilder{toolCalls: map[int]*types.ChatToolCall{}, reasoningDetails: map[int]*chatReasoningDetail{}}
}

// addChunk reads one event and adds its pieces. An error event ends the stream with a ChatStreamError.
func (builder *chatResponseBuilder) addChunk(payload string, onDelta func(types.ChatDelta)) error {
	var chunk chatStreamChunk
	if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
		return err
	}
	if chunk.Error != nil {
		return &ChatStreamError{Message: chunk.Error.Message}
	}
	if chunk.Usage != nil {
		builder.usage = chatUsageOf(*chunk.Usage)
	}
	for _, choice := range chunk.Choices {
		builder.addChoice(choice, onDelta)
	}
	return nil
}

// chatUsageOf turns the streamed usage into a ChatUsage. Without a cost every token of the call has an unknown price.
// Reported reasoning tokens are kept as thinking tokens; when absent, the thinking count stays unknown.
func chatUsageOf(usage chatStreamUsage) types.ChatUsage {
	chatUsage := types.ChatUsage{PromptTokens: usage.PromptTokens, CompletionTokens: usage.CompletionTokens}
	if thinkingTokens, reported := reportedReasoningTokens(usage); reported {
		chatUsage.ThinkingTokens = thinkingTokens
		chatUsage.ThinkingTokensKnown = true
	}
	if usage.Cost == nil {
		chatUsage.UnknownCostTokens = usage.PromptTokens + usage.CompletionTokens
		chatUsage.CostIsUnknown = true
		return chatUsage
	}
	chatUsage.CostUSD = *usage.Cost
	return chatUsage
}

// reportedReasoningTokens returns the provider's reasoning token count when one was reported.
func reportedReasoningTokens(usage chatStreamUsage) (int, bool) {
	reported := usage.ReasoningTokens
	if reported == nil && usage.CompletionTokensDetails != nil {
		reported = usage.CompletionTokensDetails.ReasoningTokens
	}
	if reported == nil || *reported < 0 {
		return 0, false
	}
	return *reported, true
}

// addChoice adds the text, reasoning and tool-call pieces of one choice and tells the caller about new text.
func (builder *chatResponseBuilder) addChoice(choice chatStreamChoice, onDelta func(types.ChatDelta)) {
	if choice.Delta.Reasoning != "" || choice.Delta.Content != "" {
		onDelta(types.ChatDelta{ReasoningText: choice.Delta.Reasoning, ContentText: choice.Delta.Content})
	}
	builder.content.WriteString(choice.Delta.Content)
	for _, toolCallPiece := range choice.Delta.ToolCalls {
		builder.addToolCallPiece(toolCallPiece)
	}
	for _, detailPiece := range choice.Delta.ReasoningDetails {
		builder.addReasoningPiece(detailPiece)
	}
	if choice.FinishReason != nil && *choice.FinishReason != "" {
		builder.finishReason = *choice.FinishReason
	}
}

// addToolCallPiece joins the pieces of one tool call: the id and name come once, the arguments in parts.
func (builder *chatResponseBuilder) addToolCallPiece(piece chatStreamToolCall) {
	toolCall, found := builder.toolCalls[piece.Index]
	if !found {
		toolCall = &types.ChatToolCall{Type: toolTypeFunction}
		builder.toolCalls[piece.Index] = toolCall
	}
	if piece.ID != "" {
		toolCall.ID = piece.ID
	}
	if piece.Function.Name != "" {
		toolCall.Function.Name = piece.Function.Name
	}
	toolCall.Function.Arguments += piece.Function.Arguments
}

// addReasoningPiece joins the pieces of one reasoning block.
func (builder *chatResponseBuilder) addReasoningPiece(piece chatReasoningDetail) {
	detail, found := builder.reasoningDetails[piece.Index]
	if !found {
		detail = &chatReasoningDetail{Index: piece.Index}
		builder.reasoningDetails[piece.Index] = detail
	}
	detail.Text += piece.Text
	detail.Summary += piece.Summary
	detail.Data += piece.Data
	keepWhenSet(&detail.Type, piece.Type)
	keepWhenSet(&detail.Signature, piece.Signature)
	keepWhenSet(&detail.ID, piece.ID)
	keepWhenSet(&detail.Format, piece.Format)
}

// keepWhenSet overwrites target only with a non-empty value.
func keepWhenSet(target *string, value string) {
	if value != "" {
		*target = value
	}
}

// response builds the finished message with tool calls and reasoning blocks in index order.
func (builder *chatResponseBuilder) response() types.ChatResponse {
	message := types.ChatMessage{Role: ChatRoleAssistant, Content: builder.content.String()}
	for _, index := range sortedToolCallIndexes(builder.toolCalls) {
		toolCall := *builder.toolCalls[index]
		// The next call must answer every tool call by its id; give one to a call the provider sent without.
		if toolCall.ID == "" {
			toolCall.ID = "call_" + strconv.Itoa(index)
		}
		message.ToolCalls = append(message.ToolCalls, toolCall)
	}
	message.ReasoningDetails = builder.encodedReasoningDetails()
	return types.ChatResponse{Message: message, FinishReason: builder.finishReason, Usage: builder.usage}
}

// encodedReasoningDetails returns the joined reasoning blocks as JSON, or nil when there are none.
func (builder *chatResponseBuilder) encodedReasoningDetails() json.RawMessage {
	if len(builder.reasoningDetails) == 0 {
		return nil
	}
	details := []chatReasoningDetail{}
	for _, index := range sortedReasoningIndexes(builder.reasoningDetails) {
		details = append(details, *builder.reasoningDetails[index])
	}
	encoded, err := json.Marshal(details)
	if err != nil {
		return nil
	}
	return encoded
}

// sortedToolCallIndexes returns the tool-call indexes from small to large.
func sortedToolCallIndexes(toolCalls map[int]*types.ChatToolCall) []int {
	indexes := make([]int, 0, len(toolCalls))
	for index := range toolCalls {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	return indexes
}

// sortedReasoningIndexes returns the reasoning-block indexes from small to large.
func sortedReasoningIndexes(details map[int]*chatReasoningDetail) []int {
	indexes := make([]int, 0, len(details))
	for index := range details {
		indexes = append(indexes, index)
	}
	sort.Ints(indexes)
	return indexes
}
