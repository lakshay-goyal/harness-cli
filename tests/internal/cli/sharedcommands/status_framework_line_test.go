package sharedcommands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/cli/sharedcommands"
)

// fakeFrameworkLineSource gives a notice and a status line, as the framework change service does.
type fakeFrameworkLineSource struct {
	notice string
	line   string
}

func (source fakeFrameworkLineSource) FrameworkNotice() string     { return source.notice }
func (source fakeFrameworkLineSource) FrameworkStatusLine() string { return source.line }

// S08-081: `forge status` shows the line "Framework   crewai = crewai, ok" on a line of its own, below the phase
// table, whether the notice for a changed config.json is there or not.
func TestStatusShowsTheFrameworkLine(t *testing.T) {
	const line = "Framework   crewai = crewai, ok"
	command := sharedcommands.NewStatusCommandWithFramework(newTestProjectService(newStatusTestStore(t)), nil, fakeFrameworkLineSource{line: line})

	result := runCommandForTest(t, command, "")

	if result.ExitCode != 0 || !strings.Contains(result.Stdout, "\n"+line+"\n") {
		t.Errorf("exit = %d, stdout = %q; want the line %q on its own line", result.ExitCode, result.Stdout, line)
	}
}

// Without a line (no signed contract) status prints no framework line, and the notice of a changed config.json
// still comes as before.
func TestStatusShowsNoFrameworkLineWhenThereIsNone(t *testing.T) {
	command := sharedcommands.NewStatusCommandWithFramework(newTestProjectService(newStatusTestStore(t)), nil, fakeFrameworkLineSource{notice: "a notice"})

	result := runCommandForTest(t, command, "")

	if strings.Contains(result.Stdout, "Framework   ") || !strings.Contains(result.Stdout, "a notice\n") {
		t.Errorf("stdout = %q; want the notice and no framework line", result.Stdout)
	}
}
