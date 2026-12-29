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

// A search says why it could not look into the file it was asked about; "no matches" would be false.
func TestGrepProjectRefusesANamedPipe(t *testing.T) {
	toolbox, projectDirectory := newFileToolbox(t)
	if err := syscall.Mkfifo(filepath.Join(projectDirectory, "pipe"), 0o600); err != nil {
		t.Skip("this system cannot make a named pipe: " + err.Error())
	}

	pipeOutput, pipeErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"plain","path":"pipe"}`)
	walked, walkErr := callFileTool(t, toolbox.GrepProject, `{"pattern":"plain"}`)

	if pipeErr == nil || !strings.Contains(pipeErr.Error(), "not a regular file") {
		t.Errorf("search of a pipe = %q, error = %v, want a refusal", pipeOutput, pipeErr)
	}
	if walkErr != nil || walked != "notes.md:1: plain notes" {
		t.Errorf("search of the project = %q, error = %v, want the pipe passed over", walked, walkErr)
	}
}
