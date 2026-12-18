package sidecar_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sidecar "harness_cli/internal/sidecar"
)

// jsonSchemaDraft202012 is the $schema every protocol schema declares (spec R01).
const jsonSchemaDraft202012 = "https://json-schema.org/draft/2020-12/schema"

// reservedTestMethod is the method no host announces; every host answers it with -32001 (D15).
const reservedTestMethod = "test.not_a_capability"

// protocolMethod is one row of spec §4.2: the method and its required (bold) fields.
type protocolMethod struct {
	name                 string
	hasResult            bool
	requiredParamsFields []string
	requiredResultFields []string
}

// protocolMethods is spec §4.2.
var protocolMethods = []protocolMethod{
	{
		name: "sidecar.hello", hasResult: true,
		requiredParamsFields: []string{"forge_version", "protocol_version"},
		requiredResultFields: []string{"protocol_version", "language", "sdk_version", "capabilities"},
	},
	{
		name: "agent.run", hasResult: true,
		requiredParamsFields: []string{"run_id", "phase", "profile_name", "prompt", "model"},
		requiredResultFields: []string{"session_id", "usage", "stop_reason"},
	},
	{
		name: "agent.fork", hasResult: true,
		requiredParamsFields: []string{"session_id"},
		requiredResultFields: []string{"session_id"},
	},
	{
		name: "agent.abort", hasResult: true,
		requiredParamsFields: []string{"run_id"},
		requiredResultFields: []string{"aborted"},
	},
	{
		name: "text.extract", hasResult: true,
		requiredParamsFields: []string{"html", "url"},
		requiredResultFields: []string{"text"},
	},
	{
		name: "sidecar.shutdown", hasResult: true,
	},
	{
		name: "agent.event", hasResult: false,
		requiredParamsFields: []string{"run_id", "event"},
	},
	{
		name: "gate.decide_tool_call", hasResult: true,
		requiredParamsFields: []string{"run_id", "phase", "profile_name", "tool_name", "input_json"},
		requiredResultFields: []string{"allow", "capture", "rule", "reason"},
	},
	{
		name: "tool.call", hasResult: true,
		requiredParamsFields: []string{"run_id", "tool_name", "input_json"},
		requiredResultFields: []string{"text"},
	},
}

// expectedTranscriptFiles is the transcript set of spec §4.6.
var expectedTranscriptFiles = []string{
	"01_hello.json",
	"02_agent_run_with_events.json",
	"03_gate_deny.json",
	"04_gate_error_denies.json",
	"05_agent_abort.json",
	"06_capability_not_supported.json",
	"07_malformed_line.json",
	"08_shutdown.json",
	"12_hello_sdk_not_installed.json",
	"13_hello_sdk_incomplete.json",
	"14_tool_call.json",
}

// jsonSchemaFile is the part of a JSON Schema file the tests read.
type jsonSchemaFile struct {
	Schema               string                     `json:"$schema"`
	Type                 string                     `json:"type"`
	Required             []string                   `json:"required"`
	Properties           map[string]json.RawMessage `json:"properties"`
	AdditionalProperties *bool                      `json:"additionalProperties"`
}

// readSchemaFile reads one schema file from sidecars/protocol/schemas.
func readSchemaFile(t *testing.T, fileName string) jsonSchemaFile {
	t.Helper()
	content, err := os.ReadFile(filepath.Join(protocolFolder, "schemas", fileName))
	if err != nil {
		t.Fatalf("expected schema %s, got %v", fileName, err)
	}
	var schema jsonSchemaFile
	if err := json.Unmarshal(content, &schema); err != nil {
		t.Fatalf("expected %s to be JSON, got %v", fileName, err)
	}
	return schema
}

// requireSchemaListsFields fails unless the schema requires and describes every field.
func requireSchemaListsFields(t *testing.T, fileName string, schema jsonSchemaFile, fields []string) {
	t.Helper()
	for _, field := range fields {
		if !containsText(schema.Required, field) {
			t.Errorf("%s: expected %q in required, got %v", fileName, field, schema.Required)
		}
		if _, found := schema.Properties[field]; !found {
			t.Errorf("%s: expected %q in properties", fileName, field)
		}
	}
}

// containsText reports whether the list holds the text.
func containsText(list []string, text string) bool {
	for _, item := range list {
		if item == text {
			return true
		}
	}
	return false
}

