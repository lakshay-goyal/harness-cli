package sharedrepositories

import (
	"encoding/json"
	"errors"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// File names inside the forge folder.
const (
	// CredentialsFileName is where `forge login` saves the user's OpenRouter API key (mode 0600).
	CredentialsFileName = "credentials.json"
)

// errUnsupportedCredentialsVersion is returned for a credentials file written by a newer Forge.
var errUnsupportedCredentialsVersion = errors.New("credentials.json has a schema_version this Forge does not know")

type credentialsRepository struct {
	fileStore types.SecretFileStore
}

// NewCredentialsRepository creates a CredentialsRepository on top of a store that can write secret files.
func NewCredentialsRepository(fileStore types.SecretFileStore) types.CredentialsRepository {
	return &credentialsRepository{fileStore: fileStore}
}

// SaveCredentials writes the .gitignore line first, so the key is never on disk without it.
func (repository *credentialsRepository) SaveCredentials(credentials sharedmodels.Credentials) error {
	if err := repository.ignoreCredentialsInGit(); err != nil {
		return err
	}
	data, err := json.MarshalIndent(credentials, "", "  ")
	if err != nil {
		return err
	}
	return repository.fileStore.WriteSecretFile(CredentialsFileName, append(data, '\n'))
}

// FindCredentials reads and decodes the credentials file.
func (repository *credentialsRepository) FindCredentials() (sharedmodels.Credentials, error) {
	data, err := repository.fileStore.ReadFile(CredentialsFileName)
	if err != nil {
		return sharedmodels.Credentials{}, err
	}
	var credentials sharedmodels.Credentials
	if err := json.Unmarshal(data, &credentials); err != nil {
		return sharedmodels.Credentials{}, err
	}
	if credentials.SchemaVersion != sharedmodels.CredentialsSchemaVersion {
		return sharedmodels.Credentials{}, errUnsupportedCredentialsVersion
	}
	return credentials, nil
}

// StorageLocation returns the folder the credentials are saved in.
func (repository *credentialsRepository) StorageLocation() string {
	return repository.fileStore.RootDirectory()
}

// ignoreCredentialsInGit adds "credentials.json" to the forge folder's .gitignore when the line is not there yet.
// Other lines the user wrote are kept.
func (repository *credentialsRepository) ignoreCredentialsInGit() error {
	return AddForgeGitignoreLine(repository.fileStore, CredentialsFileName)
}
