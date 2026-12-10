package services

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"

	"harness_cli/internal/assets"
)

// T22 (R18, D14): the embedded JSON Schema parses and its names and enums match the §4.1 model.
func TestWorkflowSpecSchemaMatchesTheModel(t *testing.T) {
	var schemaDocument map[string]any

	err := json.Unmarshal(assets.WorkflowSpecSchemaJSON, &schemaDocument)

	if err != nil {
		t.Fatalf("the embedded schema is not JSON: %v", err)
	}
	if schemaDocument["$schema"] != "https://json-schema.org/draft/2020-12/schema" {
		t.Errorf("unexpected $schema %v", schemaDocument["$schema"])
	}
	if schemaDocument["$id"] != "urn:forge:schema:workflow-spec:1" {
		t.Errorf("unexpected $id %v", schemaDocument["$id"])
	}
	definitions := objectAt(t, schemaDocument, "$defs")
	assertPropertyNames(t, "top level", schemaDocument, []string{
		"version", "id", "intent", "trigger", "schemas", "secrets", "nodes", "edges", "on_error",
	})
	nodeDefinition := objectAt(t, definitions, "node")
	assertPropertyNames(t, "node", nodeDefinition, []string{
		"id", "kind", "uses", "effects", "model", "prompt", "in", "out", "rules", "on_fail", "human",
		"idempotency_key", "replay", "retry", "rate_limit", "timeout", "tools", "step_cap", "data_egress", "covers", "verify",
	})
	assertPropertyNames(t, "trigger", objectAt(t, definitions, "trigger"), []string{"type", "cron", "every", "tz"})
	assertPropertyNames(t, "retry", objectAt(t, definitions, "retry"), []string{"on", "max", "backoff", "respect_retry_after"})
	assertPropertyNames(t, "human", objectAt(t, definitions, "human"), []string{"when", "channel", "timeout"})
	assertPropertyNames(t, "verify", objectAt(t, definitions, "verify"), []string{
		"fixtures", "assert", "eval_set", "rubric", "thresholds", "contract_tests", "mutants", "k",
	})
	assertPropertyNames(t, "schemaSubset", objectAt(t, definitions, "schemaSubset"), []string{
		"type", "description", "properties", "required", "items", "enum", "format", "minLength", "maxLength",
	})
	assertSchemaEnums(t, definitions)
	assertEveryObjectIsClosed(t, "#", schemaDocument)
}

// assertSchemaEnums checks the kind, effects, replay, backoff, trigger type and schema type enums.
func assertSchemaEnums(t *testing.T, definitions map[string]any) {
	t.Helper()

	nodeProperties := objectAt(t, objectAt(t, definitions, "node"), "properties")
	assertEnum(t, "node kind", objectAt(t, nodeProperties, "kind"), []string{
		"trigger", "action", "llm", "agent", "transform", "check", "branch", "map", "wait", "human", "store",
	})
	assertEnum(t, "node effects", objectAt(t, nodeProperties, "effects"), []string{"none", "read", "write", "external_write"})
	assertEnum(t, "node replay", objectAt(t, nodeProperties, "replay"), []string{"safe", "unsafe"})
	retryProperties := objectAt(t, objectAt(t, definitions, "retry"), "properties")
	assertEnum(t, "retry backoff", objectAt(t, retryProperties, "backoff"), []string{"exponential", "fixed", "none"})
	triggerProperties := objectAt(t, objectAt(t, definitions, "trigger"), "properties")
	assertEnum(t, "trigger type", objectAt(t, triggerProperties, "type"), []string{"schedule", "webhook", "poll", "manual"})
	schemaProperties := objectAt(t, objectAt(t, definitions, "schemaSubset"), "properties")
	assertEnum(t, "schema type", objectAt(t, schemaProperties, "type"), []string{
		"object", "array", "string", "number", "integer", "boolean", "null",
	})
}

// objectAt returns the JSON object under key, failing the test when it is missing.
func objectAt(t *testing.T, parent map[string]any, key string) map[string]any {
	t.Helper()

	child, isObject := parent[key].(map[string]any)
	if !isObject {
		t.Fatalf("expected an object at %q, got %#v", key, parent[key])
	}
	return child
}

// assertPropertyNames checks that a schema object declares exactly the expected property names.
func assertPropertyNames(t *testing.T, label string, schemaObject map[string]any, expectedNames []string) {
	t.Helper()

	properties := objectAt(t, schemaObject, "properties")
	actualNames := []string{}
	for name := range properties {
		actualNames = append(actualNames, name)
	}
	sortedExpectedNames := append([]string{}, expectedNames...)
	sort.Strings(actualNames)
	sort.Strings(sortedExpectedNames)
	if !reflect.DeepEqual(actualNames, sortedExpectedNames) {
		t.Errorf("%s: expected property names %v, got %v", label, sortedExpectedNames, actualNames)
	}
}

// assertEnum checks that a schema object's enum lists exactly the expected values, in order.
func assertEnum(t *testing.T, label string, schemaObject map[string]any, expectedValues []string) {
	t.Helper()

	enumValues, isList := schemaObject["enum"].([]any)
	if !isList {
		t.Fatalf("%s: expected an enum list, got %#v", label, schemaObject["enum"])
	}
	actualValues := []string{}
	for _, value := range enumValues {
		text, _ := value.(string)
		actualValues = append(actualValues, text)
	}
	if !reflect.DeepEqual(actualValues, expectedValues) {
		t.Errorf("%s: expected enum %v, got %v", label, expectedValues, actualValues)
	}
}

// assertEveryObjectIsClosed walks the whole schema. Every `"type": "object"` with fixed `properties`
// must say `additionalProperties: false`. Map-like objects (no `properties`, a `propertyNames` rule)
// are open on purpose: their keys are user names such as schema names or input names.
func assertEveryObjectIsClosed(t *testing.T, location string, value any) {
	t.Helper()

	switch typedValue := value.(type) {
	case map[string]any:
		_, hasProperties := typedValue["properties"]
		if typedValue["type"] == "object" && hasProperties && !isJSONFalse(typedValue["additionalProperties"]) {
			t.Errorf("%s: expected additionalProperties false, got %#v", location, typedValue["additionalProperties"])
		}
		for key, child := range typedValue {
			assertEveryObjectIsClosed(t, location+"/"+key, child)
		}
	case []any:
		for _, child := range typedValue {
			assertEveryObjectIsClosed(t, location+"/[]", child)
		}
	}
}
