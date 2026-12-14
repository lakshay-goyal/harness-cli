package sharedrepositories_test

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	sharedrepositories "harness_cli/internal/repositories/sharedrepositories"
)

// codecTestDocument is a tiny document with one known field.
type codecTestDocument struct {
	Name string `yaml:"name"`
}

// codecTestStep and codecTestWorkflow make a nested document for the round trip.
type codecTestStep struct {
	Identifier string   `yaml:"id"`
	Inputs     []string `yaml:"inputs"`
}

type codecTestWorkflow struct {
	Name  string          `yaml:"name"`
	Steps []codecTestStep `yaml:"steps"`
	Owner struct {
		Team string `yaml:"team"`
	} `yaml:"owner"`
}

// aliasBombYAML builds 9 levels of 9 references each, which expands to 9^9 values.
func aliasBombYAML() string {
	const levelNames = "abcdefghi"
	const referencesPerLevel = 9
	var builder strings.Builder
	builder.WriteString("a: &a [\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\",\"lol\"]\n")
	for levelIndex := 1; levelIndex < len(levelNames); levelIndex++ {
		previousName := string(levelNames[levelIndex-1])
		references := []string{}
		for referenceIndex := 0; referenceIndex < referencesPerLevel; referenceIndex++ {
			references = append(references, "*"+previousName)
		}
		currentName := string(levelNames[levelIndex])
		fmt.Fprintf(&builder, "%s: &%s [%s]\n", currentName, currentName, strings.Join(references, ","))
	}
	return builder.String()
}

// T22 (R12, E17, E18, E21): bad documents are rejected with the library's message, line included.
func TestDecodeYAMLStrictRejectsBadDocuments(t *testing.T) {
	testCases := []struct {
		name                string
		input               string
		target              any
		expectedMessageBits []string
	}{
		{
			name:                "unknown field",
			input:               "name: demo\nextra: 1\n",
			target:              &codecTestDocument{},
			expectedMessageBits: []string{"line 2", "field extra not found"},
		},
		{
			name:                "duplicate key",
			input:               "name: a\nname: b\n",
			target:              &codecTestDocument{},
			expectedMessageBits: []string{"mapping key \"name\" already defined at line 1"},
		},
		{
			name:                "syntax error",
			input:               "name: [unclosed\n",
			target:              &codecTestDocument{},
			expectedMessageBits: []string{"line 1"},
		},
		{
			name:                "alias bomb",
			input:               aliasBombYAML(),
			target:              &map[string]any{},
			expectedMessageBits: []string{"excessive aliasing"},
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := sharedrepositories.DecodeYAMLStrict([]byte(testCase.input), testCase.target)

			if err == nil {
				t.Fatal("expected an error, got nil")
			}
			for _, expectedMessageBit := range testCase.expectedMessageBits {
				if !strings.Contains(err.Error(), expectedMessageBit) {
					t.Errorf("expected the error to contain %q, got %q", expectedMessageBit, err.Error())
				}
			}
		})
	}
}

// T23 (R13, E19, E20): empty or comment-only input and a second document get their own errors.
func TestDecodeYAMLStrictRejectsEmptyAndMultipleDocuments(t *testing.T) {
	testCases := []struct {
		name          string
		input         string
		expectedError error
	}{
		{name: "empty input", input: "", expectedError: sharedrepositories.ErrEmptyYAMLDocument},
		{name: "only a comment", input: "# comment\n", expectedError: sharedrepositories.ErrEmptyYAMLDocument},
		{name: "two documents", input: "name: a\n---\nname: b\n", expectedError: sharedrepositories.ErrMultipleYAMLDocuments},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			var document codecTestDocument

			err := sharedrepositories.DecodeYAMLStrict([]byte(testCase.input), &document)

			if !errors.Is(err, testCase.expectedError) {
				t.Errorf("expected %v, got %v", testCase.expectedError, err)
			}
		})
	}
}