// T03 (R01): every method of spec §4.2 has a params schema (and a result schema), all draft 2020-12.
func TestProtocolHasSchemasForEveryMethod(t *testing.T) {
	for _, method := range protocolMethods {
		t.Run(method.name, func(t *testing.T) {
			paramsFileName := method.name + ".params.schema.json"

			paramsSchema := readSchemaFile(t, paramsFileName)

			if paramsSchema.Schema != jsonSchemaDraft202012 || paramsSchema.Type != "object" {
				t.Errorf("%s: expected an object schema of draft 2020-12, got $schema %q type %q", paramsFileName, paramsSchema.Schema, paramsSchema.Type)
			}
			if paramsSchema.AdditionalProperties != nil && !*paramsSchema.AdditionalProperties {
				t.Errorf("%s: params schemas must allow extra fields", paramsFileName)
			}
			requireSchemaListsFields(t, paramsFileName, paramsSchema, method.requiredParamsFields)
			requireResultSchema(t, method)
		})
	}
	t.Run("envelope and every schema file are draft 2020-12", requireEverySchemaFileIsDraft202012)
}

// requireResultSchema checks the result schema of a method, or that a notification has none.
func requireResultSchema(t *testing.T, method protocolMethod) {
	t.Helper()
	resultFileName := method.name + ".result.schema.json"
	resultPath := filepath.Join(protocolFolder, "schemas", resultFileName)
	if !method.hasResult {
		if _, err := os.Stat(resultPath); err == nil {
			t.Errorf("%s: a notification has no result schema", resultFileName)
		}
		return
	}

	resultSchema := readSchemaFile(t, resultFileName)

	if resultSchema.Schema != jsonSchemaDraft202012 || resultSchema.Type != "object" {
		t.Errorf("%s: expected an object schema of draft 2020-12, got $schema %q type %q", resultFileName, resultSchema.Schema, resultSchema.Type)
	}
	if resultSchema.AdditionalProperties == nil || *resultSchema.AdditionalProperties {
		t.Errorf("%s: result schemas must say \"additionalProperties\": false", resultFileName)
	}
	requireSchemaListsFields(t, resultFileName, resultSchema, method.requiredResultFields)
}

// requireEverySchemaFileIsDraft202012 checks that the envelope schema exists and every schema file
// is JSON with $schema draft 2020-12 (part of T03).
func requireEverySchemaFileIsDraft202012(t *testing.T) {
	schemaPaths, err := filepath.Glob(filepath.Join(protocolFolder, "schemas", "*.schema.json"))
	if err != nil {
		t.Fatalf("expected to list the schemas, got %v", err)
	}

	envelopeSchema := readSchemaFile(t, "envelope.schema.json")

	if envelopeSchema.Schema != jsonSchemaDraft202012 {
		t.Errorf("envelope.schema.json: expected $schema %q, got %q", jsonSchemaDraft202012, envelopeSchema.Schema)
	}
	for _, schemaPath := range schemaPaths {
		schema := readSchemaFile(t, filepath.Base(schemaPath))
		if schema.Schema != jsonSchemaDraft202012 {
			t.Errorf("%s: expected $schema %q, got %q", schemaPath, jsonSchemaDraft202012, schema.Schema)
		}
	}
}

// errorCodesFile is sidecars/protocol/error_codes.json (spec §4.3).
type errorCodesFile struct {
	SchemaVersion int `json:"schema_version"`
	Codes         []struct {
		Code int    `json:"code"`
		Name string `json:"name"`
	} `json:"codes"`
}

// T04 (R01, E57): error_codes.json lists exactly the codes of spec §4.3, equal to the Go constants.
func TestErrorCodesFileListsEveryCode(t *testing.T) {
	goCodes := map[string]int{
		"parse_error":              sidecar.ErrorCodeParseError,
		"invalid_request":          sidecar.ErrorCodeInvalidRequest,
		"method_not_found":         sidecar.ErrorCodeMethodNotFound,
		"invalid_params":           sidecar.ErrorCodeInvalidParams,
		"internal_error":           sidecar.ErrorCodeInternalError,
		"capability_not_supported": sidecar.ErrorCodeCapabilityNotSupported,
		"run_aborted":              sidecar.ErrorCodeRunAborted,
		"upstream_sdk_error":       sidecar.ErrorCodeUpstreamSDKError,
		"budget_exceeded":          sidecar.ErrorCodeBudgetExceeded,
	}
	specCodes := map[string]int{
		"parse_error": -32700, "invalid_request": -32600, "method_not_found": -32601, "invalid_params": -32602,
		"internal_error": -32603, "capability_not_supported": -32001, "run_aborted": -32002,
		"upstream_sdk_error": -32003, "budget_exceeded": -32004,
	}
	content, err := os.ReadFile(filepath.Join(protocolFolder, "error_codes.json"))
	if err != nil {
		t.Fatalf("expected error_codes.json, got %v", err)
	}

	var codesFile errorCodesFile
	err = json.Unmarshal(content, &codesFile)

	if err != nil {
		t.Fatalf("expected error_codes.json to be JSON, got %v", err)
	}
	if codesFile.SchemaVersion != 1 {
		t.Errorf("expected schema_version 1, got %d", codesFile.SchemaVersion)
	}
	if len(codesFile.Codes) != len(specCodes) {
		t.Errorf("expected %d codes, got %d", len(specCodes), len(codesFile.Codes))
	}
	for _, entry := range codesFile.Codes {
		if specCodes[entry.Name] != entry.Code || goCodes[entry.Name] != entry.Code {
			t.Errorf("code %s: file says %d, spec says %d, Go says %d", entry.Name, entry.Code, specCodes[entry.Name], goCodes[entry.Name])
		}
	}
}

