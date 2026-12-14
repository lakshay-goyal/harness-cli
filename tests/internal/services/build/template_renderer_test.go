package build_test

import (
	"errors"
	"io/fs"
	"reflect"
	"sort"
	"testing"
	"testing/fstest"

	compiletarget "harness_cli/compile-target"
	definitions "harness_cli/compile-target/definitions"
	typescript "harness_cli/compile-target/typescript"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
)

// templateRendererPaths returns the output paths of rendered files in byte order.
func templateRendererPaths(renderedFiles []compiletarget.RenderedFile) []string {
	paths := []string{}
	for _, file := range renderedFiles {
		paths = append(paths, file.Path)
	}
	sort.Strings(paths)
	return paths
}

// templateRendererFileByPath returns the rendered file with that output path, or fails the test.
func templateRendererFileByPath(t *testing.T, renderedFiles []compiletarget.RenderedFile, path string) compiletarget.RenderedFile {
	t.Helper()

	for _, file := range renderedFiles {
		if file.Path == path {
			return file
		}
	}
	t.Fatalf("expected a rendered file %q, got %v", path, templateRendererPaths(renderedFiles))
	return compiletarget.RenderedFile{}
}

// T06 (R08): the template root is stripped, NODE_ID segments and stems become the node id, and a final
// .stub.tmpl (LLM-owned) or .tmpl is stripped; any other path stays as it is.
func TestOutputPathForMapsTemplatePaths(t *testing.T) {
	testCases := []struct {
		name             string
		templatePath     string
		templateRoot     string
		nodeIdentifier   string
		expectedPath     string
		expectedLLMOwned bool
	}{
		{name: ".tmpl", templatePath: "typescript/project/package.json.tmpl", templateRoot: "typescript/project", expectedPath: "package.json"},
		{name: "verbatim", templatePath: "typescript/project/src/forge/run_node.ts", templateRoot: "typescript/project", expectedPath: "src/forge/run_node.ts"},
		{name: "test template", templatePath: "typescript/project/tests/forge/run_node.test.ts.tmpl", templateRoot: "typescript/project", expectedPath: "tests/forge/run_node.test.ts"},
		{name: "NODE_ID dir", templatePath: "typescript/nodes/llm/src/nodes/NODE_ID/node.ts.tmpl", templateRoot: "typescript/nodes/llm", nodeIdentifier: "draft", expectedPath: "src/nodes/draft/node.ts"},
		{name: ".stub.tmpl", templatePath: "typescript/nodes/llm/src/nodes/NODE_ID/body.ts.stub.tmpl", templateRoot: "typescript/nodes/llm", nodeIdentifier: "draft", expectedPath: "src/nodes/draft/body.ts", expectedLLMOwned: true},
		{name: "NODE_ID stem", templatePath: "typescript/nodes/llm/prompts/NODE_ID.md.stub.tmpl", templateRoot: "typescript/nodes/llm", nodeIdentifier: "draft", expectedPath: "prompts/draft.md", expectedLLMOwned: true},
		{name: "NODE_ID stem with two extensions", templatePath: "typescript/nodes/action/tests/NODE_ID.test.ts.tmpl", templateRoot: "typescript/nodes/action", nodeIdentifier: "publish", expectedPath: "tests/publish.test.ts"},
		{name: "NODE_ID inside a longer name is kept", templatePath: "typescript/nodes/action/src/MY_NODE_ID_x.ts", templateRoot: "typescript/nodes/action", nodeIdentifier: "publish", expectedPath: "src/MY_NODE_ID_x.ts"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			outputPath, llmOwned := compiletarget.OutputPathFor(testCase.templatePath, testCase.templateRoot, testCase.nodeIdentifier)

			if outputPath != testCase.expectedPath || llmOwned != testCase.expectedLLMOwned {
				t.Errorf("expected (%q, %v), got (%q, %v)", testCase.expectedPath, testCase.expectedLLMOwned, outputPath, llmOwned)
			}
		})
	}
}

