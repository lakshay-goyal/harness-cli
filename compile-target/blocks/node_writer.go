package blocks

import (
	"bytes"
	"text/template"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
)

// nodeWriter writes the node.ts of one block node for the Node runtime (typescript and agent-sdk).
type nodeWriter struct{}

// Runtime returns "node".
func (nodeWriter) Runtime() string { return definitions.BlockRuntimeNode }

// Write renders src/nodes/<id>/node.ts from the block's node.ts template.
func (nodeWriter) Write(step BlockStep, output *ProductOutput) error {
	_, catalogue, err := guardStep(step, definitions.BlockRuntimeNode)
	if err != nil {
		return err
	}
	definitionJSON, err := definitions.BuildBlockNodeDefinitionForRuntime(step.Spec, step.Node, definitions.BlockRuntimeNode)
	if err != nil {
		return err
	}
	settingsJSON, err := canonicalJSON(definitions.ConvertSettingsForRuntime(step.Node.Settings, definitions.BlockRuntimeNode))
	if err != nil {
		return builderrors.NewErrBlockSettingsInvalid(step.Node.Block, "", "settings cannot be encoded: "+err.Error())
	}
	templateContent, err := catalogue.File(step.Node.Block, "node.ts")
	if err != nil {
		return builderrors.NewErrBlockCatalogueInvalid(step.Node.Block, "node.ts is missing")
	}
	rendered, err := renderBlockTemplate(step.Node.Block+" node.ts", string(templateContent), map[string]any{
		"ID":             step.Node.ID,
		"Block":          step.Node.Block,
		"SettingsSource": string(settingsJSON),
		"DefinitionJSON": definitionJSON,
		"Source":         sourceSetting(step.Node.Settings),
		"Framework":      step.Framework,
	})
	if err != nil {
		return err
	}
	if err := output.AddFile("src/nodes/"+step.Node.ID+"/node.ts", rendered); err != nil {
		return err
	}
	return nil
}

// sourceSetting returns the source text of a code.custom block.
func sourceSetting(settings map[string]any) string {
	source, _ := settings["source"].(string)
	return source
}

// renderBlockTemplate parses a block template with the repository's <% %> delimiters and executes it.
func renderBlockTemplate(name string, content string, data any) ([]byte, error) {
	parsed, err := template.New(name).Delims(compiletarget.TemplateLeftDelimiter, compiletarget.TemplateRightDelimiter).
		Option(compiletarget.TemplateMissingKeyOption).Parse(content)
	if err != nil {
		return nil, builderrors.NewErrRenderingTemplate(name, err)
	}
	var buffer bytes.Buffer
	if err := parsed.Execute(&buffer, data); err != nil {
		return nil, builderrors.NewErrRenderingTemplate(name, err)
	}
	return buffer.Bytes(), nil
}
