package shared

import (
	"fmt"
	"strings"
	"time"
	"unicode"

	"harness_cli/internal/mappers/sharedmappers"
)

// The columns of the live status line.
const (
	statusLinePhaseWidth = 12
	statusLineLabelWidth = 20
)

// StatusLine writes the live line of a phase: phase, label and elapsed seconds, then the total cost. It reads
// "unknown" when the cost is not known.
func StatusLine(phase string, label string, elapsedSeconds int64, cost sharedmappers.CostParts) string {
	phaseText := statusPhaseText(phase)
	labelText := statusLabelText(label)
	labelAndTime := fmt.Sprintf("%s (%d s)", labelText, elapsedSeconds)
	return fmt.Sprintf("%-*s%-*s total %s", statusLinePhaseWidth, phaseText, statusLineLabelWidth, labelAndTime,
		sharedmappers.CostText(cost))
}

// statusPhaseText shows a phase in title case ("Design"), or "Forge" when it is blank.
func statusPhaseText(phase string) string {
	trimmed := strings.TrimSpace(phase)
	if trimmed == "" {
		return "Forge"
	}
	runes := []rune(trimmed)
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

// statusLabelText keeps a label on one line and shows "working" when it is blank.
func statusLabelText(label string) string {
	words := strings.Fields(label)
	if len(words) == 0 {
		return defaultHeartbeatLabel
	}
	return strings.Join(words, " ")
}

// ElapsedSeconds returns whole seconds between startedAt and now, never below zero.
func ElapsedSeconds(startedAt time.Time, now time.Time) int64 {
	elapsed := now.Sub(startedAt)
	if elapsed < 0 {
		return 0
	}
	return int64(elapsed / time.Second)
}
