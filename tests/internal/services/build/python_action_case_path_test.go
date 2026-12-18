package build_test

import (
	"testing"

	"harness_cli/internal/services/build"
)

func TestPythonActionCasePathAlwaysTargetsCasesFolder(t *testing.T) {
	for _, testCase := range []struct {
		name  string
		entry string
		want  string
	}{
		{name: "bare name", entry: "calendar", want: "tests/fixtures/next_post/cases/calendar.json"},
		{name: "recorded path", entry: "tests/fixtures/next_post/recorded/custom.json", want: "tests/fixtures/next_post/cases/custom.json"},
		{name: "unsafe path", entry: "../outside.json", want: ""},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			if got := build.PythonActionCasePath("next_post", testCase.entry); got != testCase.want {
				t.Errorf("PythonActionCasePath(%q) = %q, want %q", testCase.entry, got, testCase.want)
			}
		})
	}
}
