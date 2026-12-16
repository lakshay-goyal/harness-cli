package sharedmappers

import "fmt"

// CostText writes a cost for a person: the known sum in dollars and, when some tokens have no price, how many. Tokens
// without a price are never shown as $0.00.
//
//	CostText(0.42, 0)    → "$0.42"
//	CostText(0.42, 2000) → "$0.42 + unknown (2000 tokens)"
//	CostText(0, 2000)    → "unknown (2000 tokens)"
func CostText(knownCostUSD float64, unknownCostTokens int) string {
	knownText := fmt.Sprintf("$%.2f", knownCostUSD)
	if unknownCostTokens <= 0 {
		return knownText
	}
	if knownCostUSD <= 0 {
		return UnknownCostText(unknownCostTokens)
	}
	return knownText + " + " + UnknownCostText(unknownCostTokens)
}

// UnknownCostText writes tokens without a price: "unknown (2000 tokens)".
func UnknownCostText(unknownCostTokens int) string {
	return fmt.Sprintf("unknown (%d tokens)", unknownCostTokens)
}

// LegacyCostText writes a cost an older Forge recorded. It belongs on its own line, never in a sum with new costs.
func LegacyCostText(legacyCostUSD float64) string {
	return fmt.Sprintf("$%.2f (recorded by an older Forge with Claude prices; not exact, not in the total)", legacyCostUSD)
}
