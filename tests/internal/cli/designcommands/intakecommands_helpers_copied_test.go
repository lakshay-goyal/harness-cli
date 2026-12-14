package designcommands_test

import (
	"os"
	"path/filepath"
	"testing"
)

// Test helpers copied from the intakecommands package tests, because a test can only use helpers of its own package.

// writeIntakeAnswerFile writes an answer file into a fresh temporary folder and returns its path.
func writeIntakeAnswerFile(t *testing.T, fileName string, content string) string {
	t.Helper()
	answerFilePath := filepath.Join(t.TempDir(), fileName)
	if err := os.WriteFile(answerFilePath, []byte(content), 0o600); err != nil {
		t.Fatalf("could not write the answer file: %v", err)
	}
	return answerFilePath
}
