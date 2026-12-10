package shared

import (
	"encoding/json"
	"sort"

	"harness_cli/internal/models/designmodels"
)

// The JSON Schema subset types the target maps (S34 §4.7).
const (
	SchemaTypeString  = "string"
	SchemaTypeNumber  = "number"
	SchemaTypeInteger = "integer"
	SchemaTypeBoolean = "boolean"
	SchemaTypeNull    = "null"
	SchemaTypeArray   = "array"
	SchemaTypeObject  = "object"
)

// SortedSchemaNames returns the schema names in byte order.
func SortedSchemaNames(schemas map[string]designmodels.JSONSchemaSubset) []string {
	schemaNames := []string{}
	for schemaName := range schemas {
		schemaNames = append(schemaNames, schemaName)
	}
	sort.Strings(schemaNames)
	return schemaNames
}

// JSONText returns a value as compact JSON. Strings, string lists and pairs always encode, so no error can occur.
func JSONText(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return ApprovalNullPayload
	}
	return string(encoded)
}

// ApprovalNullPayload is what a payload becomes when it cannot be shown safely.
const ApprovalNullPayload = "null"
