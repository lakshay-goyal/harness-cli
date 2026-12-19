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

// dataHandlingFileName is the file in the forge folder that holds the data-handling record of the picked variant.
const dataHandlingFileName = "data_handling.json"

type dataHandlingRepository struct {
	fileStore types.FileStore
	runID     string
}

// NewDataHandlingRepository creates a DataHandlingRepository on top of any FileStore. The optional run id names
// runs/<run-id>/work; without one, runs/current/work is used.
func NewDataHandlingRepository(fileStore types.FileStore, runID ...string) types.DataHandlingRepository {
	normalized := sharedrepositories.NormalizeRunID("")
	if len(runID) > 0 {
		normalized = sharedrepositories.NormalizeRunID(runID[0])
	}
	return &dataHandlingRepository{fileStore: fileStore, runID: normalized}
}

// storagePath is runs/<run-id>/work/data_handling.json.
func (repository *dataHandlingRepository) storagePath() string {
	return sharedrepositories.RunWorkPath(repository.runID, dataHandlingFileName)
}

// SaveDataHandling writes the record as two-space-indented JSON with one atomic write.
func (repository *dataHandlingRepository) SaveDataHandling(record *designmodels.DataHandlingRecord) error {
	data, err := sharedrepositories.EncodePrettyJSON(record)
	if err != nil {
		return err
	}
	if err := sharedrepositories.RegisterRunID(repository.fileStore, repository.runID); err != nil {
		return err
	}
	return repository.fileStore.WriteFile(repository.storagePath(), data)
}

// FindDataHandling reads the record strictly: unknown fields, trailing data and other versions are corrupt.
func (repository *dataHandlingRepository) FindDataHandling() (*designmodels.DataHandlingRecord, error) {
	data, _, err := sharedrepositories.ReadRunWorkFile(repository.fileStore, repository.runID,
		dataHandlingFileName, dataHandlingFileName)
	if err != nil {
		return nil, err
	}
	var record designmodels.DataHandlingRecord
	if err := decodeDataHandlingFile(data, &record); err != nil {
		return nil, err
	}
	if record.SchemaVersion != designmodels.CurrentDataHandlingSchemaVersion {
		reason := fmt.Sprintf("unsupported schema_version %d", record.SchemaVersion)
		return nil, designerrors.NewErrDataHandlingFileCorrupt(dataHandlingFileName, reason, nil)
	}
	return &record, nil
}

// DeleteDataHandling removes the file. FileStore.DeleteFile ignores a missing file.
func (repository *dataHandlingRepository) DeleteDataHandling() error {
	if err := repository.fileStore.DeleteFile(repository.storagePath()); err != nil {
		return err
	}
	return repository.fileStore.DeleteFile(dataHandlingFileName)
}

// decodeDataHandlingFile decodes exactly one JSON object with no unknown field and nothing after it.
func decodeDataHandlingFile(data []byte, target *designmodels.DataHandlingRecord) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return designerrors.NewErrDataHandlingFileCorrupt(dataHandlingFileName, "cannot decode: "+err.Error(), err)
	}
	var trailingValue json.RawMessage
	if err := decoder.Decode(&trailingValue); err != io.EOF {
		return designerrors.NewErrDataHandlingFileCorrupt(dataHandlingFileName, "unexpected data after the JSON object", nil)
	}
	return nil
}
