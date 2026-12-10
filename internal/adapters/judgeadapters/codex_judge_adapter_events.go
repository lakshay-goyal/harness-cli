package judgeadapters

import (
	"encoding/json"
	"strings"
	"unicode/utf8"
)

// codexEvent is one line of the JSONL that `codex exec --json` prints.
type codexEvent struct {
	Type    string      `json:"type"`    // thread.started | turn.started | turn.completed | turn.failed | item.* | error
	Usage   *codexUsage `json:"usage"`   // on turn.completed
	Message string      `json:"message"` // on error
	Error   *struct {
		Message string `json:"message"`
	} `json:"error"` // on turn.failed
}

// codexUsage is the token count of one finished turn.
type codexUsage struct {
	InputTokens       int `json:"input_tokens"`
	CachedInputTokens int `json:"cached_input_tokens"`
	OutputTokens      int `json:"output_tokens"`
}

// Event types of codex that mean the run failed.
const (
	codexEventTurnCompleted = "turn.completed"
	codexEventTurnFailed    = "turn.failed"
	codexEventError         = "error"
)

// codexRunSummary is what the judge needs from codex's JSONL: the summed usage and the first failure.
type codexRunSummary struct {
	InputTokens       int
	CachedInputTokens int
	OutputTokens      int
	HasFailure        bool
	FailureMessage    string
}

// readCodexEvents reads every JSONL line. Blank lines and lines that are not JSON objects are skipped,
// because the verdict comes from the verdict file, not from stdout.
func readCodexEvents(stdout []byte) codexRunSummary {
	summary := codexRunSummary{}
	for _, line := range strings.Split(string(stdout), "\n") {
		event, isEvent := parseCodexEventLine(line)
		if !isEvent {
			continue
		}
		addCodexEventToSummary(&summary, event)
	}
	return summary
}

// parseCodexEventLine turns one line into an event. It reports false for a line that is not a JSON object.
func parseCodexEventLine(line string) (codexEvent, bool) {
	trimmedLine := strings.TrimSpace(line)
	if !strings.HasPrefix(trimmedLine, "{") {
		return codexEvent{}, false
	}
	var event codexEvent
	if err := json.Unmarshal([]byte(trimmedLine), &event); err != nil {
		return codexEvent{}, false
	}
	return event, true
}

// addCodexEventToSummary adds the usage of a finished turn, or remembers the first failure.
func addCodexEventToSummary(summary *codexRunSummary, event codexEvent) {
	switch event.Type {
	case codexEventTurnCompleted:
		if event.Usage == nil {
			return
		}
		summary.InputTokens += event.Usage.InputTokens
		summary.CachedInputTokens += event.Usage.CachedInputTokens
		summary.OutputTokens += event.Usage.OutputTokens
	case codexEventTurnFailed, codexEventError:
		if summary.HasFailure {
			return
		}
		summary.HasFailure = true
		summary.FailureMessage = failureMessageOf(event)
	}
}

// failureMessageOf returns the message of a turn.failed or error event.
func failureMessageOf(event codexEvent) string {
	if event.Error != nil && strings.TrimSpace(event.Error.Message) != "" {
		return strings.TrimSpace(event.Error.Message)
	}
	return strings.TrimSpace(event.Message)
}

// lastNonBlankLine returns the last line of text that is not blank, trimmed.
func lastNonBlankLine(text string) string {
	lines := strings.Split(text, "\n")
	for lineIndex := len(lines) - 1; lineIndex >= 0; lineIndex-- {
		if strings.TrimSpace(lines[lineIndex]) != "" {
			return strings.TrimSpace(lines[lineIndex])
		}
	}
	return ""
}

// cutToRunes keeps at most maxRunes characters of text.
func cutToRunes(text string, maxRunes int) string {
	if utf8.RuneCountInString(text) <= maxRunes {
		return text
	}
	return string([]rune(text)[:maxRunes])
}
