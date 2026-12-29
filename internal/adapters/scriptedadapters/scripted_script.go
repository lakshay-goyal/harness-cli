package scriptedadapters

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// currentScriptSchemaVersion is the only script version the scripted adapters read.
const currentScriptSchemaVersion = 1

// promptExcerptRuneLimit is how many runes of an unmatched prompt the error keeps.
const promptExcerptRuneLimit = 80

// promptExcerptEllipsis marks a prompt that was cut short.
const promptExcerptEllipsis = "…"

// scriptFile is the whole script: the core entries and the judge entries.
type scriptFile struct {
	SchemaVersion int                `json:"schema_version"`
	Core          []scriptCoreEntry  `json:"core"`
	Judge         []scriptJudgeEntry `json:"judge"`
}

// scriptCoreEntry is one scripted answer of the core: either a result or a failure.
type scriptCoreEntry struct {
	Profile        string                `json:"profile"`
	PromptContains string                `json:"prompt_contains"`
	MaxUses        int                   `json:"max_uses"`
	Events         []scriptEvent         `json:"events"`
	ToolCalls      []scriptToolCall      `json:"tool_calls,omitempty"`
	Result         *types.AgentRunResult `json:"result"`
	Failure        *scriptFailure        `json:"failure"`
}

// scriptToolCall is one tool action the scripted model asks for, so tests run the real tool budget without a sidecar.
type scriptToolCall struct {
	ID      string          `json:"id,omitempty"`
	Tool    string          `json:"tool"`
	Input   json.RawMessage `json:"input,omitempty"`
	Result  string          `json:"result,omitempty"`
	IsError bool            `json:"is_error,omitempty"`
}

// scriptJudgeEntry is one scripted answer of the judge: either a result or a failure.
type scriptJudgeEntry struct {
	RubricContains    string             `json:"rubric_contains"`
	MaterialsContains string             `json:"materials_contains"`
	MaxUses           int                `json:"max_uses"`
	Result            *types.JudgeResult `json:"result"`
	Failure           *scriptFailure     `json:"failure"`
}

// scriptEvent is one event the scripted core replays between run_started and usage.
type scriptEvent struct {
	Type string          `json:"type"`
	Data json.RawMessage `json:"data"`
}

// scriptFailure is a scripted failure: the message of the error and the usage spent before it.
type scriptFailure struct {
	Message string      `json:"message"`
	Usage   types.Usage `json:"usage"`
}

// loadScript reads the script file once and checks every rule. Any problem is ErrCoreScriptInvalid.
func loadScript(scriptPath string) (scriptFile, error) {
	// 1. Read the file.
	scriptBytes, err := os.ReadFile(scriptPath)
	if err != nil {
		return scriptFile{}, sharederrors.NewErrCoreScriptInvalid(scriptPath, "cannot read the script: "+err.Error())
	}
	// 2. Decode exactly one JSON value, refusing unknown fields.
	script, reason := decodeScript(scriptBytes)
	if reason != "" {
		return scriptFile{}, sharederrors.NewErrCoreScriptInvalid(scriptPath, reason)
	}
	// 3. Check the version and every entry.
	reason = checkScript(script)
	if reason != "" {
		return scriptFile{}, sharederrors.NewErrCoreScriptInvalid(scriptPath, reason)
	}
	return script, nil
}

// decodeScript turns the bytes into a scriptFile. It returns a reason when they are not one valid script.
func decodeScript(scriptBytes []byte) (scriptFile, string) {
	decoder := json.NewDecoder(bytes.NewReader(scriptBytes))
	decoder.DisallowUnknownFields()

	var script scriptFile
	if err := decoder.Decode(&script); err != nil {
		return scriptFile{}, "not a valid script: " + err.Error()
	}

	// A second value after the script (such as "{} {}") means the file is not one script.
	var extraValue json.RawMessage
	if err := decoder.Decode(&extraValue); err != io.EOF {
		return scriptFile{}, "not a valid script: unexpected data after the script"
	}
	return script, ""
}

