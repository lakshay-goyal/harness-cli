package designrepositories

import (
	"errors"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
)

// emptySpecReason is the decode reason for a file that is empty or holds only comments.
const emptySpecReason = "the file is empty"

// ErrNoSpecToSave is returned when SaveSpec is given a nil spec; nothing is written.
var ErrNoSpecToSave = errors.New("there is no workflow spec to save")

// SpecRepository saves and loads workflow spec files (spec.yaml) as YAML.
type SpecRepository interface {
	// SaveSpec writes the spec at path with one atomic write.
	SaveSpec(path string, spec *designmodels.WorkflowSpec) error
	// FindSpec reads the spec at path. It returns an fs.ErrNotExist error when there is no file,
	// and a *SpecDecodeError when the file is not a valid spec document.
	FindSpec(path string) (*designmodels.WorkflowSpec, error)
	// SpecExists reports whether a file is saved at path.
	SpecExists(path string) (bool, error)
	// StorageLocation says where path is kept (used in error messages).
	StorageLocation(path string) string
}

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
	fileStore storage.FileStore
}

// NewSpecRepository creates a SpecRepository on top of any FileStore.
func NewSpecRepository(fileStore storage.FileStore) SpecRepository {
	return &specRepository{fileStore: fileStore}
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
	return repository.fileStore.WriteFile(path, data)
}

// FindSpec reads the spec file strictly: unknown fields, duplicate keys and extra documents fail.
func (repository *specRepository) FindSpec(path string) (*designmodels.WorkflowSpec, error) {
	data, err := repository.fileStore.ReadFile(path)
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
	return repository.fileStore.FileExists(path)
}

// StorageLocation returns the full location of path, for messages.
func (repository *specRepository) StorageLocation(path string) string {
	return repository.fileStore.RootDirectory() + "/" + path
}
