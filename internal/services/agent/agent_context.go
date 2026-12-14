package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/agentmodels"
)

// Context management (context engineering). Before every model call the agent checks how full the context window
// is. It first clears old tool results, the lightest step: the model can run the tool or read the file again.
// When that is not enough, it summarizes the older part of the conversation with one model call and keeps the
// recent part as it is.
const (
	// clearToolResultsAtPercent is how full the window must be before old tool results are cleared.
	clearToolResultsAtPercent = 50
	// SummarizeAtPercent is how full the window must still be after clearing before older messages are summarized.
	SummarizeAtPercent = 75
	// keptTailPercent is how much of the window the recent messages kept after a summary may fill.
	keptTailPercent = 30
	// RecentToolResultsKept is how many of the newest tool results are never cleared.
	RecentToolResultsKept = 4
	// MinClearedToolResultLength is the size below which a tool result is not worth clearing.
	MinClearedToolResultLength = 800
	// charactersPerToken estimates tokens from characters when the provider has not reported a count yet.
	charactersPerToken = 4
	// maxTranscriptPartLength bounds one message in the transcript sent to the summarizer.
	maxTranscriptPartLength = 3000
	// clearedToolResultFormat replaces a cleared result; %s is the tool name, %d its length.
	clearedToolResultFormat = "[cleared to save context: an earlier %s result of %d characters. Run the tool again or read the file with read_project_file (offset and limit) if you need it.]"
	// ClearedToolResultStart marks a result that was already cleared.
	ClearedToolResultStart = "[cleared to save context:"
	// SummaryMessageStart starts the user message that replaces the summarized messages.
	// SummaryFocusStart introduces what the person asked /compact to keep in most detail.
	SummaryFocusStart   = "\n\nThe person asked this summary to keep the following in the most detail: "
	SummaryMessageStart = "[Summary of the earlier conversation, written by Forge to save context. The person's requests and decisions in it still hold.]\n\n"
)

// errEmptySummary is logged when the summarizer answers with no text; the conversation is then left as it is.
var errEmptySummary = errors.New("the summary came back empty")

// memoryToolNames are tools whose results are never cleared: they are small and record what the person wants.
var memoryToolNames = []string{"remember", "forget_memory", "ask_user"}

// ManageContext keeps the conversation inside the context window: it clears old tool results and, when that is
// not enough, summarizes older messages, at most once per turn (record.SummaryAttempted), so a summary that fails
// or does not help never costs a model call on every step. A failed summary is logged and the turn carries on.
func (service *AgentServiceImpl) ManageContext(ctx context.Context, session *Session, record *TurnRecord) {
	window := service.dependencies.ContextWindowTokens
	if EstimateContextTokens(session) < window*clearToolResultsAtPercent/100 {
		return
	}
	var compacted CompactionOutcome
	service.CompactToolResults(session, &compacted)
	if compacted.Deduplicated+compacted.Offloaded+compacted.Cleared > 0 {
		service.dependencies.Logger.Info("compacted old tool results to save context", "deduplicated", compacted.Deduplicated,
			"offloaded", compacted.Offloaded, "cleared", compacted.Cleared)
	}
	if record.SummaryAttempted || EstimateContextTokens(session) < window*SummarizeAtPercent/100 {
		return
	}
	record.SummaryAttempted = true
	if err := service.summarizeOlderMessages(ctx, session); err != nil {
		service.dependencies.Logger.Warn("could not summarize the conversation; carrying on without a summary", "error", err)
	}
}

// EstimateContextTokens returns the larger of the provider's last prompt count and an estimate from characters.
func EstimateContextTokens(session *Session) int {
	estimate := charactersOfMessages(session.Messages) / charactersPerToken
	if session.LastPromptTokens > estimate {
		return session.LastPromptTokens
	}
	return estimate
}

// charactersOfMessages adds up the text of messages, tool call arguments included.
func charactersOfMessages(messages []openrouteradapters.ChatMessage) int {
	total := 0
	for _, message := range messages {
		total += len(message.Content)
		for _, toolCall := range message.ToolCalls {
			total += len(toolCall.Function.Name) + len(toolCall.Function.Arguments)
		}
	}
	return total
}

// ClearOldToolResults replaces every large tool result except the newest recentToolResultsKept with a short note.
// The tool message itself stays, because the chat API needs one result for every tool call.
func ClearOldToolResults(session *Session) int {
	namesByCallID := toolNamesByCallID(session.Messages)
	toolResultsSeen := 0
	clearedCount := 0
	for index := len(session.Messages) - 1; index >= 0; index-- {
		message := &session.Messages[index]
		if message.Role != openrouteradapters.ChatRoleTool {
			continue
		}
		toolResultsSeen++
		toolName := namesByCallID[message.ToolCallID]
		if toolResultsSeen <= RecentToolResultsKept || !isClearableToolResult(toolName, message.Content) {
			continue
		}
		message.Content = fmt.Sprintf(clearedToolResultFormat, toolName, len(message.Content))
		clearedCount++
	}
	return clearedCount
}

