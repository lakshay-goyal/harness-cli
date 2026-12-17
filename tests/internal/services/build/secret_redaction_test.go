package build_test

import (
	"testing"

	build "harness_cli/internal/services/build"
)

func TestRedactSecretValuesHidesLongerValuesFirstAndSkipsTinyOnes(t *testing.T) {
	output := build.RedactSecretValues("token abcdef and abc and ab", []string{"abc", "abcdef", "ab"})

	if output != "token [REDACTED] and [REDACTED] and ab" {
		t.Fatalf("output = %q", output)
	}
}

func TestRedactSecretValuesWithoutValuesKeepsTheText(t *testing.T) {
	output := build.RedactSecretValues("nothing to hide", nil)

	if output != "nothing to hide" {
		t.Fatalf("output = %q", output)
	}
}

// A text that a program cut ends in the first characters of a value: the start of a key is as bad as the key.
func TestRedactSecretStartsHidesTheStartOfAValueAtTheEndOfAText(t *testing.T) {
	testCases := []struct {
		name           string
		text           string
		secretTexts    []string
		expectedOutput string
	}{
		{name: "six characters", text: "bad key sk-liv", secretTexts: []string{"sk-live-0123456789"}, expectedOutput: "bad key [REDACTED]"},
		{name: "all but the last character", text: "bad key sk-live-012345678", secretTexts: []string{"sk-live-0123456789"}, expectedOutput: "bad key [REDACTED]"},
		{name: "the longest start of two values", text: "x sk-live-01", secretTexts: []string{"sk-live-0123456789", "sk-live"}, expectedOutput: "x [REDACTED]"},
		{name: "five characters are ordinary text", text: "bad key sk-li", secretTexts: []string{"sk-live-0123456789"}, expectedOutput: "bad key sk-li"},
		{name: "the start is not at the end", text: "sk-live and more", secretTexts: []string{"sk-live-0123456789"}, expectedOutput: "sk-live and more"},
		{name: "a value of six characters has no start to hide", text: "the word secret", secretTexts: []string{"secret"}, expectedOutput: "the word secret"},
		{name: "a short value has no start to hide", text: "see pas", secretTexts: []string{"pass"}, expectedOutput: "see pas"},
		{name: "ordinary text that only looks alike", text: "he said hello-", secretTexts: []string{"hello world key"}, expectedOutput: "he said hello-"},
		{name: "characters, not bytes", text: "clé ünï", secretTexts: []string{"clé ünïcode-secret"}, expectedOutput: "[REDACTED]"},
		{name: "no values", text: "nothing to hide", secretTexts: nil, expectedOutput: "nothing to hide"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			output := build.RedactSecretStarts(testCase.text, testCase.secretTexts)

			if output != testCase.expectedOutput {
				t.Errorf("expected %q, got %q", testCase.expectedOutput, output)
			}
		})
	}
}

// In JSON text a cut string ends at its closing quote, and the value is written in its JSON form.
func TestRedactSecretStartsInJSONHidesTheStartOfAValueBeforeAClosingQuote(t *testing.T) {
	secretTexts := build.SecretTextsInJSON([]string{`ab"cdefgh-secret`})
	testCases := []struct {
		name           string
		text           string
		expectedOutput string
	}{
		{name: "plain start", text: `{"text":"send ab\"cdef","n":1}`, expectedOutput: `{"text":"send [REDACTED]","n":1}`},
		{name: "start up to the quote", text: `{"text":"ab"}`, expectedOutput: `{"text":"ab"}`},
		{name: "start before the quote of the value", text: `{"text":"send ab"}`, expectedOutput: `{"text":"send ab"}`},
		{name: "in the middle of a string", text: `{"text":"ab\"cdef and more"}`, expectedOutput: `{"text":"ab\"cdef and more"}`},
		{name: "two strings", text: `{"a":"ab\"cdef","b":"ab\"cdefg"}`, expectedOutput: `{"a":"[REDACTED]","b":"[REDACTED]"}`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			output := build.RedactSecretStartsInJSON(testCase.text, secretTexts)

			if output != testCase.expectedOutput {
				t.Errorf("expected %q, got %q", testCase.expectedOutput, output)
			}
		})
	}
}
