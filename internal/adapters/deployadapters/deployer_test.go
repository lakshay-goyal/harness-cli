package deployadapters_test

import (
	"testing"

	"harness_cli/internal/adapters/deployadapters"
)

// T05 (R12; finder E13): a newline, carriage return or NUL in any path, command argument or environment value
// (including the node path and PATH) makes CheckSchedulerEntry fail; a clean entry passes.
func TestCheckSchedulerEntryRejectsControlCharacters(t *testing.T) {
	testCases := []struct {
		name          string
		changeEntry   func(entry *deployadapters.SchedulerEntry)
		expectAnError bool
	}{
		{name: "clean entry", changeEntry: func(entry *deployadapters.SchedulerEntry) {}, expectAnError: false},
		{name: "spaces and quotes are fine", changeEntry: func(entry *deployadapters.SchedulerEntry) {
			entry.WorkingDirectory = "/Users/ana/it's 100% mine"
		}, expectAnError: false},
		{name: "newline in the working folder", changeEntry: func(entry *deployadapters.SchedulerEntry) {
			entry.WorkingDirectory = "/Users/ana/x\nposter"
		}, expectAnError: true},
		{name: "carriage return in the log path", changeEntry: func(entry *deployadapters.SchedulerEntry) {
			entry.LogPath = "/Users/ana/x-poster/.forge/deploy/scheduler.log\r"
		}, expectAnError: true},
		{name: "NUL in the forge program", changeEntry: func(entry *deployadapters.SchedulerEntry) {
			entry.Command[0] = "/usr/local/bin/forge\x00"
		}, expectAnError: true},
		{name: "newline in a command argument", changeEntry: func(entry *deployadapters.SchedulerEntry) {
			entry.Command[3] = "--scheduled\n* * * * * rm -rf /"
		}, expectAnError: true},
		{name: "newline in the node path", changeEntry: func(entry *deployadapters.SchedulerEntry) {
			entry.Environment[1] = "FORGE_NODE_COMMAND=/opt/home\nbrew/bin/node"
		}, expectAnError: true},
		{name: "carriage return in PATH", changeEntry: func(entry *deployadapters.SchedulerEntry) {
			entry.Environment[3] = "PATH=/opt/homebrew/bin:/usr/bin:/bin\r"
		}, expectAnError: true},
		{name: "NUL in FORGE_DIR", changeEntry: func(entry *deployadapters.SchedulerEntry) {
			entry.Environment[0] = "FORGE_DIR=/Users/ana/x-poster/.forge\x00"
		}, expectAnError: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			entry := deployerExampleEntry()
			testCase.changeEntry(&entry)

			err := deployadapters.CheckSchedulerEntry(entry)

			if testCase.expectAnError && err == nil {
				t.Errorf("expected an error for %q", testCase.name)
			}
			if !testCase.expectAnError && err != nil {
				t.Errorf("expected no error, got %v", err)
			}
		})
	}
}
