package deployadapters

import (
	"context"
	"errors"
	"strings"

	"harness_cli/internal/adapters/processadapters"
)

// CrontabBackupFile is where, inside the Forge folder, the crontab text before the last change is kept.
const CrontabBackupFile = "deploy/crontab.backup"

// crontabBackupPermission keeps the backup private: the user's crontab may hold their own secrets (S51 D21).
const crontabBackupPermission = 0o600

// crontabNoCrontabText is what `crontab -l` prints on stderr, with exit 1, for a user who has no crontab yet.
const crontabNoCrontabText = "no crontab for"

// crontabNoCrontabExitCode is the exit code of `crontab -l` for a user who has no crontab yet.
const crontabNoCrontabExitCode = 1

// The managed block markers (S51 D06) and the crontab arguments.
const (
	crontabBeginMarkerStart = "# BEGIN "
	crontabBeginMarkerNote  = " (managed by forge, do not edit)"
	crontabEndMarkerStart   = "# END "
	crontabListArgument     = "-l"
	crontabStdinArgument    = "-"
)

// crontabDeployer installs entries as a managed block in the user's crontab.
type crontabDeployer struct {
	crontabCommand string
	processRunner  processadapters.ProcessRunner
	backupPath     string
}

// NewCrontabDeployer returns the crontab Deployer. backupPath is absolute; the backup is written with mode 0600.
func NewCrontabDeployer(crontabCommand string, processRunner processadapters.ProcessRunner, backupPath string) Deployer {
	return &crontabDeployer{crontabCommand: crontabCommand, processRunner: processRunner, backupPath: backupPath}
}

// Name returns "crontab".
func (deployer *crontabDeployer) Name() string {
	return "crontab"
}

// Install reads the crontab, puts the entry's block in it, backs up the old text and writes the new text.
func (deployer *crontabDeployer) Install(ctx context.Context, entry SchedulerEntry) error {
	block, err := RenderCrontabBlock(entry)
	if err != nil {
		return err
	}
	currentCrontab, err := deployer.readCrontab(ctx)
	if err != nil {
		return err
	}
	newCrontab, err := ReplaceManagedBlock(currentCrontab, entry.ID, block)
	if err != nil {
		return err
	}
	return deployer.backUpAndWrite(ctx, currentCrontab, newCrontab)
}

// Uninstall removes the entry's block. With no block (or no crontab) it writes nothing.
func (deployer *crontabDeployer) Uninstall(ctx context.Context, entryID string) error {
	currentCrontab, err := deployer.readCrontab(ctx)
	if err != nil {
		return err
	}
	newCrontab, blockFound, err := RemoveManagedBlock(currentCrontab, entryID)
	if err != nil || !blockFound {
		return err
	}
	return deployer.backUpAndWrite(ctx, currentCrontab, newCrontab)
}

// readCrontab runs `crontab -l`. A user without a crontab gets "" instead of an error.
func (deployer *crontabDeployer) readCrontab(ctx context.Context) (string, error) {
	command := []string{deployer.crontabCommand, crontabListArgument}
	result, err := runSchedulerProgram(ctx, deployer.processRunner, command, nil)
	var programError *SchedulerProgramError
	if errors.As(err, &programError) && isNoCrontabAnswer(result) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	return string(result.Stdout), nil
}

// isNoCrontabAnswer reports whether `crontab -l` said the user has no crontab yet.
func isNoCrontabAnswer(result processadapters.ProcessResult) bool {
	return result.ExitCode == crontabNoCrontabExitCode && strings.Contains(string(result.Stderr), crontabNoCrontabText)
}

// backUpAndWrite saves the old crontab to the backup file and then installs the new text with `crontab -`.
// The crontab is never changed without a backup.
func (deployer *crontabDeployer) backUpAndWrite(ctx context.Context, currentCrontab string, newCrontab string) error {
	if err := writeFileAtomically(deployer.backupPath, []byte(currentCrontab), crontabBackupPermission); err != nil {
		return err
	}
	command := []string{deployer.crontabCommand, crontabStdinArgument}
	_, err := runSchedulerProgram(ctx, deployer.processRunner, command, []byte(newCrontab))
	return err
}

