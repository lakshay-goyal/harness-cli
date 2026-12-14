package design_test

import (
	"testing"

	design "harness_cli/internal/services/design"
)

// T28 (R20, E15): escape and newline become "?"; T45 (E13): tab, DEL, C1 and OSC sequences too; normal text stays.
func TestShownTextReplacesControlCharacters(t *testing.T) {
	testCases := []struct {
		name     string
		input    string
		expected string
	}{
		{"escape", "a\x1b[31mb", "a?[31mb"},
		{"newline", "a\nb", "a?b"},
		{"carriage return and tab", "a\r\tb", "a??b"},
		{"delete", "a\x7fb", "a?b"},
		{"c1 next line", "a\u0085b", "a?b"},
		{"c1 control sequence introducer", "a\u009bb", "a?b"},
		{"osc title sequence", "\x1b]0;evil\x07", "?]0;evil?"},
		{"plain text", "draft.out.claims", "draft.out.claims"},
		{"unicode and emoji", "日本語 مثال 😀", "日本語 مثال 😀"},
		{"empty", "", ""},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if actual := design.ReplaceControlCharacters(testCase.input); actual != testCase.expected {
				t.Errorf("expected %q, got %q", testCase.expected, actual)
			}
		})
	}
}
