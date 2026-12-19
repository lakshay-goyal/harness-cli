package assets

import "embed"

// AgentSDKProjectTemplateDirectory is the root of the agent-sdk project templates.
const AgentSDKProjectTemplateDirectory = "agentsdk/project"

// AgentSDKEngineProjectDirectory is the overlay project folder of the Agent SDK Node engine product.
const AgentSDKEngineProjectDirectory = "agentsdk/engine/project"

// AgentSDKTemplateFiles holds the agent-sdk project templates, verbatim helpers and their *.test.ts files.
//
//go:embed agentsdk/project
var AgentSDKTemplateFiles embed.FS

// AgentSDKEngineTemplateFiles holds the Agent SDK Node engine overlay templates and verbatim files.
//
//go:embed agentsdk/engine/project
var AgentSDKEngineTemplateFiles embed.FS
