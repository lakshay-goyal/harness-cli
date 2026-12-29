package sharedmappers

import "harness_cli/internal/types"

// ToChatCostParts returns the cost of the chat's own model calls, without the phases.
func ToChatCostParts(usage types.SessionUsage) CostParts {
	return CostParts{KnownUSD: usage.CostUSD, UnknownTokens: usage.UnknownCostTokens, HasUnknown: usage.HasUnknownCost}
}

// ToPhaseCostParts returns the cost of one phase.
func ToPhaseCostParts(phaseCost types.PhaseCost) CostParts {
	return CostParts{KnownUSD: phaseCost.CostUSD, UnknownTokens: phaseCost.UnknownCostTokens,
		HasUnknown: phaseCost.HasUnknownCost, IsEstimate: phaseCost.CostIsEstimate}
}

// ToTotalCostParts returns the cost of the chat and of every phase together. One estimate or one unknown part marks the sum.
func ToTotalCostParts(usage types.SessionUsage) CostParts {
	total := ToChatCostParts(usage)
	for _, phaseCost := range usage.PhaseCosts {
		total.KnownUSD += phaseCost.CostUSD
		total.UnknownTokens += phaseCost.UnknownCostTokens
		total.HasUnknown = total.HasUnknown || phaseCost.HasUnknownCost
		total.IsEstimate = total.IsEstimate || phaseCost.CostIsEstimate
	}
	return total
}
