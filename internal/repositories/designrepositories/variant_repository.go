package designrepositories

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
)

// The folder and file names of one design variant, relative to the forge folder.
const (
	variantsDirectory     = "variants"
	variantRecordFileName = "variant.json"
	variantSpecFileName   = "spec.yaml"
	variantLintFileName   = "lint.json"
	variantReviewFileName = "review.json"
	variantScoreFileName  = "score.json"
)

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

type variantRepository struct {
	fileStore storage.FileStore
}

// NewVariantRepository creates a VariantRepository on top of any FileStore.
func NewVariantRepository(fileStore storage.FileStore) VariantRepository {
	return &variantRepository{fileStore: fileStore}
}

// VariantSpecPath returns "variants/<x>/spec.yaml".
func (repository *variantRepository) VariantSpecPath(letter string) string {
	return repository.VariantFilePath(letter, variantSpecFileName)
}

// VariantFilePath returns "variants/<x>/<file>".
func (repository *variantRepository) VariantFilePath(letter string, fileName string) string {
	return variantsDirectory + "/" + letter + "/" + fileName
}

// SaveVariantRecord writes variant.json as two-space-indented JSON with one atomic write.
func (repository *variantRepository) SaveVariantRecord(record *designmodels.VariantRecord) error {
	return repository.saveVariantFile(repository.VariantFilePath(record.Letter, variantRecordFileName), record)
}

// FindVariantRecord reads variant.json strictly.
func (repository *variantRepository) FindVariantRecord(letter string) (*designmodels.VariantRecord, error) {
	path := repository.VariantFilePath(letter, variantRecordFileName)
	var record designmodels.VariantRecord
	if err := repository.findVariantFile(path, &record); err != nil {
		return nil, err
	}
	if err := checkVariantFileVersion(path, record.SchemaVersion, designmodels.CurrentVariantRecordSchemaVersion); err != nil {
		return nil, err
	}
	return &record, nil
}

// SaveVariantLint writes lint.json as two-space-indented JSON with one atomic write.
func (repository *variantRepository) SaveVariantLint(letter string, lint *designmodels.VariantLint) error {
	return repository.saveVariantFile(repository.VariantFilePath(letter, variantLintFileName), lint)
}

// FindVariantLint reads lint.json strictly.
func (repository *variantRepository) FindVariantLint(letter string) (*designmodels.VariantLint, error) {
	path := repository.VariantFilePath(letter, variantLintFileName)
	var lint designmodels.VariantLint
	if err := repository.findVariantFile(path, &lint); err != nil {
		return nil, err
	}
	if err := checkVariantFileVersion(path, lint.SchemaVersion, designmodels.CurrentVariantLintSchemaVersion); err != nil {
		return nil, err
	}
	return &lint, nil
}

// SaveVariantReview writes review.json as two-space-indented JSON with one atomic write.
func (repository *variantRepository) SaveVariantReview(letter string, review *designmodels.SpecReview) error {
	return repository.saveVariantFile(repository.VariantFilePath(letter, variantReviewFileName), review)
}

// FindVariantReview reads review.json strictly.
func (repository *variantRepository) FindVariantReview(letter string) (*designmodels.SpecReview, error) {
	path := repository.VariantFilePath(letter, variantReviewFileName)
	var review designmodels.SpecReview
	if err := repository.findVariantFile(path, &review); err != nil {
		return nil, err
	}
	if err := checkVariantFileVersion(path, review.SchemaVersion, designmodels.SpecReviewSchemaVersion); err != nil {
		return nil, err
	}
	return &review, nil
}

// SaveVariantScore writes score.json as two-space-indented JSON with one atomic write.
func (repository *variantRepository) SaveVariantScore(letter string, score *designmodels.DesignScore) error {
	return repository.saveVariantFile(repository.VariantFilePath(letter, variantScoreFileName), score)
}

// FindVariantScore reads score.json strictly.
func (repository *variantRepository) FindVariantScore(letter string) (*designmodels.DesignScore, error) {
	path := repository.VariantFilePath(letter, variantScoreFileName)
	var score designmodels.DesignScore
	if err := repository.findVariantFile(path, &score); err != nil {
		return nil, err
	}
	if err := checkVariantFileVersion(path, score.SchemaVersion, designmodels.CurrentDesignScoreSchemaVersion); err != nil {
		return nil, err
	}
	return &score, nil
}

// DeleteVariant removes spec.yaml and the four JSON files of one variant. DeleteFile ignores missing files.
func (repository *variantRepository) DeleteVariant(letter string) error {
	fileNames := []string{variantSpecFileName, variantRecordFileName, variantLintFileName, variantReviewFileName, variantScoreFileName}
	for _, fileName := range fileNames {
		if err := repository.fileStore.DeleteFile(repository.VariantFilePath(letter, fileName)); err != nil {
			return err
		}
	}
	return nil
}

// saveVariantFile encodes one value as pretty JSON and writes it with one atomic write.
func (repository *variantRepository) saveVariantFile(path string, value any) error {
	data, err := sharedrepositories.EncodePrettyJSON(value)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(path, data)
}

// findVariantFile reads one file and decodes it strictly into target. A missing file keeps its fs.ErrNotExist error.
func (repository *variantRepository) findVariantFile(path string, target any) error {
	data, err := repository.fileStore.ReadFile(path)
	if err != nil {
		return err
	}
	return decodeVariantFile(path, data, target)
}

// decodeVariantFile decodes exactly one JSON object with no unknown field and nothing after it.
func decodeVariantFile(path string, data []byte, target any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return designerrors.NewErrVariantFileCorrupt(path, "cannot decode: "+err.Error(), err)
	}
	var trailingValue json.RawMessage
	if err := decoder.Decode(&trailingValue); err != io.EOF {
		return designerrors.NewErrVariantFileCorrupt(path, "unexpected data after the JSON object", nil)
	}
	return nil
}

// checkVariantFileVersion accepts only the schema_version this forge writes.
//
//nolint:unparam // every caller passes its own file's current schema version constant; they are equal today but change one at a time
func checkVariantFileVersion(path string, version int, supportedVersion int) error {
	if version == supportedVersion {
		return nil
	}
	return designerrors.NewErrVariantFileCorrupt(path, fmt.Sprintf("unsupported schema_version %d", version), nil)
}
