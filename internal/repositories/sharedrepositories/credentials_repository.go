package sharedrepositories

import (
	"encoding/json"
	"errors"
	"io/fs"
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

// File names inside the forge folder.
const (
	// CredentialsFileName is where `forge login` saves the user's OpenRouter API key (mode 0600).
	CredentialsFileName = "credentials.json"
	// forgeGitignoreFileName keeps the credentials file out of git, whatever the project's own .gitignore says.
	forgeGitignoreFileName = ".gitignore"
)

// errUnsupportedCredentialsVersion is returned for a credentials file written by a newer Forge.
var errUnsupportedCredentialsVersion = errors.New("credentials.json has a schema_version this Forge does not know")

// CredentialsRepository saves and loads .forge/credentials.json.
type CredentialsRepository interface {
	// SaveCredentials makes sure git ignores the file, then writes it so only the owner can read it.
	SaveCredentials(credentials sharedmodels.Credentials) error
	// FindCredentials reads the file. It returns an fs.ErrNotExist error when nothing was saved.
	FindCredentials() (sharedmodels.Credentials, error)
	// StorageLocation says where the file is kept (used in messages).
	StorageLocation() string
}

type credentialsRepository struct {
	fileStore storage.SecretFileStore
}

// NewCredentialsRepository creates a CredentialsRepository on top of a store that can write secret files.
func NewCredentialsRepository(fileStore storage.SecretFileStore) CredentialsRepository {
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
	existing, err := repository.fileStore.ReadFile(forgeGitignoreFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return repository.fileStore.WriteFile(forgeGitignoreFileName, []byte(CredentialsFileName+"\n"))
	}
	if err != nil {
		return err
	}
	if gitignoreHasLine(string(existing), CredentialsFileName) {
		return nil
	}
	updated := string(existing)
	if updated != "" && !strings.HasSuffix(updated, "\n") {
		updated += "\n"
	}
	return repository.fileStore.WriteFile(forgeGitignoreFileName, []byte(updated+CredentialsFileName+"\n"))
}

// gitignoreHasLine reports whether one line of the .gitignore text is exactly wantedLine (spaces around it ignored).
func gitignoreHasLine(text string, wantedLine string) bool {
	for _, line := range strings.Split(text, "\n") {
		if strings.TrimSpace(line) == wantedLine {
			return true
		}
	}
	return false
}
