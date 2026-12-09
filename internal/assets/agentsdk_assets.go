package assets

import "embed"

// AgentSDKProjectTemplateDirectory is the root of the agent-sdk project templates.
const AgentSDKProjectTemplateDirectory = "agentsdk/project"

// AgentSDKTemplateFiles holds the agent-sdk project templates, verbatim helpers and their *.test.ts files.
//
//go:embed agentsdk/project
var AgentSDKTemplateFiles embed.FS