// checkScript checks the version and every entry. It returns the first broken rule, or "".
func checkScript(script scriptFile) string {
	if script.SchemaVersion != currentScriptSchemaVersion {
		return "schema_version must be 1"
	}
	for entryIndex, entry := range script.Core {
		if reason := checkCoreEntry(entry); reason != "" {
			return fmt.Sprintf("core entry %d: %s", entryIndex, reason)
		}
	}
	for entryIndex, entry := range script.Judge {
		if reason := checkJudgeEntry(entry); reason != "" {
			return fmt.Sprintf("judge entry %d: %s", entryIndex, reason)
		}
	}
	return ""
}

// checkCoreEntry checks one core entry. It returns the first broken rule, or "".
func checkCoreEntry(entry scriptCoreEntry) string {
	if strings.TrimSpace(entry.Profile) == "" {
		return "profile is required"
	}
	if reason := checkResultOrFailure(entry.Result != nil, entry.Failure); reason != "" {
		return reason
	}
	if entry.Result != nil && strings.TrimSpace(entry.Result.SessionID) == "" {
		return "result session_id is required"
	}
	if entry.Result != nil && !isOneOf(entry.Result.StopReason, coreadapters.StopReasons) {
		return fmt.Sprintf("unknown stop_reason %q", entry.Result.StopReason)
	}
	if entry.MaxUses < 0 {
		return "max_uses must be 0 or more"
	}
	if reason := checkScriptToolCalls(entry.ToolCalls); reason != "" {
		return reason
	}
	return checkScriptEvents(entry.Events)
}

// checkScriptToolCalls checks every scripted tool call names a tool and has valid JSON input.
func checkScriptToolCalls(toolCalls []scriptToolCall) string {
	for index, toolCall := range toolCalls {
		if strings.TrimSpace(toolCall.Tool) == "" {
			return fmt.Sprintf("tool_calls[%d]: tool is required", index)
		}
		trimmedInput := strings.TrimSpace(string(toolCall.Input))
		if trimmedInput != "" && !json.Valid(toolCall.Input) {
			return fmt.Sprintf("tool_calls[%d]: input must be valid JSON", index)
		}
	}
	return ""
}

// checkJudgeEntry checks one judge entry. It returns the first broken rule, or "".
func checkJudgeEntry(entry scriptJudgeEntry) string {
	if reason := checkResultOrFailure(entry.Result != nil, entry.Failure); reason != "" {
		return reason
	}
	if entry.MaxUses < 0 {
		return "max_uses must be 0 or more"
	}
	if entry.Result != nil && !eventadapters.IsJSONObject(entry.Result.VerdictJSON) {
		return "verdict must be a JSON object"
	}
	return ""
}

// checkResultOrFailure checks an entry has exactly one of result and failure, and a failure has a message.
func checkResultOrFailure(hasResult bool, failure *scriptFailure) string {
	hasFailure := failure != nil
	if hasResult == hasFailure {
		return "needs exactly one of result or failure"
	}
	if hasFailure && strings.TrimSpace(failure.Message) == "" {
		return "failure message is required"
	}
	return ""
}

// forgeWrittenEventTypes are the types only Forge itself writes, so a script may not play them.
var forgeWrittenEventTypes = []string{
	eventadapters.EventTypeRunStarted,
	eventadapters.EventTypeUsage,
	eventadapters.EventTypeRunFinished,
	eventadapters.EventTypeOutcomeCheck,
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

// checkScriptEvents checks each scripted event has an allowed type and object data.
func checkScriptEvents(events []scriptEvent) string {
	for eventIndex, event := range events {
		if !isOneOf(event.Type, eventadapters.EventTypes) || isOneOf(event.Type, forgeWrittenEventTypes) {
			return fmt.Sprintf("event type %q is not allowed in a script", event.Type)
		}
		if !eventadapters.IsJSONObject(event.Data) {
			return fmt.Sprintf("event %d data must be a JSON object", eventIndex)
		}
	}
	return ""
}

// isOneOf reports whether value is exactly one of allowedValues.
func isOneOf(value string, allowedValues []string) bool {
	for _, allowedValue := range allowedValues {
		if value == allowedValue {
			return true
		}
	}
	return false
}

// promptExcerpt keeps the first 80 runes of a prompt for an error message, adding "…" when it cut.
func promptExcerpt(prompt string) string {
	promptRunes := []rune(prompt)
	if len(promptRunes) <= promptExcerptRuneLimit {
		return prompt
	}
	return string(promptRunes[:promptExcerptRuneLimit]) + promptExcerptEllipsis
}
