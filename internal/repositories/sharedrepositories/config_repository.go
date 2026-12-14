package sharedrepositories

import (
	"encoding/json"
	"errors"
	"io/fs"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// ConfigFileName is where the project's central configuration lives inside the forge folder.
const ConfigFileName = "config.json"

// errUnsupportedConfigVersion is returned for a config file written by a newer Forge.
var errUnsupportedConfigVersion = errors.New("config.json has a schema_version this Forge does not know")

type projectConfigRepository struct {
	fileStore types.FileStore
}

// NewProjectConfigRepository creates a ProjectConfigRepository on top of any FileStore.
func NewProjectConfigRepository(fileStore types.FileStore) types.ProjectConfigRepository {
	return &projectConfigRepository{fileStore: fileStore}
}

// SaveProjectConfig writes the config as pretty JSON with a trailing newline.
func (repository *projectConfigRepository) SaveProjectConfig(config *sharedmodels.ProjectConfig) error {
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(ConfigFileName, append(data, '\n'))
}

// FindProjectConfig reads and decodes config.json. A missing file returns an error matching fs.ErrNotExist.
func (repository *projectConfigRepository) FindProjectConfig() (*sharedmodels.ProjectConfig, error) {
	data, err := repository.fileStore.ReadFile(ConfigFileName)
	if err != nil {
		return nil, err
	}
	var config sharedmodels.ProjectConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, err
	}
	if config.SchemaVersion > sharedmodels.CurrentProjectConfigSchemaVersion {
		return nil, errUnsupportedConfigVersion
	}
	if config.SchemaVersion == 0 {
		config.SchemaVersion = sharedmodels.CurrentProjectConfigSchemaVersion
	}
	return &config, nil
}

// ProjectConfigExists reports whether config.json has been written.
func (repository *projectConfigRepository) ProjectConfigExists() (bool, error) {
	return repository.fileStore.FileExists(ConfigFileName)
}

// StorageLocation returns the folder the config is saved in.
func (repository *projectConfigRepository) StorageLocation() string {
	return repository.fileStore.RootDirectory()
}

// IsMissingConfig says whether the error means no config.json exists yet.
func IsMissingConfig(err error) bool {
	return errors.Is(err, fs.ErrNotExist)
}
