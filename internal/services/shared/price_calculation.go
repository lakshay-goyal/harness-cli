package shared

import (
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// This file is the price calculation: the fees, the price of one usage and of one model's tokens. The price of a whole
// agent run is in run_cost_service.go, the price of a product's span in span_cost.go, the lists in model_price_service.go.

// costTokensPerPricedUnit is the number of tokens a price is quoted for (USD per million tokens).
const costTokensPerPricedUnit = 1000000.0

// claudeWebSearchUSD is the fee of one search with Claude's own web search: $10 per 1,000 searches, the same as in
// OpenRouter's price list (checked on 2026-12-17).
const claudeWebSearchUSD = 0.01

// openRouterWebSearchUSD is the fee of one search with OpenRouter's own search (Exa, up to 10 results): $0.007, from
// https://openrouter.ai/docs/guides/features/plugins/web-search (read on 2026-12-17; three measured searches agree).
const openRouterWebSearchUSD = 0.007

// PriceUsage turns the tokens of one usage into USD. It ignores usage.CostUSD.
func (service *costService) PriceUsage(usage types.Usage) (float64, error) {
	// 1. Check the usage itself.
	if err := guardUsage(usage); err != nil {
		return 0, err
	}
	// 2. Find the price of the model.
	modelPrice, found := service.findPrice(usage.Model)
	if !found {
		return 0, sharederrors.NewErrUnknownModelPrice(usage.Model, "", knownPriceNames(service.priceTable))
	}
	// 3. Add up the four token classes.
	return priceTokens(modelPrice, usage.InputTokens, usage.OutputTokens, usage.CacheReadTokens, usage.CacheWriteTokens), nil
}

// priceTokens returns the USD cost of the four token classes at the model's prices.
func priceTokens(price types.ModelListPrice, input, output, cacheRead, cacheWrite int) float64 {
	totalUSD := float64(input)*price.InputPerMillionUSD +
		float64(output)*price.OutputPerMillionUSD +
		float64(cacheRead)*price.CacheReadPerMillionUSD +
		float64(cacheWrite)*price.CacheWritePerMillionUSD
	return totalUSD / costTokensPerPricedUnit
}

// listPriceOf returns the list price of the tokens. Thinking tokens are already part of the output tokens.
func listPriceOf(price types.ModelListPrice, model types.SessionModelUsage) float64 {
	return priceTokens(price, model.InputTokens, model.OutputTokens, model.CacheReadTokens, model.CacheWriteTokens)
}

// webSearchFeeOf returns the fee of one web search. A model without a search of its own uses OpenRouter's search.
func webSearchFeeOf(price types.ModelListPrice) float64 {
	if price.WebSearchUSD > 0 {
		return price.WebSearchUSD
	}
	return openRouterWebSearchUSD
}

// claudeListPrice turns one row of the embedded table into a list price.
func claudeListPrice(price sharedmodels.ModelPrice) types.ModelListPrice {
	return types.ModelListPrice{
		Model:                   price.Model,
		InputPerMillionUSD:      price.InputPerMillionUSD,
		OutputPerMillionUSD:     price.OutputPerMillionUSD,
		CacheReadPerMillionUSD:  price.CacheReadPerMillionUSD,
		CacheWritePerMillionUSD: price.CacheWritePerMillionUSD,
		WebSearchUSD:            claudeWebSearchUSD,
		Source:                  types.CostSourceClaudeListPrice,
	}
}

// HighestPriceOf returns the highest of the four prices of one model.
func HighestPriceOf(price types.ModelListPrice) float64 {
	return max(price.InputPerMillionUSD, price.OutputPerMillionUSD, price.CacheReadPerMillionUSD, price.CacheWritePerMillionUSD)
}
