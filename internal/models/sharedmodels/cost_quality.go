package sharedmodels

// CostQuality says how far a sum of costs in dollars can be trusted. It is embedded next to the sum it describes.
type CostQuality struct {
	// HasUnknownCost is true when the cost of some run is unknown, even when not one token of it was counted.
	HasUnknownCost bool `json:"has_unknown_cost,omitempty"`
	// CostIsEstimate is true when some part comes from a price list instead of from OpenRouter's own answers.
	CostIsEstimate bool `json:"cost_is_estimate,omitempty"`
}
