package commands

import (
	"fmt"

	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/types"
)

// costCommand shows the tokens and cost of this session. /status is its alias.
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

// UsageSummary describes what the session used.
func UsageSummary(modelID string, usage types.SessionUsage) string {
	return "Model " + modelID + " · ↑ " + CompactNumber(usage.PromptTokens) + " tokens in · ↓ " +
		CompactNumber(usage.CompletionTokens) + " tokens out · " + sharedmappers.CostText(sharedmappers.CostParts{
		KnownUSD: usage.CostUSD, UnknownTokens: usage.UnknownCostTokens, HasUnknown: usage.HasUnknownCost})
}

// CompactNumber writes 1234 as 1.2k.
func CompactNumber(number int) string {
	if number < 1000 {
		return fmt.Sprintf("%d", number)
	}
	return fmt.Sprintf("%.1fk", float64(number)/1000)
}