// T05 (R01, E32, E58, E62): the eight transcripts exist and every one is well formed.
func TestConformanceTranscriptsAreWellFormed(t *testing.T) {
	for _, fileName := range expectedTranscriptFiles {
		t.Run(fileName, func(t *testing.T) {
			transcriptPath := filepath.Join(protocolFolder, "conformance", fileName)

			transcript, err := readTranscriptFile(transcriptPath)

			if err != nil {
				t.Fatalf("expected a readable JSON transcript, got %v", err)
			}
			requireTranscriptHeader(t, transcript)
			for index, step := range transcript.Steps {
				for _, problem := range describeStepProblems(step) {
					t.Errorf("step %d: %s", index, problem)
				}
			}
			for _, problem := range describeRequiredFieldProblems(transcript) {
				t.Error(problem)
			}
		})
	}
	t.Run("06 and 07 prove their special rules", requireSpecialTranscriptsProveTheirRule)
}

// requireTranscriptHeader checks the top-level fields and that hello is the first message (§4.1).
func requireTranscriptHeader(t *testing.T, transcript conformanceTranscript) {
	t.Helper()
	if transcript.SchemaVersion != 1 {
		t.Errorf("expected schema_version 1, got %d", transcript.SchemaVersion)
	}
	if strings.TrimSpace(transcript.Name) == "" || strings.TrimSpace(transcript.Description) == "" {
		t.Error("expected a name and a description")
	}
	if len(transcript.FakeCore) == 0 {
		t.Error("expected a fake_core object")
	}
	if len(transcript.Steps) == 0 {
		t.Fatal("expected steps")
	}
	firstStep := transcript.Steps[0]
	if firstStep.From != "forge" || stepMethod(firstStep) != "sidecar.hello" || firstStep.Message["id"] != float64(1) {
		t.Errorf("expected the first step to be Forge's sidecar.hello with id 1, got %v", firstStep.Message)
	}
}

// describeStepProblems lists what is wrong with one step's shape (spec §4.5).
func describeStepProblems(step conformanceStep) []string {
	var problems []string
	if step.From != "forge" && step.From != "sidecar" {
		problems = append(problems, fmt.Sprintf("from must be forge or sidecar, got %q", step.From))
	}
	if (step.Raw == nil) == (step.Message == nil) {
		problems = append(problems, "a step has exactly one of message and raw")
	}
	if step.Raw != nil && step.From != "forge" {
		problems = append(problems, "only Forge steps may be raw")
	}
	if step.Message == nil {
		return problems
	}
	if step.Message["jsonrpc"] != "2.0" {
		problems = append(problems, "jsonrpc must be \"2.0\"")
	}
	problems = append(problems, describePlaceholderProblems(step.Message, "message")...)
	method := stepMethod(step)
	if method != "" && method != reservedTestMethod && findProtocolMethod(method) == nil {
		problems = append(problems, fmt.Sprintf("method %q has no schema", method))
	}
	_, hasResult := step.Message["result"]
	_, hasError := step.Message["error"]
	if method == "" && hasResult == hasError {
		problems = append(problems, "a response has exactly one of result and error")
	}
	return problems
}

// describePlaceholderProblems finds every placeholder that spec §4.5 does not define.
func describePlaceholderProblems(value any, path string) []string {
	var problems []string
	switch recordedValue := value.(type) {
	case string:
		if strings.HasPrefix(recordedValue, "$") && !containsText(knownPlaceholders, recordedValue) {
			problems = append(problems, fmt.Sprintf("%s: unknown placeholder %q", path, recordedValue))
		}
	case map[string]any:
		for key, childValue := range recordedValue {
			problems = append(problems, describePlaceholderProblems(childValue, path+"."+key)...)
		}
	case []any:
		for index, childValue := range recordedValue {
			problems = append(problems, describePlaceholderProblems(childValue, fmt.Sprintf("%s[%d]", path, index))...)
		}
	}
	return problems
}

