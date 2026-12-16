package sharedmappers

import "fmt"

// EstimateSuffix marks a cost that comes from a price list.
const EstimateSuffix = " (estimate)"

// CostParts is everything a cost text says about a sum of costs.
type CostParts struct {
	KnownUSD      float64
	UnknownTokens int  // tokens of runs whose cost is unknown
	HasUnknown    bool // some run has an unknown cost, even when none of its tokens were counted
	IsEstimate    bool // some part of KnownUSD comes from a price list
}

// CostText writes a cost for a person. An unknown cost is never shown as $0.00, and an estimate says so:
//
//	"$0.42"
//	"$0.42 (estimate)"
//	"$0.42 (estimate) + unknown (2000 tokens)"
//	"unknown (2000 tokens)"
//	"unknown"
func CostText(parts CostParts) string {
	knownText := fmt.Sprintf("$%.2f", parts.KnownUSD)
	if parts.IsEstimate {
		knownText += EstimateSuffix
	}
	if !parts.HasUnknown && parts.UnknownTokens <= 0 {
		return knownText
	}
	if parts.KnownUSD <= 0 {
		return UnknownCostText(parts.UnknownTokens)
	}
	return knownText + " + " + UnknownCostText(parts.UnknownTokens)
}

// UnknownCostText writes an unknown cost with its tokens, "unknown (2000 tokens)", or "unknown" when none were counted.
func UnknownCostText(unknownCostTokens int) string {
	if unknownCostTokens <= 0 {
		return "unknown"
	}
	return fmt.Sprintf("unknown (%d tokens)", unknownCostTokens)
}

// LegacyCostText writes a cost an older Forge recorded. It belongs on its own line, never in a sum with new costs.
func LegacyCostText(legacyCostUSD float64) string {
	return fmt.Sprintf("$%.2f (recorded by an older Forge with Claude prices; not exact, not in the total)", legacyCostUSD)
}
