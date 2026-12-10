package deployrepositories

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/storage"
)

// Where the version store keeps its files (spec §4.1). Store paths are relative to the forge folder;
// forge.lock and prompts/ are read from the project root.
const (
	versionsDirectory       = "versions"
	versionIndexFileName    = "versions/index.json"
	liveVersionFileName     = "versions/live.json"
	versionMetaFileName     = "meta.json"
	versionDiffFileName     = "diff.json"
	projectLockFileName     = "forge.lock" // in the project root
	projectPromptsDirectory = "prompts"    // in the project root
)

// VersionRepository reads the working files a version is made from and keeps the version store.
// Raw store and decode errors are returned unchanged; fs.ErrNotExist marks a missing file.
type VersionRepository interface {
	// ReadSpecSource reads the working spec from the forge folder.
	ReadSpecSource(specPath string) ([]byte, error)
	// ReadReportSource reads the working verify report from the forge folder.
	ReadReportSource(reportPath string) ([]byte, error)
	// ReadLockSource reads forge.lock from the project root; a missing lock gives nil, false, nil.
	ReadLockSource() (data []byte, found bool, err error)
	// ReadPromptSources reads every file directly in the project's prompts/ folder as "prompts/<name>".
	ReadPromptSources() ([]deploymodels.VersionSourceFile, error)
	// WriteVersionFile writes one file under versions/<version>/.
	WriteVersionFile(version string, relativePath string, data []byte) error
	// ReadVersionFile reads one file under versions/<version>/.
	ReadVersionFile(version string, relativePath string) ([]byte, error)
	// SaveVersionDiff writes versions/<version>/diff.json as two-space indented JSON.
	SaveVersionDiff(version string, diff designmodels.SpecDiff) error
	// VersionMetaExists reports whether versions/<version>/meta.json exists.
	VersionMetaExists(version string) (bool, error)
	// FindVersionMeta reads versions/<version>/meta.json; a missing file gives fs.ErrNotExist.
	FindVersionMeta(version string) (*deploymodels.WorkflowVersionMeta, error)
	// SaveVersionMeta writes versions/<meta.Version>/meta.json.
	SaveVersionMeta(meta *deploymodels.WorkflowVersionMeta) error
	// FindVersionIndex reads versions/index.json; a missing file gives an empty version-1 index.
	FindVersionIndex() (*deploymodels.VersionIndex, error)
	// SaveVersionIndex writes versions/index.json.
	SaveVersionIndex(index *deploymodels.VersionIndex) error
	// FindLivePointer reads versions/live.json; a missing file gives nil, nil.
	FindLivePointer() (*deploymodels.LiveVersionPointer, error)
	// SaveLivePointer rewrites versions/live.json whole (the store writes atomically).
	SaveLivePointer(pointer *deploymodels.LiveVersionPointer) error
	// VersionFilePath is the forge-folder path "versions/<version>/<relativePath>".
	VersionFilePath(version string, relativePath string) string
	// StorageLocation is the forge store root plus "/" plus the path (used in history and messages).
	StorageLocation(relativePath string) string
}

// VersionDecodeError marks a JSON decode failure of index.json, live.json or meta.json.
type VersionDecodeError struct {
	Path string
	Err  error
}

// Error names the file and the decode problem.
func (decodeError *VersionDecodeError) Error() string {
	return fmt.Sprintf("%s is not valid JSON: %v", decodeError.Path, decodeError.Err)
}

// Unwrap returns the decode problem.
func (decodeError *VersionDecodeError) Unwrap() error {
	return decodeError.Err
}

type versionRepository struct {
	forgeFileStore   storage.FileStore
	projectFileStore storage.FileStore
}

// NewVersionRepository keeps versions in the FORGE_DIR store and reads forge.lock and prompts/ from the project store.
func NewVersionRepository(forgeFileStore storage.FileStore, projectFileStore storage.FileStore) VersionRepository {
	return &versionRepository{forgeFileStore: forgeFileStore, projectFileStore: projectFileStore}
}

// ReadSpecSource reads the working spec from the forge folder.
func (repository *versionRepository) ReadSpecSource(specPath string) ([]byte, error) {
	return repository.forgeFileStore.ReadFile(specPath)
}

// ReadReportSource reads the working verify report from the forge folder.
func (repository *versionRepository) ReadReportSource(reportPath string) ([]byte, error) {
	return repository.forgeFileStore.ReadFile(reportPath)
}

