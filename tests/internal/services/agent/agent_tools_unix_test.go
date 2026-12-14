//go:build unix

package agent_test

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestReadProjectFileRefusesAPipeWithoutBlocking(t *testing.T) {
	toolbox, projectDirectory := newFileToolbox(t)
	if err := syscall.Mkfifo(filepath.Join(projectDirectory, "pipe"), 0o600); err != nil {
		t.Skip("this system cannot make a named pipe: " + err.Error())
	}

	result := readFile(toolbox, "pipe")

	if !result.IsError || !strings.Contains(result.Text, "not a regular file") {
		t.Fatalf("result = %+v, want a refusal", result)
	}
}
