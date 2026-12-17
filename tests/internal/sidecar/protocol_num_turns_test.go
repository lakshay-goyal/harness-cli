package sidecar_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// T6 (S08-025): the agent.run result schema describes num_turns, and every conformance transcript that has an
// agent.run result says it. The sidecars' fake SDK answers num_turns 1, so the transcripts expect 1 (or $any_number).

// T6: the schema lists num_turns as a non-negative integer and stays closed to other fields.
func TestAgentRunResultSchemaDescribesNumTurns(t *testing.T) {
	var schema struct {
		Required             []string                  `json:"required"`
		Properties           map[string]map[string]any `json:"properties"`
		AdditionalProperties json.RawMessage           `json:"additionalProperties"`
	}
	content, readError := os.ReadFile(filepath.Join(protocolFolder, "schemas", "agent.run.result.schema.json"))
	if readError != nil {
		t.Fatalf("expected the schema file, got %v", readError)
	}
	if err := json.Unmarshal(content, &schema); err != nil {
		t.Fatalf("expected JSON, got %v", err)
	}

	numTurns, described := schema.Properties["num_turns"]

	if !described || numTurns["type"] != "integer" || numTurns["minimum"] != float64(0) {
		t.Errorf("expected num_turns as an integer with minimum 0, got %v", numTurns)
	}
	if string(schema.AdditionalProperties) != "false" {
		t.Errorf("expected the result schema to stay closed, got %s", schema.AdditionalProperties)
	}
	if containsText(schema.Required, "num_turns") {
		t.Error("num_turns must stay optional: a sidecar older than slice 2 does not send it")
	}
}

// T6: each agent.run result step of each transcript carries num_turns.
func TestConformanceTranscriptsCarryNumTurnsInEveryAgentRunResult(t *testing.T) {
	transcriptPaths, err := filepath.Glob(filepath.Join(protocolFolder, "conformance", "*.json"))
	if err != nil || len(transcriptPaths) == 0 {
		t.Fatalf("expected transcripts, got %v, %v", transcriptPaths, err)
	}
	checkedResults := 0
	for _, transcriptPath := range transcriptPaths {
		transcript, err := readTranscriptFile(transcriptPath)
		if err != nil {
			t.Fatalf("could not read %s: %v", transcriptPath, err)
		}
		for stepIndex, step := range transcript.Steps {
			result, isResult := step.Message["result"].(map[string]any)
			if step.From != "sidecar" || !isResult || result["stop_reason"] == nil || result["session_id"] == nil {
				continue
			}
			checkedResults++
			numTurns, found := result["num_turns"]
			if !found || (numTurns != float64(1) && numTurns != placeholderAnyNumber) {
				t.Errorf("%s step %d: expected num_turns 1 or %s, got %v", filepath.Base(transcriptPath), stepIndex, placeholderAnyNumber, numTurns)
			}
		}
	}
	if checkedResults == 0 {
		t.Error("expected at least one agent.run result in the transcripts")
	}
}
