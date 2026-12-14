package validators_test

import (
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	validators "harness_cli/internal/validators"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// secretValidatorsSyntheticKey builds a fake key at run time so no secret-shaped literal sits in the repo (D13).
func secretValidatorsSyntheticKey() string {
	return "sk-" + "ant-" + strings.Repeat("a1B2", 10)
}

// T01 (R01, R02, E04, E05 unicode): accepted reference forms.
func TestParseSecretReferenceAcceptsEnvironmentAndCommandForms(t *testing.T) {
	testCases := []struct {
		name            string
		value           string
		expectedKind    sharedmodels.SecretReferenceKind
		expectedName    string
		expectedCommand string
	}{
		{"upper case name", "$X", sharedmodels.SecretReferenceKindEnvironment, "X", ""},
		{"underscore and digit", "$_A1", sharedmodels.SecretReferenceKindEnvironment, "_A1", ""},
		{"lower case name", "$lower_name", sharedmodels.SecretReferenceKindEnvironment, "lower_name", ""},
		{"simple command", "!op read op://v/i", sharedmodels.SecretReferenceKindCommand, "", "op read op://v/i"},
		{"command is trimmed", "!  op read op://vault/item  ", sharedmodels.SecretReferenceKindCommand, "", "op read op://vault/item"},
		{"double bang keeps the second bang", "!!cmd", sharedmodels.SecretReferenceKindCommand, "", "!cmd"},
		{"unicode command is accepted", "!echo clé ✓", sharedmodels.SecretReferenceKindCommand, "", "echo clé ✓"},
	}
	for _, testCase := range testCases {
		reference, ok := validators.ParseSecretReference(testCase.value)
		if !ok {
			t.Errorf("%s: expected %q to be a reference", testCase.name, testCase.value)
			continue
		}
		if reference.Kind != testCase.expectedKind || reference.Name != testCase.expectedName ||
			reference.Command != testCase.expectedCommand || reference.Raw != testCase.value {
			t.Errorf("%s: unexpected reference %+v", testCase.name, reference)
		}
	}
}

// T02 (R03, E01, E02, E03, E04, E05): everything that is not a reference.
func TestParseSecretReferenceRejectsLiteralsAndMalformedReferences(t *testing.T) {
	rejectedValues := map[string]string{
		"empty":                      "",
		"bare dollar":                "$",
		"bare bang":                  "!",
		"blank command":              "!   ",
		"name starts with digit":     "$1ABC",
		"brace form":                 "${X}",
		"dash in name":               "$X-Y",
		"leading space":              " $X",
		"trailing space":             "$X ",
		"leading space command":      " !cmd",
		"newline in command":         "!op read\nop://x",
		"carriage return":            "!op read\rop://x",
		"NUL in command":             "!op read\x00x",
		"trailing newline":           "$X\n",
		"double dollar":              "$$X",
		"plain literal":              "hunter2",
		"synthetic key":              secretValidatorsSyntheticKey(),
		"unicode name":               "$é",
		"japanese name":              "$名前",
		"dollar in middle":           "a$X",
		"blank command with newline": "!\n",
	}
	for name, value := range rejectedValues {
		reference, ok := validators.ParseSecretReference(value)
		if ok {
			t.Errorf("%s: expected %q to be rejected", name, value)
		}
		if reference != (sharedmodels.SecretReference{}) {
			t.Errorf("%s: expected an empty reference, got %+v", name, reference)
		}
	}
}

// T02 (E06): a huge value is handled quickly and does not panic.
func TestParseSecretReferenceHandlesVeryLongValues(t *testing.T) {
	startedAt := time.Now()
	longName := "$" + strings.Repeat("A", 1<<20)
	if reference, ok := validators.ParseSecretReference(longName); !ok || len(reference.Name) != 1<<20 {
		t.Errorf("expected a very long name to parse, ok=%v", ok)
	}
	longCommand := "!" + strings.Repeat("x", 1<<20)
	if _, ok := validators.ParseSecretReference(longCommand); !ok {
		t.Error("expected a very long single-line command to parse (Q02: no length cap)")
	}
	if time.Since(startedAt) > 5*time.Second {
		t.Errorf("parsing took too long: %v", time.Since(startedAt))
	}
}

// T03 (R04, E05): the error names the field and never echoes the value.
func TestRequireSecretReferenceRejectsLiteralWithoutEchoingIt(t *testing.T) {
	syntheticKey := secretValidatorsSyntheticKey()
	err := validators.RequireSecretReference("api_key", syntheticKey)
	if err == nil {
		t.Fatal("expected an error for a literal value")
	}
	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %T", err)
	}
	if invalidInputError.Field != "api_key" {
		t.Errorf("expected field api_key, got %q", invalidInputError.Field)
	}
	expectedMessage := "invalid api_key: must be a secret reference ($NAME or !command), not a literal value"
	if err.Error() != expectedMessage {
		t.Errorf("expected message %q, got %q", expectedMessage, err.Error())
	}
	exitCoder, ok := err.(interface{ ExitCode() int })
	if !ok || exitCoder.ExitCode() != 2 {
		t.Errorf("expected exit code 2")
	}
	for _, text := range []string{err.Error(), fmt.Sprintf("%v", err), fmt.Sprintf("%+v", err), fmt.Sprintf("%#v", err)} {
		if strings.Contains(text, syntheticKey) {
			t.Errorf("the value leaked into %q", text)
		}
	}
	for unwrapped := errors.Unwrap(err); unwrapped != nil; unwrapped = errors.Unwrap(unwrapped) {
		if strings.Contains(unwrapped.Error(), syntheticKey) {
			t.Error("the value leaked through the Unwrap chain")
		}
	}
}

