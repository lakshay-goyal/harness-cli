package types

import (
	"harness_cli/internal/models/designmodels"
)

// DataHandlingRepository loads and saves the data-handling record of the picked variant.
//
// A missing file gives an error that matches fs.ErrNotExist. A file that exists but cannot be used is
// *apperrors.ErrDataHandlingFileCorrupt.
type DataHandlingRepository interface {
	// SaveDataHandling writes data_handling.json with one atomic write.
	SaveDataHandling(record *designmodels.DataHandlingRecord) error
	// FindDataHandling reads data_handling.json strictly.
	FindDataHandling() (*designmodels.DataHandlingRecord, error)
	// DeleteDataHandling removes data_handling.json; a missing file is not an error.
	DeleteDataHandling() error
}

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
	// ListSpecFiles lists the spec files directly inside relativeDirectory as root-relative paths.
	ListSpecFiles(relativeDirectory string) ([]string, error)
}

// TraceabilityRepository saves the traceability matrix and finds it again.
type TraceabilityRepository interface {
	SaveMatrix(matrix *designmodels.TraceabilityMatrix) error
	FindMatrix() (*designmodels.TraceabilityMatrix, error) // fs.ErrNotExist | ErrTraceabilityFileCorrupt | ErrUnsupportedTraceabilityVersion
}

// VariantRepository loads and saves the files of one design variant under variants/<x>/.
//
// A missing file gives an error that matches fs.ErrNotExist. A file that exists but cannot be used
// (bad JSON, an unknown field, data after the object, another schema_version) is *apperrors.ErrVariantFileCorrupt.
type VariantRepository interface {
	// VariantSpecPath returns "variants/<x>/spec.yaml" (for SpecRepository, lint and review).
	VariantSpecPath(letter string) string
	// VariantFilePath returns "variants/<x>/<file>".
	VariantFilePath(letter string, fileName string) string
	// SaveVariantRecord writes variant.json; the path comes from record.Letter.
	SaveVariantRecord(record *designmodels.VariantRecord) error
	// FindVariantRecord reads variant.json.
	FindVariantRecord(letter string) (*designmodels.VariantRecord, error)
	// SaveVariantLint writes lint.json.
	SaveVariantLint(letter string, lint *designmodels.VariantLint) error
	// FindVariantLint reads lint.json.
	FindVariantLint(letter string) (*designmodels.VariantLint, error)
	// SaveVariantReview writes review.json.
	SaveVariantReview(letter string, review *designmodels.SpecReview) error
	// FindVariantReview reads review.json.
	FindVariantReview(letter string) (*designmodels.SpecReview, error)
	// SaveVariantScore writes score.json.
	SaveVariantScore(letter string, score *designmodels.DesignScore) error
	// FindVariantScore reads score.json.
	FindVariantScore(letter string) (*designmodels.DesignScore, error)
	// DeleteVariant removes the five files of one variant; a missing file is fine.
	DeleteVariant(letter string) error
}
