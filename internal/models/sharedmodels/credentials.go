package sharedmodels

// CredentialsSchemaVersion is the version of .forge/credentials.json this code writes and reads.
const CredentialsSchemaVersion = 1

// Credentials is .forge/credentials.json: the user's own OpenRouter API key, saved by `forge login`.
// There is no shared or built-in key: every user brings their own (ADR 0008).
type Credentials struct {
	SchemaVersion    int    `json:"schema_version"`
	OpenRouterAPIKey string `json:"openrouter_api_key"`
}
