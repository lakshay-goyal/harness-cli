package assets

import _ "embed"

// ModelPricesJSON is the embedded model price table (see docs/features/002-forge-v1/specs/S22-cost-projection-pricing.md §4.2).
// To re-check prices: edit the JSON, set prices_as_of to the day the official page was read, and run the price table test.
//
//go:embed pricing/model_prices.json
var ModelPricesJSON []byte
