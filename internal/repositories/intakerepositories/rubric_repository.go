package intakerepositories

import (
	"io/fs"
	"path"
	"strings"

	"harness_cli/internal/types"
)

type rubricRepository struct {
	projectFileStore types.FileStore
}

// NewRubricRepository creates the repository on the project folder store (the project root).
func NewRubricRepository(projectFileStore types.FileStore) types.RubricRepository {
	return &rubricRepository{projectFileStore: projectFileStore}
}

// SaveDefaultRubric creates a rubric file when it does not exist yet. An existing rubric is kept unchanged.
func (repository *rubricRepository) SaveDefaultRubric(relativePath string, criterionText string) error {
	cleanPath := path.Clean(relativePath)
	if relativePath == "" || cleanPath != relativePath || strings.HasPrefix(cleanPath, "../") || cleanPath == ".." || strings.HasPrefix(cleanPath, "/") {
		return &fs.PathError{Op: "save rubric", Path: relativePath, Err: fs.ErrInvalid}
	}
	exists, err := repository.projectFileStore.FileExists(cleanPath)
	if err != nil {
		return err
	}
	if exists {
		return nil
	}
	content := "# Rubric\n\nCriterion: " + strings.TrimSpace(criterionText) + "\n\n" +
		"Check each output against this criterion. Replace this note with the questions or examples the check should use.\n"
	return repository.projectFileStore.WriteFile(cleanPath, []byte(content))
}
