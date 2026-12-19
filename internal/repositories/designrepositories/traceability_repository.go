package designrepositories

import (
	"bytes"
	"encoding/json"
	"strconv"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/types"
)

// TraceabilityFile is the matrix path, relative to the forge folder (FORGE_DIR).
const TraceabilityFile = "traceability.json"

// traceabilitySchemaVersionKey is the JSON field that holds the file format version.
const traceabilitySchemaVersionKey = "schema_version"

type traceabilityRepository struct {
	fileStore types.FileStore
	runID     string
}

// NewTraceabilityRepository creates a TraceabilityRepository on the FORGE_DIR file store. The optional run id
// names runs/<run-id>/work; without one, runs/current/work is used.
func NewTraceabilityRepository(fileStore types.FileStore, runID ...string) types.TraceabilityRepository {
	normalized := sharedrepositories.NormalizeRunID("")
	if len(runID) > 0 {
		normalized = sharedrepositories.NormalizeRunID(runID[0])
	}
	return &traceabilityRepository{fileStore: fileStore, runID: normalized}
}

// storagePath is runs/<run-id>/work/traceability.json.
func (repository *traceabilityRepository) storagePath() string {
	return sharedrepositories.RunWorkPath(repository.runID, TraceabilityFile)
}

// SaveMatrix writes traceability.json as pretty JSON. The caller's value is not changed.
func (repository *traceabilityRepository) SaveMatrix(matrix *designmodels.TraceabilityMatrix) error {
	if matrix == nil {
		return sharederrors.NewErrInvalidInput("matrix", "is required")
	}
	data, err := encodeTraceabilityMatrix(matrix)
	if err != nil {
		return err
	}
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(repository.storagePath(), data)
}

// FindMatrix reads traceability.json. A missing file matches fs.ErrNotExist.
func (repository *traceabilityRepository) FindMatrix() (*designmodels.TraceabilityMatrix, error) {
	data, _, err := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID,
		TraceabilityFile, TraceabilityFile)
	if err != nil {
		return nil, err
	}
	return decodeTraceabilityMatrix(data)
}

// encodeTraceabilityMatrix copies the matrix, turns nil lists into [] and writes two-space indented JSON.
func encodeTraceabilityMatrix(matrix *designmodels.TraceabilityMatrix) ([]byte, error) {
	copiedMatrix := designmodels.TraceabilityMatrix{
		SchemaVersion: designmodels.CurrentTraceabilitySchemaVersion,
		Criteria:      []designmodels.TracedCriterion{},
	}
	for _, criterion := range matrix.Criteria {
		if criterion.Covers == nil {
			criterion.Covers = []designmodels.CoverRef{} // criterion is a copy, so the caller's value stays nil
		}
		copiedMatrix.Criteria = append(copiedMatrix.Criteria, criterion)
	}
	return sharedrepositories.EncodePrettyJSON(copiedMatrix)
}

// decodeTraceabilityMatrix requires a JSON object with a whole schema_version of at least 1 this forge can read.
func decodeTraceabilityMatrix(data []byte) (*designmodels.TraceabilityMatrix, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(data, &fields); err != nil {
		return nil, designerrors.NewErrTraceabilityFileCorrupt("cannot decode: "+err.Error(), err)
	}
	if fields == nil {
		return nil, designerrors.NewErrTraceabilityFileCorrupt("not a JSON object", nil)
	}
	version, err := readTraceabilitySchemaVersion(fields)
	if err != nil {
		return nil, err
	}
	if version > designmodels.CurrentTraceabilitySchemaVersion {
		return nil, designerrors.NewErrUnsupportedTraceabilityVersion(version, designmodels.CurrentTraceabilitySchemaVersion)
	}
	var matrix designmodels.TraceabilityMatrix
	if err := json.Unmarshal(data, &matrix); err != nil {
		return nil, designerrors.NewErrTraceabilityFileCorrupt("cannot decode: "+err.Error(), err)
	}
	if matrix.Criteria == nil {
		matrix.Criteria = []designmodels.TracedCriterion{} // callers never see a nil list
	}
	return &matrix, nil
}

// readTraceabilitySchemaVersion returns schema_version when it is a whole number of at least 1.
// It is read as a json.Number, so 1.5, 1e0 and numbers too large for an int are refused.
func readTraceabilitySchemaVersion(fields map[string]json.RawMessage) (int, error) {
	rawVersion, found := fields[traceabilitySchemaVersionKey]
	if !found {
		return 0, designerrors.NewErrTraceabilityFileCorrupt("schema_version is missing", nil)
	}
	isQuotedText := bytes.HasPrefix(bytes.TrimSpace(rawVersion), []byte(`"`))
	if isQuotedText {
		return 0, designerrors.NewErrTraceabilityFileCorrupt("schema_version is not a number", nil)
	}
	var versionNumber json.Number
	if err := json.Unmarshal(rawVersion, &versionNumber); err != nil {
		return 0, designerrors.NewErrTraceabilityFileCorrupt("schema_version is not a number", err)
	}
	version, err := strconv.Atoi(versionNumber.String())
	if err != nil {
		return 0, designerrors.NewErrTraceabilityFileCorrupt("schema_version is not a whole number", err)
	}
	if version < 1 {
		return 0, designerrors.NewErrTraceabilityFileCorrupt("schema_version must be 1 or more", nil)
	}
	return version, nil
}
