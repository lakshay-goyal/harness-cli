package testutil

import (
	"testing"

	"harness_cli/internal/assets"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// FakeModelPrices is a price list held in a map, keyed by the exact model id. An empty one knows no price.
type FakeModelPrices map[string]types.ModelListPrice

// FindModelPrice returns the listed price of the model, or false.
func (prices FakeModelPrices) FindModelPrice(model string) (types.ModelListPrice, bool) {
	price, found := prices[model]
	return price, found
}

// NewCostServiceWithPrices builds the real cost service on the given prices.
func NewCostServiceWithPrices(t *testing.T, prices types.ModelPriceLookup) types.CostService {
	t.Helper()
	costService, err := shared.NewCostServiceWithModelPrices(assets.ModelPricesJSON, prices, FixedClock())
	if err != nil {
		t.Fatalf("could not build the cost service: %v", err)
	}
	return costService
}