// findProtocolMethod returns the §4.2 row of a method, or nil.
func findProtocolMethod(name string) *protocolMethod {
	for index := range protocolMethods {
		if protocolMethods[index].name == name {
			return &protocolMethods[index]
		}
	}
	return nil
}

// describeRequiredFieldProblems checks the required params of every request and the required result
// fields of every response, matching responses to requests by id and direction.
func describeRequiredFieldProblems(transcript conformanceTranscript) []string {
	var problems []string
	requestMethods := map[string]string{} // "<from>/<id>" → method
	for index, step := range transcript.Steps {
		method := stepMethod(step)
		if method != "" {
			problems = append(problems, describeMissingFields(index, method, "params", step.Message["params"], requiredParamsOf(method))...)
			requestMethods[step.From+"/"+fmt.Sprint(step.Message["id"])] = method
			continue
		}
		if step.Message == nil || step.Message["result"] == nil {
			continue
		}
		requestMethod := requestMethods[otherSide(step.From)+"/"+fmt.Sprint(step.Message["id"])]
		problems = append(problems, describeMissingFields(index, requestMethod, "result", step.Message["result"], requiredResultOf(requestMethod))...)
	}
	return problems
}

// describeMissingFields lists the required fields an object lacks.
func describeMissingFields(index int, method string, part string, value any, requiredFields []string) []string {
	var problems []string
	object, isObject := value.(map[string]any)
	if !isObject {
		return []string{fmt.Sprintf("step %d: %s %s must be an object", index, method, part)}
	}
	for _, field := range requiredFields {
		if _, found := object[field]; !found {
			problems = append(problems, fmt.Sprintf("step %d: %s %s lacks required %q", index, method, part, field))
		}
	}
	return problems
}

// requiredParamsOf returns the required params fields of a method (none for unknown methods).
func requiredParamsOf(method string) []string {
	protocolMethod := findProtocolMethod(method)
	if protocolMethod == nil {
		return nil
	}
	return protocolMethod.requiredParamsFields
}

// requiredResultOf returns the required result fields of a method (none for unknown methods).
func requiredResultOf(method string) []string {
	protocolMethod := findProtocolMethod(method)
	if protocolMethod == nil {
		return nil
	}
	return protocolMethod.requiredResultFields
}

// otherSide returns the side that sent the request a response answers.
func otherSide(from string) string {
	if from == "forge" {
		return "sidecar"
	}
	return "forge"
}

// requireSpecialTranscriptsProveTheirRule checks that transcript 06 calls the reserved method (D15)
// and transcript 07 sends a raw line answered by -32700 with id null (part of T05).
func requireSpecialTranscriptsProveTheirRule(t *testing.T) {
	capabilityTranscript, err := readTranscriptFile(filepath.Join(protocolFolder, "conformance", "06_capability_not_supported.json"))
	if err != nil {
		t.Fatalf("expected transcript 06, got %v", err)
	}
	malformedTranscript, err := readTranscriptFile(filepath.Join(protocolFolder, "conformance", "07_malformed_line.json"))
	if err != nil {
		t.Fatalf("expected transcript 07, got %v", err)
	}

	calledMethods := forgeCalledMethods(capabilityTranscript)
	parseErrorFound := hasSidecarErrorWithNullID(malformedTranscript, -32700)

	if !containsText(calledMethods, reservedTestMethod) {
		t.Errorf("expected transcript 06 to call %s (D15), got %v", reservedTestMethod, calledMethods)
	}
	if !hasRawForgeStep(malformedTranscript) || !parseErrorFound {
		t.Error("expected transcript 07 to send a raw line and get -32700 with id null")
	}
}

// hasRawForgeStep reports whether Forge sends a raw line in the transcript.
func hasRawForgeStep(transcript conformanceTranscript) bool {
	for _, step := range transcript.Steps {
		if step.From == "forge" && step.Raw != nil {
			return true
		}
	}
	return false
}

// hasSidecarErrorWithNullID reports whether the sidecar answers with this error code and id null.
func hasSidecarErrorWithNullID(transcript conformanceTranscript, code int) bool {
	for _, step := range transcript.Steps {
		errorObject, isError := step.Message["error"].(map[string]any)
		id, hasID := step.Message["id"]
		if step.From == "sidecar" && isError && hasID && id == nil && errorObject["code"] == float64(code) {
			return true
		}
	}
	return false
}
