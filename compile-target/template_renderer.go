package compiletarget

import (
	"bytes"
	"errors"
	"io/fs"
	"path"
	"strings"
	"text/template"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
)

// Template file endings: a .stub.tmpl file is LLM-owned, a .tmpl file is rendered, any other file is copied.
const (
	TemplateFileSuffix     = ".tmpl"
	stubTemplateFileSuffix = ".stub.tmpl"
)

// templateNodeIdentifierMarker is the path segment (or file-name stem) that becomes the node id.
const templateNodeIdentifierMarker = "NODE_ID"

// Template delimiters: <% %> lets prompt stubs and TypeScript use {{ }} freely (S34 D05).
const (
	TemplateLeftDelimiter  = "<%"
	TemplateRightDelimiter = "%>"
)

// TemplateMissingKeyOption makes a template fail on a map key it does not know.
const TemplateMissingKeyOption = "missingkey=error"

// runtimeOutputFolder is where runtime modules are copied in a compiled project.
const runtimeOutputFolder = "src/runtime"

// RuntimeTestFileSuffix marks runtime test files, which are not copied (S34 D06).
const RuntimeTestFileSuffix = ".test.ts"

// RenderedFile is one output file of a compile, still in memory.
type RenderedFile struct {
	Path     string // output path, relative to the output root
	Content  []byte
	LLMOwned bool   // written only when absent (from a .stub.tmpl)
	Source   string // the template or runtime file it came from
}

// TemplateRenderer renders the project and node templates of the TypeScript target.
type TemplateRenderer struct {
	files         fs.FS
	templates     map[string]*template.Template // parsed .tmpl files by path
	templatePaths []string                      // every template file found, in walk (byte) order
}

// NewTemplateRenderer finds every file under the project and node template folders and parses every .tmpl.
func NewTemplateRenderer(files fs.FS) (*TemplateRenderer, error) {
	return NewTemplateRendererForFolders(files, assets.TypeScriptProjectTemplateDirectory, assets.TypeScriptNodeTemplateDirectory)
}

// NewTemplateRendererForFolders builds a renderer over the given template folders, parsing every .tmpl in them.
func NewTemplateRendererForFolders(files fs.FS, templateFolders ...string) (*TemplateRenderer, error) {
	renderer := &TemplateRenderer{files: files, templates: map[string]*template.Template{}, templatePaths: []string{}}
	for _, templateFolder := range templateFolders {
		if err := renderer.DiscoverFolder(templateFolder); err != nil {
			return nil, err
		}
	}
	return renderer, nil
}

// TemplatePaths returns every template file found, in walk (byte) order.
func (renderer *TemplateRenderer) TemplatePaths() []string {
	return append([]string{}, renderer.templatePaths...)
}

// DiscoverFolder walks one template folder, remembers every file and parses every .tmpl.
// A folder that does not exist holds no templates.
func (renderer *TemplateRenderer) DiscoverFolder(templateFolder string) error {
	if _, err := fs.Stat(renderer.files, templateFolder); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return builderrors.NewErrRenderingTemplate(templateFolder, err)
	}
	return fs.WalkDir(renderer.files, templateFolder, func(templatePath string, entry fs.DirEntry, walkError error) error {
		if walkError != nil {
			return builderrors.NewErrRenderingTemplate(templatePath, walkError)
		}
		if entry.IsDir() {
			return nil
		}
		renderer.templatePaths = append(renderer.templatePaths, templatePath)
		if !strings.HasSuffix(templatePath, TemplateFileSuffix) {
			return nil
		}
		return renderer.parseTemplate(templatePath)
	})
}

// parseTemplate parses one .tmpl file with <% %> delimiters.
func (renderer *TemplateRenderer) parseTemplate(templatePath string) error {
	content, err := fs.ReadFile(renderer.files, templatePath)
	if err != nil {
		return builderrors.NewErrRenderingTemplate(templatePath, err)
	}
	parsed, err := template.New(templatePath).Delims(TemplateLeftDelimiter, TemplateRightDelimiter).Option(TemplateMissingKeyOption).Parse(string(content))
	if err != nil {
		return builderrors.NewErrRenderingTemplate(templatePath, err)
	}
	renderer.templates[templatePath] = parsed
	return nil
}

// RenderProject renders every file under the project template folder once.
func (renderer *TemplateRenderer) RenderProject(data definitions.ProjectTemplateData) ([]RenderedFile, error) {
	return renderer.RenderFolder(assets.TypeScriptProjectTemplateDirectory, "", data)
}

