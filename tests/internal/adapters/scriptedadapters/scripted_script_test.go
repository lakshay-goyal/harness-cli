package scriptedadapters_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/scriptedadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/testutil"
)

// scriptsFolder holds the shared script fixtures (spec §4.9).
const scriptsFolder = "../../../../internal/testutil/testdata/scripts"

// testModel is the model every scripted request asks for.
const testModel = "claude-opus-5-5"

// fixturePath returns the path of one shared script fixture.
func fixturePath(fixtureName string) string {
	return filepath.Join(scriptsFolder, fixtureName)
}

// writeScriptFile writes a script into a fresh temporary folder and returns its path.
func writeScriptFile(t *testing.T, scriptContent string) string {
	t.Helper()
	scriptPath := filepath.Join(t.TempDir(), "script.json")
	if err := os.WriteFile(scriptPath, []byte(scriptContent), 0o644); err != nil {
		t.Fatalf("could not write the script: %v", err)
	}
	return scriptPath
}

// coreEntryJSON builds one core entry with a result and no scripted events.
func coreEntryJSON(profile string, promptContains string, maxUses int, sessionID string) string {
	return fmt.Sprintf(`{"profile":%q,"prompt_contains":%q,"max_uses":%d,"result":{"session_id":%q,"final_text":"done",`+
		`"stop_reason":"completed","num_turns":1,"usage":{"model":"","input_tokens":10,"output_tokens":5,`+
		`"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0.01}}}`, profile, promptContains, maxUses, sessionID)
}

// scriptWithCoreEntries builds a version 1 script from core entries.
func scriptWithCoreEntries(entries ...string) string {
	return `{"schema_version":1,"core":[` + strings.Join(entries, ",") + `]}`
}

// scriptWithJudgeEntries builds a version 1 script from judge entries.
func scriptWithJudgeEntries(entries ...string) string {
	return `{"schema_version":1,"judge":[` + strings.Join(entries, ",") + `]}`
}

// coreRequest builds a request for one profile and prompt.
func coreRequest(profileName string, prompt string) coreadapters.AgentRunRequest {
	return coreadapters.AgentRunRequest{RunID: "run-1", ProfileName: profileName, Prompt: prompt, Model: testModel}
}

// loadCore builds a scripted core and stops the test when the script does not load.
func loadCore(t *testing.T, scriptPath string) coreadapters.CoreAdapter {
	t.Helper()
	core, err := scriptedadapters.NewScriptedCoreAdapter(scriptPath)
	if err != nil {
		t.Fatalf("expected the script %s to load, got %v", scriptPath, err)
	}
	return core
}

// eventTypesOf lists the types of the events in order.
func eventTypesOf(events []eventadapters.Event) []string {
	eventTypes := []string{}
	for _, event := range events {
		eventTypes = append(eventTypes, event.Type)
	}
	return eventTypes
}

// compactJSON removes the spaces from raw JSON so two encodings can be compared.
func compactJSON(t *testing.T, rawJSON []byte) string {
	t.Helper()
	var compacted bytes.Buffer
	if err := json.Compact(&compacted, rawJSON); err != nil {
		t.Fatalf("could not compact %s: %v", rawJSON, err)
	}
	return compacted.String()
}

// assertScriptInvalid checks the error is ErrCoreScriptInvalid for that path, with that reason, exit 2.
func assertScriptInvalid(t *testing.T, err error, expectedPath string, expectedReason string, reasonIsPrefix bool) {
	t.Helper()
	var scriptInvalidError *sharederrors.ErrCoreScriptInvalid
	if !errors.As(err, &scriptInvalidError) {
		t.Fatalf("expected ErrCoreScriptInvalid, got %v", err)
	}
	if scriptInvalidError.Path != expectedPath {
		t.Errorf("expected path %q, got %q", expectedPath, scriptInvalidError.Path)
	}
	if reasonIsPrefix && !strings.HasPrefix(scriptInvalidError.Reason, expectedReason) {
		t.Errorf("expected reason to start with %q, got %q", expectedReason, scriptInvalidError.Reason)
	}
	if !reasonIsPrefix && scriptInvalidError.Reason != expectedReason {
		t.Errorf("expected reason %q, got %q", expectedReason, scriptInvalidError.Reason)
	}
	if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, sharederrors.ExitCodeFor(err))
	}
}

// validResultJSON is a result that passes every load rule.
const validResultJSON = `{"session_id":"sess-1","final_text":"x","stop_reason":"completed","num_turns":1,` +
	`"usage":{"model":"","input_tokens":0,"output_tokens":0,"cache_read_tokens":0,"cache_write_tokens":0,"cost_usd":0}}`

// coreEntryWithEvent builds a valid builder entry with one scripted event.
func coreEntryWithEvent(eventType string, eventData string) string {
	return `{"profile":"builder","prompt_contains":"","events":[{"type":"` + eventType + `","data":` + eventData + `}],"result":` + validResultJSON + `}`
}

