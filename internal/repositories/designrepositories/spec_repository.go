package designrepositories

import (
	"errors"
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// emptySpecReason is the decode reason for a file that is empty or holds only comments.
const emptySpecReason = "the file is empty"

// ErrNoSpecToSave is returned when SaveSpec is given a nil spec; nothing is written.
var ErrNoSpecToSave = errors.New("there is no workflow spec to save")

// SpecDecodeError says a spec file is not a valid spec document.
type SpecDecodeError struct {
	Path string
	Err  error
}

// Error returns "<path>: <reason>".
func (decodeError *SpecDecodeError) Error() string {
	return decodeError.Path + ": " + specDecodeReason(decodeError.Path, decodeError.Err)
}

// Unwrap returns the codec error, so callers can still match it with errors.Is.
func (decodeError *SpecDecodeError) Unwrap() error {
	return decodeError.Err
}

// specDecodeReason turns a codec error into a short reason a person can act on.
func specDecodeReason(path string, err error) string {
	if errors.Is(err, sharedrepositories.ErrEmptyYAMLDocument) {
		return emptySpecReason
	}
	if errors.Is(err, sharedrepositories.ErrMultipleYAMLDocuments) {
		return path + " must hold exactly one YAML document"
	}
	return err.Error()
}

type specRepository struct {
	fileStore types.FileStore
	runID     string
}

// NewSpecRepository creates a SpecRepository on top of any FileStore. The optional run id names the work
// folder of variant specs (runs/<run-id>/work); without one, runs/current/work is used.
func NewSpecRepository(fileStore types.FileStore, runID ...string) types.SpecRepository {
	normalized := sharedrepositories.NormalizeRunID("")
	if len(runID) > 0 {
		normalized = sharedrepositories.NormalizeRunID(runID[0])
	}
	return &specRepository{fileStore: fileStore, runID: normalized}
}

// isWorkPath reports whether path is a design work file that lives under runs/<run-id>/work/.
func isWorkPath(path string) bool {
	return strings.HasPrefix(path, "variants/")
}

// storagePath turns a logical work path into its new path under runs/<run-id>/work/.
func (repository *specRepository) storagePath(path string) string {
	if !isWorkPath(path) {
		return path
	}
	return sharedrepositories.RunWorkPath(repository.runID, path)
}

// SaveSpec writes the spec as 2-space-indented YAML in the field order of the model.
func (repository *specRepository) SaveSpec(path string, spec *designmodels.WorkflowSpec) error {
	if spec == nil {
		return ErrNoSpecToSave
	}
	data, err := sharedrepositories.EncodeYAML(spec)
	if err != nil {
		return err
	}
	if isWorkPath(path) {
		if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
			return err
		}
	}
	return repository.fileStore.WriteFile(repository.storagePath(path), data)
}

// FindSpec reads the spec file strictly: unknown fields, duplicate keys and extra documents fail.
func (repository *specRepository) FindSpec(path string) (*designmodels.WorkflowSpec, error) {
	var data []byte
	var err error
	if isWorkPath(path) {
		data, _, err = sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID, path, path)
	} else {
		data, err = repository.fileStore.ReadFile(path)
	}
	if err != nil {
		return nil, err
	}

	var spec designmodels.WorkflowSpec
	if err := sharedrepositories.DecodeYAMLStrict(data, &spec); err != nil {
		return nil, &SpecDecodeError{Path: path, Err: err}
	}
	return &spec, nil
}

// SpecExists reports whether a spec file is saved at path.
func (repository *specRepository) SpecExists(path string) (bool, error) {
	if isWorkPath(path) {
		return sharedrepositories.RunWorkFileExists(repository.fileStore, repository.runID, path, path)
	}
	return repository.fileStore.FileExists(path)
}

// StorageLocation returns the full location of path, for messages.
func (repository *specRepository) StorageLocation(path string) string {
	return repository.fileStore.RootDirectory() + "/" + path
}

// ListSpecFiles lists the spec files directly inside relativeDirectory as root-relative paths.
func (repository *specRepository) ListSpecFiles(relativeDirectory string) ([]string, error) {
	return repository.fileStore.ListFiles(relativeDirectory)
}
