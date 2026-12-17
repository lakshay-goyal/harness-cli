package config

import (
	"strings"

	"harness_cli/internal/types"
)

// Settings of the model price list download.
const (
	// ModelPricesAPIBaseURLEnvName is where the price list comes from. "off" turns downloads off: the saved list and the
	// Claude list inside Forge are still used.
	ModelPricesAPIBaseURLEnvName = "FORGE_MODEL_PRICES_API_BASE_URL"
	// ModelPricesOffValue is the value that turns downloads off.
	ModelPricesOffValue = "off"
)

// LoadModelPriceConfig reads the price list settings from the environment.
func LoadModelPriceConfig() types.ModelPriceConfig {
	apiBaseURL := strings.TrimRight(readEnvOrDefault(ModelPricesAPIBaseURLEnvName, DefaultAgentAPIBaseURL), "/")
	if strings.EqualFold(strings.TrimSpace(apiBaseURL), ModelPricesOffValue) {
		return types.ModelPriceConfig{}
	}
	return types.ModelPriceConfig{APIBaseURL: apiBaseURL}
}