// T47 (R12, R13, edge cases E34, E36): Windows line endings and a byte-order mark decode normally,
// tab indentation is a syntax error with its line, and a trailing "---" counts as a second document.
func TestDecodeYAMLStrictHandlesRealWorldInputForms(t *testing.T) {
	t.Run("CRLF line endings", func(t *testing.T) {
		var document codecTestDocument

		err := sharedrepositories.DecodeYAMLStrict([]byte("name: demo\r\n"), &document)

		if err != nil || document.Name != "demo" {
			t.Errorf("expected name demo and no error, got %q and %v", document.Name, err)
		}
	})

	t.Run("UTF-8 byte-order mark", func(t *testing.T) {
		var document codecTestDocument

		err := sharedrepositories.DecodeYAMLStrict([]byte("\xef\xbb\xbfname: demo\n"), &document)

		if err != nil || document.Name != "demo" {
			t.Errorf("expected name demo and no error, got %q and %v", document.Name, err)
		}
	})

	t.Run("tab indentation", func(t *testing.T) {
		var document codecTestDocument

		err := sharedrepositories.DecodeYAMLStrict([]byte("name: demo\n\textra: 1\n"), &document)

		if err == nil || !strings.Contains(err.Error(), "line 2") {
			t.Errorf("expected a syntax error naming line 2, got %v", err)
		}
	})

	t.Run("trailing empty document", func(t *testing.T) {
		var document codecTestDocument

		err := sharedrepositories.DecodeYAMLStrict([]byte("name: demo\n---\n"), &document)

		if !errors.Is(err, sharedrepositories.ErrMultipleYAMLDocuments) {
			t.Errorf("expected ErrMultipleYAMLDocuments, got %v", err)
		}
	})
}

// T24 (R14): encoding uses 2-space indentation and decoding gives back an equal value.
func TestEncodeYAMLRoundTripsWithTwoSpaceIndent(t *testing.T) {
	original := codecTestWorkflow{
		Name:  "daily-post",
		Steps: []codecTestStep{{Identifier: "fetch", Inputs: []string{"feed", "date"}}, {Identifier: "post", Inputs: []string{}}},
	}
	original.Owner.Team = "growth"

	encoded, encodeError := sharedrepositories.EncodeYAML(original)
	var decoded codecTestWorkflow
	decodeError := sharedrepositories.DecodeYAMLStrict(encoded, &decoded)

	if encodeError != nil || decodeError != nil {
		t.Fatalf("expected no errors, got encode %v and decode %v", encodeError, decodeError)
	}
	if !strings.Contains(string(encoded), "\nowner:\n  team: growth\n") {
		t.Errorf("expected 2-space indentation under owner, got:\n%s", encoded)
	}
	if strings.Contains(string(encoded), "\n    team:") {
		t.Errorf("expected no 4-space indentation, got:\n%s", encoded)
	}
	// reflect.DeepEqual, not a printed string: a nil and an empty slice print the same way.
	if !reflect.DeepEqual(decoded, original) {
		t.Errorf("expected the decoded value to equal the original\nwant %#v\ngot  %#v", original, decoded)
	}
}

// Review F05: a nil list is written as "[]" and comes back as an empty, non-nil list.
// Repository tests that compare round-tripped models must expect this.
func TestEncodeYAMLTurnsANilListIntoAnEmptyList(t *testing.T) {
	original := codecTestWorkflow{Name: "daily-post", Steps: []codecTestStep{{Identifier: "post"}}}

	encoded, encodeError := sharedrepositories.EncodeYAML(original)
	var decoded codecTestWorkflow
	decodeError := sharedrepositories.DecodeYAMLStrict(encoded, &decoded)

	if encodeError != nil || decodeError != nil {
		t.Fatalf("expected no errors, got encode %v and decode %v", encodeError, decodeError)
	}
	if len(decoded.Steps) != 1 {
		t.Fatalf("expected one step, got %#v", decoded.Steps)
	}
	if decoded.Steps[0].Inputs == nil || len(decoded.Steps[0].Inputs) != 0 {
		t.Errorf("expected an empty non-nil list, got %#v", decoded.Steps[0].Inputs)
	}
}
