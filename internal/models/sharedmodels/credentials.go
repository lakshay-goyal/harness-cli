package sharedmodels

// CredentialsSchemaVersion is the version of .forge/credentials.json this code writes and reads.
const CredentialsSchemaVersion = 1

// DefaultAgentModel is the OpenRouter model the forge agent uses when `forge login` saved none.
const DefaultAgentModel = "deepseek/deepseek-v4.1-flash"

// Credentials is .forge/credentials.json: the user's own OpenRouter API key and the model the forge agent thinks
// with, both saved by `forge login`. There is no shared or built-in key: every user brings their own (ADR 0008).
// Model and Framework were added without a new schema version: a file without Model means DefaultAgentModel, and
// a file without Framework means typescript. The same choices are copied to .forge/config.json, which is where
// later stages read them first; each project records its own pick in intent.yaml.
type Credentials struct {
	SchemaVersion    int    `json:"schema_version"`
	OpenRouterAPIKey string `json:"openrouter_api_key"`
	Model            string `json:"model,omitempty"`
	Framework        string `json:"framework,omitempty"`
}
