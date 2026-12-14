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

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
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
func CheckSchedulerEntry(entry types.SchedulerEntry) error {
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
func runSchedulerProgram(ctx context.Context, processRunner types.ProcessRunner, command []string, stdin []byte) (types.ProcessResult, error) {
	result, err := processRunner.Run(ctx, types.ProcessRequest{Command: command, Stdin: stdin, Timeout: schedulerCommandTimeout})
	if err != nil {
		return types.ProcessResult{}, err
	}
	if result.ExitCode != 0 {
		return result, newSchedulerProgramError(command, result)
	}
	return result, nil
}

// newSchedulerProgramError builds the error of a program that exited non-zero, keeping at most 200 characters of stderr.
func newSchedulerProgramError(command []string, result types.ProcessResult) *SchedulerProgramError {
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
