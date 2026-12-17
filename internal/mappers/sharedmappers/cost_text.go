package sharedmappers

import (
	"fmt"
	"strconv"
)

// EstimateSuffix marks a cost that comes from a price list.
const EstimateSuffix = " (estimate)"

// halfACentUSD is the smallest amount that does not round to $0.00.
const halfACentUSD = 0.005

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
//	"<$0.01"
//	"$0.42 (estimate)"
//	"$0.42 (estimate) + unknown (2000 tokens)"
//	"unknown (2000 tokens)"
//	"unknown"
func CostText(parts CostParts) string {
	knownText := DollarText(parts.KnownUSD)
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

// DollarText writes a known amount with two decimals. An amount that would round to $0.00 is "<$0.01", because only
// nothing costs nothing.
func DollarText(amountUSD float64) string {
	if amountUSD > 0 && amountUSD < halfACentUSD {
		return "<$0.01"
	}
	return fmt.Sprintf("$%.2f", amountUSD)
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
	return DollarText(legacyCostUSD) + " (recorded by an older Forge with Claude prices; not exact, not in the total)"
}

// CodexUsageText writes the calls of the Codex judge on a line of their own, "Codex: 14 calls, 230,000 tokens, no price".
// It is "" without a call.
func CodexUsageText(calls int, tokens int) string {
	if calls <= 0 {
		return ""
	}
	callWord := "calls"
	if calls == 1 {
		callWord = "call"
	}
	return fmt.Sprintf("Codex: %d %s, %s tokens, no price", calls, callWord, withThousandsSeparators(tokens))
}

// CostWithCodexText writes a cost and the Codex calls next to it. Codex has no price, so the calls alone are never
// "$0.00":
//
//	"$0.42"
//	"$0.42 + Codex: 14 calls, 230,000 tokens, no price"
//	"Codex: 14 calls, 230,000 tokens, no price"
func CostWithCodexText(parts CostParts, codexCalls int, codexTokens int) string {
	if codexCalls <= 0 {
		return CostText(parts)
	}
	hasOtherCost := parts.KnownUSD > 0 || parts.HasUnknown || parts.UnknownTokens > 0
	if !hasOtherCost {
		return CodexUsageText(codexCalls, codexTokens)
	}
	return CostText(parts) + " + " + CodexUsageText(codexCalls, codexTokens)
}

// withThousandsSeparators writes 230000 as "230,000".
func withThousandsSeparators(number int) string {
	digits := strconv.Itoa(number)
	text := ""
	for len(digits) > 3 {
		text = "," + digits[len(digits)-3:] + text
		digits = digits[:len(digits)-3]
	}
	return digits + text
}