// T07 (R04, R05, edge cases E01–E03, E06, E38): every load rule of §4.5 gives its exact reason, exit 2 and no adapter.
func TestScriptedCoreRejectsInvalidScripts(t *testing.T) {
	validBuilderEntry := `{"profile":"builder","prompt_contains":"","result":` + validResultJSON + `}`
	testCases := []struct {
		name           string
		fixtureName    string
		scriptContent  string
		missingFile    bool
		expectedReason string
		reasonIsPrefix bool
	}{
		{name: "missing file (E03)", missingFile: true, expectedReason: "cannot read the script: ", reasonIsPrefix: true},
		{name: "not JSON", scriptContent: `{`, expectedReason: "not a valid script: ", reasonIsPrefix: true},
		{name: "unknown field prompt_contain (E02)", fixtureName: "invalid_unknown_field.json", expectedReason: `not a valid script: json: unknown field "prompt_contain"`, reasonIsPrefix: true},
		{name: "schema_version 2", fixtureName: "invalid_schema_version.json", expectedReason: "schema_version must be 1"},
		{name: "empty object has no schema_version (E01)", scriptContent: `{}`, expectedReason: "schema_version must be 1"},
		{name: "schema_version 0", scriptContent: `{"schema_version":0}`, expectedReason: "schema_version must be 1"},
		{name: "schema_version is a string (E06)", scriptContent: `{"schema_version":"1"}`, expectedReason: "not a valid script: ", reasonIsPrefix: true},
		{
			name:           "second core entry without a profile",
			scriptContent:  scriptWithCoreEntries(validBuilderEntry, `{"profile":"  ","result":`+validResultJSON+`}`),
			expectedReason: "core entry 1: profile is required",
		},
		{
			name:           "both result and failure",
			scriptContent:  scriptWithCoreEntries(`{"profile":"builder","result":` + validResultJSON + `,"failure":{"message":"boom"}}`),
			expectedReason: "core entry 0: needs exactly one of result or failure",
		},
		{
			name:           "neither result nor failure",
			scriptContent:  scriptWithCoreEntries(`{"profile":"builder"}`),
			expectedReason: "core entry 0: needs exactly one of result or failure",
		},
		{
			name:           "blank failure message",
			scriptContent:  scriptWithCoreEntries(`{"profile":"builder","failure":{"message":"  "}}`),
			expectedReason: "core entry 0: failure message is required",
		},
		{
			name:           "blank result session_id",
			scriptContent:  scriptWithCoreEntries(`{"profile":"builder","result":{"session_id":" ","stop_reason":"completed"}}`),
			expectedReason: "core entry 0: result session_id is required",
		},
		{
			name:           "unknown stop_reason",
			scriptContent:  scriptWithCoreEntries(`{"profile":"builder","result":{"session_id":"sess-1","stop_reason":"done"}}`),
			expectedReason: `core entry 0: unknown stop_reason "done"`,
		},
		{
			name:           "negative max_uses",
			scriptContent:  scriptWithCoreEntries(`{"profile":"builder","max_uses":-1,"result":` + validResultJSON + `}`),
			expectedReason: "core entry 0: max_uses must be 0 or more",
		},
		{name: "scripted run_started event", scriptContent: scriptWithCoreEntries(coreEntryWithEvent("run_started", `{}`)), expectedReason: `core entry 0: event type "run_started" is not allowed in a script`},
		{name: "scripted usage event", scriptContent: scriptWithCoreEntries(coreEntryWithEvent("usage", `{}`)), expectedReason: `core entry 0: event type "usage" is not allowed in a script`},
		{name: "scripted run_finished event", scriptContent: scriptWithCoreEntries(coreEntryWithEvent("run_finished", `{}`)), expectedReason: `core entry 0: event type "run_finished" is not allowed in a script`},
		{name: "scripted outcome_check event (E38)", scriptContent: scriptWithCoreEntries(coreEntryWithEvent("outcome_check", `{}`)), expectedReason: `core entry 0: event type "outcome_check" is not allowed in a script`},
		{name: "unknown event type", scriptContent: scriptWithCoreEntries(coreEntryWithEvent("chat", `{}`)), expectedReason: `core entry 0: event type "chat" is not allowed in a script`},
		{
			name: "second event data is not an object",
			scriptContent: scriptWithCoreEntries(`{"profile":"builder","events":[{"type":"assistant_text","data":{"text":"a"}},` +
				`{"type":"assistant_text","data":"hi"}],"result":` + validResultJSON + `}`),
			expectedReason: "core entry 0: event 1 data must be a JSON object",
		},
		{
			name:           "judge verdict is not an object",
			scriptContent:  scriptWithJudgeEntries(`{"rubric_contains":"","materials_contains":"","result":{"verdict":[1],"model_family":"gpt"}}`),
			expectedReason: "judge entry 0: verdict must be a JSON object",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			scriptPath := filepath.Join(t.TempDir(), "does-not-exist.json")
			if testCase.fixtureName != "" {
				scriptPath = fixturePath(testCase.fixtureName)
			}
			if testCase.scriptContent != "" {
				scriptPath = writeScriptFile(t, testCase.scriptContent)
			}

			core, err := scriptedadapters.NewScriptedCoreAdapter(scriptPath)

			if core != nil {
				t.Errorf("expected no adapter, got %v", core)
			}
			assertScriptInvalid(t, err, scriptPath, testCase.expectedReason, testCase.reasonIsPrefix)
		})
	}

	t.Run("a path with spaces loads normally (E03)", func(t *testing.T) {
		folderWithSpaces := filepath.Join(t.TempDir(), "my scripts")
		if err := os.MkdirAll(folderWithSpaces, 0o755); err != nil {
			t.Fatalf("could not make the folder: %v", err)
		}
		scriptPath := filepath.Join(folderWithSpaces, "core script.json")
		if err := os.WriteFile(scriptPath, []byte(scriptWithCoreEntries(validBuilderEntry)), 0o644); err != nil {
			t.Fatalf("could not write the script: %v", err)
		}

		core, err := scriptedadapters.NewScriptedCoreAdapter(scriptPath)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if core == nil {
			t.Fatal("expected an adapter, got nil")
		}
	})
}