// ReadLockSource reads forge.lock from the project root. A missing lock is not an error.
func (repository *versionRepository) ReadLockSource() ([]byte, bool, error) {
	data, err := repository.projectFileStore.ReadFile(projectLockFileName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// ReadPromptSources reads every file directly in the project's prompts/ folder, sorted by name.
// Sub-folders and *.tmp files are left out by ListFiles; a missing folder gives an empty list.
func (repository *versionRepository) ReadPromptSources() ([]deploymodels.VersionSourceFile, error) {
	promptPaths, err := repository.projectFileStore.ListFiles(projectPromptsDirectory)
	if err != nil {
		return nil, err
	}
	promptFiles := []deploymodels.VersionSourceFile{}
	for _, promptPath := range promptPaths {
		data, err := repository.projectFileStore.ReadFile(promptPath)
		if err != nil {
			return nil, err
		}
		promptFiles = append(promptFiles, deploymodels.VersionSourceFile{Path: promptPath, Data: data})
	}
	return promptFiles, nil
}

// WriteVersionFile writes one file under versions/<version>/.
func (repository *versionRepository) WriteVersionFile(version string, relativePath string, data []byte) error {
	return repository.forgeFileStore.WriteFile(repository.VersionFilePath(version, relativePath), data)
}

// ReadVersionFile reads one file under versions/<version>/.
func (repository *versionRepository) ReadVersionFile(version string, relativePath string) ([]byte, error) {
	return repository.forgeFileStore.ReadFile(repository.VersionFilePath(version, relativePath))
}

// SaveVersionDiff writes versions/<version>/diff.json as two-space indented JSON.
func (repository *versionRepository) SaveVersionDiff(version string, diff designmodels.SpecDiff) error {
	return repository.saveJSON(repository.VersionFilePath(version, versionDiffFileName), diff)
}

// VersionMetaExists reports whether versions/<version>/meta.json exists.
func (repository *versionRepository) VersionMetaExists(version string) (bool, error) {
	return repository.forgeFileStore.FileExists(repository.VersionFilePath(version, versionMetaFileName))
}

// FindVersionMeta reads versions/<version>/meta.json. A missing file gives fs.ErrNotExist.
func (repository *versionRepository) FindVersionMeta(version string) (*deploymodels.WorkflowVersionMeta, error) {
	var meta deploymodels.WorkflowVersionMeta
	if err := repository.loadJSON(repository.VersionFilePath(version, versionMetaFileName), &meta); err != nil {
		return nil, err
	}
	return &meta, nil
}

// SaveVersionMeta writes versions/<meta.Version>/meta.json.
func (repository *versionRepository) SaveVersionMeta(meta *deploymodels.WorkflowVersionMeta) error {
	return repository.saveJSON(repository.VersionFilePath(meta.Version, versionMetaFileName), meta)
}

// FindVersionIndex reads versions/index.json. A missing file means no version was handed out yet.
func (repository *versionRepository) FindVersionIndex() (*deploymodels.VersionIndex, error) {
	var index deploymodels.VersionIndex
	err := repository.loadJSON(versionIndexFileName, &index)
	if errors.Is(err, fs.ErrNotExist) {
		return &deploymodels.VersionIndex{SchemaVersion: deploymodels.CurrentVersionStoreSchemaVersion, Versions: []deploymodels.VersionIndexEntry{}}, nil
	}
	if err != nil {
		return nil, err
	}
	return &index, nil
}

// SaveVersionIndex writes versions/index.json.
func (repository *versionRepository) SaveVersionIndex(index *deploymodels.VersionIndex) error {
	return repository.saveJSON(versionIndexFileName, index)
}

// FindLivePointer reads versions/live.json. A missing file means no version is live.
func (repository *versionRepository) FindLivePointer() (*deploymodels.LiveVersionPointer, error) {
	var pointer deploymodels.LiveVersionPointer
	err := repository.loadJSON(liveVersionFileName, &pointer)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &pointer, nil
}

// SaveLivePointer rewrites versions/live.json whole.
func (repository *versionRepository) SaveLivePointer(pointer *deploymodels.LiveVersionPointer) error {
	return repository.saveJSON(liveVersionFileName, pointer)
}

// VersionFilePath is the forge-folder path "versions/<version>/<relativePath>".
func (repository *versionRepository) VersionFilePath(version string, relativePath string) string {
	return versionsDirectory + "/" + version + "/" + relativePath
}

// StorageLocation is the forge store root plus "/" plus the path.
func (repository *versionRepository) StorageLocation(relativePath string) string {
	return repository.forgeFileStore.RootDirectory() + "/" + relativePath
}

// loadJSON reads one forge-store file and decodes it. A decode failure is a *VersionDecodeError naming the file.
func (repository *versionRepository) loadJSON(relativePath string, target any) error {
	data, err := repository.forgeFileStore.ReadFile(relativePath)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, target); err != nil {
		return &VersionDecodeError{Path: relativePath, Err: err}
	}
	return nil
}

// saveJSON writes a value to the forge store as two-space indented JSON.
func (repository *versionRepository) saveJSON(relativePath string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return repository.forgeFileStore.WriteFile(relativePath, data)
}
