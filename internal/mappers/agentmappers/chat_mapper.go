// Package agentmappers turns the running conversation of the forge agent into the chat Forge saves, and back.
package agentmappers

import (
	"time"

	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/types"
)

// ToChat returns the chat to save. The first message of a session is the system prompt, which is left out.
func ToChat(session *types.Session, changedAt time.Time) agentmodels.Chat {
	chat := agentmodels.Chat{
		SchemaVersion: agentmodels.ChatSchemaVersion,
		ID:            session.ID, StartedAt: session.StartedAt, ChangedAt: changedAt,
		Title: session.Title, LastPrompt: session.LastPrompt,
		Model: session.Model, ReasoningEffort: session.ReasoningEffort,
		ReasoningEffortSetByUser: session.ReasoningEffortSetByUser, DifficultyNumber: session.DifficultyNumber,
		TurnCount: session.TurnCount, ReflectedTurnCount: session.ReflectedTurnCount,
		CompactionCount: session.CompactionCount, LastPromptTokens: session.LastPromptTokens,
		Usage:    toChatUsage(session.Usage),
		Messages: []agentmodels.ChatMessage{},
	}
	for index, message := range session.Messages {
		if index > 0 {
			chat.Messages = append(chat.Messages, toSavedMessage(message))
		}
	}
	return chat
}

// ToSession returns the session a saved chat goes on with. The caller puts the system prompt before its messages.
func ToSession(chat agentmodels.Chat) *types.Session {
	session := &types.Session{
		ID: chat.ID, StartedAt: chat.StartedAt, Title: chat.Title, LastPrompt: chat.LastPrompt,
		Model: chat.Model, ReasoningEffort: chat.ReasoningEffort,
		ReasoningEffortSetByUser: chat.ReasoningEffortSetByUser, DifficultyNumber: chat.DifficultyNumber,
		TurnCount: chat.TurnCount, ReflectedTurnCount: chat.ReflectedTurnCount,
		CompactionCount: chat.CompactionCount, LastPromptTokens: chat.LastPromptTokens,
		Usage: toSessionUsage(chat.Usage),
	}
	for _, message := range chat.Messages {
		session.Messages = append(session.Messages, toSessionMessage(message))
	}
	return session
}

// ToChatSummary returns what the list of /resume shows of a chat.
func ToChatSummary(chat agentmodels.Chat) types.ChatSummary {
	return types.ChatSummary{ID: chat.ID, Title: chat.Title, ChangedAt: chat.ChangedAt, MessageCount: len(chat.Messages)}
}

// toSavedMessage copies one message of the session.
func toSavedMessage(message types.ChatMessage) agentmodels.ChatMessage {
	saved := agentmodels.ChatMessage{
		Role: message.Role, Content: message.Content, ToolCallID: message.ToolCallID, ReasoningDetails: message.ReasoningDetails,
	}
	for _, toolCall := range message.ToolCalls {
		saved.ToolCalls = append(saved.ToolCalls, agentmodels.ChatToolCall{
			ID: toolCall.ID, Type: toolCall.Type, Name: toolCall.Function.Name, Arguments: toolCall.Function.Arguments,
		})
	}
	return saved
}

// toSessionMessage copies one saved message.
func toSessionMessage(saved agentmodels.ChatMessage) types.ChatMessage {
	message := types.ChatMessage{
		Role: saved.Role, Content: saved.Content, ToolCallID: saved.ToolCallID, ReasoningDetails: saved.ReasoningDetails,
	}
	for _, toolCall := range saved.ToolCalls {
		message.ToolCalls = append(message.ToolCalls, types.ChatToolCall{
			ID: toolCall.ID, Type: toolCall.Type,
			Function: types.ToolCallFunction{Name: toolCall.Name, Arguments: toolCall.Arguments},
		})
	}
	return message
}

// toChatUsage copies the usage of the session.
func toChatUsage(usage types.SessionUsage) agentmodels.ChatUsage {
	saved := agentmodels.ChatUsage{
		PromptTokens: usage.PromptTokens, CompletionTokens: usage.CompletionTokens, CostUSD: usage.CostUSD,
		UnknownCostTokens: usage.UnknownCostTokens, HasUnknownCost: usage.HasUnknownCost,
		CodexCalls: usage.CodexCalls, CodexTokens: usage.CodexTokens,
	}
	for _, phaseCost := range usage.PhaseCosts {
		saved.PhaseCosts = append(saved.PhaseCosts, agentmodels.ChatPhaseCost(phaseCost))
	}
	return saved
}

// toSessionUsage copies the saved usage.
func toSessionUsage(saved agentmodels.ChatUsage) types.SessionUsage {
	usage := types.SessionUsage{
		PromptTokens: saved.PromptTokens, CompletionTokens: saved.CompletionTokens, CostUSD: saved.CostUSD,
		UnknownCostTokens: saved.UnknownCostTokens, HasUnknownCost: saved.HasUnknownCost,
		CodexCalls: saved.CodexCalls, CodexTokens: saved.CodexTokens,
	}
	for _, phaseCost := range saved.PhaseCosts {
		usage.PhaseCosts = append(usage.PhaseCosts, types.PhaseCost(phaseCost))
	}
	return usage
}
