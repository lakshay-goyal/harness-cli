// Package typescript holds the TypeScript compile target: it turns a workflow spec into a Node project that runs
// with type stripping.
package typescript

import (
	"io/fs"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/blocks"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// typeScriptCompileTarget turns a workflow spec into a TypeScript project that Node runs with type stripping.
type typeScriptCompileTarget struct {
	framework       string
	renderer        *compiletarget.TemplateRenderer
	runtimeFiles    []types.RenderedFile
	hashSpec        func(*designmodels.WorkflowSpec) (string, error)
	overlayRenderer *compiletarget.TemplateRenderer
	overlayRoot     string
	extraFiles      []types.RenderedFile
}

// NewTarget builds the TypeScript target.
func NewTarget(templateFiles fs.FS, runtimeFiles fs.FS, hashSpec func(*designmodels.WorkflowSpec) (string, error)) (types.CompileTarget, error) {
	return NewTargetForFramework(buildmodels.CompileTargetTypeScript, templateFiles, runtimeFiles, hashSpec)
}

// NewTargetForFramework builds the Node runtime project for typescript or agent-sdk. Both frameworks share the Node
// engine; only the framework's block support list and target label differ.
func NewTargetForFramework(framework string, templateFiles fs.FS, runtimeFiles fs.FS, hashSpec func(*designmodels.WorkflowSpec) (string, error)) (types.CompileTarget, error) {
	return NewTargetForFrameworkWithOverlay(framework, templateFiles, runtimeFiles, hashSpec, nil, "", nil)
}

// NewTargetForFrameworkWithOverlay builds the Node runtime project for typescript or agent-sdk and lets one
// overlay folder replace project files and add extra verbatim files, such as the Agent SDK engine overlay.
func NewTargetForFrameworkWithOverlay(framework string, templateFiles fs.FS, runtimeFiles fs.FS, hashSpec func(*designmodels.WorkflowSpec) (string, error),
	overlayFiles fs.FS, overlayRoot string, extraFiles []types.RenderedFile) (types.CompileTarget, error) {
	renderer, err := compiletarget.NewTemplateRenderer(templateFiles)
	if err != nil {
		return nil, err
	}
	copiedRuntimeFiles, err := compiletarget.CopyRuntimeFiles(runtimeFiles, assets.TypeScriptRuntimeDirectory)
	if err != nil {
		return nil, err
	}
	target := &typeScriptCompileTarget{framework: framework, renderer: renderer, runtimeFiles: copiedRuntimeFiles, hashSpec: hashSpec, extraFiles: extraFiles}
	if overlayFiles != nil && overlayRoot != "" {
		overlayRenderer, err := compiletarget.NewTemplateRendererForFolders(overlayFiles, overlayRoot)
		if err != nil {
			return nil, err
		}
		target.overlayRenderer = overlayRenderer
		target.overlayRoot = overlayRoot
	}
	return target, nil
}

// Name returns "typescript".
func (target *typeScriptCompileTarget) Name() string {
	if target.framework == "" {
		return buildmodels.CompileTargetTypeScript
	}
	return target.framework
}

// CheckSpec lists every part of the spec this target cannot build, in a fixed order.
func (target *typeScriptCompileTarget) CheckSpec(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []designmodels.SpecValidationProblem {
	return definitions.ProblemsOf(target.findUnsupported(spec, intent))
}

// findUnsupported adds the block checks for this framework to the regular spec checks.
func (target *typeScriptCompileTarget) findUnsupported(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) []types.UnsupportedSpecPart {
	parts := definitions.FindUnsupportedParts(spec, intent)
	return append(parts, definitions.BlockProblems(spec, target.Name())...)
}

// Compile writes the TypeScript project of a spec into out and says what it wrote.
func (target *typeScriptCompileTarget) Compile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out types.FileStore) (buildmodels.CompileResult, error) {
	// 1. Refuse what CheckSpec reports, before any write.
	if err := definitions.FirstRefusal(target.findUnsupported(spec, intent)); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 2. Hash the spec: the hash goes into package.json, workflow.ts and the result.
	specHash, err := target.hashSpec(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 3. From here on the product is written from a copy of the spec whose model names are real model ids.
	spec, err = definitions.SpecForProduct(spec, target.Name())
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 4. Put the nodes in run order (Kahn's method over the edges, ties by spec order).
	orderedNodes, err := definitions.OrderNodes(spec)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 5. Turn the spec into template data.
	projectData, nodeDataByID, err := definitions.BuildProjectTemplateData(spec, intent, specHash, orderedNodes)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	projectData.TargetJSON = shared.JSONText(target.Name())
	// 6. Render every output in memory: project templates, each node's templates (spec order), the runtime.
	renderedFiles, err := target.renderEveryFile(spec, intent, projectData, nodeDataByID)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 7. Two sources for one output path is an error.
	if err := compiletarget.GuardOneSourcePerOutputPath(renderedFiles); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 8. LLM-owned files that already exist are kept, so a recompile never erases what forge build wrote.
	keptPaths, err := compiletarget.FindKeptFiles(renderedFiles, out)
	if err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 9. Write every other file, in byte order of path.
	if err := compiletarget.WriteRenderedFiles(renderedFiles, keptPaths, out); err != nil {
		return buildmodels.CompileResult{}, err
	}
	// 10. Say what was written.
	return compiletarget.BuildCompileResult(target.Name(), spec, specHash, renderedFiles, keptPaths, out.RootDirectory()), nil
}

// renderEveryFile renders the project templates, each node's templates in spec order, then the runtime copies.
func (target *typeScriptCompileTarget) renderEveryFile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, projectData types.ProjectTemplateData, nodeDataByID map[string]types.NodeTemplateData) ([]types.RenderedFile, error) {
	renderedFiles, err := target.renderer.RenderProject(projectData)
	if err != nil {
		return nil, err
	}
	if target.overlayRenderer != nil {
		renderedFiles, err = target.mergeOverlayFiles(renderedFiles, projectData)
		if err != nil {
			return nil, err
		}
	}
	renderedFiles = append(renderedFiles, target.extraFiles...)
	renderedFiles, err = target.appendNodeFiles(renderedFiles, spec, intent, nodeDataByID)
	if err != nil {
		return nil, err
	}
	setupGuide, err := definitions.SetupGuideFor(spec, target.Name())
	if err != nil {
		return nil, err
	}
	renderedFiles = append(renderedFiles, types.RenderedFile{Path: definitions.SetupGuideFile, Content: []byte(setupGuide), Source: "generated:" + definitions.SetupGuideFile})
	return append(renderedFiles, target.runtimeFiles...), nil
}

// mergeOverlayFiles replaces every default template path with its overlay file.
func (target *typeScriptCompileTarget) mergeOverlayFiles(renderedFiles []types.RenderedFile, projectData types.ProjectTemplateData) ([]types.RenderedFile, error) {
	overlayFiles, err := target.overlayRenderer.RenderFolder(target.overlayRoot, "", projectData)
	if err != nil {
		return nil, err
	}
	overlayPaths := map[string]bool{}
	for _, file := range overlayFiles {
		overlayPaths[file.Path] = true
	}
	keptFiles := []types.RenderedFile{}
	for _, file := range renderedFiles {
		if !overlayPaths[file.Path] {
			keptFiles = append(keptFiles, file)
		}
	}
	keptFiles = append(keptFiles, overlayFiles...)
	return keptFiles, nil
}

// appendNodeFiles renders every node's files in spec order and appends them to renderedFiles.
func (target *typeScriptCompileTarget) appendNodeFiles(renderedFiles []types.RenderedFile, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, nodeDataByID map[string]types.NodeTemplateData) ([]types.RenderedFile, error) {
	for _, node := range spec.Nodes {
		nodeFiles, err := target.renderNodeFiles(spec, intent, node, nodeDataByID[node.ID])
		if err != nil {
			return nil, err
		}
		renderedFiles = append(renderedFiles, nodeFiles...)
	}
	return renderedFiles, nil
}

func (target *typeScriptCompileTarget) renderNodeFiles(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, node designmodels.SpecNode, nodeData types.NodeTemplateData) ([]types.RenderedFile, error) {
	if node.Block != "" {
		return renderNodeBlockFiles(spec, intent, node, target.Name())
	}
	return target.renderer.RenderNode(node.Kind, nodeData)
}

// renderNodeBlockFiles asks the node block writer for one node's files and turns them into rendered files.
func renderNodeBlockFiles(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, node designmodels.SpecNode, framework string) ([]types.RenderedFile, error) {
	writer, err := blocks.NewWriter(blocks.RuntimeForFramework(framework))
	if err != nil {
		return nil, err
	}
	output := blocks.NewProductOutput(writer.Runtime())
	step := blocks.BlockStep{Spec: spec, Node: node, Intent: intent, Framework: framework}
	if err := writer.Write(step, output); err != nil {
		return nil, err
	}
	renderedFiles := []types.RenderedFile{}
	for _, filePath := range output.FilePaths() {
		renderedFiles = append(renderedFiles, types.RenderedFile{Path: filePath, Content: output.Files[filePath], Source: "block:" + node.Block})
	}
	return renderedFiles, nil
}