// T07 (R07): files are found by walking the embedded folders, so a new file appears without a hand-kept list,
// and a kind without a folder renders no node files.
func TestTemplateRendererDiscoversEveryFileWithoutAList(t *testing.T) {
	templateFiles := fstest.MapFS{
		"typescript/project/a.txt":                            {Data: []byte("a\n")},
		"typescript/project/src/b.ts.tmpl":                    {Data: []byte("export const b = <% .NodeCount %>;\n")},
		"typescript/nodes/llm/src/nodes/NODE_ID/node.ts.tmpl": {Data: []byte("// <% .ID %>\n")},
	}
	renderer, err := compiletarget.NewTemplateRenderer(templateFiles)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	templateFiles["typescript/project/src/new_file.ts"] = &fstest.MapFile{Data: []byte("export {};\n")}
	rendererWithNewFile, err := compiletarget.NewTemplateRenderer(templateFiles)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	projectFiles, projectError := renderer.RenderProject(definitions.ProjectTemplateData{NodeCount: 2})
	projectFilesWithNewFile, newFileError := rendererWithNewFile.RenderProject(definitions.ProjectTemplateData{NodeCount: 2})
	llmFiles, llmError := renderer.RenderNode("llm", definitions.NodeTemplateData{ID: "draft", Kind: "llm"})
	waitFiles, waitError := renderer.RenderNode("wait", definitions.NodeTemplateData{ID: "pause", Kind: "wait"})

	if projectError != nil || newFileError != nil || llmError != nil || waitError != nil {
		t.Fatalf("expected no errors, got %v, %v, %v, %v", projectError, newFileError, llmError, waitError)
	}
	if !reflect.DeepEqual(templateRendererPaths(projectFiles), []string{"a.txt", "src/b.ts"}) {
		t.Errorf("expected a.txt and src/b.ts, got %v", templateRendererPaths(projectFiles))
	}
	if !reflect.DeepEqual(templateRendererPaths(projectFilesWithNewFile), []string{"a.txt", "src/b.ts", "src/new_file.ts"}) {
		t.Errorf("expected the new file to be found, got %v", templateRendererPaths(projectFilesWithNewFile))
	}
	if string(templateRendererFileByPath(t, projectFiles, "src/b.ts").Content) != "export const b = 2;\n" {
		t.Errorf("expected src/b.ts to be rendered with the data")
	}
	if !reflect.DeepEqual(templateRendererPaths(llmFiles), []string{"src/nodes/draft/node.ts"}) {
		t.Errorf("expected the llm node file, got %v", templateRendererPaths(llmFiles))
	}
	if len(waitFiles) != 0 {
		t.Errorf("expected no files for a kind without a folder, got %v", templateRendererPaths(waitFiles))
	}
}

// T08 (R08, R11, E30): templates use <% %> so {{ }} stays as text; a missing field or a parse error is
// ErrRenderingTemplate naming the template path; a file without .tmpl is copied byte for byte.
func TestTemplateRendererUsesPercentDelimitersAndFailsOnMissingKeys(t *testing.T) {
	goodTemplates := fstest.MapFS{
		"typescript/project/x.ts.tmpl": {Data: []byte(`const a = "{{x}}"; const id = <% .SpecIDJSON %>;`)},
		"typescript/project/copy.ts":   {Data: []byte(`const b = "<% .SpecIDJSON %>";`)},
	}
	missingFieldTemplates := fstest.MapFS{
		"typescript/project/bad.ts.tmpl": {Data: []byte(`<% .Missing %>`)},
	}
	brokenTemplates := fstest.MapFS{
		"typescript/project/broken.ts.tmpl": {Data: []byte(`<% if %>`)},
	}

	goodRenderer, goodError := compiletarget.NewTemplateRenderer(goodTemplates)
	_, brokenError := compiletarget.NewTemplateRenderer(brokenTemplates)
	missingRenderer, missingConstructorError := compiletarget.NewTemplateRenderer(missingFieldTemplates)

	if goodError != nil {
		t.Fatalf("expected no error, got %v", goodError)
	}
	renderedFiles, err := goodRenderer.RenderProject(definitions.ProjectTemplateData{SpecIDJSON: `"demo"`})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if content := string(templateRendererFileByPath(t, renderedFiles, "x.ts").Content); content != `const a = "{{x}}"; const id = "demo";` {
		t.Errorf("expected {{x}} kept and the id rendered, got %q", content)
	}
	if content := string(templateRendererFileByPath(t, renderedFiles, "copy.ts").Content); content != `const b = "<% .SpecIDJSON %>";` {
		t.Errorf("expected a file without .tmpl to be copied byte for byte, got %q", content)
	}
	templateRendererExpectRenderingError(t, brokenError, "typescript/project/broken.ts.tmpl")
	if missingConstructorError != nil {
		templateRendererExpectRenderingError(t, missingConstructorError, "typescript/project/bad.ts.tmpl")
		return
	}
	_, missingRenderError := missingRenderer.RenderProject(definitions.ProjectTemplateData{})
	templateRendererExpectRenderingError(t, missingRenderError, "typescript/project/bad.ts.tmpl")
}

