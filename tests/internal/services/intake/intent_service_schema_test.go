package intake_test

import (
	"encoding/json"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"testing"

	"harness_cli/internal/assets"
)

// schemaDefinitionsPrefix is how a local "$ref" names a definition in the same schema.
const schemaDefinitionsPrefix = "#/$defs/"

// T23 (R21): the embedded JSON Schema keeps names, required fields and enums in step with the Go model.
func TestIntentSchemaMatchesTheModel(t *testing.T) {
	var schema map[string]any
	if err := json.Unmarshal(assets.IntentSchemaJSON, &schema); err != nil {
		t.Fatalf("expected the schema to be valid JSON, got %v", err)
	}

	t.Run("dialect and id", func(t *testing.T) {
		if schema["$schema"] != "https://json-schema.org/draft/2020-12/schema" {
			t.Errorf("expected JSON Schema 2020-12, got %v", schema["$schema"])
		}
		if schema["$id"] != "urn:forge:schema:intent:1" {
			t.Errorf("expected $id urn:forge:schema:intent:1, got %v", schema["$id"])
		}
	})

	t.Run("top-level property names and required fields", func(t *testing.T) {
		expectedPropertyNames := []string{
			"assumptions", "autonomy", "budget", "canary_runs", "constraints", "failure_policy", "goal", "inputs",
			"irreversible_actions", "outputs", "owner_timezone", "recipe_id", "regulated_domain", "schema_version",
			"signature", "success_criteria", "target", "trigger",
		}
		expectedRequired := []string{
			"autonomy", "budget", "failure_policy", "goal", "owner_timezone", "schema_version", "success_criteria", "trigger",
		}

		assertSameStrings(t, "top-level properties", expectedPropertyNames, schemaPropertyNames(schema))
		assertSameStrings(t, "top-level required", expectedRequired, schemaStringList(schema["required"]))
	})

	t.Run("nested property names", func(t *testing.T) {
		testCases := []struct {
			name                  string
			pathToObject          []string
			expectedPropertyNames []string
		}{
			{name: "trigger", pathToObject: []string{"trigger"}, expectedPropertyNames: []string{"cron", "every", "type"}},
			{name: "irreversible action", pathToObject: []string{"irreversible_actions", "[]"}, expectedPropertyNames: []string{"action", "financial"}},
			{name: "success criterion", pathToObject: []string{"success_criteria", "[]"}, expectedPropertyNames: []string{"check", "evidence", "id", "note", "origin", "rubric", "text"}},
			{name: "budget", pathToObject: []string{"budget"}, expectedPropertyNames: []string{"llm_usd_per_month"}},
			{name: "failure policy", pathToObject: []string{"failure_policy"}, expectedPropertyNames: []string{"notify", "on"}},
			{name: "assumption", pathToObject: []string{"assumptions", "[]"}, expectedPropertyNames: []string{"assumed", "slot", "unresolved", "value"}},
			{name: "signature", pathToObject: []string{"signature"}, expectedPropertyNames: []string{"content_hash", "signed_at", "signed_by"}},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				objectSchema := schemaNodeAtPath(t, schema, testCase.pathToObject)

				assertSameStrings(t, testCase.name, testCase.expectedPropertyNames, schemaPropertyNames(objectSchema))
			})
		}
	})

	t.Run("enums", func(t *testing.T) {
		testCases := []struct {
			name           string
			pathToValue    []string
			expectedValues []string
		}{
			{name: "autonomy", pathToValue: []string{"autonomy"}, expectedValues: []string{"L0", "L1", "L2", "L3"}},
			{name: "trigger type", pathToValue: []string{"trigger", "type"}, expectedValues: []string{"manual", "poll", "schedule", "webhook"}},
			{name: "criterion check", pathToValue: []string{"success_criteria", "[]", "check"}, expectedValues: []string{"deterministic", "judge", "simulated-clock"}},
		}

		for _, testCase := range testCases {
			t.Run(testCase.name, func(t *testing.T) {
				valueSchema := schemaNodeAtPath(t, schema, testCase.pathToValue)

				enumValues := findFirstSchemaEnum(schema, valueSchema)

				assertSameStrings(t, testCase.name+" enum", testCase.expectedValues, enumValues)
			})
		}
	})

	t.Run("every object with fixed properties is closed", func(t *testing.T) {
		openObjectPaths := []string{}
		collectOpenObjectPaths(schema, "#", &openObjectPaths)

		if len(openObjectPaths) != 0 {
			t.Errorf("expected additionalProperties: false next to every \"properties\", missing at %v", openObjectPaths)
		}
	})
}

