package coreadapters_test

import (
	"encoding/json"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/types"
)

// forgeInternalImportPrefix is the only non-standard import an adapter file may have.
const forgeInternalImportPrefix = "harness_cli/internal/"

// minimumContractFiles is core_adapter.go, judge_adapter.go and events.go.
const minimumContractFiles = 3

// isAllowedAdapterImport reports whether an import is the standard library or Forge's own internal code.
func isAllowedAdapterImport(importPath string) bool {
	if strings.HasPrefix(importPath, forgeInternalImportPrefix) {
		return true
	}
	firstPathElement := strings.Split(importPath, "/")[0]
	if firstPathElement == "harness_cli" {
		return false
	}
	return !strings.Contains(firstPathElement, ".")
}

// T02 (R01, D03): no adapter file imports an SDK or any other outside package.
func TestAdaptersImportOnlyTheStandardLibraryAndForge(t *testing.T) {
	adaptersFolder := filepath.Join("..", "..", "..", "..", "internal", "adapters")
	directoryEntries, err := os.ReadDir(adaptersFolder)
	if err != nil {
		t.Fatalf("could not list the adapters folder: %v", err)
	}

	checkedFiles := 0
	fileSet := token.NewFileSet()
	for _, directoryEntry := range directoryEntries {
		fileName := directoryEntry.Name()
		if directoryEntry.IsDir() || !strings.HasSuffix(fileName, ".go") || strings.HasSuffix(fileName, "_test.go") {
			continue
		}
		parsedFile, err := parser.ParseFile(fileSet, filepath.Join(adaptersFolder, fileName), nil, parser.ImportsOnly)
		if err != nil {
			t.Fatalf("could not parse %s: %v", fileName, err)
		}
		checkedFiles++
		for _, importSpec := range parsedFile.Imports {
			importPath, err := strconv.Unquote(importSpec.Path.Value)
			if err != nil {
				t.Fatalf("could not read an import of %s: %v", fileName, err)
			}
			if !isAllowedAdapterImport(importPath) {
				t.Errorf("%s imports %q; adapters may import only the standard library and %s", fileName, importPath, forgeInternalImportPrefix)
			}
		}
	}

	if checkedFiles < minimumContractFiles {
		t.Errorf("expected at least %d non-test files in internal/adapters, found %d", minimumContractFiles, checkedFiles)
	}
}

// T03 (R01, D23): EventTypes lists the event types once each, in order. S75 row 16b (R11, D35): ablation_applied
// joins the closed list as its 13th entry. Feature 012 slice 2 adds eight types after it; no old position moves.
func TestEventTypesListsEveryTypeOnceInOrder(t *testing.T) {
	expectedEventTypes := []string{
		eventadapters.EventTypeRunStarted,
		eventadapters.EventTypeAssistantText,
		eventadapters.EventTypeToolCall,
		eventadapters.EventTypeToolResult,
		eventadapters.EventTypeGateDecision,
		eventadapters.EventTypeUsage,
		eventadapters.EventTypeRunFinished,
		eventadapters.EventTypeError,
		eventadapters.EventTypePhaseChanged,
		eventadapters.EventTypeQuestion,
		eventadapters.EventTypeAnswer,
		eventadapters.EventTypeOutcomeCheck,
		eventadapters.EventTypeAblationApplied,
		eventadapters.EventTypePhaseStarted,
		eventadapters.EventTypePhaseFinished,
		eventadapters.EventTypeProgress,
		eventadapters.EventTypeModelCall,
		eventadapters.EventTypeRepair,
		eventadapters.EventTypeWaitingForUser,
		eventadapters.EventTypeFrameworkCheck,
		eventadapters.EventTypeToolLimit,
		eventadapters.EventTypeChatTool,
	}

	actualEventTypes := eventadapters.EventTypes

	if len(actualEventTypes) != len(expectedEventTypes) {
		t.Fatalf("expected %d event types, got %d: %v", len(expectedEventTypes), len(actualEventTypes), actualEventTypes)
	}
	seenEventTypes := map[string]bool{}
	for index, eventType := range actualEventTypes {
		if eventType != expectedEventTypes[index] {
			t.Errorf("event type %d: expected %q, got %q", index, expectedEventTypes[index], eventType)
		}
		if seenEventTypes[eventType] {
			t.Errorf("event type %q is listed twice", eventType)
		}
		seenEventTypes[eventType] = true
	}
	if actualEventTypes[12] != "ablation_applied" {
		t.Errorf("expected ablation_applied to stay the 13th type, got %q", actualEventTypes[12])
	}
}

// decodeJSONKeys turns an encoded JSON object into its raw values by key.
func decodeJSONKeys(t *testing.T, encoded []byte) map[string]json.RawMessage {
	t.Helper()
	decoded := map[string]json.RawMessage{}
	if err := json.Unmarshal(encoded, &decoded); err != nil {
		t.Fatalf("could not decode %s: %v", encoded, err)
	}
	return decoded
}

// T04 (R01, D02, edge case E70): the request encodes with snake_case keys and a raw JSON schema.
func TestAgentRunRequestEncodesAsSnakeCaseWithRawSchema(t *testing.T) {
	schemaBytes := []byte(`{"type":"object"}`)
	request := types.AgentRunRequest{
		RunID:            "run-1",
		ProfileName:      "researcher",
		SystemPrompt:     "You research.",
		Prompt:           "facet: legal",
		Model:            "claude-opus-5-5",
		AllowedTools:     []string{"WebFetch"},
		WriteAllowlist:   []string{"research/"},
		MaxTurns:         5,
		TokenBudget:      1000,
		ResumeSessionID:  "sess-1",
		WorkingDirectory: "/tmp/project",
	}
	request.OutputSchemaJSON = schemaBytes

	encodedRequest, err := json.Marshal(request)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	encodedKeys := decodeJSONKeys(t, encodedRequest)
	expectedKeys := []string{
		"run_id", "profile_name", "system_prompt", "prompt", "model", "allowed_tools", "write_allowlist",
		"max_turns", "token_budget", "output_schema", "resume_session_id", "working_directory",
	}
	for _, expectedKey := range expectedKeys {
		if _, found := encodedKeys[expectedKey]; !found {
			t.Errorf("expected key %q in %s", expectedKey, encodedRequest)
		}
	}
	if len(encodedKeys) != len(expectedKeys) {
		t.Errorf("expected exactly %d keys, got %d in %s", len(expectedKeys), len(encodedKeys), encodedRequest)
	}
	if string(encodedKeys["output_schema"]) != `{"type":"object"}` {
		t.Errorf("expected output_schema to be the raw object, got %s", encodedKeys["output_schema"])
	}

	t.Run("empty optional fields are left out (E70)", func(t *testing.T) {
		encodedEmptyRequest, err := json.Marshal(types.AgentRunRequest{RunID: "run-1"})
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		encodedEmptyResult, err := json.Marshal(types.AgentRunResult{SessionID: "sess-1"})
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		requestKeys := decodeJSONKeys(t, encodedEmptyRequest)
		resultKeys := decodeJSONKeys(t, encodedEmptyResult)
		if _, found := requestKeys["output_schema"]; found {
			t.Errorf("expected no output_schema key, got %s", encodedEmptyRequest)
		}
		if _, found := requestKeys["resume_session_id"]; found {
			t.Errorf("expected no resume_session_id key, got %s", encodedEmptyRequest)
		}
		if _, found := resultKeys["structured_output"]; found {
			t.Errorf("expected no structured_output key, got %s", encodedEmptyResult)
		}
	})
}
