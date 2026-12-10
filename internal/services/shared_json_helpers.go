package services

import (
	"encoding/json"
	"sort"

	"harness_cli/internal/models"
)

// The JSON Schema subset types the target maps (S34 §4.7).
const (
	schemaTypeString  = "string"
	schemaTypeNumber  = "number"
	schemaTypeInteger = "integer"
	schemaTypeBoolean = "boolean"
	schemaTypeNull    = "null"
	schemaTypeArray   = "array"
	schemaTypeObject  = "object"
)

// sortedSchemaNames returns the schema names in byte order.
func sortedSchemaNames(schemas map[string]models.JSONSchemaSubset) []string {
	schemaNames := []string{}
	for schemaName := range schemas {
		schemaNames = append(schemaNames, schemaName)
	}
	sort.Strings(schemaNames)
	return schemaNames
}

// jsonText returns a value as compact JSON. Strings, string lists and pairs always encode, so no error can occur.
func jsonText(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return approvalNullPayload
	}
	return string(encoded)
}

// approvalNullPayload is what a payload becomes when it cannot be shown safely.
const approvalNullPayload = "null"
