package agent

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/apperrors/agenterrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/requests"
)

// Compaction keeps the conversation small in two kinds of steps (feature 010).
//
// Lossless steps lose nothing the agent can need: they tidy tool output, keep one copy of identical tool results,
// and move big old tool results into .forge/context/ files that read_project_file and grep_project can read again.
//
// Lossy steps drop detail, so they run only after the lossless ones: a result that could not be moved is cleared
// (the tool can run again), and older messages are summarized by the model.
const (
	// minDeduplicatedLength is the size below which an identical tool result is not worth replacing.
	minDeduplicatedLength = 200
	// OffloadPreviewLines and offloadPreviewLineLength bound the preview kept in place of a moved result.
	OffloadPreviewLines      = 3
	OffloadPreviewLineLength = 120
	// MaxOffloadedResults is how many moved results Forge keeps in .forge/context/; older ones are deleted.
	MaxOffloadedResults = 500
	// offloadedResultsDisplayFolder is where moved results are, relative to the project (the forge folder).
	offloadedResultsDisplayFolder = ".forge/"
	// OffloadedToolResultStart marks a result that was moved to a file.
	OffloadedToolResultStart = "[moved out of the conversation to save context:"
	// offloadedToolResultFormat replaces a moved result: tool name, length, path, preview.
	offloadedToolResultFormat = OffloadedToolResultStart + " the %s result of %d characters is saved in %s. " +
		"Read it with read_project_file (offset and limit) or search it with grep_project if you need it. It starts:\n%s]"
	// deduplicatedToolResultStart marks a result that is identical to a later one.
	deduplicatedToolResultStart = "[identical to a later result:"
	// deduplicatedToolResultFormat replaces an older identical result: tool name, the later call's id.
	deduplicatedToolResultFormat = deduplicatedToolResultStart + " this %s result is the same as the result of call %s further down, kept once to save context. If that result was moved or cleared later, its note says where it went.]"
	// manualKeptTailPercent is how much of the window the recent messages kept by /compact may fill.
	manualKeptTailPercent = 10
	// offloadTimeFormat starts every moved result's file name, so the names sort in save order.
	offloadTimeFormat = "20060102T150405.000000000Z"
	// unknownSessionFilePart names offloaded files of a session without an id.
	unknownSessionFilePart = "session"
)

// terminalEscapeSequence matches the colour and cursor codes programs print for terminals: ESC [, parameter
// characters, intermediate characters (space to slash) and one final character (@ to ~).
var terminalEscapeSequence = regexp.MustCompile(`\x1b\[[0-9;?]*[\x20-\x2f]*[\x40-\x7e]`)

// CompactionOutcome is what one compaction changed. Token counts are estimates (characters ÷ 4).
type CompactionOutcome struct {
	Skipped             bool // the conversation had nothing to compact
	TokensBefore        int
	TokensAfterLossless int
	TokensAfter         int
	CharactersTidied    int // lossless: escape codes, trailing spaces and extra blank lines removed
	Deduplicated        int // lossless: older copies of identical tool results replaced by a pointer
	Offloaded           int // lossless: big old tool results moved to .forge/context/
	Cleared             int // lossy: old tool results that could not be moved, replaced by a note
	SummarizedMessages  int // lossy: older messages replaced by the model's summary
}

// CompactSession compacts the conversation now (/compact): first every lossless step, then, unless the request
// asks for lossless steps only, a summary of everything but the newest messages. The person's latest request is
// never summarized. A failed summary keeps the lossless steps and returns ErrCompactionFailed.
func (service *AgentServiceImpl) CompactSession(ctx context.Context, session *Session, request requests.CompactConversationRequest) (CompactionOutcome, error) {
	// 1. Check the input, and that there is something to compact.
	if err := request.Validate(); err != nil {
		return CompactionOutcome{}, err
	}
	if err := service.guardFocusHoldsNoSecret(request.Focus); err != nil {
		return CompactionOutcome{}, err
	}
	if !hasMessagesToCompact(session.Messages) {
		return CompactionOutcome{Skipped: true}, nil
	}
	outcome := CompactionOutcome{TokensBefore: charactersOfMessages(session.Messages) / charactersPerToken}
	// 2. Run the lossless steps (and clear what could not be moved).
	service.CompactToolResults(session, &outcome)
	outcome.TokensAfterLossless = charactersOfMessages(session.Messages) / charactersPerToken
	outcome.TokensAfter = outcome.TokensAfterLossless
	if request.LosslessOnly {
		return outcome, nil
	}
	// 3. Summarize the older messages, keeping the newest ones and the latest request word for word.
	cutIndex := FindSummaryCutIndex(session.Messages, service.dependencies.ContextWindowTokens*manualKeptTailPercent/100)
	if cutIndex <= 1 {
		return outcome, nil
	}
	summary, err := service.requestSummary(ctx, session, session.Messages[1:cutIndex], strings.TrimSpace(request.Focus))
	if err != nil {
		return outcome, service.compactionError(ctx, err)
	}
	service.replaceWithSummary(session, cutIndex, summary)
	// 4. Report what changed.
	outcome.SummarizedMessages = cutIndex - 1
	outcome.TokensAfter = charactersOfMessages(session.Messages) / charactersPerToken
	service.dependencies.Logger.Info("compacted the conversation", "tokens_before", outcome.TokensBefore, "tokens_after", outcome.TokensAfter,
		"deduplicated", outcome.Deduplicated, "offloaded", outcome.Offloaded, "cleared", outcome.Cleared, "summarized_messages", outcome.SummarizedMessages)
	return outcome, nil
}

