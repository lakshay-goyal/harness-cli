package commands

import (
	"fmt"
	"strings"

	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/types"
)

// newCostCommand builds /cost, which shows the tokens and cost of this session. /status is its alias.
func newCostCommand() Command {
	return Command{
		Name:      "/cost",
		Aliases:   []string{"/status"},
		HelpLines: []string{"  /cost              show the tokens and cost of this session"},
		Run: func(host Host, _ string) Result {
			host.PrintNotice(UsageSummary(host.SessionState().Model, host.SessionUsage()))
			return Result{}
		},
	}
}

// UsageSummary describes what the session used: one line for the chat, one for each phase and the total of both. Codex
// calls have no price, so they get a line of their own.
func UsageSummary(modelID string, usage types.SessionUsage) string {
	lines := []string{usageLine("Model "+modelID, usage.PromptTokens, usage.CompletionTokens, sharedmappers.ToChatCostParts(usage))}
	for _, phaseCost := range usage.PhaseCosts {
		lines = append(lines, usageLine(phaseTitle(phaseCost.Phase), phaseCost.InputTokens, phaseCost.OutputTokens,
			sharedmappers.ToPhaseCostParts(phaseCost)))
	}
	if len(usage.PhaseCosts) > 0 {
		lines[0] = "Chat · " + lines[0]
		lines = append(lines, "Total · "+sharedmappers.CostText(sharedmappers.ToTotalCostParts(usage)))
	}
	if usage.CodexCalls > 0 {
		lines = append(lines, sharedmappers.CodexUsageText(usage.CodexCalls, usage.CodexTokens))
	}
	return strings.Join(lines, "\n")
}

// usageLine writes the tokens and the cost of one part of the session.
func usageLine(title string, inputTokens int, outputTokens int, cost sharedmappers.CostParts) string {
	return title + " · ↑ " + CompactNumber(inputTokens) + " tokens in · ↓ " + CompactNumber(outputTokens) + " tokens out · " +
		sharedmappers.CostText(cost)
}

// phaseTitle writes a phase with a capital letter, as in the status line.
func phaseTitle(phase string) string {
	if phase == "" {
		return "Outside a phase"
	}
	return strings.ToUpper(phase[:1]) + phase[1:]
}

// CompactNumber writes 1234 as 1.2k.
func CompactNumber(number int) string {
	if number < 1000 {
		return fmt.Sprintf("%d", number)
	}
	return fmt.Sprintf("%.1fk", float64(number)/1000)
}
