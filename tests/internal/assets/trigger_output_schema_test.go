package assets_test

import (
	"bytes"
	"encoding/json"
	"os"
	"sort"
	"testing"
)

// triggerOutputSchemaPath is where the published TriggerOutput schema lives, relative to this test's folder.
const triggerOutputSchemaPath = "../../../internal/assets/schemas/trigger_output.schema.json"

// runtimeTriggerOutputSchemaPath is the copy the generated trigger test reads inside a compiled product.
const runtimeTriggerOutputSchemaPath = "../../../internal/assets/typescript/runtime/trigger_output.schema.json"

// T2 (slice 14a): the trigger output is a published JSON Schema with exactly the five fields every trigger gives
// (L0-15 of slice 25 checks specs against it; the generated trigger test compares with it).
func TestTriggerOutputSchemaIsPublishedWithTheFiveFields(t *testing.T) {
	schemaBytes, readError := os.ReadFile(triggerOutputSchemaPath)
	if readError != nil {
		t.Fatalf("the TriggerOutput schema must exist at %s: %v", triggerOutputSchemaPath, readError)
	}

	var schema struct {
		Type                 string                    `json:"type"`
		Required             []string                  `json:"required"`
		AdditionalProperties *bool                     `json:"additionalProperties"`
		Properties           map[string]map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(schemaBytes, &schema); err != nil {
		t.Fatalf("the schema must be valid JSON: %v", err)
	}

	expectedFields := []string{"fired_at", "run_date", "run_id", "window_end", "window_start"}
	if schema.Type != "object" {
		t.Errorf("expected type object, got %q", schema.Type)
	}
	sort.Strings(schema.Required)
	if len(schema.Required) != len(expectedFields) {
		t.Fatalf("expected %v to be required, got %v", expectedFields, schema.Required)
	}
	for index, field := range expectedFields {
		if schema.Required[index] != field {
			t.Errorf("expected required field %q at %d, got %q", field, index, schema.Required[index])
		}
		if schema.Properties[field]["type"] != "string" {
			t.Errorf("expected %s to be a string, got %v", field, schema.Properties[field]["type"])
		}
	}
	if schema.AdditionalProperties == nil || *schema.AdditionalProperties {
		t.Error("expected additionalProperties to be false, so a wrong field name is found")
	}
	if schema.Properties["run_date"]["format"] != "date" {
		t.Errorf("expected run_date to have format date, got %v", schema.Properties["run_date"]["format"])
	}
}

// T4 (slice 14a): the runtime copy the generated trigger test validates against must not drift from the published
// TriggerOutput schema.
func TestRuntimeTriggerOutputSchemaMatchesThePublishedSchema(t *testing.T) {
	published, publishedError := os.ReadFile(triggerOutputSchemaPath)
	runtimeCopy, runtimeError := os.ReadFile(runtimeTriggerOutputSchemaPath)
	if publishedError != nil {
		t.Fatalf("cannot read published schema: %v", publishedError)
	}
	if runtimeError != nil {
		t.Fatalf("the generated trigger test needs the runtime copy at %s: %v", runtimeTriggerOutputSchemaPath, runtimeError)
	}
	if !bytes.Equal(published, runtimeCopy) {
		t.Fatal("internal/assets/typescript/runtime/trigger_output.schema.json drifted from internal/assets/schemas/trigger_output.schema.json")
	}
}
