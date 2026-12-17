package shared_test

import (
	"testing"

	"harness_cli/internal/models/deploymodels"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// spanCostPrices knows Qwen ($0.10 in, $0.40 out) and Opus ($4 in, $20 out).
func spanCostPrices() testutil.FakeModelPrices {
	return testutil.FakeModelPrices{"qwen/qwen4-35b-a3b": qwenListPrice(), "claude-opus-5-5": opusListPrice()}
}

// D40: a product's span names its models and their tokens, and Forge prices them with its own list.
func TestPriceSpanPricesEveryModelCallWithTheListPrice(t *testing.T) {
	span := deploymodels.TraceSpan{CostSource: types.CostSourceUnknown, Tokens: 1500000, ModelCalls: []deploymodels.ModelCall{
		{Model: "qwen/qwen4-35b-a3b", InputTokens: 900000, OutputTokens: 100000},
		{Model: "claude-opus-5-5", InputTokens: 400000, OutputTokens: 100000},
	}}

	priced := shared.PriceSpan(span, spanCostPrices())

	// Qwen 0.09 + 0.04, Opus 1.60 + 2.00.
	requireCostClose(t, "the cost", 3.73, priced.CostUSD)
	if priced.CostSource == types.CostSourceUnknown || priced.Tokens != 1500000 {
		t.Errorf("expected a known source and the tokens unchanged, got %+v", priced)
	}
}

// D40: the tokens of a model without a price stay unknown, next to the known dollars of the other model.
func TestPriceSpanKeepsTheTokensOfAModelWithoutAPriceUnknown(t *testing.T) {
	span := deploymodels.TraceSpan{CostSource: types.CostSourceUnknown, Tokens: 1000300, ModelCalls: []deploymodels.ModelCall{
		{Model: "qwen/qwen4-35b-a3b", InputTokens: 1000000},
		{Model: "nobody/knows", InputTokens: 200, OutputTokens: 100},
	}}

	priced := shared.PriceSpan(span, spanCostPrices())

	requireCostClose(t, "the known part", 0.10, priced.CostUSD)
	if priced.CostSource != types.CostSourceUnknown || priced.Tokens != 300 {
		t.Errorf("expected unknown with 300 tokens, got %+v", priced)
	}
}

// A model call without a token count (CrewAI) is never priced at $0, and an old span without model calls is untouched.
func TestPriceSpanNeverMakesACallFree(t *testing.T) {
	withoutTokens := deploymodels.TraceSpan{CostSource: types.CostSourceUnknown, ModelCalls: []deploymodels.ModelCall{{Model: "claude-opus-5-5"}}}
	oldSpan := deploymodels.TraceSpan{CostSource: types.CostSourceUnknown, Tokens: 1200}
	spanWithoutModel := deploymodels.TraceSpan{CostUSD: 0.5}

	if priced := shared.PriceSpan(withoutTokens, spanCostPrices()); priced.CostSource != types.CostSourceUnknown || priced.Tokens != 0 {
		t.Errorf("expected a call without tokens to stay unknown, got %+v", priced)
	}
	if priced := shared.PriceSpan(oldSpan, spanCostPrices()); priced.CostSource != types.CostSourceUnknown || priced.Tokens != 1200 {
		t.Errorf("expected the old span unchanged, got %+v", priced)
	}
	if priced := shared.PriceSpan(spanWithoutModel, spanCostPrices()); priced.CostSource != "" || priced.CostUSD != 0.5 {
		t.Errorf("expected the span without a model call unchanged, got %+v", priced)
	}
}
