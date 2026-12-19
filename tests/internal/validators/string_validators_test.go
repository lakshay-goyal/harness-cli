package validators_test

import (
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	validators "harness_cli/internal/validators"
)

func TestRequireNotBlank(t *testing.T) {
	if err := validators.RequireNotBlank("name", "forge"); err != nil {
		t.Errorf("expected a normal value to pass, got %v", err)
	}
	if err := validators.RequireNotBlank("name", "   "); err == nil {
		t.Error("expected a blank value to fail")
	}
}

func TestRequireMaxLength(t *testing.T) {
	if err := validators.RequireMaxLength("name", "abc", 3); err != nil {
		t.Errorf("expected exactly max length to pass, got %v", err)
	}
	if err := validators.RequireMaxLength("name", "abcd", 3); err == nil {
		t.Error("expected a value over max length to fail")
	}
}

func TestRequireSimpleName(t *testing.T) {
	validNames := []string{"forge", "my-project", "project-2", "2fast"}
	for _, name := range validNames {
		if err := validators.RequireSimpleName("name", name); err != nil {
			t.Errorf("expected %q to be valid, got %v", name, err)
		}
	}

	invalidNames := []string{"My-Project", "-starts-with-dash", "has space", "under_score", ""}
	for _, name := range invalidNames {
		if err := validators.RequireSimpleName("name", name); err == nil {
			t.Errorf("expected %q to be invalid", name)
		}
	}
}

func TestRequireNoWhitespace(t *testing.T) {
	if err := validators.RequireNoWhitespace("api key", "sk-or-v1-abc"); err != nil {
		t.Errorf("expected a value without spaces to pass, got %v", err)
	}
	for _, value := range []string{"sk-or v1", "sk-or\tv1", "sk-or-v1\n", "sk\r"} {
		if err := validators.RequireNoWhitespace("api key", value); err == nil {
			t.Errorf("expected %q to fail", value)
		}
	}
}

func TestRequireModelIdentifierAcceptsModelIdsAndRefusesOtherText(t *testing.T) {
	testCases := []struct {
		name    string
		value   string
		isValid bool
	}{
		{name: "openrouter id", value: "deepseek/deepseek-v4.1-flash", isValid: true},
		{name: "forge id", value: "claude-opus-5-5", isValid: true},
		{name: "variant suffix", value: "deepseek/deepseek-r1:free", isValid: true},
		{name: "space", value: "deepseek v4", isValid: false},
		{name: "shell text", value: "x;rm", isValid: false},
		{name: "escape sequence", value: "a\x1b[2J", isValid: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := validators.RequireModelIdentifier("model", testCase.value)

			if (err == nil) != testCase.isValid {
				t.Fatalf("RequireModelIdentifier(%q) error = %v, want valid = %v", testCase.value, err, testCase.isValid)
			}
		})
	}
}

func TestRequireNoRefusedSuffixRefusesOnlyTheListedSuffixAfterTheLastSeparator(t *testing.T) {
	testCases := []struct {
		name           string
		value          string
		wantSuggestion string // empty: the id is valid
	}{
		{name: "no variant", value: "z-ai/glm-5.3-flash"},
		{name: "free", value: "deepseek/deepseek-r1:free"},
		{name: "nitro", value: "z-ai/glm-5.3-flash:nitro"},
		{name: "floor", value: "z-ai/glm-5.3-flash:floor"},
		{name: "online", value: "z-ai/glm-5.3-flash:online"},
		{name: "thinking", value: "anthropic/claude-sonnet-5.5:thinking"},
		{name: "extended", value: "z-ai/glm-5.3-flash:extended"},
		{name: "exacto", value: "z-ai/glm-5.3-flash:exacto"},
		{name: "only the last separator counts", value: "z-ai/x:batch:free"},
		{name: "batch", value: "z-ai/glm-5.3-flash:batch", wantSuggestion: "use z-ai/glm-5.3-flash instead"},
		{name: "batch in capitals", value: "z-ai/glm-5.3-flash:BATCH", wantSuggestion: "use z-ai/glm-5.3-flash instead"},
		{name: "batch without a provider", value: "glm-5.3-flash:batch", wantSuggestion: "use glm-5.3-flash instead"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := validators.RequireNoRefusedSuffix("model", testCase.value, ":", []string{"batch"}, "no batch here")

			if testCase.wantSuggestion == "" {
				if err != nil {
					t.Fatalf("RequireNoRefusedSuffix(%q) error = %v, want valid", testCase.value, err)
				}
				return
			}
			var invalidInputError *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInputError) || invalidInputError.Field != "model" {
				t.Fatalf("RequireNoRefusedSuffix(%q) error = %v, want ErrInvalidInput on field model", testCase.value, err)
			}
			if !strings.Contains(err.Error(), "no batch here") || !strings.Contains(err.Error(), testCase.wantSuggestion) {
				t.Errorf("error = %q, want it to say why and %q", err.Error(), testCase.wantSuggestion)
			}
		})
	}
}

func TestRequireOneOfAcceptsOnlyAnOptionAndListsTheOptions(t *testing.T) {
	options := []string{"typescript", "python"}
	testCases := []struct {
		name    string
		value   string
		isValid bool
	}{
		{name: "first option", value: "typescript", isValid: true},
		{name: "second option", value: "python", isValid: true},
		{name: "other case", value: "Python", isValid: false},
		{name: "unknown", value: "cobol", isValid: false},
		{name: "blank", value: "", isValid: false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := validators.RequireOneOf("framework", testCase.value, options)

			if (err == nil) != testCase.isValid {
				t.Fatalf("RequireOneOf(%q) error = %v, want valid = %v", testCase.value, err, testCase.isValid)
			}
			if err != nil && !strings.Contains(err.Error(), "typescript, python") {
				t.Errorf("error %q does not list the options", err.Error())
			}
		})
	}
}

func TestRequireSingleLine(t *testing.T) {
	if err := validators.RequireSingleLine("name", "one line"); err != nil {
		t.Errorf("RequireSingleLine(one line) error = %v", err)
	}
	for _, value := range []string{"a\nb", "a\rb", "a\x1b[31mb", "a\tb", "a\u0085b"} {
		if err := validators.RequireSingleLine("name", value); err == nil {
			t.Errorf("RequireSingleLine(%q) = nil, want an error", value)
		}
	}
}

func TestRequireNotContaining(t *testing.T) {
	if err := validators.RequireNotContaining("name", "plain", "**"); err != nil {
		t.Errorf("RequireNotContaining(plain) error = %v", err)
	}
	if err := validators.RequireNotContaining("name", "a**b", "**"); err == nil {
		t.Error("RequireNotContaining(a**b) = nil, want an error")
	}
}