// toolNamesByCallID maps every tool call id of the conversation to the tool's name.
func toolNamesByCallID(messages []openrouteradapters.ChatMessage) map[string]string {
	names := map[string]string{}
	for _, message := range messages {
		for _, toolCall := range message.ToolCalls {
			names[toolCall.ID] = toolCall.Function.Name
		}
	}
	return names
}

// isClearableToolResult reports whether a result is large, not cleared yet and not from a memory tool.
func isClearableToolResult(toolName string, content string) bool {
	if len(content) < MinClearedToolResultLength || isCompactionNote(content) {
		return false
	}
	return !containsText(memoryToolNames, toolName)
}

// summarizeOlderMessages asks the model for a summary of the older messages and puts it in their place, as one
// user message after the system prompt. The cut is never inside a tool call and its results.
func (service *AgentServiceImpl) summarizeOlderMessages(ctx context.Context, session *Session) error {
	cutIndex := FindSummaryCutIndex(session.Messages, service.dependencies.ContextWindowTokens*keptTailPercent/100)
	if cutIndex <= 1 {
		return nil
	}
	summary, err := service.requestSummary(ctx, session, session.Messages[1:cutIndex], "")
	if err != nil {
		return err
	}
	service.replaceWithSummary(session, cutIndex, summary)
	service.dependencies.Logger.Info("summarized the older conversation to save context", "summarized_messages", cutIndex-1)
	return nil
}

// replaceWithSummary replaces the messages between the system prompt and cutIndex with one user message holding
// the summary, and saves the summary as an episode.
func (service *AgentServiceImpl) replaceWithSummary(session *Session, cutIndex int, summary string) {
	keptMessages := append([]openrouteradapters.ChatMessage{}, session.Messages[cutIndex:]...)
	summaryMessage := openrouteradapters.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: SummaryMessageStart + summary}
	session.Messages = append([]openrouteradapters.ChatMessage{session.Messages[0], summaryMessage}, keptMessages...)
	session.LastPromptTokens = 0
	session.CompactionCount++
	service.dependencies.Memory.RecordEpisode(agentmodels.Episode{SessionID: session.ID, Kind: agentmodels.EpisodeKindSummary, Outcome: summary})
}

// FindSummaryCutIndex returns the first message kept after a summary: the earliest user or assistant message from
// which the rest fits in tailTokens. Tool results never start the kept part, so no tool call loses its result, and
// the cut is never after the latest user message, so the person's current request is always kept word for word.
// It returns 0 when nothing can be summarized.
func FindSummaryCutIndex(messages []openrouteradapters.ChatMessage, tailTokens int) int {
	lastCandidate := 0
	latestUserIndex := latestUserMessageIndex(messages)
	for index := 2; index <= latestUserIndex; index++ {
		if messages[index].Role == openrouteradapters.ChatRoleTool {
			continue
		}
		lastCandidate = index
		if charactersOfMessages(messages[index:])/charactersPerToken <= tailTokens {
			return index
		}
	}
	return lastCandidate
}

// latestUserMessageIndex returns the index of the newest user message, or 0 when there is none.
func latestUserMessageIndex(messages []openrouteradapters.ChatMessage) int {
	for index := len(messages) - 1; index > 0; index-- {
		if messages[index].Role == openrouteradapters.ChatRoleUser {
			return index
		}
	}
	return 0
}

// requestSummary sends the older messages as one transcript to the model, without tools, and returns its summary.
func (service *AgentServiceImpl) requestSummary(ctx context.Context, session *Session, olderMessages []openrouteradapters.ChatMessage, focus string) (string, error) {
	transcript := renderTranscript(olderMessages)
	if focus != "" {
		transcript += SummaryFocusStart + focus
	}
	request := openrouteradapters.ChatRequest{
		Model: session.Model,
		Messages: []openrouteradapters.ChatMessage{
			{Role: openrouteradapters.ChatRoleSystem, Content: assets.AgentCompactionPrompt},
			{Role: openrouteradapters.ChatRoleUser, Content: transcript},
		},
	}
	response, err := service.dependencies.ChatClient.StreamChat(ctx, request, func(openrouteradapters.ChatDelta) {})
	if err != nil {
		return "", err
	}
	session.Usage.PromptTokens += response.Usage.PromptTokens
	session.Usage.CompletionTokens += response.Usage.CompletionTokens
	session.Usage.CostUSD += response.Usage.CostUSD
	summary := strings.TrimSpace(response.Message.Content)
	if summary == "" {
		return "", errEmptySummary
	}
	return summary, nil
}

// renderTranscript writes messages as plain text for the summarizer, each part cut to maxTranscriptPartLength.
func renderTranscript(messages []openrouteradapters.ChatMessage) string {
	var transcript strings.Builder
	for _, message := range messages {
		if strings.TrimSpace(message.Content) != "" {
			transcript.WriteString(message.Role + ": " + cutText(message.Content, maxTranscriptPartLength, " …(cut)") + "\n\n")
		}
		for _, toolCall := range message.ToolCalls {
			arguments := cutText(toolCall.Function.Arguments, maxTranscriptPartLength, " …(cut)")
			transcript.WriteString("assistant called " + toolCall.Function.Name + " " + arguments + "\n\n")
		}
	}
	return transcript.String()
}
