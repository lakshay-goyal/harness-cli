// Package typescript holds the TypeScript compile target: it turns a workflow spec into a Node project that runs
// with type stripping.
package typescript

import (
	"io/fs"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/types"
)

// typeScriptCompileTarget turns a workflow spec into a TypeScript project that Node runs with type stripping.
type typeScriptCompileTarget struct {
	renderer     *compiletarget.TemplateRenderer
	runtimeFiles []types.RenderedFile
	hashSpec     func(*designmodels.WorkflowSpec) (string, error)
}

// NewTarget parses every template and reads the runtime once, so a broken template fails at startup.
func NewTarget(templateFiles fs.FS, runtimeFiles fs.FS, hashSpec func(*designmodels.WorkflowSpec) (string, error)) (types.CompileTarget, error) {
	renderer, err := compiletarget.NewTemplateRenderer(templateFiles)
	if err != nil {
		return nil, err
	}
	copiedRuntimeFiles, err := compiletarget.CopyRuntimeFiles(runtimeFiles, assets.TypeScriptRuntimeDirectory)
	if err != nil {
		return nil, err
	}
	return &typeScriptCompileTarget{renderer: renderer, runtimeFiles: copiedRuntimeFiles, hashSpec: hashSpec}, nil
}

// Name returns "typescript".
func (target *typeScriptCompileTarget) Name() string {
	return buildmodels.CompileTargetTypeScript
}

// CheckSpec lists every part of the spec this target cannot build, in a fixed order.
func (target *typeScriptCompileTarget) CheckSpec(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []designmodels.SpecValidationProblem {
	return definitions.ProblemsOf(definitions.FindUnsupportedParts(spec, intent))
}

// Compile writes the TypeScript project of a spec into out and says what it wrote.
func (target *typeScriptCompileTarget) Compile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out types.FileStore) (buildmodels.CompileResult, error) {
	// 1. Refuse what CheckSpec reports, before any write.
	if err := definitions.FirstRefusal(definitions.FindUnsupportedParts(spec, intent)); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 2. Hash the spec: the hash goes into package.json, workflow.ts and the result.
	specHash, err := target.hashSpec(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 3. Put the nodes in run order (Kahn's method over the edges, ties by spec order).
	orderedNodes, err := definitions.OrderNodes(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 4. Turn the spec into template data.
	projectData, nodeDataByID, err := definitions.BuildProjectTemplateData(spec, intent, specHash, orderedNodes)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 5. Render every output in memory: project templates, each node's templates (spec order), the runtime.
	renderedFiles, err := target.renderEveryFile(spec, projectData, nodeDataByID)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 6. Two sources for one output path is an error.
	if err := compiletarget.GuardOneSourcePerOutputPath(renderedFiles); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 7. LLM-owned files that already exist are kept, so a recompile never erases what forge build wrote.
	keptPaths, err := compiletarget.FindKeptFiles(renderedFiles, out)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 8. Write every other file, in byte order of path.
	if err := compiletarget.WriteRenderedFiles(renderedFiles, keptPaths, out); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 9. Say what was written.
	return compiletarget.BuildCompileResult(buildmodels.CompileTargetTypeScript, spec, specHash, renderedFiles, keptPaths, out.RootDirectory()), nil
}

// renderEveryFile renders the project templates, each node's templates in spec order, then the runtime copies.
func (target *typeScriptCompileTarget) renderEveryFile(spec *designmodels.WorkflowSpec, projectData types.ProjectTemplateData, nodeDataByID map[string]types.NodeTemplateData) ([]types.RenderedFile, error) {
	renderedFiles, err := target.renderer.RenderProject(projectData)
	if err != nil {
		return nil, err
	}
	for _, node := range spec.Nodes {
		nodeFiles, err := target.renderer.RenderNode(node.Kind, nodeDataByID[node.ID])
		if err != nil {
			return nil, err
		}
		renderedFiles = append(renderedFiles, nodeFiles...)
	}
	return append(renderedFiles, target.runtimeFiles...), nil
}
