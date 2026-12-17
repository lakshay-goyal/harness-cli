package designrepositories

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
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

type variantRepository struct {
	fileStore types.FileStore
	runID     string
}

// NewVariantRepository creates a VariantRepository on top of any FileStore. The optional run id names
// runs/<run-id>/work; without one, runs/current/work is used.
func NewVariantRepository(fileStore types.FileStore, runID ...string) types.VariantRepository {
	normalized := sharedrepositories.NormalizeRunID("")
	if len(runID) > 0 {
		normalized = sharedrepositories.NormalizeRunID(runID[0])
	}
	return &variantRepository{fileStore: fileStore, runID: normalized}
}

// storagePath routes a logical variants/<letter>/<file> path to runs/<run-id>/work/variants/<letter>/<file>.
func (repository *variantRepository) storagePath(logicalPath string) string {
	return sharedrepositories.RunWorkPath(repository.runID, logicalPath)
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
	logicalPath := repository.VariantFilePath(record.Letter, variantRecordFileName)
	return repository.saveVariantFile(repository.storagePath(logicalPath), record)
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
	logicalPath := repository.VariantFilePath(letter, variantLintFileName)
	return repository.saveVariantFile(repository.storagePath(logicalPath), lint)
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
	logicalPath := repository.VariantFilePath(letter, variantReviewFileName)
	return repository.saveVariantFile(repository.storagePath(logicalPath), review)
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
	logicalPath := repository.VariantFilePath(letter, variantScoreFileName)
	return repository.saveVariantFile(repository.storagePath(logicalPath), score)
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
		logicalPath := repository.VariantFilePath(letter, fileName)
		if err := repository.fileStore.DeleteFile(repository.storagePath(logicalPath)); err != nil {
			return err
		}
		if err := repository.fileStore.DeleteFile(logicalPath); err != nil {
			return err
		}
	}
	return nil
}

// saveVariantFile encodes one value as pretty JSON and writes it with one atomic write to storagePath.
func (repository *variantRepository) saveVariantFile(storagePath string, value any) error {
	data, err := sharedrepositories.EncodePrettyJSON(value)
	if err != nil {
		return err
	}
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(storagePath, data)
}

// findVariantFile reads one file new-path-first (own run, newest earlier run, old variants/) and decodes it strictly.
func (repository *variantRepository) findVariantFile(path string, target any) error {
	data, _, err := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID, path, path)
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
