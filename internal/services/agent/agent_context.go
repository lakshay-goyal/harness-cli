package agent

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Context management (context engineering). Before every model call the agent checks how full the context window
// is. It first moves or clears old tool results, the lightest step: the model can run the tool or read the file again.
// When that is not enough, it summarizes the older part of the conversation with one model call and keeps the
// recent part as it is.
const (
	// clearToolResultsAtPercent is how full the window must be before old tool results are moved or cleared.
	clearToolResultsAtPercent = 50
	// minFreedPercent is how much of the window these steps must free while the window is below SummarizeAtPercent.
	// Changing an old message makes the provider read everything after it again at full price, so a small gain is
	// not worth it.
	minFreedPercent = 10
	// SummarizeAtPercent is how full the window must still be after clearing before older messages are summarized.
	SummarizeAtPercent = 75
	// keptTailPercent is how much of the window the recent messages kept after a summary may fill.
	keptTailPercent = 30
	// RecentToolResultsKept is how many of the newest tool results are never cleared.
	RecentToolResultsKept = 4
	// MinClearedToolResultLength is the size below which a tool result is not worth clearing.
	MinClearedToolResultLength = 800
	// MaxContextWindowTokens is the most Forge uses of a very large model. Every call sends the whole conversation
	// again, so a fuller window makes each step cost more.
	MaxContextWindowTokens = 400000
	// loweredWindowPercent is how much of a conversation the model refused as too long is the model's window from then on.
	loweredWindowPercent = 75
	// minLoweredWindowTokens is the smallest window Forge works with after such a refusal. The system prompt alone takes
	// thousands of tokens, so a smaller one would ask for a summary in every turn.
	minLoweredWindowTokens = 8000
	// summaryTranscriptPercent is how much of the window the transcript of a summary call may fill. The recent messages
	// that are kept, keptTailPercent, are not in it.
	summaryTranscriptPercent = 100 - keptTailPercent
	// transcriptHeadPart says that one fourth of a transcript that is cut comes from its start, where the first request or
	// an earlier summary is.
	transcriptHeadPart = 4
	// charactersPerToken estimates tokens from characters when the provider has not reported a count yet.
	charactersPerToken = 4
	// maxTranscriptPartLength bounds one tool result, one tool call or one answer in the transcript sent to the
	// summarizer and the reflection.
	maxTranscriptPartLength = 3000
	// maxTranscriptUserPartLength bounds one user message there. It is much larger, because the person's own words
	// and an earlier summary are the only record of what was asked and decided.
	maxTranscriptUserPartLength = 40000
	// TranscriptCutNotice stands where the middle of a transcript was left out of a summary call.
	TranscriptCutNotice = "\n\n(the middle part of the conversation was left out, because it does not fit)\n\n"
	// transcriptIndent starts every line of content in the transcript, so only Forge starts a line with a role.
	transcriptIndent = "    "
	// summaryTask and summaryRequest are what the task card of a summary call says.
	summaryTask    = "form: summarize the older conversation accurately in a few words"
	summaryRequest = "Summarize the conversation below this card."
	// clearedToolResultFormat replaces a cleared result; %s is the tool name, %d its length.
	clearedToolResultFormat = "[cleared to save context: an earlier %s result of %d characters. Run the tool again or read the file with read_project_file (offset and limit) if you need it.]"
	// ClearedToolResultStart marks a result that was already cleared.
	ClearedToolResultStart = "[cleared to save context:"
	// SummaryFocusStart introduces what the person asked /compact to keep in most detail.
	SummaryFocusStart = "\n\nThe person asked this summary to keep the following in the most detail: "
	// memoryChangeNoteStart starts the user message that tells the running conversation about a /memory change.
	memoryChangeNoteStart = "[Memory change, recorded by Forge] "
	// SummaryMessageStart starts the user message that replaces the summarized messages.
	SummaryMessageStart = "[Summary of the earlier conversation, written by Forge to save context. The person's requests and decisions in it still hold.]\n\n"
)

// These errors are logged when the summarizer answers with no text, or with a text that stops in the middle; the
// conversation is then left as it is.
var (
	errEmptySummary   = errors.New("the summary came back empty")
	errCutSummary     = errors.New("the summary was cut off by the model's length limit")
	errStoppedSummary = errors.New("the provider stopped the summary before it was done")
)

