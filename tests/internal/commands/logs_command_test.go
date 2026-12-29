package commands_test

import (
	"strings"
	"testing"

	"harness_cli/internal/commands"
)

// logsTestHost is a session screen that knows where the logs are.
type logsTestHost struct {
	difficultyTestHost
	logFilePath    string
	runsFolderPath string
}

func (host *logsTestHost) LogFilePath() string    { return host.logFilePath }
func (host *logsTestHost) RunsFolderPath() string { return host.runsFolderPath }

// runCommandLine looks the slash command up and runs it on the host.
func runCommandLine(t *testing.T, host commands.Host, name string, arguments string) {
	t.Helper()
	slashCommand, found := commands.Lookup(name)
	if !found {
		t.Fatalf("%s is not registered", name)
	}
	slashCommand.Run(host, arguments)
}

// OB-5: /logs names the log file and the run folders, and says how to find the folder of a log line. It does not promise a
// folder for this session, because a session gets its folder only at its first event.
func TestLogsCommandPrintsBothPlaces(t *testing.T) {
	host := &logsTestHost{logFilePath: "/home/ada/.cache/forge/logs/session.log", runsFolderPath: "/work/digest/.forge/runs"}

	runCommandLine(t, host, "/logs", "")

	printed := strings.Join(host.notices, "\n")
	for _, expectedText := range []string{host.logFilePath, host.runsFolderPath, "forge_run", "at its first event"} {
		if !strings.Contains(printed, expectedText) {
			t.Errorf("expected %q in %q", expectedText, printed)
		}
	}
	if !strings.Contains(commands.HelpText(), "/logs") {
		t.Error("expected /logs in /help")
	}
}

// OB-5: without a cache folder there is no log file, and /logs says so instead of printing a blank.
func TestLogsCommandSaysWhenThereIsNoLogFile(t *testing.T) {
	host := &logsTestHost{runsFolderPath: "/work/digest/.forge/runs"}

	runCommandLine(t, host, "/logs", "")

	if printed := strings.Join(host.notices, "\n"); !strings.Contains(printed, "no log file") || !strings.Contains(printed, host.runsFolderPath) {
		t.Errorf("expected the missing log file and the run folders, got %q", printed)
	}
}

// OB-5: a screen without the capability gives an error, not a panic.
func TestLogsCommandOnAScreenWithoutLogs(t *testing.T) {
	host := &difficultyTestHost{}

	runCommandLine(t, host, "/logs", "")

	if len(host.errors) != 1 || len(host.notices) != 0 {
		t.Errorf("expected one error, got errors %v and notices %v", host.errors, host.notices)
	}
}
