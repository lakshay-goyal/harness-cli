package sharedmodels

// CredentialsSchemaVersion is the version of .forge/credentials.json this code writes and reads.
const CredentialsSchemaVersion = 1

// DefaultAgentModel is the OpenRouter model the forge agent uses when `forge login` saved none.
const DefaultAgentModel = "deepseek/deepseek-v4.1-flash"

// Credentials is .forge/credentials.json: the user's own OpenRouter API key and the model the forge agent thinks
// with, both saved by `forge login`. There is no shared or built-in key: every user brings their own (ADR 0008).
// Model was added without a new schema version: a file without it means DefaultAgentModel. Framework is only read,
// once, from a file of an older Forge: the framework lives in .forge/config.json, and `forge login` no longer writes
// a copy here.
type Credentials struct {
	SchemaVersion    int    `json:"schema_version"`
	OpenRouterAPIKey string `json:"openrouter_api_key"`
	Model            string `json:"model,omitempty"`
	Framework        string `json:"framework,omitempty"`
}
