package config

import (
	"strings"

	"harness_cli/internal/types"
)

// Environment variables and defaults of the forge agent (ADR 0009).
const (
	AgentModelEnvName      = "FORGE_AGENT_MODEL"
	AgentAPIBaseURLEnvName = "FORGE_AGENT_API_BASE_URL"
	// DefaultAgentAPIBaseURL is OpenRouter's API root. Tests point it at a local server.
	DefaultAgentAPIBaseURL = "https://openrouter.ai/api"
)

// LoadAgentConfig reads the agent settings from the environment.
func LoadAgentConfig() types.AgentConfig {
	return types.AgentConfig{
		Model:      strings.TrimSpace(readEnvOrDefault(AgentModelEnvName, "")),
		APIBaseURL: strings.TrimRight(readEnvOrDefault(AgentAPIBaseURLEnvName, DefaultAgentAPIBaseURL), "/"),
	}
}