// schemaNodeAtPath walks property names from the root; "[]" steps into an array's items. Local $refs are followed.
func schemaNodeAtPath(t *testing.T, rootSchema map[string]any, path []string) map[string]any {
	t.Helper()

	currentNode := rootSchema
	for _, step := range path {
		var nextNode any
		if step == "[]" {
			nextNode = currentNode["items"]
		} else {
			properties, _ := currentNode["properties"].(map[string]any)
			nextNode = properties[step]
		}
		resolvedNode, isObject := resolveSchemaReference(rootSchema, nextNode).(map[string]any)
		if !isObject {
			t.Fatalf("expected a schema object at %q of %v, got %#v", step, path, nextNode)
		}
		currentNode = resolvedNode
	}
	return currentNode
}

// resolveSchemaReference follows a local "#/$defs/<name>" reference, or returns the node unchanged.
func resolveSchemaReference(rootSchema map[string]any, node any) any {
	nodeObject, isObject := node.(map[string]any)
	if !isObject {
		return node
	}
	reference, hasReference := nodeObject["$ref"].(string)
	if !hasReference || !strings.HasPrefix(reference, schemaDefinitionsPrefix) {
		return node
	}
	definitions, _ := rootSchema["$defs"].(map[string]any)
	return definitions[strings.TrimPrefix(reference, schemaDefinitionsPrefix)]
}

// schemaPropertyNames returns the sorted names under "properties".
func schemaPropertyNames(objectSchema map[string]any) []string {
	properties, _ := objectSchema["properties"].(map[string]any)
	names := []string{}
	for name := range properties {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// schemaStringList turns a JSON array of strings into a sorted Go list.
func schemaStringList(value any) []string {
	items, _ := value.([]any)
	texts := []string{}
	for _, item := range items {
		text, isText := item.(string)
		if isText {
			texts = append(texts, text)
		}
	}
	sort.Strings(texts)
	return texts
}

// findFirstSchemaEnum searches a value's schema (through anyOf/oneOf/allOf and local $refs) for the first "enum".
func findFirstSchemaEnum(rootSchema map[string]any, node any) []string {
	nodeObject, isObject := resolveSchemaReference(rootSchema, node).(map[string]any)
	if !isObject {
		return nil
	}
	if enumValue, hasEnum := nodeObject["enum"]; hasEnum {
		return schemaStringList(enumValue)
	}
	for _, combinerName := range []string{"anyOf", "oneOf", "allOf"} {
		branches, _ := nodeObject[combinerName].([]any)
		for _, branch := range branches {
			if enumValues := findFirstSchemaEnum(rootSchema, branch); enumValues != nil {
				return enumValues
			}
		}
	}
	return nil
}

// collectOpenObjectPaths records every schema node that lists "properties" without additionalProperties: false.
func collectOpenObjectPaths(node any, path string, openObjectPaths *[]string) {
	switch typedNode := node.(type) {
	case map[string]any:
		if _, hasProperties := typedNode["properties"]; hasProperties && !isJSONFalse(typedNode["additionalProperties"]) {
			*openObjectPaths = append(*openObjectPaths, path)
		}
		for key, child := range typedNode {
			collectOpenObjectPaths(child, path+"/"+key, openObjectPaths)
		}
	case []any:
		for index, child := range typedNode {
			collectOpenObjectPaths(child, path+"/"+strconv.Itoa(index), openObjectPaths)
		}
	}
}

// assertSameStrings compares two sorted lists of names.
func assertSameStrings(t *testing.T, what string, expected []string, actual []string) {
	t.Helper()

	if !reflect.DeepEqual(actual, expected) {
		t.Errorf("%s: expected %v, got %v", what, expected, actual)
	}
}
