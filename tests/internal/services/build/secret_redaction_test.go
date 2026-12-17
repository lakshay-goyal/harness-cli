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

// Review R01: the start of a value goes first, then the whole values. A short value inside a long one must not leave
// the rest of the long one visible.
func TestHideSecretsHidesStartsBeforeWholeValues(t *testing.T) {
	testCases := []struct {
		name           string
		text           string
		secretValues   []string
		expectedOutput string
	}{
		{name: "a short value inside the cut start of a long one", text: "key sk-live-51Habcdef", secretValues: []string{"live", "sk-live-51Habcdefghijkl"}, expectedOutput: "key [REDACTED]"},
		{name: "a value that is the start of another", text: "sk-live and key sk-live-51Habcdef", secretValues: []string{"sk-live", "sk-live-51Habcdefghijkl"}, expectedOutput: "[REDACTED] and key [REDACTED]"},
		{name: "whole values still hidden", text: "a live b", secretValues: []string{"live"}, expectedOutput: "a [REDACTED] b"},
		{name: "a start at the end of a line", text: "x sk-live-51Habc\nnext line", secretValues: []string{"sk-live-51Habcdefghijkl"}, expectedOutput: "x [REDACTED]\nnext line"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			output := build.HideSecrets(testCase.text, build.SecretTextsInJSON(testCase.secretValues))

			if output != testCase.expectedOutput {
				t.Errorf("expected %q, got %q", testCase.expectedOutput, output)
			}
		})
	}
}

// Review R05: a start that ends in a backslash is left alone, because a cut never lands inside an escape and hiding it
// could break the JSON around it.
func TestRedactSecretStartsLeavesAStartThatEndsInABackslash(t *testing.T) {
	secretTexts := build.SecretTextsInJSON([]string{`abcdef\ghijkl`})

	output := build.RedactSecretStarts(`text abcdef\`, secretTexts)

	if output != `text abcdef\` {
		t.Errorf("expected the text unchanged, got %q", output)
	}
}

// D72: a start made of lower-case letters only is an ordinary word and stays; with a capital, a digit or a sign it is
// hidden. A whole value is always hidden, whatever it looks like.
func TestHideSecretsKeepsAStartOfLowerCaseLettersOnly(t *testing.T) {
	testCases := []struct {
		name           string
		text           string
		secretValue    string
		expectedOutput string
	}{
		{name: "lower-case word stays", text: "connector github", secretValue: "github_pat_abc123XYZ789", expectedOutput: "connector github"},
		{name: "a sign makes it a key", text: "key github_pat", secretValue: "github_pat_abc123XYZ789", expectedOutput: "key [REDACTED]"},
		{name: "a capital makes it a key", text: "key sk-live-51H", secretValue: "sk-live-51Habcdef", expectedOutput: "key [REDACTED]"},
		{name: "a digit makes it a key", text: "key abcdef1", secretValue: "abcdef12345678", expectedOutput: "key [REDACTED]"},
		{name: "a whole lower-case value is hidden", text: "connector github", secretValue: "github", expectedOutput: "connector [REDACTED]"},
		{name: "postgres stays, the url start goes", text: "db postgres and postgres://us", secretValue: "postgres://user:pw@host/db", expectedOutput: "db postgres and [REDACTED]"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			output := build.HideSecrets(testCase.text, build.SecretTextsInJSON([]string{testCase.secretValue}))

			if output != testCase.expectedOutput {
				t.Errorf("expected %q, got %q", testCase.expectedOutput, output)
			}
		})
	}
}

// D79: up to 12 lower-case letters are an ordinary word; 13 or more in a row are hidden.
func TestHideSecretsKeepsAWordOfTwelveLetterAndHidesThirteen(t *testing.T) {
	secretTexts := build.SecretTextsInJSON([]string{"abcdefghijklmnopqrstuvwx"})

	twelve := build.HideSecrets("password abcdefghijkl", secretTexts)
	thirteen := build.HideSecrets("password abcdefghijklm", secretTexts)

	if twelve != "password abcdefghijkl" {
		t.Errorf("expected 12 letters to stay, got %q", twelve)
	}
	if thirteen != "password [REDACTED]" {
		t.Errorf("expected 13 letters hidden, got %q", thirteen)
	}
}
