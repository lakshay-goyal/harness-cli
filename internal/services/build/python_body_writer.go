package build

import (
	"errors"
	"io/fs"
	"log/slog"
	"strings"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// pythonBuilderMarkerPrefix is the first line of every body forge build wrote directly in Python.
const pythonBuilderMarkerPrefix = "# forge:builder "

// pythonNodeBodyFolder and pythonPromptFolder hold LLM-owned files of a Python product.
const (
	pythonNodeBodyFolder = "/nodes/"
	pythonPromptFolder   = "/prompts/"
)

// pythonBodyWriter writes builder output into a Python product's export folder.
type pythonBodyWriter struct {
	projectFileStore types.FileStore
	writeAllowlist   []string
	framework        string
	directory        string
}

// newPythonBodyWriter builds a writer that may write only the paths the builder profile's allowlist matches.
func newPythonBodyWriter(projectFileStore types.FileStore, profileAllowlist []string, framework string) *pythonBodyWriter {
	directory := compiletarget.ExportDirectoryOf(framework)
	return &pythonBodyWriter{projectFileStore: projectFileStore, writeAllowlist: profileAllowlist, framework: framework, directory: directory}
}

// PythonNodeBodyPath is "exports/<framework>/nodes/<id>_body.py".
func PythonNodeBodyPath(framework string, nodeID string) string {
	return compiletarget.ExportDirectoryOf(framework) + pythonNodeBodyFolder + nodeID + "_body.py"
}

// PythonPromptPath is "exports/<framework>/prompts/<id>.md".
func PythonPromptPath(framework string, nodeID string) string {
	return compiletarget.ExportDirectoryOf(framework) + pythonPromptFolder + nodeID + ".md"
}

// PathsFor returns the prompt (llm only) and body paths, checked against the allowlist.
func (writer *pythonBodyWriter) PathsFor(node designmodels.SpecNode) ([]string, error) {
	paths := []string{}
	if NodeKindHasPrompt(node.Kind) {
		paths = append(paths, PythonPromptPath(writer.framework, node.ID))
	}
	paths = append(paths, PythonNodeBodyPath(writer.framework, node.ID))
	for _, path := range paths {
		if !MatchesWriteAllowlist(path, writer.writeAllowlist) {
			return nil, builderrors.NewErrBuildWriteNotAllowed(path)
		}
	}
	return paths, nil
}

// WriteNodeBody writes the prompt when given (llm only) and then the marked Python body. Returns the paths written.
func (writer *pythonBodyWriter) WriteNodeBody(node designmodels.SpecNode, output buildmodels.PythonBodyOutput, specHash string) ([]string, error) {
	if _, err := writer.PathsFor(node); err != nil {
		return nil, err
	}
	writtenPaths := []string{}
	if NodeKindHasPrompt(node.Kind) && strings.TrimSpace(output.PromptMD) != "" {
		if err := writer.writeFile(PythonPromptPath(writer.framework, node.ID), output.PromptMD); err != nil {
			return writtenPaths, err
		}
		writtenPaths = append(writtenPaths, PythonPromptPath(writer.framework, node.ID))
	}
	body := pythonBuilderMarkerLine(node.ID, specHash) + "\n" + output.BodyPy
	if err := writer.writeFile(PythonNodeBodyPath(writer.framework, node.ID), body); err != nil {
		return writtenPaths, err
	}
	writtenPaths = append(writtenPaths, PythonNodeBodyPath(writer.framework, node.ID))
	return writtenPaths, nil
}

// pythonBuilderMarkerLine is the first line of a Python body forge build wrote for this spec hash.
func pythonBuilderMarkerLine(nodeID string, specHash string) string {
	return pythonBuilderMarkerPrefix + "node=" + nodeID + " spec=" + specHash
}

// writeFile writes one file or returns ErrSavingNodeBody.
func (writer *pythonBodyWriter) writeFile(relativePath string, content string) error {
	if err := writer.projectFileStore.WriteFile(relativePath, []byte(content)); err != nil {
		return builderrors.NewErrSavingNodeBody(relativePath, err)
	}
	return nil
}

// CurrentBody returns the body text and whether it carries the builder marker for this spec hash.
func (writer *pythonBodyWriter) CurrentBody(nodeID string, specHash string) (string, bool, error) {
	bodyText, err := writer.readFile(PythonNodeBodyPath(writer.framework, nodeID))
	if err != nil {
		return "", false, err
	}
	firstLine, _, _ := strings.Cut(bodyText, "\n")
	return bodyText, firstLine == pythonBuilderMarkerLine(nodeID, specHash), nil
}

// RemoveMarker takes the builder's first line off a body, so the next build writes the step again. The code stays.
func (writer *pythonBodyWriter) RemoveMarker(nodeID string) error {
	bodyPath := PythonNodeBodyPath(writer.framework, nodeID)
	bodyText, err := writer.readFile(bodyPath)
	if err != nil {
		return err
	}
	firstLine, code, _ := strings.Cut(bodyText, "\n")
	if !strings.HasPrefix(firstLine, pythonBuilderMarkerPrefix) {
		return nil
	}
	return writer.writeFile(bodyPath, code)
}

// RemoveBuilderBody deletes a body the builder wrote and reports whether it did. Any other body stays.
func (writer *pythonBodyWriter) RemoveBuilderBody(nodeID string) (bool, error) {
	bodyPath := PythonNodeBodyPath(writer.framework, nodeID)
	bodyText, err := writer.readFile(bodyPath)
	if err != nil || !strings.HasPrefix(bodyText, pythonBuilderMarkerPrefix) {
		return false, err
	}
	if err := writer.projectFileStore.DeleteFile(bodyPath); err != nil {
		return false, builderrors.NewErrSavingNodeBody(bodyPath, err)
	}
	return true, nil
}

// CurrentPrompt returns prompts/<id>.md, or "" when missing.
func (writer *pythonBodyWriter) CurrentPrompt(nodeID string) (string, error) {
	return writer.readFile(PythonPromptPath(writer.framework, nodeID))
}

// readFile reads one file; a missing file is "", any other failure is ErrLoadingNodeBody.
func (writer *pythonBodyWriter) readFile(relativePath string) (string, error) {
	content, err := writer.projectFileStore.ReadFile(relativePath)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", builderrors.NewErrLoadingNodeBody(relativePath, err)
	}
	return string(content), nil
}

// BuildPythonNodePrompt is the direct Python builder prompt: one Python function, the Python context API, the
// examples, allowed imports, tests, current files and any earlier problem, with the task first and last.
func BuildPythonNodePrompt(framework string, input types.NodePromptInput) string {
	return buildPythonNodePromptWithLogger(framework, input, nil)
}

// BuildPythonNodePromptWithLogger is the direct Python builder prompt with prompt-limit drop logging.
func BuildPythonNodePromptWithLogger(framework string, input types.NodePromptInput, logger *slog.Logger) string {
	return buildPythonNodePromptWithLogger(framework, input, logger)
}
