package sharedmodels

// CurrentPriceTableSchemaVersion is the version of internal/assets/pricing/model_prices.json.
const CurrentPriceTableSchemaVersion = 1

// ModelPrice is what one model costs, in USD per million tokens.
type ModelPrice struct {
	Model                   string  `json:"model"`
	InputPerMillionUSD      float64 `json:"input_per_million_usd"`
	OutputPerMillionUSD     float64 `json:"output_per_million_usd"`
	CacheReadPerMillionUSD  float64 `json:"cache_read_per_million_usd"`
	CacheWritePerMillionUSD float64 `json:"cache_write_per_million_usd"` // 5-minute cache write
}

// TokenEstimate is the number of tokens one model call is expected to use.
type TokenEstimate struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

// CostEstimates are the token guesses used when a spec does not say how many tokens a node uses.
type CostEstimates struct {
	LLMCall           TokenEstimate `json:"llm_call"`
	AgentStep         TokenEstimate `json:"agent_step"`
	DefaultAgentSteps int           `json:"default_agent_steps"`
}

// PriceTable is the embedded price list.
type PriceTable struct {
	SchemaVersion    int               `json:"schema_version"`
	Source           string            `json:"source"`
	PricesAsOf       string            `json:"prices_as_of"` // YYYY-MM-DD
	RecheckAfterDays int               `json:"recheck_after_days"`
	Currency         string            `json:"currency"` // "USD"
	DefaultModel     string            `json:"default_model"`
	Aliases          map[string]string `json:"aliases"`
	Models           []ModelPrice      `json:"models"`
	Estimates        CostEstimates     `json:"estimates"`
}

// CostProjection is the expected monthly run cost of one workflow spec. It is an estimate, not a bill.
type CostProjection struct {
	RunsPerMonth     int                `json:"runs_per_month"`
	LLMUSDPerMonth   float64            `json:"llm_usd_per_month"`
	APIUSDPerMonth   float64            `json:"api_usd_per_month"`
	TotalUSDPerMonth float64            `json:"total_usd_per_month"`
	PerNode          map[string]float64 `json:"per_node"`    // never nil; llm and agent nodes only
	Assumptions      []string           `json:"assumptions"` // never nil; fixed order
	PricesAsOf       string             `json:"prices_as_of"`
	PricesStale      bool               `json:"prices_stale"`
}
