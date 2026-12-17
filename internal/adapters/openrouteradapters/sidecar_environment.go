package openrouteradapters

// The variables the Claude Agent SDK reads to find its model provider.
const (
	baseURLVariable   = "ANTHROPIC_BASE_URL"
	authTokenVariable = "ANTHROPIC_AUTH_TOKEN"
	apiKeyVariable    = "ANTHROPIC_API_KEY"
	// The SDK switches to Bedrock or Vertex when these are set; they are blanked so calls always go to OpenRouter.
	useBedrockVariable = "CLAUDE_CODE_USE_BEDROCK"
	useVertexVariable  = "CLAUDE_CODE_USE_VERTEX"
	// The SDK asks a model for a terminal title at the start of a session. Forge never shows it, and OpenRouter's cost
	// of that call is not visible to Forge, so it is switched off.
	disableTitleVariable = "CLAUDE_CODE_DISABLE_TERMINAL_TITLE"
)

// SidecarEnvironment returns the "NAME=value" entries that send every Agent SDK call of a sidecar to OpenRouter
// with the user's own key. ANTHROPIC_API_KEY is set blank on purpose: a key left in the user's shell would
// otherwise be sent to Anthropic instead, and the Bedrock and Vertex switches are blanked so no shell setting sends
// calls around OpenRouter (there is no shared key and no fallback, ADR 0008).
func SidecarEnvironment(apiKey string) []string {
	return []string{
		baseURLVariable + "=" + APIBaseURL,
		authTokenVariable + "=" + apiKey,
		apiKeyVariable + "=",
		useBedrockVariable + "=",
		useVertexVariable + "=",
		disableTitleVariable + "=1",
	}
}
