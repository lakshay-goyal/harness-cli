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

// dataHandlingFileName is the file in the forge folder that holds the data-handling record of the picked variant.
const dataHandlingFileName = "data_handling.json"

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

type dataHandlingRepository struct {
	fileStore storage.FileStore
}

// NewDataHandlingRepository creates a DataHandlingRepository on top of any FileStore.
func NewDataHandlingRepository(fileStore storage.FileStore) DataHandlingRepository {
	return &dataHandlingRepository{fileStore: fileStore}
}

// SaveDataHandling writes the record as two-space-indented JSON with one atomic write.
func (repository *dataHandlingRepository) SaveDataHandling(record *designmodels.DataHandlingRecord) error {
	data, err := sharedrepositories.EncodePrettyJSON(record)
	if err != nil {
		return err
	}
	return repository.fileStore.WriteFile(dataHandlingFileName, data)
}

// FindDataHandling reads the record strictly: unknown fields, trailing data and other versions are corrupt.
func (repository *dataHandlingRepository) FindDataHandling() (*designmodels.DataHandlingRecord, error) {
	data, err := repository.fileStore.ReadFile(dataHandlingFileName)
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
