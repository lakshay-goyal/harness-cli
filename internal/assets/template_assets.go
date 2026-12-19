package assets

import "embed"

// TemplateDirectory is the root folder of Forge's block-only starter templates.
const TemplateDirectory = "templates"

// TemplateFiles holds Forge's own templates: each one has spec.yaml, tags.yaml, sample.json and expected/<framework>.json.
// Templates are written by Forge and never by a model (D02).
//
//go:embed all:templates
var TemplateFiles embed.FS
