package deployadapters

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"harness_cli/internal/adapters/processadapters"
)

// launchdPlistPermission lets launchd read the agent file; it is owned by the user (S51 D09).
const launchdPlistPermission = 0o644

// launchdMinuteTickSeconds is the StartInterval of the minute_tick mode.
const launchdMinuteTickSeconds = 60

// minuteTickScheduleMode is the schedule mode that fires every minute (models.ScheduleModeMinuteTick).
const minuteTickScheduleMode = "minute_tick"

// The launchctl sub-commands (S51 D09: bootstrap and bootout, not the deprecated load and unload).
const (
	launchctlBootout   = "bootout"
	launchctlBootstrap = "bootstrap"
	launchdDomainStart = "gui/"
)

// launchdPlistHeader starts every plist Forge writes.
const launchdPlistHeader = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
`

// launchdPlistFooter ends every plist Forge writes.
const launchdPlistFooter = "</dict>\n</plist>\n"

// launchdDeployer installs entries as launchd user agents.
type launchdDeployer struct {
	launchctlCommand      string
	processRunner         processadapters.ProcessRunner
	launchAgentsDirectory string
	userID                int
}

// NewLaunchdDeployer returns the launchd Deployer for the user's gui/<uid> domain.
func NewLaunchdDeployer(launchctlCommand string, processRunner processadapters.ProcessRunner, launchAgentsDirectory string, userID int) Deployer {
	return &launchdDeployer{
		launchctlCommand:      launchctlCommand,
		processRunner:         processRunner,
		launchAgentsDirectory: launchAgentsDirectory,
		userID:                userID,
	}
}

// Name returns "launchd".
func (deployer *launchdDeployer) Name() string {
	return "launchd"
}

// Install writes <LaunchAgents>/<id>.plist, unloads any old agent with that label and loads the new one.
func (deployer *launchdDeployer) Install(ctx context.Context, entry SchedulerEntry) error {
	plist, err := RenderLaunchdPlist(entry)
	if err != nil {
		return err
	}
	plistPath := deployer.plistPath(entry.ID)
	if err := writeFileAtomically(plistPath, plist, launchdPlistPermission); err != nil {
		return err
	}
	if err := deployer.bootOut(ctx, entry.ID); err != nil {
		return removePlistAfterFailedLoad(plistPath, err)
	}
	bootstrapCommand := []string{deployer.launchctlCommand, launchctlBootstrap, deployer.domain(), plistPath}
	if _, err := runSchedulerProgram(ctx, deployer.processRunner, bootstrapCommand, nil); err != nil {
		return removePlistAfterFailedLoad(plistPath, err)
	}
	return nil
}

// removePlistAfterFailedLoad deletes a plist launchd did not load, so launchd does not load it at the next login while
// Forge has no deployment for it. The load error stays findable with errors.As and errors.Is.
func removePlistAfterFailedLoad(plistPath string, loadError error) error {
	if removeError := removeFileIfPresent(plistPath); removeError != nil {
		return errors.Join(loadError, removeError)
	}
	return loadError
}

// Uninstall unloads the agent and deletes its plist. A missing agent or plist is not an error.
func (deployer *launchdDeployer) Uninstall(ctx context.Context, entryID string) error {
	if err := deployer.bootOut(ctx, entryID); err != nil {
		return err
	}
	err := os.Remove(deployer.plistPath(entryID))
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// bootOut runs `launchctl bootout gui/<uid>/<id>`. A non-zero exit only means the agent was not loaded, so it is
// ignored; a launchctl that cannot start comes back as the start error.
func (deployer *launchdDeployer) bootOut(ctx context.Context, entryID string) error {
	bootoutCommand := []string{deployer.launchctlCommand, launchctlBootout, deployer.domain() + "/" + entryID}
	_, err := runSchedulerProgram(ctx, deployer.processRunner, bootoutCommand, nil)
	var programError *SchedulerProgramError
	if errors.As(err, &programError) {
		return nil
	}
	return err
}

// domain is the user's launchd domain, gui/<uid>.
func (deployer *launchdDeployer) domain() string {
	return launchdDomainStart + strconv.Itoa(deployer.userID)
}

// plistPath is <LaunchAgents dir>/<id>.plist.
func (deployer *launchdDeployer) plistPath(entryID string) string {
	return filepath.Join(deployer.launchAgentsDirectory, entryID+".plist")
}

// RenderLaunchdPlist returns the entry's launchd agent file (§4.2 key order, every string XML-escaped).
func RenderLaunchdPlist(entry SchedulerEntry) ([]byte, error) {
	if err := CheckSchedulerEntry(entry); err != nil {
		return nil, err
	}
	var plist strings.Builder
	plist.WriteString(launchdPlistHeader)
	plist.WriteString("  <key>Label</key>" + plistString(entry.ID) + "\n")
	plist.WriteString("  <key>ProgramArguments</key><array>")
	for _, argument := range entry.Command {
		plist.WriteString(plistString(argument))
	}
	plist.WriteString("</array>\n")
	plist.WriteString("  <key>WorkingDirectory</key>" + plistString(entry.WorkingDirectory) + "\n")
	plist.WriteString("  <key>EnvironmentVariables</key>" + plistEnvironment(entry.Environment) + "\n")
	plist.WriteString("  <key>StandardOutPath</key>" + plistString(entry.LogPath) + "\n")
	plist.WriteString("  <key>StandardErrorPath</key>" + plistString(entry.LogPath) + "\n")
	plist.WriteString(plistSchedule(entry))
	plist.WriteString(launchdPlistFooter)
	return []byte(plist.String()), nil
}

// plistEnvironment renders KEY=VALUE pairs as a dict with the keys sorted.
func plistEnvironment(environment []string) string {
	sortedEnvironment := append([]string{}, environment...)
	sort.Strings(sortedEnvironment)
	var dict strings.Builder
	dict.WriteString("<dict>")
	for _, environmentValue := range sortedEnvironment {
		name, value, _ := strings.Cut(environmentValue, "=")
		dict.WriteString(plistKey(name) + plistString(value))
	}
	dict.WriteString("</dict>")
	return dict.String()
}

// plistSchedule renders StartInterval 60 for minute_tick, else one StartCalendarInterval dict per interval.
func plistSchedule(entry SchedulerEntry) string {
	if entry.ScheduleMode == minuteTickScheduleMode {
		return "  <key>StartInterval</key><integer>" + strconv.Itoa(launchdMinuteTickSeconds) + "</integer>\n"
	}
	var schedule strings.Builder
	schedule.WriteString("  <key>StartCalendarInterval</key><array>\n")
	for _, interval := range entry.CalendarIntervals {
		schedule.WriteString("    " + plistCalendarInterval(interval) + "\n")
	}
	schedule.WriteString("  </array>\n")
	return schedule.String()
}

// plistCalendarInterval renders one interval with its keys in the order Month, Day, Weekday, Hour, Minute.
func plistCalendarInterval(interval CalendarInterval) string {
	var dict strings.Builder
	dict.WriteString("<dict>")
	dict.WriteString(plistOptionalInteger("Month", interval.Month))
	dict.WriteString(plistOptionalInteger("Day", interval.Day))
	dict.WriteString(plistOptionalInteger("Weekday", interval.Weekday))
	dict.WriteString(plistOptionalInteger("Hour", interval.Hour))
	dict.WriteString(plistOptionalInteger("Minute", interval.Minute))
	dict.WriteString("</dict>")
	return dict.String()
}

// plistOptionalInteger renders <key>name</key><integer>value</integer>, or nothing when value is nil (any).
func plistOptionalInteger(name string, value *int) string {
	if value == nil {
		return ""
	}
	return plistKey(name) + "<integer>" + strconv.Itoa(*value) + "</integer>"
}

// plistKey renders an escaped <key>.
func plistKey(text string) string {
	return "<key>" + escapePlistText(text) + "</key>"
}

// plistString renders an escaped <string>.
func plistString(text string) string {
	return "<string>" + escapePlistText(text) + "</string>"
}

// escapePlistText escapes text for XML with xml.EscapeText.
func escapePlistText(text string) string {
	var escaped bytes.Buffer
	// xml.EscapeText only fails when the writer fails, and a bytes.Buffer never does.
	_ = xml.EscapeText(&escaped, []byte(text))
	return escaped.String()
}
