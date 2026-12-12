package assets

import _ "embed"

// AgentSystemPrompt is the system prompt of the forge agent: the pipeline, its tools and when to stop for the user
// (ADR 0009).
//
//go:embed agent/system_prompt.md
var AgentSystemPrompt string
