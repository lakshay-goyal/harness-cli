package deployadapters_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/adapters/deployadapters"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/types"
)

// deployerLaunchdUserID is the user id the launchd tests use in gui/<uid>.
const deployerLaunchdUserID = 501

// deployerPlistHead is the §4.2 plist up to the schedule key, for the example entry.
const deployerPlistHead = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key><string>forge-1a2b3c4d5e6f</string>
  <key>ProgramArguments</key><array><string>/usr/local/bin/forge</string><string>runs</string><string>start</string><string>--scheduled</string></array>
  <key>WorkingDirectory</key><string>/Users/ana/x-poster</string>
  <key>EnvironmentVariables</key><dict><key>FORGE_DIR</key><string>/Users/ana/x-poster/.forge</string><key>FORGE_NODE_COMMAND</key><string>/opt/homebrew/bin/node</string><key>FORGE_PROJECT_DIR</key><string>/Users/ana/x-poster</string><key>PATH</key><string>/opt/homebrew/bin:/usr/bin:/bin</string></dict>
  <key>StandardOutPath</key><string>/Users/ana/x-poster/.forge/deploy/scheduler.log</string>
  <key>StandardErrorPath</key><string>/Users/ana/x-poster/.forge/deploy/scheduler.log</string>
`

// deployerPlistTail closes the plist.
const deployerPlistTail = "</dict>\n</plist>\n"

// deployerLaunchdCalendarEntry is the example entry with two calendar intervals (Mon and Tue at 09:00).
func deployerLaunchdCalendarEntry() types.SchedulerEntry {
	entry := deployerExampleEntry()
	entry.Schedule = "0 9 * * 1-2"
	entry.CalendarIntervals = []types.CalendarInterval{
		{Weekday: deployerIntPointer(1), Hour: deployerIntPointer(9), Minute: deployerIntPointer(0)},
		{Weekday: deployerIntPointer(2), Hour: deployerIntPointer(9), Minute: deployerIntPointer(0)},
	}
	return entry
}

// T11 (R13; finder E11): the plist matches §4.2 byte for byte for calendar mode (interval keys in the order Month, Day,
// Weekday, Hour, Minute, as the §4.2 text says) and for minute_tick (StartInterval 60); strings are XML-escaped and
// non-ASCII text stays as it is.
func TestRenderLaunchdPlistMatchesTheContract(t *testing.T) {
	minuteTickEntry := deployerExampleEntry()
	minuteTickEntry.Schedule = "* * * * *"
	minuteTickEntry.ScheduleMode = deploymodels.ScheduleModeMinuteTick
	testCases := []struct {
		name          string
		entry         types.SchedulerEntry
		expectedPlist string
	}{
		{
			name:  "calendar",
			entry: deployerLaunchdCalendarEntry(),
			expectedPlist: deployerPlistHead + "  <key>StartCalendarInterval</key><array>\n" +
				"    <dict><key>Weekday</key><integer>1</integer><key>Hour</key><integer>9</integer><key>Minute</key><integer>0</integer></dict>\n" +
				"    <dict><key>Weekday</key><integer>2</integer><key>Hour</key><integer>9</integer><key>Minute</key><integer>0</integer></dict>\n" +
				"  </array>\n" + deployerPlistTail,
		},
		{
			name:          "minute tick",
			entry:         minuteTickEntry,
			expectedPlist: deployerPlistHead + "  <key>StartInterval</key><integer>60</integer>\n" + deployerPlistTail,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			plist, err := deployadapters.RenderLaunchdPlist(testCase.entry)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if string(plist) != testCase.expectedPlist {
				t.Errorf("expected plist\n%s\ngot\n%s", testCase.expectedPlist, plist)
			}
		})
	}

	t.Run("escaping", func(t *testing.T) {
		entry := deployerExampleEntry()
		entry.WorkingDirectory = "/Users/ana/R&D <x>"
		entry.LogPath = "/Users/jürgen/x-poster/.forge/deploy/scheduler.log"

		plist, err := deployadapters.RenderLaunchdPlist(entry)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !strings.Contains(string(plist), "<string>/Users/ana/R&amp;D &lt;x&gt;</string>") {
			t.Errorf("expected & and < escaped, got\n%s", plist)
		}
		if !strings.Contains(string(plist), "<string>/Users/jürgen/x-poster/.forge/deploy/scheduler.log</string>") {
			t.Errorf("expected non-ASCII text kept as it is, got\n%s", plist)
		}
	})
}

// T12 (R13, R14; E08, E09): install writes <dir>/<id>.plist with mode 0644 (folder created, no temp file left), runs
// bootout then bootstrap; a failing bootout exit is ignored, a failing bootstrap is a SchedulerProgramError and a
// missing launchctl comes back unchanged. Uninstall boots out and deletes the plist; a missing plist is not an error.
func TestLaunchdDeployerBootsOutThenBootstraps(t *testing.T) {
	entry := deployerLaunchdCalendarEntry()
	bootoutCommand := []string{"launchctl", "bootout", "gui/501/forge-1a2b3c4d5e6f"}

	t.Run("install with bootout not loaded (E08)", func(t *testing.T) {
		launchAgentsDirectory := filepath.Join(t.TempDir(), "LaunchAgents")
		plistPath := filepath.Join(launchAgentsDirectory, deployerExampleEntryID+".plist")
		processRunner := &deployerScriptedProcessRunner{answers: []deployerScriptedAnswer{
			deployerExitAnswer(113, "", "Boot-out failed: 113: Could not find specified service\n"), deployerExitAnswer(0, "", ""),
		}}
		deployer := deployadapters.NewLaunchdDeployer("launchctl", processRunner, launchAgentsDirectory, deployerLaunchdUserID)

		err := deployer.Install(context.Background(), entry)

		if err != nil {
			t.Fatalf("expected a failed bootout to be ignored, got %v", err)
		}
		expectedCommands := [][]string{bootoutCommand, {"launchctl", "bootstrap", "gui/501", plistPath}}
		if !reflect.DeepEqual(processRunner.commands(), expectedCommands) {
			t.Errorf("expected %q, got %q", expectedCommands, processRunner.commands())
		}
		plistInfo, err := os.Stat(plistPath)
		if err != nil {
			t.Fatalf("expected the plist file, got %v", err)
		}
		if plistInfo.Mode().Perm() != 0o644 {
			t.Errorf("expected mode 0644, got %v", plistInfo.Mode().Perm())
		}
		writtenPlist, err := os.ReadFile(plistPath)
		expectedPlist, renderError := deployadapters.RenderLaunchdPlist(entry)
		if err != nil || renderError != nil || !bytes.Equal(writtenPlist, expectedPlist) {
			t.Errorf("expected the rendered plist on disk, got %v / %v", err, renderError)
		}
		folderEntries, err := os.ReadDir(launchAgentsDirectory)
		if err != nil || len(folderEntries) != 1 {
			t.Errorf("expected only the plist in the folder (no temp file), got %d entries (%v)", len(folderEntries), err)
		}
		if deployer.Name() != "launchd" {
			t.Errorf("expected the name launchd, got %q", deployer.Name())
		}
	})

	t.Run("bootstrap fails (E09)", func(t *testing.T) {
		processRunner := &deployerScriptedProcessRunner{answers: []deployerScriptedAnswer{
			deployerExitAnswer(0, "", ""), deployerExitAnswer(5, "", "Bootstrap failed: 5: Input/output error\n"),
		}}
		launchAgentsDirectory := t.TempDir()
		deployer := deployadapters.NewLaunchdDeployer("launchctl", processRunner, launchAgentsDirectory, deployerLaunchdUserID)

		err := deployer.Install(context.Background(), entry)

		var programError *deployadapters.SchedulerProgramError
		if !errors.As(err, &programError) {
			t.Fatalf("expected a SchedulerProgramError, got %v", err)
		}
		if programError.Program != "launchctl" || programError.ExitCode != 5 || !strings.Contains(programError.Stderr, "Bootstrap failed: 5: Input/output error") {
			t.Errorf("expected launchctl exit 5 with the stderr, got %+v", programError)
		}
		plistPath := filepath.Join(launchAgentsDirectory, entry.ID+".plist")
		if _, statError := os.Stat(plistPath); !errors.Is(statError, os.ErrNotExist) {
			t.Errorf("expected the plist launchd did not load to be removed (review F04), got %v", statError)
		}
	})

	t.Run("launchctl missing", func(t *testing.T) {
		processRunner := &deployerScriptedProcessRunner{answers: []deployerScriptedAnswer{{err: &exec.Error{Name: "launchctl", Err: exec.ErrNotFound}}}}
		launchAgentsDirectory := t.TempDir()
		deployer := deployadapters.NewLaunchdDeployer("launchctl", processRunner, launchAgentsDirectory, deployerLaunchdUserID)

		err := deployer.Install(context.Background(), entry)

		if !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("expected the start error unchanged, got %v", err)
		}
		plistPath := filepath.Join(launchAgentsDirectory, entry.ID+".plist")
		if _, statError := os.Stat(plistPath); !errors.Is(statError, os.ErrNotExist) {
			t.Errorf("expected the plist launchd did not load to be removed (review F04), got %v", statError)
		}
	})

	t.Run("uninstall deletes the plist", func(t *testing.T) {
		launchAgentsDirectory := t.TempDir()
		plistPath := filepath.Join(launchAgentsDirectory, deployerExampleEntryID+".plist")
		if err := os.WriteFile(plistPath, []byte("<plist/>"), 0o644); err != nil {
			t.Fatalf("could not write the plist: %v", err)
		}
		processRunner := &deployerScriptedProcessRunner{answers: []deployerScriptedAnswer{deployerExitAnswer(0, "", "")}}
		deployer := deployadapters.NewLaunchdDeployer("launchctl", processRunner, launchAgentsDirectory, deployerLaunchdUserID)

		err := deployer.Uninstall(context.Background(), deployerExampleEntryID)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !reflect.DeepEqual(processRunner.commands(), [][]string{bootoutCommand}) {
			t.Errorf("expected one bootout, got %q", processRunner.commands())
		}
		if _, statError := os.Stat(plistPath); !errors.Is(statError, os.ErrNotExist) {
			t.Errorf("expected the plist to be deleted, got %v", statError)
		}
	})

	t.Run("uninstall of a missing entry", func(t *testing.T) {
		processRunner := &deployerScriptedProcessRunner{answers: []deployerScriptedAnswer{deployerExitAnswer(113, "", "Boot-out failed: 113\n")}}
		deployer := deployadapters.NewLaunchdDeployer("launchctl", processRunner, t.TempDir(), deployerLaunchdUserID)

		err := deployer.Uninstall(context.Background(), deployerExampleEntryID)

		if err != nil {
			t.Errorf("expected a missing entry not to be an error, got %v", err)
		}
	})
}
