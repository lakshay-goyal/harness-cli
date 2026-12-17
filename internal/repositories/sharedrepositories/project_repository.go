package sharedrepositories

import (
	"encoding/json"
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// ProjectStateFileName is where the project state lives inside the forge folder.
const ProjectStateFileName = "state.json"

type projectRepository struct {
	fileStore types.FileStore
}

// NewProjectRepository creates a ProjectRepository on top of any FileStore.
func NewProjectRepository(fileStore types.FileStore) types.ProjectRepository {
	return &projectRepository{fileStore: fileStore}
}

// SaveProjectState writes the state as pretty JSON.
func (repository *projectRepository) SaveProjectState(state *sharedmodels.ProjectState) error {
	data, err := EncodeProjectState(state)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(ProjectStateFileName, data)
}

// FindProjectState reads the state file and upgrades an older version in memory (the
// file itself is never rewritten here). It returns an fs.ErrNotExist error when there is
// no file; call ProjectStateExists first to avoid that. Bytes that are not a valid state
// give ErrProjectStateCorrupt, and a newer version gives ErrUnsupportedProjectStateVersion.
func (repository *projectRepository) FindProjectState() (*sharedmodels.ProjectState, error) {
	data, err := repository.fileStore.ReadFile(ProjectStateFileName)
	if err != nil {
		return nil, err
	}
	return DecodeProjectState(data)
}

// EncodeProjectState returns the state as the pretty JSON of a state file.
func EncodeProjectState(state *sharedmodels.ProjectState) ([]byte, error) {
	return json.MarshalIndent(state, "", "  ")
}

// DecodeProjectState turns the bytes of a state file into the state of the current version.
func DecodeProjectState(data []byte) (*sharedmodels.ProjectState, error) {
	currentVersionData, err := UpgradeProjectState(data)
	if err != nil {
		return nil, err
	}

	var state sharedmodels.ProjectState
	if err := json.Unmarshal(currentVersionData, &state); err != nil {
		return nil, sharederrors.NewErrProjectStateCorrupt(fmt.Sprintf("a field has the wrong type: %v", err))
	}
	return &state, nil
}

// ProjectStateExists reports whether a state file was saved before.
func (repository *projectRepository) ProjectStateExists() (bool, error) {
	return repository.fileStore.FileExists(ProjectStateFileName)
}

// StorageLocation returns the folder the state is saved in.
func (repository *projectRepository) StorageLocation() string {
	return repository.fileStore.RootDirectory()
}
