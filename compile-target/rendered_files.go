package compiletarget

import (
	"errors"
	"sort"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/types"
)

// GuardOneSourcePerOutputPath returns ErrRenderingTemplate naming the second source of any output path.
func GuardOneSourcePerOutputPath(renderedFiles []types.RenderedFile) error {
	firstSourceByPath := map[string]string{}
	for _, file := range renderedFiles {
		firstSource, alreadyWritten := firstSourceByPath[file.Path]
		if alreadyWritten {
			return builderrors.NewErrRenderingTemplate(file.Source, errors.New("output "+file.Path+" also comes from "+firstSource))
		}
		firstSourceByPath[file.Path] = file.Source
	}
	return nil
}

// FindKeptFiles returns the LLM-owned outputs that already exist in the store. When the store cannot say,
// the compile stops: an existing stub is never assumed absent.
func FindKeptFiles(renderedFiles []types.RenderedFile, out types.FileStore) (map[string]bool, error) {
	keptPaths := map[string]bool{}
	for _, file := range renderedFiles {
		if !file.LLMOwned {
			continue
		}
		exists, err := out.FileExists(file.Path)
		if err != nil {
			return nil, builderrors.NewErrWritingCompiledProject(file.Path, err)
		}
		if exists {
			keptPaths[file.Path] = true
		}
	}
	return keptPaths, nil
}

// WriteRenderedFiles writes every output that is not kept, in byte order of path, each one atomically.
func WriteRenderedFiles(renderedFiles []types.RenderedFile, keptPaths map[string]bool, out types.FileStore) error {
	sortedFiles := append([]types.RenderedFile{}, renderedFiles...)
	sort.Slice(sortedFiles, func(left int, right int) bool { return sortedFiles[left].Path < sortedFiles[right].Path })
	for _, file := range sortedFiles {
		if keptPaths[file.Path] {
			continue
		}
		if err := out.WriteFile(file.Path, file.Content); err != nil {
			return builderrors.NewErrWritingCompiledProject(file.Path, err)
		}
	}
	return nil
}

// BuildCompileResult lists every output and counts templated and LLM-owned files for one target.
func BuildCompileResult(targetName string, spec *designmodels.WorkflowSpec, specHash string, renderedFiles []types.RenderedFile, keptPaths map[string]bool, outDirectory string) buildmodels.CompileResult {
	result := buildmodels.CompileResult{
		Target:        targetName,
		OutDirectory:  outDirectory,
		Files:         []string{},
		LLMOwnedFiles: []string{},
		KeptFiles:     []string{},
		SpecHash:      specHash,
		SpecID:        spec.ID,
		NodeCount:     len(spec.Nodes),
	}
	for _, file := range renderedFiles {
		result.Files = append(result.Files, file.Path)
		if !file.LLMOwned {
			result.TemplatedFiles++
			continue
		}
		result.LLMFiles++
		result.LLMOwnedFiles = append(result.LLMOwnedFiles, file.Path)
		if keptPaths[file.Path] {
			result.KeptFiles = append(result.KeptFiles, file.Path)
		}
	}
	sort.Strings(result.Files)
	sort.Strings(result.LLMOwnedFiles)
	sort.Strings(result.KeptFiles)
	return result
}