// T03 (E07): an empty value is a literal too, not "is required".
func TestRequireSecretReferenceRejectsEmptyValueAsLiteral(t *testing.T) {
	err := validators.RequireSecretReference("token", "")
	if err == nil {
		t.Fatal("expected an error for an empty value")
	}
	expectedMessage := "invalid token: must be a secret reference ($NAME or !command), not a literal value"
	if err.Error() != expectedMessage {
		t.Errorf("expected message %q, got %q", expectedMessage, err.Error())
	}
}

// T04 (R04): references pass.
func TestRequireSecretReferenceAcceptsReferences(t *testing.T) {
	for _, value := range []string{"$X", "!cmd", "!op read op://v/i"} {
		if err := validators.RequireSecretReference("token", value); err != nil {
			t.Errorf("expected %q to pass, got %v", value, err)
		}
	}
}

// Review F03 (PRD §14, orchestrator decision 2026-12-09, D44): env-style credential names count; look-alikes do not.
func TestIsCredentialKeyNameMatchesEnvironmentStyleNames(t *testing.T) {
	testCases := []struct {
		keyName      string
		isCredential bool
	}{
		{"DB_PASSWORD", true},
		{"AWS_SECRET_ACCESS_KEY", true},
		{"OPENAI_API_KEY", true},
		{"access_token", true},
		{"github-token", true},
		{"tokens_used", false},
		{"secretary_name", false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.keyName, func(t *testing.T) {
			isCredential := validators.IsCredentialKeyName(testCase.keyName)

			if isCredential != testCase.isCredential {
				t.Errorf("IsCredentialKeyName(%q) = %v, want %v", testCase.keyName, isCredential, testCase.isCredential)
			}
		})
	}
}

// T32 (E37, D02): validators and apperrors stay leaves; neither may import logger or services.
func TestValidatorsAndApperrorsDoNotImportLoggerOrServices(t *testing.T) {
	packageFolders := []string{".", filepath.Join("..", "apperrors")}
	for _, folder := range packageFolders {
		goFiles, err := filepath.Glob(filepath.Join(folder, "*.go"))
		if err != nil {
			t.Fatalf("glob failed: %v", err)
		}
		for _, goFile := range goFiles {
			if _, statErr := os.Stat(goFile); statErr != nil {
				continue
			}
			parsedFile, parseErr := parser.ParseFile(token.NewFileSet(), goFile, nil, parser.ImportsOnly)
			if parseErr != nil {
				t.Fatalf("cannot parse %s: %v", goFile, parseErr)
			}
			for _, importSpec := range parsedFile.Imports {
				importPath := strings.Trim(importSpec.Path.Value, `"`)
				if strings.HasSuffix(importPath, "internal/logger") || strings.HasSuffix(importPath, "internal/services") {
					t.Errorf("%s imports %s, which would make an import cycle", goFile, importPath)
				}
			}
		}
	}
}
