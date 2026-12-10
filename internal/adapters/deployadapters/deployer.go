package deployadapters

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
)

// schedulerCommandTimeout bounds every crontab and launchctl call; both answer at once on a healthy machine.
const schedulerCommandTimeout = 30 * time.Second

// schedulerStderrLimit is the most characters of a failing scheduler program's stderr kept in an error.
const schedulerStderrLimit = 200

// schedulerForbiddenCharacters may never appear in a scheduler entry: they would end the crontab line or the plist value.
const schedulerForbiddenCharacters = "\n\r\x00"

// schedulerControlCharacterReason is the reason given when a path, argument or value holds a forbidden character.
const schedulerControlCharacterReason = "must not contain a line break, carriage return or NUL"

// schedulerFolderPermission is the mode of folders a deployer creates (the LaunchAgents and deploy folders).
const schedulerFolderPermission = 0o755

// SchedulerEntry is one thing the OS scheduler runs.
type SchedulerEntry struct {
	ID                string             `json:"id"`
	Schedule          string             `json:"schedule"` // 5 crontab fields; "* * * * *" for minute_tick
	ScheduleMode      string             `json:"schedule_mode"`
	CalendarIntervals []CalendarInterval `json:"calendar_intervals"` // launchd, calendar mode only
	Command           []string           `json:"command"`
	Environment       []string           `json:"environment"` // KEY=VALUE, sorted
	WorkingDirectory  string             `json:"working_directory"`
	LogPath           string             `json:"log_path"`
}

// CalendarInterval is one launchd StartCalendarInterval dict; nil means any value.
type CalendarInterval struct {
	Month   *int `json:"month,omitempty"`
	Day     *int `json:"day,omitempty"`
	Weekday *int `json:"weekday,omitempty"`
	Hour    *int `json:"hour,omitempty"`
	Minute  *int `json:"minute,omitempty"`
}

// Deployer installs and removes scheduler entries. It holds no business rules.
type Deployer interface {
	// Name is the scheduler: crontab, launchd or fake.
	Name() string
	// Install adds the entry, replacing an entry with the same ID.
	Install(ctx context.Context, entry SchedulerEntry) error
	// Uninstall removes the entry; a missing entry is not an error.
	Uninstall(ctx context.Context, entryID string) error
}

// ErrManagedBlockBroken means the crontab holds a forge block without its matching marker, or twice.
var ErrManagedBlockBroken = deployerrors.ErrManagedBlockBroken

// SchedulerProgramError is a scheduler program that ran and failed.
type SchedulerProgramError struct {
	Program   string
	Arguments []string
	ExitCode  int
	Stderr    string // at most 200 characters
}

// Error names the program, its arguments, its exit code and what it printed on stderr.
func (e *SchedulerProgramError) Error() string {
	commandText := strings.Join(append([]string{e.Program}, e.Arguments...), " ")
	return fmt.Sprintf("%q exited %d: %q", commandText, e.ExitCode, e.Stderr)
}

// CheckSchedulerEntry refuses a line break, carriage return or NUL in any path, command argument or environment value.
func CheckSchedulerEntry(entry SchedulerEntry) error {
	textsToCheck := []string{entry.ID, entry.Schedule, entry.WorkingDirectory, entry.LogPath}
	textsToCheck = append(textsToCheck, entry.Command...)
	textsToCheck = append(textsToCheck, entry.Environment...)
	for _, text := range textsToCheck {
		if strings.ContainsAny(text, schedulerForbiddenCharacters) {
			return sharederrors.NewErrInvalidInput("path", schedulerControlCharacterReason)
		}
	}
	return nil
}

// runSchedulerProgram runs one scheduler program call with the scheduler timeout. A program that cannot start comes
// back as the raw start error; a non-zero exit is a *SchedulerProgramError.
func runSchedulerProgram(ctx context.Context, processRunner processadapters.ProcessRunner, command []string, stdin []byte) (processadapters.ProcessResult, error) {
	result, err := processRunner.Run(ctx, processadapters.ProcessRequest{Command: command, Stdin: stdin, Timeout: schedulerCommandTimeout})
	if err != nil {
		return processadapters.ProcessResult{}, err
	}
	if result.ExitCode != 0 {
		return result, newSchedulerProgramError(command, result)
	}
	return result, nil
}

// newSchedulerProgramError builds the error of a program that exited non-zero, keeping at most 200 characters of stderr.
func newSchedulerProgramError(command []string, result processadapters.ProcessResult) *SchedulerProgramError {
	stderrText := strings.TrimSpace(string(result.Stderr))
	if utf8.RuneCountInString(stderrText) > schedulerStderrLimit {
		stderrText = string([]rune(stderrText)[:schedulerStderrLimit])
	}
	return &SchedulerProgramError{Program: command[0], Arguments: command[1:], ExitCode: result.ExitCode, Stderr: stderrText}
}

// writeFileAtomically writes data to a temporary file in the target's folder (created when missing), gives it the
// mode, and renames it over the target, so a crash never leaves a half-written file.
func writeFileAtomically(targetPath string, data []byte, mode os.FileMode) error {
	folder := filepath.Dir(targetPath)
	if err := os.MkdirAll(folder, schedulerFolderPermission); err != nil {
		return err
	}
	temporaryFile, err := os.CreateTemp(folder, "."+filepath.Base(targetPath)+".*.tmp")
	if err != nil {
		return err
	}
	temporaryPath := temporaryFile.Name()
	if err := fillTemporaryFile(temporaryFile, data, mode); err != nil {
		removeError := os.Remove(temporaryPath)
		return errors.Join(err, removeError)
	}
	if err := os.Rename(temporaryPath, targetPath); err != nil {
		removeError := os.Remove(temporaryPath)
		return errors.Join(err, removeError)
	}
	return nil
}

// fillTemporaryFile writes data, sets the mode and closes the file, returning the first failure.
func fillTemporaryFile(temporaryFile *os.File, data []byte, mode os.FileMode) error {
	if _, err := temporaryFile.Write(data); err != nil {
		closeError := temporaryFile.Close()
		return errors.Join(err, closeError)
	}
	if err := temporaryFile.Chmod(mode); err != nil {
		closeError := temporaryFile.Close()
		return errors.Join(err, closeError)
	}
	return temporaryFile.Close()
}
