package deployadapters_test

import (
	"context"
	"fmt"

	"harness_cli/internal/adapters/deployadapters"
	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/models/deploymodels"
)

// deployerExampleEntryID is the entry id of the §4.2 examples.
const deployerExampleEntryID = "forge-1a2b3c4d5e6f"

// deployerExampleBeginMarker and deployerExampleEndMarker are the §4.2 block markers of the example entry.
const (
	deployerExampleBeginMarker = "# BEGIN forge-1a2b3c4d5e6f (managed by forge, do not edit)"
	deployerExampleEndMarker   = "# END forge-1a2b3c4d5e6f"
)

// deployerExampleCrontabLine is the one crontab line of the example entry. Environment values come in the entry's
// sorted order (the §4.2 example lists them unsorted; S51 decision in the test manifest).
const deployerExampleCrontabLine = "0 9,13,18 * * 1-5 cd '/Users/ana/x-poster' && " +
	"FORGE_DIR='/Users/ana/x-poster/.forge' FORGE_NODE_COMMAND='/opt/homebrew/bin/node' " +
	"FORGE_PROJECT_DIR='/Users/ana/x-poster' PATH='/opt/homebrew/bin:/usr/bin:/bin' " +
	"'/usr/local/bin/forge' 'runs' 'start' '--scheduled' >> '/Users/ana/x-poster/.forge/deploy/scheduler.log' 2>&1"

// deployerScriptedAnswer is one canned answer of the scripted process runner.
type deployerScriptedAnswer struct {
	result processadapters.ProcessResult
	err    error
}

// deployerScriptedProcessRunner records every request and answers the n-th Run with the n-th scripted answer.
// When the script runs out it answers exit 0 with no output.
type deployerScriptedProcessRunner struct {
	answers  []deployerScriptedAnswer
	requests []processadapters.ProcessRequest
}

// Run records the request and returns the next scripted answer.
func (runner *deployerScriptedProcessRunner) Run(ctx context.Context, request processadapters.ProcessRequest) (processadapters.ProcessResult, error) {
	runner.requests = append(runner.requests, request)
	callIndex := len(runner.requests) - 1
	if callIndex >= len(runner.answers) {
		return processadapters.ProcessResult{}, nil
	}
	answer := runner.answers[callIndex]
	return answer.result, answer.err
}

// LookPath is never used by a deployer: a missing program shows up as the start error of Run.
func (runner *deployerScriptedProcessRunner) LookPath(program string) (string, error) {
	return "", fmt.Errorf("LookPath must not be called by a deployer, got %q", program)
}

// commands returns the command of every recorded request, in order.
func (runner *deployerScriptedProcessRunner) commands() [][]string {
	commands := [][]string{}
	for _, request := range runner.requests {
		commands = append(commands, request.Command)
	}
	return commands
}

// deployerExitAnswer is an answer for a program that ran and exited with the code, stdout and stderr.
func deployerExitAnswer(exitCode int, stdout string, stderr string) deployerScriptedAnswer {
	return deployerScriptedAnswer{result: processadapters.ProcessResult{ExitCode: exitCode, Stdout: []byte(stdout), Stderr: []byte(stderr)}}
}

// deployerExampleEntry is the §4.2 entry: calendar mode, absolute paths and the four sorted environment values.
func deployerExampleEntry() deployadapters.SchedulerEntry {
	return deployadapters.SchedulerEntry{
		ID:           deployerExampleEntryID,
		Schedule:     "0 9,13,18 * * 1-5",
		ScheduleMode: deploymodels.ScheduleModeCalendar,
		Command:      []string{"/usr/local/bin/forge", "runs", "start", "--scheduled"},
		Environment: []string{
			"FORGE_DIR=/Users/ana/x-poster/.forge",
			"FORGE_NODE_COMMAND=/opt/homebrew/bin/node",
			"FORGE_PROJECT_DIR=/Users/ana/x-poster",
			"PATH=/opt/homebrew/bin:/usr/bin:/bin",
		},
		WorkingDirectory: "/Users/ana/x-poster",
		LogPath:          "/Users/ana/x-poster/.forge/deploy/scheduler.log",
	}
}

// deployerExampleBlock is the managed block of the example entry, ending with a newline.
func deployerExampleBlock() string {
	return deployerExampleBeginMarker + "\n" + deployerExampleCrontabLine + "\n" + deployerExampleEndMarker + "\n"
}

// deployerBlockFor is a managed block for any id with one line inside.
func deployerBlockFor(entryID string, line string) string {
	return "# BEGIN " + entryID + " (managed by forge, do not edit)\n" + line + "\n# END " + entryID + "\n"
}

// deployerIntPointer returns a pointer to the number, for calendar intervals.
func deployerIntPointer(number int) *int {
	return &number
}
