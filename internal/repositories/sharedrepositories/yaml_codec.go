package sharedrepositories

import (
	"bytes"
	"errors"
	"io"

	"gopkg.in/yaml.v3"
)

// ErrEmptyYAMLDocument is returned when the YAML input is empty or holds only comments.
var ErrEmptyYAMLDocument = errors.New("yaml: the document is empty")

// ErrMultipleYAMLDocuments is returned when the YAML input holds more than one document.
var ErrMultipleYAMLDocuments = errors.New("yaml: only one document is allowed")

// yamlIndentSpaces is how far each nested level is indented in the files Forge writes.
const yamlIndentSpaces = 2

// DecodeYAMLStrict reads exactly one YAML document into target (a pointer). Unknown fields,
// duplicate keys, syntax errors and excessive aliasing are errors from the library, with the
// line number. Errors are returned raw; the service that owns the file wraps them.
func DecodeYAMLStrict(data []byte, target any) error {
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	err := decoder.Decode(target)
	if errors.Is(err, io.EOF) {
		return ErrEmptyYAMLDocument
	}
	if err != nil {
		return err
	}

	return expectNoMoreYAMLDocuments(decoder)
}

// expectNoMoreYAMLDocuments returns ErrMultipleYAMLDocuments when anything follows the first
// document, even an empty one after a trailing "---". A syntax error inside that second
// document is dropped on purpose: any second document is already an error, so one clear
// message is enough.
func expectNoMoreYAMLDocuments(decoder *yaml.Decoder) error {
	var nextDocument yaml.Node
	err := decoder.Decode(&nextDocument)
	if errors.Is(err, io.EOF) {
		return nil
	}
	return ErrMultipleYAMLDocuments
}

// EncodeYAML writes value as YAML with 2-space indentation.
func EncodeYAML(value any) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := yaml.NewEncoder(&buffer)
	encoder.SetIndent(yamlIndentSpaces)

	if err := encoder.Encode(value); err != nil {
		return nil, errors.Join(err, encoder.Close())
	}
	if err := encoder.Close(); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}
