package design_test

import (
	"encoding/json"
	"reflect"
	"regexp"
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
		"version", "id", "intent", "target", "trigger", "schemas", "secrets", "nodes", "edges", "on_error",
	})
	nodeDefinition := objectAt(t, definitions, "node")
	assertPropertyNames(t, "node", nodeDefinition, []string{
		"id", "kind", "block", "settings", "role", "goal", "backstory", "uses", "effects", "model", "prompt", "in", "out", "rules", "on_fail", "human",
		"idempotency_key", "replay", "retry", "rate_limit", "timeout", "tools", "step_cap", "data_egress", "covers", "verify",
	})
	assertPropertyNames(t, "trigger", objectAt(t, definitions, "trigger"), []string{"type", "cron", "every", "tz"})
	assertPropertyNames(t, "retry", objectAt(t, definitions, "retry"), []string{"on", "max", "backoff", "respect_retry_after"})
	assertPropertyNames(t, "human", objectAt(t, definitions, "human"), []string{"when", "channel", "timeout", "policy", "shows"})
	assertPropertyNames(t, "verify", objectAt(t, definitions, "verify"), []string{
		"fixtures", "assert", "eval_set", "rubric", "thresholds", "contract_tests", "mutants", "k",
	})
	assertPropertyNames(t, "schemaSubset", objectAt(t, definitions, "schemaSubset"), []string{
		"type", "description", "properties", "required", "items", "enum", "format", "minLength", "maxLength",
	})
	assertSchemaEnums(t, definitions)
	assertEveryObjectIsClosed(t, "#", schemaDocument)
}

// The schema says what the typescript compiler (the default build target) accepts, wherever a schema can say it,
// so a spec that passes the schema and lint also compiles. The architect's output schema copies this schema.
// Only rules that name other nodes (earlier nodes, direct successors, existing llm schemas) stay compile-only.
// A store node's key is the hash of its idempotency_key parts, so without one every run shares one key.
func TestWorkflowSpecSchemaSaysWhatTheTypeScriptCompilerAccepts(t *testing.T) {
	var schemaDocument map[string]any
	requireNoErrorInSchemaTest(t, json.Unmarshal(assets.WorkflowSpecSchemaJSON, &schemaDocument))
	definitions := objectAt(t, schemaDocument, "$defs")
	nodeDefinition := objectAt(t, definitions, "node")
	nodeProperties := objectAt(t, nodeDefinition, "properties")
	retryProperties := objectAt(t, objectAt(t, definitions, "retry"), "properties")
	verifyProperties := objectAt(t, objectAt(t, definitions, "verify"), "properties")
	const partPattern = `(run_id|[a-z][a-z0-9_]*\.out(\.[A-Za-z_][A-Za-z0-9_]*)?)`

	checks := []struct {
		name     string
		actual   any
		expected any
	}{
		{"in binding", objectAt(t, nodeProperties, "in")["additionalProperties"],
			map[string]any{"type": "string", "pattern": `^[a-z][a-z0-9_]*\.out(?:\.[A-Za-z_][A-Za-z0-9_]*)+(?:\?)?$|^[a-z][a-z0-9_]*\.out$`}},
		{"idempotency_key", nodeProperties["idempotency_key"],
			map[string]any{"type": "string", "pattern": `^(` + partPattern + `|sha256\(\s*` + partPattern + `(\s*,\s*` + partPattern + `)*\s*\))$`}},
		{"on_fail", nodeProperties["on_fail"], map[string]any{"type": "string", "pattern": `^(stop|route\([a-z][a-z0-9_]*\))$`}},
		{"retry on", retryProperties["on"], map[string]any{"type": "array", "items": map[string]any{"type": "string", "pattern": `^(429|5xx|timeout|5[0-9][0-9])$`}}},
		{"retry max", retryProperties["max"], map[string]any{"type": "integer", "minimum": float64(0), "maximum": float64(10)}},
		{"action uses", schemaConditionFor(t, nodeDefinition, "kind", "action")["properties"],
			map[string]any{"uses": map[string]any{"type": "string", "pattern": "^mcp:[a-z0-9][a-z0-9-]*/[A-Za-z0-9][A-Za-z0-9_-]*$"}}},
		{"verify assert", verifyProperties["assert"], map[string]any{"type": "array", "items": map[string]any{"type": "string",
			"pattern": `^out(\.[A-Za-z_][A-Za-z0-9_]*)* +(==|!=) +('[^']*'|-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?|true|false|null)$`}}},
		{"verify fixtures", verifyProperties["fixtures"], map[string]any{"type": "array", "items": map[string]any{"type": "string",
			"pattern": `^([a-z0-9][a-z0-9_-]{0,63}|tests/fixtures/([A-Za-z0-9_-][A-Za-z0-9_.-]*/)*[A-Za-z0-9_-][A-Za-z0-9_.-]*\.json)$`}}},
		{"writes need a key", schemaConditionFor(t, nodeDefinition, "effects", "write")["required"], []any{"idempotency_key"}},
		{"store nodes need a key", schemaConditionFor(t, nodeDefinition, "kind", "store")["required"], []any{"idempotency_key"}},
	}
	for _, check := range checks {
		if !reflect.DeepEqual(check.actual, check.expected) {
			t.Errorf("%s: expected %v, got %v", check.name, check.expected, check.actual)
		}
	}
}

