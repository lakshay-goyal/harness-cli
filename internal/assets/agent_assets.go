package assets

import _ "embed"

// AgentSystemPrompt is the system prompt of the forge agent: the pipeline, its tools and when to stop for the user
// (ADR 0009).
//
//go:embed agent/system_prompt.md
var AgentSystemPrompt string

// AgentCompactionPrompt is the system prompt of the call that summarizes a long agent conversation when it nears
// the model's context window.
//
//go:embed agent/compaction_prompt.md
var AgentCompactionPrompt string

// AgentReflectionPrompt is the system prompt of the end-of-session reflection: one call that reads the session and
// the current memory and answers with the memory changes to make, as JSON.
//
//go:embed agent/reflection_prompt.md
var AgentReflectionPrompt string