// RenderNode renders every file under the folder of one node kind for one node. A kind without a folder renders nothing.
func (renderer *TemplateRenderer) RenderNode(kind string, data definitions.NodeTemplateData) ([]RenderedFile, error) {
	return renderer.RenderFolder(assets.TypeScriptNodeTemplateDirectory+"/"+kind, data.ID, data)
}

// RenderFolder renders every discovered file under one template root with the given data.
func (renderer *TemplateRenderer) RenderFolder(templateRoot string, nodeIdentifier string, data any) ([]RenderedFile, error) {
	renderedFiles := []RenderedFile{}
	for _, templatePath := range renderer.templatePaths {
		if !strings.HasPrefix(templatePath, templateRoot+"/") {
			continue
		}
		content, err := renderer.renderOneFile(templatePath, data)
		if err != nil {
			return nil, err
		}
		outputPath, llmOwned := OutputPathFor(templatePath, templateRoot, nodeIdentifier)
		renderedFiles = append(renderedFiles, RenderedFile{Path: outputPath, Content: content, LLMOwned: llmOwned, Source: templatePath})
	}
	return renderedFiles, nil
}

// renderOneFile executes a .tmpl file, or returns any other file byte for byte.
func (renderer *TemplateRenderer) renderOneFile(templatePath string, data any) ([]byte, error) {
	parsed, isTemplate := renderer.templates[templatePath]
	if !isTemplate {
		content, err := fs.ReadFile(renderer.files, templatePath)
		if err != nil {
			return nil, builderrors.NewErrRenderingTemplate(templatePath, err)
		}
		return content, nil
	}
	var output bytes.Buffer
	if err := parsed.Execute(&output, data); err != nil {
		return nil, builderrors.NewErrRenderingTemplate(templatePath, err)
	}
	return output.Bytes(), nil
}

// CopyRuntimeFiles copies every runtime module to src/runtime/<same relative path>, byte for byte,
// except files whose name ends in .test.ts.
func CopyRuntimeFiles(runtimeFiles fs.FS, runtimeDirectory string) ([]RenderedFile, error) {
	copiedFiles := []RenderedFile{}
	walkError := fs.WalkDir(runtimeFiles, runtimeDirectory, func(runtimePath string, entry fs.DirEntry, err error) error {
		if err != nil {
			return builderrors.NewErrRenderingTemplate(runtimePath, err)
		}
		if entry.IsDir() || strings.HasSuffix(entry.Name(), RuntimeTestFileSuffix) {
			return nil
		}
		content, err := fs.ReadFile(runtimeFiles, runtimePath)
		if err != nil {
			return builderrors.NewErrRenderingTemplate(runtimePath, err)
		}
		relativePath := strings.TrimPrefix(runtimePath, runtimeDirectory+"/")
		copiedFiles = append(copiedFiles, RenderedFile{Path: runtimeOutputFolder + "/" + relativePath, Content: content, Source: runtimePath})
		return nil
	})
	if walkError != nil {
		return nil, walkError
	}
	return copiedFiles, nil
}

// OutputPathFor turns a template path into its output path: it strips the template root, puts the node id in
// place of every NODE_ID segment or file-name stem, and strips a final .stub.tmpl (LLM-owned) or .tmpl.
func OutputPathFor(templatePath string, templateRoot string, nodeIdentifier string) (string, bool) {
	relativePath := strings.TrimPrefix(templatePath, templateRoot+"/")
	llmOwned := strings.HasSuffix(relativePath, stubTemplateFileSuffix)
	if llmOwned {
		relativePath = strings.TrimSuffix(relativePath, stubTemplateFileSuffix)
	} else {
		relativePath = strings.TrimSuffix(relativePath, TemplateFileSuffix)
	}
	if nodeIdentifier == "" {
		return relativePath, llmOwned
	}
	segments := strings.Split(relativePath, "/")
	for index, segment := range segments {
		segments[index] = replaceNodeIdentifierMarker(segment, nodeIdentifier)
	}
	return path.Join(segments...), llmOwned
}

// replaceNodeIdentifierMarker returns the segment with the node id in place of a NODE_ID segment or stem.
func replaceNodeIdentifierMarker(segment string, nodeIdentifier string) string {
	stem, extensions, hasExtension := strings.Cut(segment, ".")
	if stem != templateNodeIdentifierMarker {
		return segment
	}
	if !hasExtension {
		return nodeIdentifier
	}
	return nodeIdentifier + "." + extensions
}