// memoryToolNames are tools whose results are never cleared: they are small and record what the person wants.
var memoryToolNames = []string{"remember", "forget_memory", "ask_user"}

// ManageContext keeps the conversation inside the context window: it moves or clears old tool results and, when
// that is not enough, summarizes older messages, at most once per turn (record.SummaryAttempted), so a summary that
// fails or does not help never costs a model call on every step. A failed summary is logged and the turn carries on.
func (service *AgentServiceImpl) ManageContext(ctx context.Context, session *types.Session, record *types.TurnRecord) {
	window := service.contextWindowFor(session.Model)
	usedTokens := EstimateContextTokens(session)
	if usedTokens < window*clearToolResultsAtPercent/100 {
		return
	}
	// Before a summary these steps always run, because they lose nothing and a summary does.
	isNearlyFull := usedTokens >= window*SummarizeAtPercent/100
	if !isNearlyFull && tokensFreedByToolResults(session.Messages) < window*minFreedPercent/100 {
		return
	}
	var compacted types.CompactionOutcome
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

// contextWindowFor returns how many tokens Forge uses of the model's context window: the smaller of the person's setting
// and the model's own window, up to MaxContextWindowTokens. A window that the model list does not name is the setting.
// A model that refused a conversation as too long has a smaller one.
func (service *AgentServiceImpl) contextWindowFor(model string) int {
	window := service.dependencies.ContextWindowTokens
	if listedWindow := service.listedContextWindow(model); listedWindow > 0 {
		window = min(window, listedWindow, MaxContextWindowTokens)
	}
	if loweredWindow, wasLowered := service.loweredWindows[model]; wasLowered {
		window = min(window, loweredWindow)
	}
	return window
}

// listedContextWindow returns the window the model list names, or 0. OpenRouter also accepts suffixes such as ":nitro"
// that its list does not name; such a model has the window of the id without the suffix.
func (service *AgentServiceImpl) listedContextWindow(model string) int {
	if service.dependencies.ModelPrices == nil {
		return 0
	}
	listedModel, isListed := service.dependencies.ModelPrices.FindModelPrice(model)
	if !isListed {
		modelWithoutSuffix, _, _ := strings.Cut(model, ":")
		listedModel, _ = service.dependencies.ModelPrices.FindModelPrice(modelWithoutSuffix)
	}
	return listedModel.ContextWindowTokens
}

// shortenAndCallAgain makes a conversation shorter that the model refused as too long, and makes the model call once more.
// It returns the refusal when nothing could be made shorter.
func (service *AgentServiceImpl) shortenAndCallAgain(ctx context.Context, session *types.Session, observer types.Observer,
	record *types.TurnRecord, refusal error) (types.ChatResponse, error) {
	// 1. Remember that this model takes less than Forge thought.
	charactersBefore := charactersOfMessages(session.Messages)
	window := max(EstimateContextTokens(session)*loweredWindowPercent/100, minLoweredWindowTokens)
	service.loweredWindows[session.Model] = min(window, service.contextWindowFor(session.Model))
	// 2. Run the steps that lose nothing first, then summarize the older messages.
	var compacted types.CompactionOutcome
	service.CompactToolResults(session, &compacted)
	record.SummaryAttempted = true
	if err := service.summarizeOlderMessages(ctx, session); err != nil {
		service.dependencies.Logger.Warn("could not summarize the conversation the model refused as too long", "error", err)
	}
	if ctx.Err() != nil {
		keepStoppedAnswer(session, "", true)
		return types.ChatResponse{}, agenterrors.NewErrAgentTurnCancelled()
	}
	// 3. Ask again, unless the conversation is as long as before.
	if charactersOfMessages(session.Messages) >= charactersBefore {
		return types.ChatResponse{}, refusal
	}
	service.dependencies.Logger.Info("shortened a conversation the model refused as too long; asking again", "model", session.Model,
		"window_tokens", service.loweredWindows[session.Model])
	return service.callModel(ctx, session, observer)
}

// tokensFreedByToolResults estimates how many tokens the steps on tool results would free. It runs them on a copy
// of the messages, so the conversation stays as it is and no file is written.
func tokensFreedByToolResults(messages []types.ChatMessage) int {
	trial := &types.Session{Messages: append([]types.ChatMessage{}, messages...)}
	TidyToolResults(trial.Messages)
	DeduplicateToolResults(trial.Messages)
	ClearOldToolResults(trial)
	return (charactersOfMessages(messages) - charactersOfMessages(trial.Messages)) / charactersPerToken
}

// EstimateContextTokens returns the larger of the provider's last prompt count and an estimate from characters.
func EstimateContextTokens(session *types.Session) int {
	estimate := charactersOfMessages(session.Messages) / charactersPerToken
	if session.LastPromptTokens > estimate {
		return session.LastPromptTokens
	}
	return estimate
}

// charactersOfMessages adds up the text of messages, tool call arguments included.
func charactersOfMessages(messages []types.ChatMessage) int {
	total := 0
	for _, message := range messages {
		total += len(message.Content)
		for _, toolCall := range message.ToolCalls {
			total += len(toolCall.Function.Name) + len(toolCall.Function.Arguments)
		}
	}
	return total
}

// ClearOldToolResults replaces every large tool result except the newest RecentToolResultsKept with a short note.
// The tool message itself stays, because the chat API needs one result for every tool call.
func ClearOldToolResults(session *types.Session) int {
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
func toolNamesByCallID(messages []types.ChatMessage) map[string]string {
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
// user message after the system prompt. The cut is never inside a tool call and its results. Nothing happens when the
// older messages are an earlier summary and little else.
func (service *AgentServiceImpl) summarizeOlderMessages(ctx context.Context, session *types.Session) error {
	window := service.contextWindowFor(session.Model)
	cutIndex := FindSummaryCutIndex(session.Messages, window*keptTailPercent/100)
	if cutIndex <= 1 {
		return nil
	}
	olderMessages := session.Messages[1:cutIndex]
	if isMostlyASummary(olderMessages, window) {
		return nil
	}
	summary, err := service.requestSummary(ctx, session, olderMessages, "")
	if err != nil {
		return err
	}
	service.replaceWithSummary(session, cutIndex, summary)
	service.dependencies.Logger.Info("summarized the older conversation to save context", "summarized_messages", cutIndex-1)
	return nil
}

// isMostlyASummary reports whether the messages are an earlier summary followed by less than minFreedPercent of the window.
// A summary of them would cost a model call, lose detail and free almost nothing.
func isMostlyASummary(messages []types.ChatMessage, window int) bool {
	if !strings.HasPrefix(messages[0].Content, SummaryMessageStart) {
		return false
	}
	return charactersOfMessages(messages[1:])/charactersPerToken < window*minFreedPercent/100
}

// replaceWithSummary replaces the messages between the system prompt and cutIndex with one user message holding
// the summary, and saves the summary as an episode. Every big tool result in those messages is first moved to a
// file, and the summary ends with the list of these files, so the agent can still find them. It returns how many
// results it moved.
func (service *AgentServiceImpl) replaceWithSummary(session *types.Session, cutIndex int, summary string) int {
	olderMessages := session.Messages[1:cutIndex]
	moved := service.offloadToolResults(session.ID, olderMessages, 0)
	content := SummaryMessageStart + summary + renderSavedResults(savedResultLines(olderMessages))
	keptMessages := append([]types.ChatMessage{}, session.Messages[cutIndex:]...)
	summaryMessage := types.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: content}
	session.Messages = append([]types.ChatMessage{session.Messages[0], summaryMessage}, keptMessages...)
	session.LastPromptTokens = 0
	session.CompactionCount++
	service.saveChat(session)
	service.dependencies.Memory.RecordEpisode(agentmodels.Episode{SessionID: session.ID, Kind: agentmodels.EpisodeKindSummary, Outcome: summary})
	return moved
}

// FindSummaryCutIndex returns the first message kept after a summary: the earliest user or assistant message from
// which the rest fits in tailTokens. Tool results never start the kept part, so no tool call loses its result, and
// the cut is never after the latest user message, so the person's current request is always kept word for word.
// It returns 0 when nothing can be summarized.
func FindSummaryCutIndex(messages []types.ChatMessage, tailTokens int) int {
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

// latestUserMessageIndex returns the index of the person's newest message, or 0 when there is none.
func latestUserMessageIndex(messages []types.ChatMessage) int {
	for index := len(messages) - 1; index > 0; index-- {
		if messages[index].Role == openrouteradapters.ChatRoleUser && !isWrittenByForge(messages[index].Content) {
			return index
		}
	}
	return 0
}

// isWrittenByForge reports whether a user message comes from Forge and not from the person: a note about a memory
// change, or the instruction to go on after a cut or empty answer.
func isWrittenByForge(content string) bool {
	return strings.HasPrefix(content, memoryChangeNoteStart) || strings.HasPrefix(content, GoOnInstructionStart)
}

// AddMemoryChangeNote tells the running conversation that the person or a reflection changed the memory. The memory block in the
// system prompt is from the start of the session and stays as it is, so the provider's prompt cache stays valid.
func AddMemoryChangeNote(session *types.Session, change string) {
	note := memoryChangeNoteStart + change + " This is newer than the memory block at the start of this conversation."
	session.Messages = append(session.Messages, types.ChatMessage{Role: openrouteradapters.ChatRoleUser, Content: note})
}

// requestSummary sends the older messages as one transcript to the model, without tools, and returns its summary. A
// transcript that does not fit in the model's window loses its middle part.
// An answer that stops at the length limit, or that the provider stopped, is refused, because its last sections are missing.
func (service *AgentServiceImpl) requestSummary(ctx context.Context, session *types.Session, olderMessages []types.ChatMessage, focus string) (string, error) {
	maxTranscriptLength := service.contextWindowFor(session.Model) * summaryTranscriptPercent / 100 * charactersPerToken
	transcript := cutMiddleOfTranscript(renderTranscript(withoutSavedResultsList(olderMessages)), maxTranscriptLength)
	if focus != "" {
		transcript += SummaryFocusStart + focus
	}
	userContent := transcript
	if card := service.taskCardFor(summaryTask, summaryRequest); card != "" {
		userContent = shared.PrependTaskCard(card, transcript)
	}
	request := types.ChatRequest{
		Model: session.Model,
		Messages: []types.ChatMessage{
			{Role: openrouteradapters.ChatRoleSystem, Content: assets.AgentCompactionPrompt},
			{Role: openrouteradapters.ChatRoleUser, Content: userContent},
		},
	}
	response, err := service.callHelperModel(ctx, session, request, types.ModelRoleChatSummary)
	if err != nil {
		return "", err
	}
	if isStoppedByProvider(response.FinishReason) {
		return "", errStoppedSummary
	}
	if response.FinishReason == finishReasonLength {
		return "", errCutSummary
	}
	summary := strings.TrimSpace(response.Message.Content)
	if summary == "" {
		return "", errEmptySummary
	}
	return summary, nil
}

// renderTranscript writes messages as plain text for the summarizer and the reflection. Each message is a line with
// its role and then its content, cut by role and indented, so text in a file can never look like a new message.
func renderTranscript(messages []types.ChatMessage) string {
	var transcript strings.Builder
	for _, message := range messages {
		if strings.TrimSpace(message.Content) != "" {
			maxLength := maxTranscriptPartLength
			if message.Role == openrouteradapters.ChatRoleUser {
				maxLength = maxTranscriptUserPartLength
			}
			transcript.WriteString(message.Role + ":\n" + indentedTranscriptPart(message.Content, maxLength) + "\n\n")
		}
		for _, toolCall := range message.ToolCalls {
			arguments := indentedTranscriptPart(toolCall.Function.Arguments, maxTranscriptPartLength)
			transcript.WriteString("assistant called " + toolCall.Function.Name + ":\n" + arguments + "\n\n")
		}
	}
	return transcript.String()
}

// cutMiddleOfTranscript leaves out the middle of a transcript that is longer than maxLength. The start holds the first
// request or an earlier summary, and the end holds the newest work.
func cutMiddleOfTranscript(transcript string, maxLength int) string {
	if len(transcript) <= maxLength {
		return transcript
	}
	headLength := maxLength / transcriptHeadPart
	tailLength := maxLength - headLength
	head := strings.ToValidUTF8(transcript[:headLength], "")
	tail := strings.ToValidUTF8(transcript[len(transcript)-tailLength:], "")
	// The cut can fall inside a line of a file, so the first line of the tail is indented again: it is never the person's.
	return head + TranscriptCutNotice + transcriptIndent + "…" + tail
}

// indentedTranscriptPart cuts content to maxLength and indents every line of it.
func indentedTranscriptPart(content string, maxLength int) string {
	content = cutText(content, maxLength, " …(cut)")
	content = strings.ReplaceAll(strings.ReplaceAll(content, "\r\n", "\n"), "\r", "\n")
	return transcriptIndent + strings.ReplaceAll(content, "\n", "\n"+transcriptIndent)
}