// RenderCrontabBlock returns the managed block of an entry: the BEGIN marker, one crontab line and the END marker,
// each ending with a newline. Every path and value is single-quoted with % escaped, so cron and the shell read it as is.
func RenderCrontabBlock(entry SchedulerEntry) (string, error) {
	if err := CheckSchedulerEntry(entry); err != nil {
		return "", err
	}
	lineParts := []string{entry.Schedule, "cd", quoteForCrontab(entry.WorkingDirectory), "&&"}
	for _, environmentValue := range entry.Environment {
		name, value, _ := strings.Cut(environmentValue, "=")
		lineParts = append(lineParts, name+"="+quoteForCrontab(value))
	}
	for _, argument := range entry.Command {
		lineParts = append(lineParts, quoteForCrontab(argument))
	}
	lineParts = append(lineParts, ">>", quoteForCrontab(entry.LogPath), "2>&1")
	crontabLine := strings.Join(lineParts, " ")
	return crontabBeginMarkerStart + entry.ID + crontabBeginMarkerNote + "\n" + crontabLine + "\n" + crontabEndMarkerStart + entry.ID + "\n", nil
}

// quoteForCrontab puts text in single quotes for the shell (a single quote inside closes the quotes, adds an escaped
// quote and opens them again) and escapes % as \%, because cron turns a bare % into a newline.
func quoteForCrontab(text string) string {
	escapedText := strings.ReplaceAll(text, "%", `\%`)
	escapedText = strings.ReplaceAll(escapedText, "'", `'\''`)
	return "'" + escapedText + "'"
}

// ReplaceManagedBlock puts block in place of the entry's managed block, or appends it when there is none.
// Every other line stays byte for byte. A broken block is ErrManagedBlockBroken.
func ReplaceManagedBlock(crontab string, entryID string, block string) (string, error) {
	lines := strings.SplitAfter(crontab, "\n")
	beginIndex, endIndex, blockFound, err := findManagedBlock(lines, entryID)
	if err != nil {
		return "", err
	}
	if !blockFound {
		return appendCrontabBlock(crontab, block), nil
	}
	before := strings.Join(lines[:beginIndex], "")
	after := strings.Join(lines[endIndex+1:], "")
	return before + block + after, nil
}

// RemoveManagedBlock takes the entry's managed block out of the crontab. The bool says whether a block was found.
func RemoveManagedBlock(crontab string, entryID string) (string, bool, error) {
	lines := strings.SplitAfter(crontab, "\n")
	beginIndex, endIndex, blockFound, err := findManagedBlock(lines, entryID)
	if err != nil {
		return "", false, err
	}
	if !blockFound {
		return crontab, false, nil
	}
	before := strings.Join(lines[:beginIndex], "")
	after := strings.Join(lines[endIndex+1:], "")
	return before + after, true, nil
}

// appendCrontabBlock adds the block at the end, after a newline when the old text does not end with one.
func appendCrontabBlock(crontab string, block string) string {
	if crontab != "" && !strings.HasSuffix(crontab, "\n") {
		crontab += "\n"
	}
	return crontab + block
}

// findManagedBlock returns the line numbers of the entry's BEGIN and END markers. No markers at all is "not found";
// exactly one BEGIN followed later by one END is the block; anything else is ErrManagedBlockBroken.
func findManagedBlock(lines []string, entryID string) (int, int, bool, error) {
	beginIndexes := []int{}
	endIndexes := []int{}
	for lineIndex, line := range lines {
		lineText := strings.TrimSuffix(line, "\n")
		if isBeginMarker(lineText, entryID) {
			beginIndexes = append(beginIndexes, lineIndex)
		}
		if lineText == crontabEndMarkerStart+entryID {
			endIndexes = append(endIndexes, lineIndex)
		}
	}
	if len(beginIndexes) == 0 && len(endIndexes) == 0 {
		return 0, 0, false, nil
	}
	if len(beginIndexes) != 1 || len(endIndexes) != 1 || beginIndexes[0] > endIndexes[0] {
		return 0, 0, false, ErrManagedBlockBroken
	}
	return beginIndexes[0], endIndexes[0], true, nil
}

// isBeginMarker reports whether a whole line is the entry's BEGIN marker: "# BEGIN <id>" alone or followed by a space.
// A longer id that starts with ours, or a marker quoted inside other text, is not a marker.
func isBeginMarker(lineText string, entryID string) bool {
	marker := crontabBeginMarkerStart + entryID
	return lineText == marker || strings.HasPrefix(lineText, marker+" ")
}
