package assets

import "embed"

// TypeScriptProjectTemplateDirectory is the folder inside TypeScriptTemplateFiles whose files are rendered once
// per compiled project.
const TypeScriptProjectTemplateDirectory = "typescript/project"

// TypeScriptNodeTemplateDirectory is the folder inside TypeScriptTemplateFiles that holds one folder per node
// kind; its files are rendered once per node of that kind.
const TypeScriptNodeTemplateDirectory = "typescript/nodes"

// TypeScriptTemplateFiles holds the templates and verbatim harness files of the TypeScript compile target.
//
//go:embed typescript/project typescript/nodes
var TypeScriptTemplateFiles embed.FS
