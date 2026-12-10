package sharedrepositories

import (
	"bytes"
	"encoding/json"
)

// EncodePrettyJSON writes 2-space-indented JSON ending in a newline, without escaping & < >.
func EncodePrettyJSON(value any) ([]byte, error) {
	return EncodeJSON(value, "  ")
}

// EncodeJSON is the one place that sets up the JSON encoder.
func EncodeJSON(value any, indent string) ([]byte, error) {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if indent != "" {
		encoder.SetIndent("", indent)
	}
	if err := encoder.Encode(value); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}