// guardFocusHoldsNoSecret refuses a /compact focus that looks like it holds a secret: the focus goes to the model
// and shapes a summary that is saved as an episode.
func (service *AgentServiceImpl) guardFocusHoldsNoSecret(focus string) error {
	if service.dependencies.SecretScanner == nil || len(service.dependencies.SecretScanner.FindLiteralSecrets(focus)) == 0 {
		return nil
	}
	err := sharederrors.NewErrInvalidInput("focus", "it looks like it holds a secret; secrets belong in .env, never in chat")
	service.dependencies.Logger.Warn("refused a compaction focus that looks like a secret")
	return err
}

// hasMessagesToCompact reports whether there is more than the system prompt and an earlier summary.
func hasMessagesToCompact(messages []openrouteradapters.ChatMessage) bool {
	if len(messages) > 2 {
		return true
	}
	return len(messages) == 2 && !strings.HasPrefix(messages[1].Content, SummaryMessageStart)
}

// compactionError turns a failed summary into a cancelled compaction (Esc) or ErrCompactionFailed.
func (service *AgentServiceImpl) compactionError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return agenterrors.NewErrAgentTurnCancelled()
	}
	service.dependencies.Logger.Error("the compaction summary failed", "error", err)
	return agenterrors.NewErrCompactionFailed(err)
}

// CompactToolResults runs the steps on tool results, lossless first: tidy, deduplicate, move to files; then it
// clears the old results that could not be moved. Automatic compaction and /compact both use it.
func (service *AgentServiceImpl) CompactToolResults(session *Session, outcome *CompactionOutcome) {
	outcome.CharactersTidied += TidyToolResults(session.Messages)
	outcome.Deduplicated += DeduplicateToolResults(session.Messages)
	outcome.Offloaded += service.OffloadOldToolResults(session)
	outcome.Cleared += ClearOldToolResults(session)
	if outcome.Deduplicated+outcome.Offloaded+outcome.Cleared > 0 || outcome.CharactersTidied > 0 {
		session.LastPromptTokens = 0 // the provider's count is stale now; estimate from characters until the next call
	}
}

// fileContentToolNames return text from project files. Their spaces and blank lines are kept, so what the agent
// sees still matches the file line for line.
var fileContentToolNames = []string{readProjectFileToolName, grepProjectToolName}

// TidyToolResults removes terminal escape codes and other control characters from every tool result, and trailing
// spaces and runs of blank lines from results that are not file content. It returns how many characters it removed.
func TidyToolResults(messages []openrouteradapters.ChatMessage) int {
	toolNames := toolNamesByCallID(messages)
	removed := 0
	for index := range messages {
		if messages[index].Role != openrouteradapters.ChatRoleTool {
			continue
		}
		keepSpacing := containsText(fileContentToolNames, toolNames[messages[index].ToolCallID])
		tidied := TidyText(messages[index].Content, keepSpacing)
		removed += len(messages[index].Content) - len(tidied)
		messages[index].Content = tidied
	}
	return removed
}

// TidyText is one tool result without escape codes and control characters; a lone carriage return (a progress
// bar redrawing its line) becomes a line break. Unless keepSpacing, trailing spaces and extra blank lines go too.
func TidyText(text string, keepSpacing bool) string {
	text = terminalEscapeSequence.ReplaceAllString(text, "")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	lines := strings.Split(text, "\n")
	tidiedLines := make([]string, 0, len(lines))
	blankLinesInARow := 0
	for _, line := range lines {
		line = dropControlCharacters(line)
		if keepSpacing {
			tidiedLines = append(tidiedLines, line)
			continue
		}
		line = strings.TrimRight(line, " \t")
		if line == "" {
			blankLinesInARow++
		} else {
			blankLinesInARow = 0
		}
		if blankLinesInARow <= 1 {
			tidiedLines = append(tidiedLines, line)
		}
	}
	return strings.Join(tidiedLines, "\n")
}

// dropControlCharacters removes control characters other than the tab.
func dropControlCharacters(line string) string {
	var kept strings.Builder
	for _, character := range line {
		isControl := character < 0x20 || character == 0x7f
		if isControl && character != '\t' {
			continue
		}
		kept.WriteRune(character)
	}
	return kept.String()
}

// DeduplicateToolResults replaces every older copy of an identical tool result with a pointer to the newest copy,
// which stays in the conversation. Memory and question results are left alone. It returns how many it replaced.
func DeduplicateToolResults(messages []openrouteradapters.ChatMessage) int {
	toolNames := toolNamesByCallID(messages)
	newestCallByContent := map[string]string{}
	replaced := 0
	for index := len(messages) - 1; index >= 0; index-- {
		message := &messages[index]
		toolName := toolNames[message.ToolCallID]
		if message.Role != openrouteradapters.ChatRoleTool || !isDeduplicableToolResult(toolName, message.Content) {
			continue
		}
		newerCallID, seen := newestCallByContent[message.Content]
		if !seen {
			newestCallByContent[message.Content] = message.ToolCallID
			continue
		}
		message.Content = fmt.Sprintf(deduplicatedToolResultFormat, toolName, newerCallID)
		replaced++
	}
	return replaced
}

// isDeduplicableToolResult reports whether a result is big enough to replace and is not already a note.
func isDeduplicableToolResult(toolName string, content string) bool {
	if len(content) < minDeduplicatedLength || isCompactionNote(content) {
		return false
	}
	return !containsText(memoryToolNames, toolName)
}

// isCompactionNote reports whether a result was already cleared, moved or deduplicated.
func isCompactionNote(content string) bool {
	return strings.HasPrefix(content, ClearedToolResultStart) || strings.HasPrefix(content, OffloadedToolResultStart) ||
		strings.HasPrefix(content, deduplicatedToolResultStart)
}
