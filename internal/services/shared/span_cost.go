package shared

import (
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/types"
)

// PriceSpan prices the model calls of one node of a finished product run. A product has no price list, so its span
// only names the models and their tokens. When every model has a price, the span gets the dollars and the source of
// the price. Otherwise it stays unknown: CostUSD is the part that is known, Tokens are the tokens without a price.
// A span without model calls (an old one, or a node that called no model) comes back unchanged.
func PriceSpan(span deploymodels.TraceSpan, costService types.CostService) deploymodels.TraceSpan {
	if span.CostSource != types.CostSourceUnknown || len(span.ModelCalls) == 0 {
		return span
	}
	knownUSD := 0.0
	unpricedTokens := 0
	priceSource := ""
	isFullyPriced := true
	for _, modelCall := range span.ModelCalls {
		inputTokens := max(0, modelCall.InputTokens)
		outputTokens := max(0, modelCall.OutputTokens)
		callUSD, err := costService.PriceUsage(types.Usage{Model: modelCall.Model, InputTokens: inputTokens, OutputTokens: outputTokens})
		// A call without a token count is not free: its framework reports none (CrewAI), or the call failed.
		if err != nil || inputTokens+outputTokens == 0 {
			isFullyPriced = false
			unpricedTokens += inputTokens + outputTokens
			continue
		}
		knownUSD += callUSD
		price, _ := costService.FindModelPrice(modelCall.Model)
		priceSource = price.Source
	}
	span.CostUSD = knownUSD
	if isFullyPriced {
		span.CostSource = priceSource
		return span
	}
	span.Tokens = unpricedTokens
	return span
}
