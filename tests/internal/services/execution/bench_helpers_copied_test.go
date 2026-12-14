package execution_test

import (
	"bytes"
	"strings"
	"testing"
)

// Test helpers copied from the bench package tests, because a test can only use helpers of its own package.

// ablationRequireLogLine fails unless one log line holds every one of the parts.
func ablationRequireLogLine(t *testing.T, logOutput *bytes.Buffer, parts ...string) {
	t.Helper()
	for _, line := range strings.Split(logOutput.String(), "\n") {
		if ablationLineHasAll(line, parts) {
			return
		}
	}
	t.Errorf("expected a log line with %q, got:\n%s", parts, logOutput.String())
}

// ablationLineHasAll says whether the line contains every part.
func ablationLineHasAll(line string, parts []string) bool {
	for _, part := range parts {
		if !strings.Contains(line, part) {
			return false
		}
	}
	return true
}
