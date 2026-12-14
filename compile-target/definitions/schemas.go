package definitions

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
)

// Reasons for schemas the TypeScript target cannot map (S34 §4.8).
const (
	unsupportedSchemaNameReason = "schema name must start with a capital letter and use only letters, digits and _"
	unsupportedLLMSchemaReason  = "llm output schema %q must exist and be an object"
)

// unsupportedSchemasName is the node name of a schema-name problem, which belongs to no node.
const unsupportedSchemasName = "schemas"

// TypeScript text the schema mapping writes.
const (
	typeScriptUnionSeparator  = " | "
	typeScriptUnknownType     = "unknown"
	typeScriptEmptyObjectType = "Record<string, unknown>"
)

// Patterns of schema names and of property names TypeScript accepts without quotes.
var (
	typeScriptSchemaNamePattern = regexp.MustCompile(`^[A-Z][A-Za-z0-9_]*$`)
	typeScriptIdentifierPattern = regexp.MustCompile(`^[A-Za-z_$][A-Za-z0-9_$]*$`)
)

// TypeScriptJSONSchema is one schema written as JSON Schema; every object is closed with additionalProperties false.
type TypeScriptJSONSchema struct {
	Type                 string                          `json:"type"`
	Description          string                          `json:"description,omitempty"`
	Properties           map[string]TypeScriptJSONSchema `json:"properties,omitempty"`
	Required             []string                        `json:"required,omitempty"`
	Items                *TypeScriptJSONSchema           `json:"items,omitempty"`
	Enum                 []string                        `json:"enum,omitempty"`
	Format               string                          `json:"format,omitempty"`
	MinLength            *int                            `json:"minLength,omitempty"`
	MaxLength            *int                            `json:"maxLength,omitempty"`
	AdditionalProperties *bool                           `json:"additionalProperties,omitempty"`
}

// buildSchemaOutputs checks the schema names and returns the TypeScript types and the schemas JSON.
func buildSchemaOutputs(spec *designmodels.WorkflowSpec) (string, string, error) {
	schemaNames := shared.SortedSchemaNames(spec.Schemas)
	for _, schemaName := range schemaNames {
		if !typeScriptSchemaNamePattern.MatchString(schemaName) {
			return "", "", builderrors.NewErrCompileSpecUnsupported(unsupportedSchemasName, schemaName, unsupportedSchemaNameReason)
		}
	}
	jsonSchemas := map[string]TypeScriptJSONSchema{}
	for _, schemaName := range schemaNames {
		jsonSchemas[schemaName] = SchemaToJSONSchema(spec.Schemas[schemaName])
	}
	schemasJSON, err := json.MarshalIndent(jsonSchemas, "", "  ")
	if err != nil {
		return "", "", builderrors.NewErrRenderingTemplate("src/schemas.ts", err)
	}
	return renderSchemaTypes(spec.Schemas), string(schemasJSON), nil
}

// checkLLMOutputSchema stops an llm node whose output schema is missing or not an object.
func checkLLMOutputSchema(spec *designmodels.WorkflowSpec, node designmodels.SpecNode) error {
	schema, exists := spec.Schemas[node.Out.Schema]
	if exists && schema.Type == shared.SchemaTypeObject {
		return nil
	}
	return builderrors.NewErrCompileSpecUnsupported(node.ID, "out.schema", fmt.Sprintf(unsupportedLLMSchemaReason, node.Out.Schema))
}

// renderSchemaTypes writes `export type <Name> = <type>;` for every schema, in byte order of name.
func renderSchemaTypes(schemas map[string]designmodels.JSONSchemaSubset) string {
	var builder strings.Builder
	for _, schemaName := range shared.SortedSchemaNames(schemas) {
		builder.WriteString("export type " + schemaName + " = " + typeScriptTypeFor(schemas[schemaName]) + ";\n")
	}
	return builder.String()
}

// typeScriptTypeFor maps one subset schema to a TypeScript type (S34 §4.7).
func typeScriptTypeFor(schema designmodels.JSONSchemaSubset) string {
	switch schema.Type {
	case shared.SchemaTypeString:
		return typeScriptStringType(schema.Enum)
	case shared.SchemaTypeNumber, shared.SchemaTypeInteger:
		return shared.SchemaTypeNumber
	case shared.SchemaTypeBoolean, shared.SchemaTypeNull:
		return schema.Type
	case shared.SchemaTypeArray:
		return typeScriptArrayType(schema.Items)
	case shared.SchemaTypeObject:
		return typeScriptObjectType(schema)
	}
	return typeScriptUnknownType
}

// typeScriptStringType is string, or a union of the JSON-quoted enum values in enum order.
func typeScriptStringType(enumValues []string) string {
	if len(enumValues) == 0 {
		return shared.SchemaTypeString
	}
	quotedValues := []string{}
	for _, enumValue := range enumValues {
		quotedValues = append(quotedValues, shared.JSONText(enumValue))
	}
	return strings.Join(quotedValues, typeScriptUnionSeparator)
}

// typeScriptArrayType is <items type>[], with the item type in brackets when it is a union; no items is unknown[].
func typeScriptArrayType(items *designmodels.JSONSchemaSubset) string {
	if items == nil {
		return typeScriptUnknownType + "[]"
	}
	itemType := typeScriptTypeFor(*items)
	if strings.Contains(itemType, typeScriptUnionSeparator) {
		return "(" + itemType + ")[]"
	}
	return itemType + "[]"
}

// typeScriptObjectType is { a: string; b?: number } with properties in byte order; no properties is Record<string, unknown>.
func typeScriptObjectType(schema designmodels.JSONSchemaSubset) string {
	if len(schema.Properties) == 0 {
		return typeScriptEmptyObjectType
	}
	required := map[string]bool{}
	for _, propertyName := range schema.Required {
		required[propertyName] = true
	}
	members := []string{}
	for _, propertyName := range shared.SortedSchemaNames(schema.Properties) {
		optionalMark := "?"
		if required[propertyName] {
			optionalMark = ""
		}
		members = append(members, typeScriptPropertyName(propertyName)+optionalMark+": "+typeScriptTypeFor(schema.Properties[propertyName]))
	}
	return "{ " + strings.Join(members, "; ") + " }"
}

// typeScriptPropertyName returns the name as it is when it is an identifier, else JSON-quoted.
func typeScriptPropertyName(propertyName string) string {
	if typeScriptIdentifierPattern.MatchString(propertyName) {
		return propertyName
	}
	return shared.JSONText(propertyName)
}

// SchemaToJSONSchema copies a subset schema and closes every object with additionalProperties false.
func SchemaToJSONSchema(schema designmodels.JSONSchemaSubset) TypeScriptJSONSchema {
	jsonSchema := TypeScriptJSONSchema{
		Type:        schema.Type,
		Description: schema.Description,
		Required:    schema.Required,
		Enum:        schema.Enum,
		Format:      schema.Format,
		MinLength:   schema.MinLength,
		MaxLength:   schema.MaxLength,
	}
	if schema.Items != nil {
		items := SchemaToJSONSchema(*schema.Items)
		jsonSchema.Items = &items
	}
	if len(schema.Properties) > 0 {
		jsonSchema.Properties = map[string]TypeScriptJSONSchema{}
		for propertyName, property := range schema.Properties {
			jsonSchema.Properties[propertyName] = SchemaToJSONSchema(property)
		}
	}
	if schema.Type == shared.SchemaTypeObject {
		closed := false
		jsonSchema.AdditionalProperties = &closed
	}
	return jsonSchema
}
