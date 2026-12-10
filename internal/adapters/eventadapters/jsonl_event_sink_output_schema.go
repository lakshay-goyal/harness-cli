package eventadapters

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"

	"harness_cli/internal/apperrors/executionerrors"
	"harness_cli/internal/models/designmodels"
)

// MaxOutputSchemaFileBytes is the largest --output-schema file Forge reads (1 MiB).
const MaxOutputSchemaFileBytes = 1 << 20

// Names and reason texts for an --output-schema file that cannot be used.
const (
	outputSchemaFlag               = "output-schema"
	outputSchemaTopLevelType       = "object"
	outputSchemaReasonTooLarge     = "is larger than 1048576 bytes"
	outputSchemaReasonDecodePart   = "is not a JSON Schema in Forge's subset: "
	outputSchemaReasonDataAfter    = "has data after the JSON object"
	outputSchemaReasonTopNotObject = `the top-level "type" must be "object"`
)

// outputSchemaDocument is the top level of an --output-schema file: the subset plus three keys that only describe it.
type outputSchemaDocument struct {
	designmodels.JSONSchemaSubset
	SchemaURI string `json:"$schema,omitempty"`
	SchemaID  string `json:"$id,omitempty"`
	Title     string `json:"title,omitempty"`
}

// ReadOutputSchemaFile reads a JSON Schema in S05's subset. The top level may also hold "$schema", "$id" and "title".
// Keywords outside the subset are refused, never ignored.
func ReadOutputSchemaFile(path string) (designmodels.JSONSchemaSubset, error) {
	// 1. Read the whole file, never more than the size limit plus one byte.
	fileBytes, err := readOutputSchemaBytes(path)
	if err != nil {
		return designmodels.JSONSchemaSubset{}, err
	}
	// 2. Decode it strictly: one JSON object, no unknown keyword, nothing after it.
	document, err := decodeOutputSchemaDocument(path, fileBytes)
	if err != nil {
		return designmodels.JSONSchemaSubset{}, err
	}
	// 3. The result line is an object, so the schema must describe an object.
	if document.Type != outputSchemaTopLevelType {
		return designmodels.JSONSchemaSubset{}, executionerrors.NewErrExecOutputSchemaInvalid(path, outputSchemaReasonTopNotObject, nil)
	}
	return document.JSONSchemaSubset, nil
}

// readOutputSchemaBytes opens and reads the file, turning each failure into a typed error.
func readOutputSchemaBytes(path string) ([]byte, error) {
	file, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, executionerrors.NewErrExecInputNotFound(outputSchemaFlag, path)
	}
	if err != nil {
		return nil, executionerrors.NewErrReadingExecInput(outputSchemaFlag, path, err)
	}
	defer file.Close()

	fileBytes, err := io.ReadAll(io.LimitReader(file, MaxOutputSchemaFileBytes+1))
	if err != nil {
		return nil, executionerrors.NewErrReadingExecInput(outputSchemaFlag, path, err)
	}
	if len(fileBytes) > MaxOutputSchemaFileBytes {
		return nil, executionerrors.NewErrExecOutputSchemaInvalid(path, outputSchemaReasonTooLarge, nil)
	}
	return fileBytes, nil
}

// decodeOutputSchemaDocument decodes exactly one JSON object and refuses unknown keywords and trailing data.
func decodeOutputSchemaDocument(path string, fileBytes []byte) (outputSchemaDocument, error) {
	var document outputSchemaDocument
	decoder := json.NewDecoder(bytes.NewReader(fileBytes))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&document); err != nil {
		return document, executionerrors.NewErrExecOutputSchemaInvalid(path, outputSchemaReasonDecodePart+err.Error(), err)
	}
	var anythingAfter json.RawMessage
	if err := decoder.Decode(&anythingAfter); !errors.Is(err, io.EOF) {
		return document, executionerrors.NewErrExecOutputSchemaInvalid(path, outputSchemaReasonDataAfter, nil)
	}
	return document, nil
}
