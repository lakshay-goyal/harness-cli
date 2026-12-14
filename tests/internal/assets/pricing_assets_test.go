package assets_test

import (
	"bytes"
	"encoding/json"
	"math"
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/sharedmodels"
)

// pricingAssetClose says whether two prices are equal enough.
func pricingAssetClose(actual float64, expected float64) bool {
	return math.Abs(actual-expected) < 1e-9
}

// T01 (R01, E08, E13): the embedded price table decodes and holds the official list prices of 2026-11-03.
func TestEmbeddedPriceTableMatchesTheOfficialListPrices(t *testing.T) {
	if len(assets.ModelPricesJSON) == 0 {
		t.Fatal("expected the embedded price table to be non-empty")
	}

	var priceTable sharedmodels.PriceTable
	decoder := json.NewDecoder(bytes.NewReader(assets.ModelPricesJSON))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&priceTable); err != nil {
		t.Fatalf("expected the embedded price table to decode strictly, got %v", err)
	}

	if sharedmodels.CurrentPriceTableSchemaVersion != 1 {
		t.Errorf("expected the current schema version to be 1, got %d", sharedmodels.CurrentPriceTableSchemaVersion)
	}
	if priceTable.SchemaVersion != sharedmodels.CurrentPriceTableSchemaVersion {
		t.Errorf("expected schema version %d, got %d", sharedmodels.CurrentPriceTableSchemaVersion, priceTable.SchemaVersion)
	}
	if priceTable.Source != "https://platform.claude.com/docs/en/about-claude/pricing" {
		t.Errorf("unexpected source %q", priceTable.Source)
	}
	if priceTable.PricesAsOf != "2026-11-03" || priceTable.RecheckAfterDays != 365 || priceTable.Currency != "USD" {
		t.Errorf("unexpected as-of / recheck / currency: %q %d %q", priceTable.PricesAsOf, priceTable.RecheckAfterDays, priceTable.Currency)
	}
	if priceTable.DefaultModel != "claude-opus-5-5" {
		t.Errorf("expected default model claude-opus-5-5, got %q", priceTable.DefaultModel)
	}
	if len(priceTable.Aliases) != 1 || priceTable.Aliases["tier:fast"] != "claude-haiku-5-5" {
		t.Errorf("expected only the alias tier:fast -> claude-haiku-5-5, got %v", priceTable.Aliases)
	}

	expectedPrices := []sharedmodels.ModelPrice{
		{Model: "claude-haiku-5-5", InputPerMillionUSD: 0.10, OutputPerMillionUSD: 0.50, CacheReadPerMillionUSD: 0.01, CacheWritePerMillionUSD: 0.125},
		{Model: "claude-opus-5-5", InputPerMillionUSD: 4.00, OutputPerMillionUSD: 20.00, CacheReadPerMillionUSD: 0.20, CacheWritePerMillionUSD: 5.00},
		{Model: "claude-sonnet-5-5", InputPerMillionUSD: 2.00, OutputPerMillionUSD: 10.00, CacheReadPerMillionUSD: 0.10, CacheWritePerMillionUSD: 2.50},
	}
	if len(priceTable.Models) != len(expectedPrices) {
		t.Fatalf("expected %d models, got %d", len(expectedPrices), len(priceTable.Models))
	}
	for index, expected := range expectedPrices {
		actual := priceTable.Models[index]
		if actual.Model != expected.Model ||
			!pricingAssetClose(actual.InputPerMillionUSD, expected.InputPerMillionUSD) ||
			!pricingAssetClose(actual.OutputPerMillionUSD, expected.OutputPerMillionUSD) ||
			!pricingAssetClose(actual.CacheReadPerMillionUSD, expected.CacheReadPerMillionUSD) ||
			!pricingAssetClose(actual.CacheWritePerMillionUSD, expected.CacheWritePerMillionUSD) {
			t.Errorf("model %d: expected %+v, got %+v", index, expected, actual)
		}
	}

	expectedEstimates := sharedmodels.CostEstimates{
		LLMCall:           sharedmodels.TokenEstimate{InputTokens: 2000, OutputTokens: 500},
		AgentStep:         sharedmodels.TokenEstimate{InputTokens: 4000, OutputTokens: 800},
		DefaultAgentSteps: 10,
	}
	if priceTable.Estimates != expectedEstimates {
		t.Errorf("expected estimates %+v, got %+v", expectedEstimates, priceTable.Estimates)
	}
}
