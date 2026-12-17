package testutil

import "harness_cli/internal/types"

// FakeModelPrices is a price list held in a map, keyed by the exact model id. An empty one knows no price.
type FakeModelPrices map[string]types.ModelListPrice

// FindModelPrice returns the listed price of the model, or false.
func (prices FakeModelPrices) FindModelPrice(model string) (types.ModelListPrice, bool) {
	price, found := prices[model]
	return price, found
}
