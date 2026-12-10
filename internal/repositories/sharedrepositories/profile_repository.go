package sharedrepositories

import (
	"io/fs"
	"path"
	"sort"
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

const (
	embeddedProfileDirectory = "profiles" // inside assets.ProfileFiles
	profileOverrideDirectory = "profiles" // inside the forge FileStore (.forge/profiles/)
	toolCatalogFileName      = "tools.yaml"
)

// profileFileExtension ends the file name of every profile.
const profileFileExtension = ".yaml"

// overrideSourcePrefix is how messages name the override folder: the forge folder is always called .forge there.
const overrideSourcePrefix = ".forge/"

// ProfileRepository loads agent profiles, their system prompts and the tool catalog.
type ProfileRepository interface {
	// FindProfile returns the override in .forge/profiles/ if there is one, else the embedded profile.
	// When neither exists the error matches fs.ErrNotExist.
	FindProfile(name string) (*sharedmodels.AgentProfile, error)
	// ListProfiles returns the seven profiles in name order, each loaded like FindProfile.
	ListProfiles() ([]sharedmodels.AgentProfile, error)
	// ListOverrideFileNames returns the *.yaml file names directly inside .forge/profiles/, sorted.
	ListOverrideFileNames() ([]string, error)
	// FindSystemPrompt returns a profile's prompt text: an override profile's prompt is read from
	// .forge/profiles/ first, then from the embedded files; an embedded profile's only from the embedded files.
	FindSystemPrompt(profile sharedmodels.AgentProfile) (string, error)
	// FindToolCatalog returns the embedded tool catalog (profiles/tools.yaml).
	FindToolCatalog() (*sharedmodels.ToolCatalog, error)
}

// ProfileDecodeError means a profile or catalog file exists but is not valid YAML for its model.
type ProfileDecodeError struct {
	Source string
	Cause  error
}

// Error names the file and the decode problem.
func (e *ProfileDecodeError) Error() string {
	return e.Source + ": " + e.Cause.Error()
}

// Unwrap returns the decode problem.
func (e *ProfileDecodeError) Unwrap() error { return e.Cause }

// ProfileSourceText says where a profile with this name and source lives, for messages:
// ".forge/profiles/<name>.yaml" for an override, "profiles/<name>.yaml" for an embedded profile.
func ProfileSourceText(source string, name string) string {
	fileName := name + profileFileExtension
	if source == sharedmodels.ProfileSourceOverride {
		return overrideSourcePrefix + path.Join(profileOverrideDirectory, fileName)
	}
	return path.Join(embeddedProfileDirectory, fileName)
}

type profileRepository struct {
	forgeFileStore storage.FileStore
	embeddedFiles  fs.FS
}

// NewProfileRepository reads overrides through forgeFileStore and defaults from embeddedFiles (assets.ProfileFiles).
func NewProfileRepository(forgeFileStore storage.FileStore, embeddedFiles fs.FS) ProfileRepository {
	return &profileRepository{forgeFileStore: forgeFileStore, embeddedFiles: embeddedFiles}
}

// FindProfile returns the override profile if its file exists, else the embedded profile.
func (repository *profileRepository) FindProfile(name string) (*sharedmodels.AgentProfile, error) {
	overridePath := path.Join(profileOverrideDirectory, name+profileFileExtension)
	overrideExists, err := repository.forgeFileStore.FileExists(overridePath)
	if err != nil {
		return nil, err
	}
	if overrideExists {
		data, err := repository.forgeFileStore.ReadFile(overridePath)
		if err != nil {
			return nil, err
		}
		return decodeProfile(data, name, sharedmodels.ProfileSourceOverride)
	}

	data, err := fs.ReadFile(repository.embeddedFiles, path.Join(embeddedProfileDirectory, name+profileFileExtension))
	if err != nil {
		return nil, err
	}
	return decodeProfile(data, name, sharedmodels.ProfileSourceEmbedded)
}

// decodeProfile turns the YAML text of one profile file into a profile marked with its source.
func decodeProfile(data []byte, name string, source string) (*sharedmodels.AgentProfile, error) {
	var profile sharedmodels.AgentProfile
	if err := DecodeYAMLStrict(data, &profile); err != nil {
		return nil, &ProfileDecodeError{Source: ProfileSourceText(source, name), Cause: err}
	}
	profile.Source = source
	return &profile, nil
}

// ListProfiles loads the seven profiles in name order.
func (repository *profileRepository) ListProfiles() ([]sharedmodels.AgentProfile, error) {
	profiles := []sharedmodels.AgentProfile{}
	for _, name := range sharedmodels.AgentProfileNames() {
		profile, err := repository.FindProfile(name)
		if err != nil {
			return nil, err
		}
		profiles = append(profiles, *profile)
	}
	return profiles, nil
}

// ListOverrideFileNames returns the bare *.yaml names in .forge/profiles/, sorted. A missing folder gives none.
func (repository *profileRepository) ListOverrideFileNames() ([]string, error) {
	filePaths, err := repository.forgeFileStore.ListFiles(profileOverrideDirectory)
	if err != nil {
		return nil, err
	}

	fileNames := []string{}
	for _, filePath := range filePaths {
		fileName := path.Base(filePath)
		if strings.HasSuffix(fileName, profileFileExtension) {
			fileNames = append(fileNames, fileName)
		}
	}
	sort.Strings(fileNames)
	return fileNames, nil
}

// FindSystemPrompt reads the prompt file of a profile (see the interface for the order).
func (repository *profileRepository) FindSystemPrompt(profile sharedmodels.AgentProfile) (string, error) {
	if profile.Source == sharedmodels.ProfileSourceOverride {
		overridePath := path.Join(profileOverrideDirectory, profile.SystemPromptFile)
		overrideExists, err := repository.forgeFileStore.FileExists(overridePath)
		if err != nil {
			return "", err
		}
		if overrideExists {
			data, err := repository.forgeFileStore.ReadFile(overridePath)
			return string(data), err
		}
	}

	data, err := fs.ReadFile(repository.embeddedFiles, path.Join(embeddedProfileDirectory, profile.SystemPromptFile))
	if err != nil {
		return "", err
	}
	return string(data), nil
}

// FindToolCatalog reads and decodes the embedded tool catalog.
func (repository *profileRepository) FindToolCatalog() (*sharedmodels.ToolCatalog, error) {
	catalogPath := path.Join(embeddedProfileDirectory, toolCatalogFileName)
	data, err := fs.ReadFile(repository.embeddedFiles, catalogPath)
	if err != nil {
		return nil, err
	}

	var catalog sharedmodels.ToolCatalog
	if err := DecodeYAMLStrict(data, &catalog); err != nil {
		return nil, &ProfileDecodeError{Source: catalogPath, Cause: err}
	}
	return &catalog, nil
}
