package sidecar_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// sessionModelsFields are the fields of one session_models entry.
var sessionModelsFields = []string{"model", "input_tokens", "output_tokens", "thinking_tokens", "cache_read_tokens", "cache_write_tokens"}

// T4: the agent.run result schema describes the optional usage.session_models list and its entries.
func TestAgentRunResultSchemaDescribesSessionModels(t *testing.T) {
	var schema struct {
		Properties struct {
			Usage struct {
				Required   []string `json:"required"`
				Properties map[string]struct {
					Type  string `json:"type"`
					Items struct {
						Required             []string        `json:"required"`
						Properties           map[string]any  `json:"properties"`
						AdditionalProperties json.RawMessage `json:"additionalProperties"`
					} `json:"items"`
				} `json:"properties"`
			} `json:"usage"`
		} `json:"properties"`
	}
	content, readError := os.ReadFile(filepath.Join(protocolFolder, "schemas", "agent.run.result.schema.json"))
	if readError != nil {
		t.Fatalf("expected the schema file, got %v", readError)
	}
	if err := json.Unmarshal(content, &schema); err != nil {
		t.Fatalf("expected JSON, got %v", err)
	}

	sessionModels, described := schema.Properties.Usage.Properties["session_models"]

	if !described || sessionModels.Type != "array" {
		t.Fatalf("expected usage.session_models as an array, got %+v", sessionModels)
	}
	for _, field := range sessionModelsFields {
		if !containsText(sessionModels.Items.Required, field) || sessionModels.Items.Properties[field] == nil {
			t.Errorf("expected %q required and described in the items", field)
		}
	}
	if sessionModels.Items.Properties["thinking_tokens_known"] == nil {
		t.Error("expected thinking_tokens_known described in the session model items")
	}
	if string(sessionModels.Items.AdditionalProperties) != "false" {
		t.Errorf("expected items to refuse extra fields, got %s", sessionModels.Items.AdditionalProperties)
	}
	if containsText(schema.Properties.Usage.Required, "session_models") {
		t.Error("session_models must stay optional: the SDK may give none")
	}
}

// T4: the conformance case 09 exists, carries session_models and is a valid transcript.
func TestConformanceCaseNineCarriesSessionModels(t *testing.T) {
	transcript, err := readTranscriptFile(filepath.Join(protocolFolder, "conformance", "09_agent_run_session_models.json"))

	if err != nil {
		t.Fatalf("expected a readable transcript, got %v", err)
	}
	requireTranscriptHeader(t, transcript)
	resultStep := transcript.Steps[len(transcript.Steps)-1]
	encoded, err := json.Marshal(resultStep.Message)
	if err != nil {
		t.Fatalf("expected the last step as JSON, got %v", err)
	}
	var parsed struct {
		Result struct {
			Usage struct {
				SessionModels []map[string]any `json:"session_models"`
			} `json:"usage"`
		} `json:"result"`
	}
	if err := json.Unmarshal(encoded, &parsed); err != nil || len(parsed.Result.Usage.SessionModels) != 2 {
		t.Errorf("expected two session models in the last step, got %s (%v)", encoded, err)
	}
}

// requireUsageCase reads a conformance case and returns the usage found under the given keys of its step.
func requireUsageCase(t *testing.T, fileName string, stepIndexFromEnd int, keys ...string) map[string]any {
	t.Helper()
	transcript, err := readTranscriptFile(filepath.Join(protocolFolder, "conformance", fileName))
	if err != nil {
		t.Fatalf("expected a readable transcript, got %v", err)
	}
	requireTranscriptHeader(t, transcript)
	encoded, err := json.Marshal(transcript.Steps[len(transcript.Steps)-stepIndexFromEnd].Message)
	if err != nil {
		t.Fatalf("expected the step as JSON, got %v", err)
	}
	found := map[string]any{}
	if err := json.Unmarshal(encoded, &found); err != nil {
		t.Fatalf("expected a JSON object, got %v", err)
	}
	for _, key := range keys {
		inner, isObject := found[key].(map[string]any)
		if !isObject {
			t.Fatalf("expected %q in %s", key, encoded)
		}
		found = inner
	}
	return found
}

// D51: an early end and a normal end both carry the cost the provider named, and agent.abort answers with it.
func TestConformanceCasesCarryReportedCost(t *testing.T) {
	usages := map[string]map[string]any{
		"abort answer":       requireUsageCase(t, "10_agent_abort_usage.json", 2, "result", "usage"),
		"aborted run answer": requireUsageCase(t, "10_agent_abort_usage.json", 1, "error", "data", "usage"),
		"completed run":      requireUsageCase(t, "11_agent_run_reported_cost.json", 1, "result", "usage"),
	}
	for name, usage := range usages {
		reportedCost, isObject := usage["reported_cost"].(map[string]any)
		if !isObject || reportedCost["cost_usd"] != 0.75 {
			t.Errorf("%s: expected a reported cost of 0.75, got %v", name, usage["reported_cost"])
		}
	}
}