// T4: both published schemas accept an optional binding like send.out.error? and refuse draft.out?.
func TestOutputSchemasAcceptOptionalBindings(t *testing.T) {
	for name, schemaJSON := range map[string][]byte{
		"workflow spec":    assets.WorkflowSpecSchemaJSON,
		"variant proposal": assets.VariantProposalSchemaJSON,
	} {
		t.Run(name, func(t *testing.T) {
			var schema map[string]any
			requireNoErrorInSchemaTest(t, json.Unmarshal(schemaJSON, &schema))
			var pattern string
			if name == "workflow spec" {
				node := objectAt(t, objectAt(t, schema, "$defs"), "node")
				pattern = objectAt(t, objectAt(t, node, "properties"), "in")["additionalProperties"].(map[string]any)["pattern"].(string)
			} else {
				pattern = findInPattern(schema)
			}
			if pattern == "" {
				t.Fatalf("%s schema has no input binding pattern", name)
			}
			re := regexp.MustCompile(pattern)
			for _, good := range []string{"send.out", "send.out.error", "send.out.error?"} {
				if !re.MatchString(good) {
					t.Errorf("%s pattern refuses %q", name, good)
				}
			}
			if re.MatchString("send.out?") {
				t.Errorf("%s pattern accepts send.out?", name)
			}
		})
	}
}

func findInPattern(value any) string {
	typed, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	if in, ok := typed["in"].(map[string]any); ok {
		if props, ok := in["additionalProperties"].(map[string]any); ok {
			if pattern, ok := props["pattern"].(string); ok {
				return pattern
			}
		}
	}
	for _, child := range typed {
		if found := findInPattern(child); found != "" {
			return found
		}
	}
	return ""
}

// schemaConditionFor returns the "then" of the node's allOf entry whose "if" names the property and value
// (as a const, or inside an enum). It fails the test when there is none.
func schemaConditionFor(t *testing.T, nodeDefinition map[string]any, propertyName string, value string) map[string]any {
	t.Helper()
	conditions, _ := nodeDefinition["allOf"].([]any)
	for _, condition := range conditions {
		conditionObject, _ := condition.(map[string]any)
		ifObject, _ := conditionObject["if"].(map[string]any)
		ifProperties, _ := ifObject["properties"].(map[string]any)
		property, _ := ifProperties[propertyName].(map[string]any)
		enumValues, _ := property["enum"].([]any)
		if property["const"] == value || slicesContainsAny(enumValues, value) {
			thenObject, _ := conditionObject["then"].(map[string]any)
			return thenObject
		}
	}
	t.Fatalf("expected an allOf entry for %s %q", propertyName, value)
	return nil
}

// slicesContainsAny reports whether a decoded JSON list holds the string value.
func slicesContainsAny(values []any, value string) bool {
	for _, candidate := range values {
		if candidate == value {
			return true
		}
	}
	return false
}

// requireNoErrorInSchemaTest stops the test when the schema cannot be decoded.
func requireNoErrorInSchemaTest(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatalf("the embedded schema is not JSON: %v", err)
	}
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

// B2: every kind-specific condition of both published schemas skips a node that names a block.
func TestBlockNodesAreExemptFromKindConditionsInBothSchemas(t *testing.T) {
	for _, label := range []string{"workflow spec", "variant proposal"} {
		raw := assets.WorkflowSpecSchemaJSON
		if label == "variant proposal" {
			raw = assets.VariantProposalSchemaJSON
		}
		var schemaDocument map[string]any
		requireNoErrorInSchemaTest(t, json.Unmarshal(raw, &schemaDocument))
		nodeDefinition := objectAt(t, objectAt(t, schemaDocument, "$defs"), "node")
		conditions, ok := nodeDefinition["allOf"].([]any)
		if !ok || len(conditions) == 0 {
			t.Fatalf("%s: expected node allOf conditions", label)
		}
		for _, condition := range conditions {
			conditionObject := condition.(map[string]any)
			ifObject := conditionObject["if"].(map[string]any)
			notObject, hasNot := ifObject["not"].(map[string]any)
			requiresBlock := false
			if hasNot {
				if required, ok := notObject["required"].([]any); ok {
					for _, item := range required {
						if item == "block" {
							requiresBlock = true
						}
					}
				}
			}
			if !requiresBlock {
				t.Errorf("%s: kind condition %v does not exempt block nodes in if.not.required", label, ifObject)
			}
			if thenObject, ok := conditionObject["then"].(map[string]any); ok {
				if _, hasThenNot := thenObject["not"]; hasThenNot {
					t.Errorf("%s: then must not carry not.required block: %v", label, thenObject)
				}
			}
		}
	}
}
