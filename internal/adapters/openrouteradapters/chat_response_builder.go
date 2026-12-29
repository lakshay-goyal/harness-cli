package openrouteradapters

import (
	"encoding/json"
	"slices"
	"sort"
	"strconv"
	"strings"

	"harness_cli/internal/types"
)

// reasoningTypeEncrypted marks a reasoning block only the provider can read. It arrives whole, in one piece.
const reasoningTypeEncrypted = "reasoning.encrypted"

// chatReasoningDetail is one piece of the model's structured reasoning. Pieces with the same index and type belong
// to one reasoning block; the stream sends the text of a block in many pieces and its signature at the end.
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
	reasoningDetails []*chatReasoningDetail // in the order the blocks arrived
	finishReason     string
	usage            types.ChatUsage
	generationID     string
}

// newChatResponseBuilder starts with an unknown cost, because an answer that has begun may cost money. A usage event
// replaces it.
func newChatResponseBuilder() *chatResponseBuilder {
	return &chatResponseBuilder{toolCalls: map[int]*types.ChatToolCall{}, usage: types.ChatUsage{CostIsUnknown: true}}
}

// addChunk reads one event and adds its pieces. An error event ends the stream with a ChatStreamError.
func (builder *chatResponseBuilder) addChunk(payload string, onDelta func(types.ChatDelta)) error {
	var chunk chatStreamChunk
	if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
		return err
	}
	keepWhenSet(&builder.generationID, chunk.ID)
	if chunk.Usage != nil {
		builder.usage = chatUsageOf(*chunk.Usage)
	}
	if chunk.Error != nil {
		return newChatStreamError(*chunk.Error)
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

// addChoice adds the text, reasoning and tool-call pieces of one choice and tells the caller what arrived.
func (builder *chatResponseBuilder) addChoice(choice chatStreamChoice, onDelta func(types.ChatDelta)) {
	delta := types.ChatDelta{ReasoningText: choice.Delta.Reasoning, ContentText: choice.Delta.Content,
		HasToolCallPiece: len(choice.Delta.ToolCalls) > 0}
	if delta != (types.ChatDelta{}) {
		onDelta(delta)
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

// addReasoningPiece adds a piece to the block it belongs to, or starts a new block.
func (builder *chatResponseBuilder) addReasoningPiece(piece chatReasoningDetail) {
	detail := builder.findReasoningBlock(piece)
	if detail == nil {
		detail = &chatReasoningDetail{Index: piece.Index}
		builder.reasoningDetails = append(builder.reasoningDetails, detail)
	}
	detail.Text += piece.Text
	detail.Summary += piece.Summary
	detail.Data += piece.Data
	keepWhenSet(&detail.Type, piece.Type)
	keepWhenSet(&detail.Signature, piece.Signature)
	keepWhenSet(&detail.ID, piece.ID)
	keepWhenSet(&detail.Format, piece.Format)
}

// findReasoningBlock returns the newest block with the piece's index and type, or nil when the piece starts a new block.
// A piece without a type continues the newest block with its index. The provider wants its blocks back unchanged
// (ADR 0009), so two encrypted blocks are never joined, also when they have the same index.
func (builder *chatResponseBuilder) findReasoningBlock(piece chatReasoningDetail) *chatReasoningDetail {
	if piece.Type == reasoningTypeEncrypted {
		return nil
	}
	for _, block := range slices.Backward(builder.reasoningDetails) {
		if block.Index == piece.Index && (piece.Type == "" || piece.Type == block.Type) {
			return block
		}
	}
	return nil
}

// keepWhenSet overwrites target only with a non-empty value.
func keepWhenSet(target *string, value string) {
	if value != "" {
		*target = value
	}
}

// response builds the finished message with its tool calls in index order.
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
	return types.ChatResponse{Message: message, FinishReason: builder.finishReason, Usage: builder.usage, GenerationID: builder.generationID}
}

// failedResponse is what a failed answer returns next to its error: what it used and its id, but no message, because
// half a message must not be used.
func (builder *chatResponseBuilder) failedResponse() types.ChatResponse {
	return types.ChatResponse{Usage: builder.usage, GenerationID: builder.generationID}
}

// encodedReasoningDetails returns the joined reasoning blocks as JSON, or nil when there are none.
func (builder *chatResponseBuilder) encodedReasoningDetails() json.RawMessage {
	if len(builder.reasoningDetails) == 0 {
		return nil
	}
	encoded, err := json.Marshal(builder.reasoningDetails)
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
