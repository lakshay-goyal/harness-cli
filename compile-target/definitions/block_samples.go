package definitions

import (
	"strings"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/shared"
)

// The string formats a sample text fits.
const (
	sampleFormatDateTime = "date-time"
	sampleFormatDate     = "date"
	sampleFormatURI      = "uri"
	sampleFormatEmail    = "email"
)

// sampleTextStart starts every sample text without a format: sample-<step id>.
const sampleTextStart = "sample-"

// SampleBlockOutput returns the example output of a block, with the fields the design names where the block leaves
// them open: the output of fields.set and code.custom, the items of a list block and the headers of http.read. A
// field the block does not give at all stays out, so the sample run still finds that mistake.
func SampleBlockOutput(block BlockDefinition, schema designmodels.JSONSchemaSubset, stepID string) any {
	return fitExampleToSchema(block.ExampleOut, block.Out, schema, stepID)
}

// fitExampleToSchema fits one example value to the design's schema; given is what the block says about that value.
func fitExampleToSchema(example any, given map[string]any, schema designmodels.JSONSchemaSubset, stepID string) any {
	givenType, _ := given["type"].(string)
	if givenType != "" && givenType != schema.Type {
		return example
	}
	switch schema.Type {
	case shared.SchemaTypeObject:
		return fitExampleObject(example, given, schema, stepID)
	case shared.SchemaTypeArray:
		return fitExampleList(example, given, schema, stepID)
	case shared.SchemaTypeString:
		return fitExampleText(example, schema, stepID)
	}
	return example
}

// fitExampleObject fits every field the block gives, or builds the whole object when the block names no fields.
func fitExampleObject(example any, given map[string]any, schema designmodels.JSONSchemaSubset, stepID string) any {
	exampleObject, isObject := example.(map[string]any)
	if !isObject || len(schema.Properties) == 0 {
		return example
	}
	givenFields, _ := given["properties"].(map[string]any)
	if len(givenFields) == 0 {
		return SampleOfSchema(schema, stepID)
	}
	fitted := map[string]any{}
	for name, value := range exampleObject {
		fitted[name] = value
		givenField, isGiven := givenFields[name].(map[string]any)
		property, isNamed := schema.Properties[name]
		if isGiven && isNamed {
			fitted[name] = fitExampleToSchema(value, givenField, property, stepID)
		}
	}
	return fitted
}

// fitExampleList fits every item, or builds one item when the block does not say what its items hold.
func fitExampleList(example any, given map[string]any, schema designmodels.JSONSchemaSubset, stepID string) any {
	exampleItems, isList := example.([]any)
	if !isList || schema.Items == nil {
		return example
	}
	givenItem, isGiven := given["items"].(map[string]any)
	if !isGiven && schema.Items.Type == shared.SchemaTypeObject && len(schema.Items.Properties) == 0 {
		return example
	}
	if !isGiven {
		return SampleOfSchema(schema, stepID)
	}
	fitted := []any{}
	for _, item := range exampleItems {
		fitted = append(fitted, fitExampleToSchema(item, givenItem, *schema.Items, stepID))
	}
	return fitted
}

// fitExampleText fits an example that is a text; any other value stays as it is.
func fitExampleText(example any, schema designmodels.JSONSchemaSubset, stepID string) any {
	text, isText := example.(string)
	if !isText {
		return example
	}
	return FitSampleText(text, schema, stepID)
}

// FitSampleText returns a sample text the schema allows: its first listed value, a text in its format, or the given
// text with a length it allows.
func FitSampleText(text string, schema designmodels.JSONSchemaSubset, stepID string) string {
	if len(schema.Enum) > 0 {
		return schema.Enum[0]
	}
	if schema.Format != "" {
		return sampleTextOfSchema(schema, stepID)
	}
	return fitTextLength(text, schema)
}

// SampleOfSchema fills one value from a schema of the design.
func SampleOfSchema(schema designmodels.JSONSchemaSubset, stepID string) any {
	if len(schema.Enum) > 0 {
		return schema.Enum[0]
	}
	switch schema.Type {
	case shared.SchemaTypeObject:
		object := map[string]any{}
		for name, property := range schema.Properties {
			object[name] = SampleOfSchema(property, stepID)
		}
		return object
	case shared.SchemaTypeArray:
		if schema.Items == nil {
			return []any{}
		}
		return []any{SampleOfSchema(*schema.Items, stepID)}
	case shared.SchemaTypeString:
		return sampleTextOfSchema(schema, stepID)
	case shared.SchemaTypeInteger, shared.SchemaTypeNumber:
		return 0
	case shared.SchemaTypeBoolean:
		return false
	}
	return nil
}

// sampleTextOfSchema returns the sample text of one string schema, by its format, else with a length it allows.
func sampleTextOfSchema(schema designmodels.JSONSchemaSubset, stepID string) string {
	switch schema.Format {
	case sampleFormatDateTime:
		return "2027-01-04T09:00:00.000Z"
	case sampleFormatDate:
		return "2027-01-04"
	case sampleFormatURI:
		return "https://example.com"
	case sampleFormatEmail:
		return "person@example.com"
	}
	return fitTextLength(sampleTextStart+stepID, schema)
}

// fitTextLength repeats or cuts a text until its length is one the schema allows.
func fitTextLength(text string, schema designmodels.JSONSchemaSubset) string {
	characters := []rune(text)
	if schema.MinLength != nil && len(characters) > 0 && len(characters) < *schema.MinLength {
		characters = []rune(strings.Repeat(text, *schema.MinLength/len(characters)+1))[:*schema.MinLength]
	}
	if schema.MaxLength != nil && len(characters) > *schema.MaxLength {
		characters = characters[:*schema.MaxLength]
	}
	return string(characters)
}