// templateRendererExpectRenderingError fails the test unless err is ErrRenderingTemplate for that path (exit 1).
func templateRendererExpectRenderingError(t *testing.T, err error, templatePath string) {
	t.Helper()

	var renderingError *builderrors.ErrRenderingTemplate
	if !errors.As(err, &renderingError) {
		t.Fatalf("expected ErrRenderingTemplate, got %v", err)
	}
	if renderingError.TemplatePath != templatePath {
		t.Errorf("expected template path %q, got %q", templatePath, renderingError.TemplatePath)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInternalError, sharederrors.ExitCodeFor(err))
	}
}

// T09 (R10, E31, E33): runtime files are copied byte for byte to src/runtime/<same path>, except names
// ending in .test.ts; look-alikes such as foo.test.ts.bak and x.test.mts are copied.
func TestCopyRuntimeFilesSkipsTestFiles(t *testing.T) {
	runtimeFiles := fstest.MapFS{
		"typescript/runtime/retry.ts":              {Data: []byte("export const retry = 1;\n")},
		"typescript/runtime/retry.test.ts":         {Data: []byte("test\n")},
		"typescript/runtime/.test.ts":              {Data: []byte("test\n")},
		"typescript/runtime/sim/run_simulation.ts": {Data: []byte("export const simulate = 2;\n")},
		"typescript/runtime/sim/sim.test.ts":       {Data: []byte("test\n")},
		"typescript/runtime/foo.test.ts.bak":       {Data: []byte("backup\n")},
		"typescript/runtime/x.test.mts":            {Data: []byte("module test\n")},
	}

	copiedFiles, err := compiletarget.CopyRuntimeFiles(runtimeFiles, "typescript/runtime")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	expectedPaths := []string{"src/runtime/foo.test.ts.bak", "src/runtime/retry.ts", "src/runtime/sim/run_simulation.ts", "src/runtime/x.test.mts"}
	if !reflect.DeepEqual(templateRendererPaths(copiedFiles), expectedPaths) {
		t.Errorf("expected %v, got %v", expectedPaths, templateRendererPaths(copiedFiles))
	}
	simulationFile := templateRendererFileByPath(t, copiedFiles, "src/runtime/sim/run_simulation.ts")
	if string(simulationFile.Content) != "export const simulate = 2;\n" || simulationFile.LLMOwned {
		t.Errorf("expected a byte-for-byte, not LLM-owned copy, got %+v", simulationFile)
	}
}

// templateRendererBrokenFS is a file system whose every Open fails, so walking it fails.
type templateRendererBrokenFS struct{}

// Open always fails with a permission error.
func (templateRendererBrokenFS) Open(name string) (fs.File, error) {
	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
}

// T58 (R07, R11, E32): a failing walk of the template folders is ErrRenderingTemplate (exit 1), never a raw error.
func TestNewTypeScriptTargetTurnsWalkErrorsIntoRenderingErrors(t *testing.T) {
	_, err := typescript.NewTarget(templateRendererBrokenFS{}, fstest.MapFS{}, typeScriptTargetFixedHash)

	var renderingError *builderrors.ErrRenderingTemplate
	if !errors.As(err, &renderingError) {
		t.Fatalf("expected ErrRenderingTemplate, got %v", err)
	}
	if !errors.Is(err, fs.ErrPermission) {
		t.Error("expected the walk error to be kept as the cause")
	}
	if assets.TypeScriptProjectTemplateDirectory != "typescript/project" || assets.TypeScriptNodeTemplateDirectory != "typescript/nodes" {
		t.Errorf("unexpected template folders %q and %q", assets.TypeScriptProjectTemplateDirectory, assets.TypeScriptNodeTemplateDirectory)
	}
}