// T35 (R05, edge case E04): an empty, truncated or two-value script is not a valid script.
func TestScriptedCoreRejectsEmptyTruncatedAndTrailingDataScripts(t *testing.T) {
	testCases := []struct {
		name          string
		scriptContent string
	}{
		{name: "empty file", scriptContent: ""},
		{name: "truncated script", scriptContent: `{"schema_version":1,"core":[`},
		{name: "trailing data after the first value", scriptContent: `{"schema_version":1} {}`},
		{name: "trailing garbage after the first value", scriptContent: `{"schema_version":1} x`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			scriptPath := writeScriptFile(t, testCase.scriptContent)

			core, err := scriptedadapters.NewScriptedCoreAdapter(scriptPath)

			if core != nil {
				t.Errorf("expected no adapter, got %v", core)
			}
			assertScriptInvalid(t, err, scriptPath, "not a valid script: ", true)
		})
	}
}

// T36 (R04, edge case E05): a relative script path resolves against the working folder once, at load.
func TestScriptedCoreLoadsARelativeScriptPathOnce(t *testing.T) {
	scriptFolder := t.TempDir()
	scriptContent := scriptWithCoreEntries(coreEntryJSON("builder", "", 0, "sess-relative"))
	if err := os.WriteFile(filepath.Join(scriptFolder, "relative.json"), []byte(scriptContent), 0o644); err != nil {
		t.Fatalf("could not write the script: %v", err)
	}
	t.Chdir(scriptFolder)
	core := loadCore(t, "relative.json")
	t.Chdir(t.TempDir())

	result, err := core.Run(context.Background(), coreRequest("builder", "any prompt"), &testutil.RecordingEventSink{})

	if err != nil {
		t.Fatalf("expected the script read at load to still serve calls, got %v", err)
	}
	if result.SessionID != "sess-relative" {
		t.Errorf("expected session sess-relative, got %q", result.SessionID)
	}
}

// T37 (R05, edge cases E07, E08): judge entries break the §4.5 rules with the prefix "judge entry <i>:".
func TestScriptedJudgeRejectsInvalidJudgeEntries(t *testing.T) {
	validJudgeResult := `{"verdict":{"pass":true},"model_family":"gpt"}`
	validJudgeEntry := `{"rubric_contains":"","materials_contains":"","result":` + validJudgeResult + `}`
	testCases := []struct {
		name           string
		judgeEntry     string
		expectedReason string
	}{
		{name: "both result and failure", judgeEntry: `{"result":` + validJudgeResult + `,"failure":{"message":"boom"}}`, expectedReason: "judge entry 1: needs exactly one of result or failure"},
		{name: "neither result nor failure", judgeEntry: `{"rubric_contains":"x"}`, expectedReason: "judge entry 1: needs exactly one of result or failure"},
		{name: "blank failure message", judgeEntry: `{"failure":{"message":" "}}`, expectedReason: "judge entry 1: failure message is required"},
		{name: "negative max_uses", judgeEntry: `{"max_uses":-1,"result":` + validJudgeResult + `}`, expectedReason: "judge entry 1: max_uses must be 0 or more"},
		{name: "verdict is null", judgeEntry: `{"result":{"verdict":null,"model_family":"gpt"}}`, expectedReason: "judge entry 1: verdict must be a JSON object"},
		{name: "verdict is an array", judgeEntry: `{"result":{"verdict":[true],"model_family":"gpt"}}`, expectedReason: "judge entry 1: verdict must be a JSON object"},
		{name: "verdict is missing", judgeEntry: `{"result":{"model_family":"gpt"}}`, expectedReason: "judge entry 1: verdict must be a JSON object"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			scriptPath := writeScriptFile(t, scriptWithJudgeEntries(validJudgeEntry, testCase.judgeEntry))

			judge, err := scriptedadapters.NewScriptedJudgeAdapter(scriptPath)

			if judge != nil {
				t.Errorf("expected no adapter, got %v", judge)
			}
			assertScriptInvalid(t, err, scriptPath, testCase.expectedReason, false)
		})
	}
}
