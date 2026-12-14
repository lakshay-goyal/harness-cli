package agentrepositories

import (
	"path"
	"strings"

	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// Where offloaded tool results live, relative to the forge folder (.forge).
const (
	// offloadedResultsFolderName holds one text file per offloaded tool result.
	offloadedResultsFolderName = "context"
	// offloadedResultsGitignoreLine keeps offloaded results out of git: they are copies of tool output.
	offloadedResultsGitignoreLine = "context/"
	// offloadedResultExtension is the extension of an offloaded result file.
	offloadedResultExtension = ".txt"
)

// contextRepository stores offloaded results through a FileStore rooted at the forge folder.
type contextRepository struct {
	fileStore types.FileStore
}

// NewContextRepository builds a ContextRepository on the forge folder's FileStore.
func NewContextRepository(fileStore types.FileStore) types.ContextRepository {
	return &contextRepository{fileStore: fileStore}
}

// SaveToolResult adds the .gitignore line first, so a result is never on disk without it.
func (repository *contextRepository) SaveToolResult(fileName string, content string) (string, error) {
	if err := sharedrepositories.AddForgeGitignoreLine(repository.fileStore, offloadedResultsGitignoreLine); err != nil {
		return "", err
	}
	relativePath := repository.ToolResultPath(fileName)
	if err := repository.fileStore.WriteFile(relativePath, []byte(content)); err != nil {
		return "", err
	}
	return relativePath, nil
}

// ToolResultPath is context/<fileName>.txt.
func (repository *contextRepository) ToolResultPath(fileName string) string {
	return path.Join(offloadedResultsFolderName, fileName+offloadedResultExtension)
}

// ListToolResults lists the .txt files of the context folder, sorted by name.
func (repository *contextRepository) ListToolResults() ([]string, error) {
	files, err := repository.fileStore.ListFiles(offloadedResultsFolderName)
	if err != nil {
		return nil, err
	}
	results := []string{}
	for _, file := range files {
		if strings.HasSuffix(file, offloadedResultExtension) {
			results = append(results, file)
		}
	}
	return results, nil
}

// DeleteToolResult removes one file of the context folder.
func (repository *contextRepository) DeleteToolResult(relativePath string) error {
	return repository.fileStore.DeleteFile(relativePath)
}
