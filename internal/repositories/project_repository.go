// Package repositories loads and saves models. Nothing else.
//
// Rules: no business decisions, no logging, no validation. A repository
// turns a model into bytes (and back) and asks the FileStore to keep them.
package repositories

import (
	"encoding/json"

	"harness_cli/internal/models"
	"harness_cli/internal/storage"
)

// projectStateFileName is where the project state lives inside the forge folder.
const projectStateFileName = "state.json"

// ProjectRepository saves and loads the project state file.
type ProjectRepository interface {
	SaveProjectState(state *models.ProjectState) error
	FindProjectState() (*models.ProjectState, error)
	ProjectStateExists() (bool, error)
	// StorageLocation says where the state is kept (used in error messages).
	StorageLocation() string
}

type projectRepository struct {
	fileStore storage.FileStore
}

// NewProjectRepository creates a ProjectRepository on top of any FileStore.
func NewProjectRepository(fileStore storage.FileStore) ProjectRepository {
	return &projectRepository{fileStore: fileStore}
}

// SaveProjectState writes the state as pretty JSON.
func (repository *projectRepository) SaveProjectState(state *models.ProjectState) error {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(projectStateFileName, data)
}

// FindProjectState reads the state file. It returns an fs.ErrNotExist error
// when there is no file; call ProjectStateExists first to avoid that.
func (repository *projectRepository) FindProjectState() (*models.ProjectState, error) {
	data, err := repository.fileStore.ReadFile(projectStateFileName)
	if err != nil {
		return nil, err
	}

	var state models.ProjectState
	if err := json.Unmarshal(data, &state); err != nil {
		return nil, err
	}
	return &state, nil
}

// ProjectStateExists reports whether a state file was saved before.
func (repository *projectRepository) ProjectStateExists() (bool, error) {
	return repository.fileStore.FileExists(projectStateFileName)
}

// StorageLocation returns the folder the state is saved in.
func (repository *projectRepository) StorageLocation() string {
	return repository.fileStore.RootDirectory()
}
