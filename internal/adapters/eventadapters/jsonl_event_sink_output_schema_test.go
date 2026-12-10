package eventadapters_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/executionerrors"
	"harness_cli/internal/apperrors/sharederrors"
)

// outputSchemaTestExample is the §4.5 example result-schema.json.
const outputSchemaTestExample = `{"$schema": "https://json-schema.org/draft/2020-12/schema", "$id": "https://example.com/result.json", "title": "Forge result", "type": "object",
 "required": ["status", "exit_code"],
 "properties": {"status": {"type": "string", "enum": ["finished", "stopped_after"]}, "exit_code": {"type": "integer"}}}`

// outputSchemaTestWriteFile writes content to a file in a fresh temp folder whose name has a space, and returns its path.
func outputSchemaTestWriteFile(t *testing.T, content string) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "schema folder")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatalf("could not make the folder: %v", err)
	}
	path := filepath.Join(folder, "result-schema.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("could not write the schema: %v", err)
	}
	return path
}

// outputSchemaTestPadded returns a valid top-level object schema padded with spaces to exactly size bytes.
func outputSchemaTestPadded(size int) string {
	schema := `{"type":"object"}`
	return schema + strings.Repeat(" ", size-len(schema))
}

// T07 (R02, §4.5, E08; finder E-15, E-16, E-17): the example schema is read; anything outside S05's subset,
// a file that is not one JSON object, too large or not an object at the top is ErrExecOutputSchemaInvalid (2).
func TestReadOutputSchemaFileAcceptsSubsetAndRejectsOthers(t *testing.T) {
	testCases := []struct {
		name          string
		content       string
		expectedValid bool
		reasonPart    string // part of the reason for an invalid schema
	}{
		{name: "the example with $schema, $id and title", content: outputSchemaTestExample, expectedValid: true},
		{name: "exactly 1 MiB", content: outputSchemaTestPadded(eventadapters.MaxOutputSchemaFileBytes), expectedValid: true},
		{name: "additionalProperties", content: `{"type":"object","additionalProperties":false}`, reasonPart: "additionalProperties"},
		{name: "oneOf", content: `{"type":"object","oneOf":[{"type":"object"}]}`, reasonPart: "oneOf"},
		{name: "unknown keyword deep inside", content: `{"type":"object","properties":{"status":{"type":"string","pattern":"^f"}}}`, reasonPart: "pattern"},
		{name: "not JSON", content: `type: object`},
		{name: "empty file", content: ``},
		{name: "a JSON array", content: `[{"type":"object"}]`},
		{name: "data after the object", content: `{"type":"object"} {"type":"object"}`},
		{name: "top type array", content: `{"type":"array","items":{"type":"string"}}`},
		{name: "top type missing", content: `{"required":["status"]}`},
		{name: "one byte over 1 MiB", content: outputSchemaTestPadded(eventadapters.MaxOutputSchemaFileBytes + 1)},
		{name: "a byte order mark", content: "\xef\xbb\xbf" + `{"type":"object"}`},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			path := outputSchemaTestWriteFile(t, testCase.content)

			schema, err := eventadapters.ReadOutputSchemaFile(path)

			if testCase.expectedValid {
				if err != nil {
					t.Fatalf("expected the schema to be read, got %v", err)
				}
				if schema.Type != "object" {
					t.Errorf("expected top type object, got %q", schema.Type)
				}
				return
			}
			var schemaInvalid *executionerrors.ErrExecOutputSchemaInvalid
			if !errors.As(err, &schemaInvalid) {
				t.Fatalf("expected ErrExecOutputSchemaInvalid, got %T: %v", err, err)
			}
			if schemaInvalid.Path != path || schemaInvalid.Reason == "" {
				t.Errorf("expected the path and a reason, got %#v", schemaInvalid)
			}
			if testCase.reasonPart != "" && !strings.Contains(schemaInvalid.Reason, testCase.reasonPart) {
				t.Errorf("expected the reason to name %q, got %q", testCase.reasonPart, schemaInvalid.Reason)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInvalidInput {
				t.Errorf("expected exit 2, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}
}

// T07 (R02, §4.5): the example's required list and properties are kept in the returned schema.
func TestReadOutputSchemaFileKeepsTheExampleRules(t *testing.T) {
	path := outputSchemaTestWriteFile(t, outputSchemaTestExample)

	schema, err := eventadapters.ReadOutputSchemaFile(path)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if strings.Join(schema.Required, ",") != "status,exit_code" {
		t.Errorf("expected required status,exit_code, got %v", schema.Required)
	}
	status, found := schema.Properties["status"]
	if !found || status.Type != "string" || strings.Join(status.Enum, ",") != "finished,stopped_after" {
		t.Errorf("unexpected status property %#v", status)
	}
	if schema.Properties["exit_code"].Type != "integer" {
		t.Errorf("unexpected exit_code property %#v", schema.Properties["exit_code"])
	}
}

// T07 (R02, §4.5): a missing file is ErrExecInputNotFound (3) and a folder is ErrReadingExecInput (1), both for output-schema.
func TestReadOutputSchemaFileMissingOrUnreadable(t *testing.T) {
	missingPath := filepath.Join(t.TempDir(), "missing.json")
	folderPath := t.TempDir()

	_, missingError := eventadapters.ReadOutputSchemaFile(missingPath)
	_, folderError := eventadapters.ReadOutputSchemaFile(folderPath)

	var notFound *executionerrors.ErrExecInputNotFound
	if !errors.As(missingError, &notFound) || notFound.Flag != "output-schema" || notFound.Path != missingPath {
		t.Errorf("expected ErrExecInputNotFound for output-schema, got %T: %v", missingError, missingError)
	}
	if sharederrors.ExitCodeFor(missingError) != sharederrors.ExitCodeNotFound {
		t.Errorf("expected exit 3, got %d", sharederrors.ExitCodeFor(missingError))
	}
	var readingError *executionerrors.ErrReadingExecInput
	if !errors.As(folderError, &readingError) || readingError.Flag != "output-schema" || readingError.Path != folderPath {
		t.Errorf("expected ErrReadingExecInput for output-schema, got %T: %v", folderError, folderError)
	}
	if sharederrors.ExitCodeFor(folderError) != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit 1, got %d", sharederrors.ExitCodeFor(folderError))
	}
}
