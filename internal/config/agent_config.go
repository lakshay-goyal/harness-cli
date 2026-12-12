package config

import "strings"

// Environment variables and defaults of the forge agent (ADR 0009).
const (
	AgentModelEnvName      = "FORGE_AGENT_MODEL"
	AgentAPIBaseURLEnvName = "FORGE_AGENT_API_BASE_URL"
	// DefaultAgentAPIBaseURL is OpenRouter's API root. Tests point it at a local server.
	DefaultAgentAPIBaseURL = "https://openrouter.ai/api"
)

// AgentConfig is the interactive agent's settings.
type AgentConfig struct {
	// Model is FORGE_AGENT_MODEL, or "" when it is not set: the agent then starts with the model `forge login` saved
	// (sharedmodels.DefaultAgentModel when none is saved). /model changes it for one session.
	Model string
	// APIBaseURL is where the chat calls go: OpenRouter, or a local test server.
	APIBaseURL string
}

// LoadAgentConfig reads the agent settings from the environment.
func LoadAgentConfig() AgentConfig {
	return AgentConfig{
		Model:      strings.TrimSpace(readEnvOrDefault(AgentModelEnvName, "")),
		APIBaseURL: strings.TrimRight(readEnvOrDefault(AgentAPIBaseURLEnvName, DefaultAgentAPIBaseURL), "/"),
	}
}
