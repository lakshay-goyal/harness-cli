package deployadapters_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/deployadapters"
	"harness_cli/internal/types"
)

// deployerCrontabListCommand and deployerCrontabWriteCommand are the only two crontab calls (§4.3).
var (
	deployerCrontabListCommand  = []string{"crontab", "-l"}
	deployerCrontabWriteCommand = []string{"crontab", "-"}
)

// deployerNoCrontabStderr is what crontab -l prints, with exit 1, for a user without a crontab (E01).
const deployerNoCrontabStderr = "crontab: no crontab for ana\n"

// deployerBackupPath returns <temp>/deploy/crontab.backup; the deploy folder does not exist yet.
func deployerBackupPath(t *testing.T) string {
	t.Helper()

	return filepath.Join(t.TempDir(), "deploy", "crontab.backup")
}

// deployerRequireOnlyBackupInFolder fails the test when the backup folder holds anything but the backup (no temp file left).
func deployerRequireOnlyBackupInFolder(t *testing.T, backupPath string) {
	t.Helper()

	folderEntries, err := os.ReadDir(filepath.Dir(backupPath))
	if err != nil {
		t.Fatalf("expected the backup folder to exist, got %v", err)
	}
	if len(folderEntries) != 1 || folderEntries[0].Name() != filepath.Base(backupPath) {
		names := []string{}
		for _, folderEntry := range folderEntries {
			names = append(names, folderEntry.Name())
		}
		t.Errorf("expected only %s in the folder, got %v", filepath.Base(backupPath), names)
	}
}

// T06 (R12, R08; E05, E06; finder E12): the block is the §4.2 markers plus one line; every path and environment value
// is single-quoted, a ' becomes '\” and a % becomes \%; spaces, $ and backticks stay inside the quotes.
func TestRenderCrontabBlockQuotesPathsAndEscapesPercent(t *testing.T) {
	percentEntry := types.SchedulerEntry{
		ID:               deployerExampleEntryID,
		Schedule:         "30 8 * * *",
		Command:          []string{"/Users/ana/100% sure/bin/forge", "runs", "start", "--scheduled"},
		Environment:      []string{"FORGE_DIR=/Users/ana/100% sure/it's/.forge"},
		WorkingDirectory: "/Users/ana/100% sure/it's",
		LogPath:          "/Users/ana/100% sure/it's/.forge/deploy/scheduler.log",
	}
	shellEntry := types.SchedulerEntry{
		ID:               deployerExampleEntryID,
		Schedule:         "* * * * *",
		Command:          []string{"/usr/local/bin/forge", "runs", "start", "--scheduled"},
		Environment:      []string{"FORGE_DIR=/Users/ana/my $HOME `x`/.forge", "PATH=/opt/my node/bin:/usr/bin:/bin"},
		WorkingDirectory: "/Users/ana/my $HOME `x`",
		LogPath:          "/tmp/scheduler.log",
	}
	testCases := []struct {
		name         string
		entry        types.SchedulerEntry
		expectedLine string
	}{
		{name: "contract example", entry: deployerExampleEntry(), expectedLine: deployerExampleCrontabLine},
		{
			name:  "percent and single quote (E05, E06)",
			entry: percentEntry,
			expectedLine: "30 8 * * * cd '/Users/ana/100\\% sure/it'\\''s' && FORGE_DIR='/Users/ana/100\\% sure/it'\\''s/.forge' " +
				"'/Users/ana/100\\% sure/bin/forge' 'runs' 'start' '--scheduled' >> '/Users/ana/100\\% sure/it'\\''s/.forge/deploy/scheduler.log' 2>&1",
		},
		{
			name:  "spaces, dollar and backticks stay quoted (finder E12)",
			entry: shellEntry,
			expectedLine: "* * * * * cd '/Users/ana/my $HOME `x`' && FORGE_DIR='/Users/ana/my $HOME `x`/.forge' " +
				"PATH='/opt/my node/bin:/usr/bin:/bin' '/usr/local/bin/forge' 'runs' 'start' '--scheduled' >> '/tmp/scheduler.log' 2>&1",
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			block, err := deployadapters.RenderCrontabBlock(testCase.entry)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			lines := strings.Split(strings.TrimSuffix(block, "\n"), "\n")
			expectedLines := []string{deployerExampleBeginMarker, testCase.expectedLine, deployerExampleEndMarker}
			if !reflect.DeepEqual(lines, expectedLines) {
				t.Errorf("expected block lines\n%q\ngot\n%q", expectedLines, lines)
			}
		})
	}

	t.Run("a control character is refused", func(t *testing.T) {
		entry := deployerExampleEntry()
		entry.WorkingDirectory = "/Users/ana/x\nposter"

		_, err := deployadapters.RenderCrontabBlock(entry)

		if err == nil {
			t.Errorf("expected an error for a newline in a path")
		}
	})
}

// T07 (R10, R11; E02, E03, E04): the block is appended when absent, replaced when present, every other line stays byte
// for byte, installing twice changes nothing, and a broken block (BEGIN only, END only, two blocks) is refused.
func TestReplaceManagedBlockKeepsOtherLinesAndRefusesBrokenBlocks(t *testing.T) {
	newBlock := deployerExampleBlock()
	oldBlock := deployerBlockFor(deployerExampleEntryID, "0 7 * * * old line")
	userLines := "MAILTO=\"\"\n0 1 * * * /bin/backup\n"
	testCases := []struct {
		name           string
		crontab        string
		expectedResult string
		expectBroken   bool
	}{
		{name: "empty crontab", crontab: "", expectedResult: newBlock},
		{name: "append after user lines", crontab: userLines, expectedResult: userLines + newBlock},
		{name: "no trailing newline (E02)", crontab: "# my jobs\n0 1 * * * /bin/backup", expectedResult: "# my jobs\n0 1 * * * /bin/backup\n" + newBlock},
		{name: "replace in the middle", crontab: "MAILTO=\"\"\n" + oldBlock + "0 1 * * * /bin/backup\n", expectedResult: "MAILTO=\"\"\n" + newBlock + "0 1 * * * /bin/backup\n"},
		{name: "same block again (E03)", crontab: userLines + newBlock, expectedResult: userLines + newBlock},
		{name: "BEGIN without END (E04)", crontab: userLines + deployerExampleBeginMarker + "\n0 7 * * * old line\n", expectBroken: true},
		{name: "END without BEGIN", crontab: userLines + "0 7 * * * old line\n" + deployerExampleEndMarker + "\n", expectBroken: true},
		{name: "two blocks for the id", crontab: oldBlock + userLines + oldBlock, expectBroken: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result, err := deployadapters.ReplaceManagedBlock(testCase.crontab, deployerExampleEntryID, newBlock)

			if testCase.expectBroken {
				if !errors.Is(err, deployadapters.ErrManagedBlockBroken) {
					t.Errorf("expected ErrManagedBlockBroken, got %v (result %q)", err, result)
				}
				return
			}
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if result != testCase.expectedResult {
				t.Errorf("expected\n%q\ngot\n%q", testCase.expectedResult, result)
			}
			secondResult, err := deployadapters.ReplaceManagedBlock(result, deployerExampleEntryID, newBlock)
			if err != nil || secondResult != result {
				t.Errorf("expected a second install to change nothing (E03), got %q and %v", secondResult, err)
			}
		})
	}
}

// T50 (R10, §4.3 ReplaceManagedBlock/RemoveManagedBlock; finder E05): markers match whole lines only. Another project's
// block whose id starts with ours, and a marker quoted inside a user comment, are never touched or counted.
func TestManagedBlockMarkersMatchWholeLinesOnly(t *testing.T) {
	longerEntryID := deployerExampleEntryID + "0"
	otherProjectBlock := deployerBlockFor(longerEntryID, "0 6 * * * other project")
	quotingComment := "# copied from docs: " + deployerExampleBeginMarker + "\n"

	t.Run("another block whose id starts with ours is kept", func(t *testing.T) {
		result, err := deployadapters.ReplaceManagedBlock(otherProjectBlock, deployerExampleEntryID, deployerExampleBlock())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if result != otherProjectBlock+deployerExampleBlock() {
			t.Errorf("expected our block appended after the other one, got %q", result)
		}
	})

	t.Run("a marker inside a user comment is not a marker", func(t *testing.T) {
		result, err := deployadapters.ReplaceManagedBlock(quotingComment, deployerExampleEntryID, deployerExampleBlock())

		if err != nil {
			t.Fatalf("expected no broken-block error, got %v", err)
		}
		if result != quotingComment+deployerExampleBlock() {
			t.Errorf("expected the comment kept and our block appended, got %q", result)
		}
	})

	t.Run("remove leaves another project's block alone", func(t *testing.T) {
		result, found, err := deployadapters.RemoveManagedBlock(otherProjectBlock+quotingComment, deployerExampleEntryID)

		if err != nil || found {
			t.Fatalf("expected no block found and no error, got %v and %v", found, err)
		}
		if result != otherProjectBlock+quotingComment {
			t.Errorf("expected the text unchanged, got %q", result)
		}
	})
}

// T08 (R10; E01, E48): install reads the crontab with `crontab -l`, saves it byte for byte to the backup with mode 0600
// (folder created, no temp file left), and writes old text + block through `crontab -` on stdin, each call with a 30 s
// timeout. A user without a crontab gets the block only and an empty backup.
func TestCrontabDeployerInstallBacksUpAndWritesThroughStdin(t *testing.T) {
	userCrontab := "MAILTO=\"\"\nAPI_KEY=abc123\n0 1 * * * /bin/backup\n"

	t.Run("existing crontab with a secret line (E48)", func(t *testing.T) {
		backupPath := deployerBackupPath(t)
		processRunner := &deployerScriptedProcessRunner{answers: []deployerScriptedAnswer{deployerExitAnswer(0, userCrontab, ""), deployerExitAnswer(0, "", "")}}
		deployer := deployadapters.NewCrontabDeployer("crontab", processRunner, backupPath)

		err := deployer.Install(context.Background(), deployerExampleEntry())

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if !reflect.DeepEqual(processRunner.commands(), [][]string{deployerCrontabListCommand, deployerCrontabWriteCommand}) {
			t.Fatalf("expected crontab -l then crontab -, got %q", processRunner.commands())
		}
		if string(processRunner.requests[1].Stdin) != userCrontab+deployerExampleBlock() {
			t.Errorf("expected stdin = old crontab + block, got %q", processRunner.requests[1].Stdin)
		}
		for _, request := range processRunner.requests {
			if request.Timeout != 30*time.Second {
				t.Errorf("expected a 30s timeout, got %v", request.Timeout)
			}
		}
		backupInfo, err := os.Stat(backupPath)
		if err != nil {
			t.Fatalf("expected a backup file, got %v", err)
		}
		if backupInfo.Mode().Perm() != 0o600 {
			t.Errorf("expected mode 0600, got %v", backupInfo.Mode().Perm())
		}
		backupData, err := os.ReadFile(backupPath)
		if err != nil || string(backupData) != userCrontab {
			t.Errorf("expected the backup to hold the old crontab byte for byte, got %q (%v)", backupData, err)
		}
		deployerRequireOnlyBackupInFolder(t, backupPath)
		if deployer.Name() != "crontab" {
			t.Errorf("expected the name crontab, got %q", deployer.Name())
		}
	})

	t.Run("no crontab yet (E01)", func(t *testing.T) {
		backupPath := deployerBackupPath(t)
		processRunner := &deployerScriptedProcessRunner{answers: []deployerScriptedAnswer{deployerExitAnswer(1, "", deployerNoCrontabStderr), deployerExitAnswer(0, "", "")}}
		deployer := deployadapters.NewCrontabDeployer("crontab", processRunner, backupPath)

		err := deployer.Install(context.Background(), deployerExampleEntry())

		if err != nil {
			t.Fatalf("expected `no crontab for` to mean empty, got %v", err)
		}
		if len(processRunner.requests) != 2 || string(processRunner.requests[1].Stdin) != deployerExampleBlock() {
			t.Fatalf("expected crontab - with the block only, got %d calls", len(processRunner.requests))
		}
		backupData, err := os.ReadFile(backupPath)
		if err != nil || len(backupData) != 0 {
			t.Errorf("expected an empty backup file, got %q (%v)", backupData, err)
		}
	})
}

// T09 (R14; finder E01, E09): a program that cannot start comes back unchanged (exec.ErrNotFound); a non-zero exit other
// than `no crontab for` is a SchedulerProgramError with at most 200 characters of stderr; a failed `crontab -` keeps the
// backup.
func TestCrontabDeployerReturnsProgramErrors(t *testing.T) {
	longStderr := strings.Repeat("x", 300)
	testCases := []struct {
		name               string
		answers            []deployerScriptedAnswer
		expectNotFound     bool
		expectedExitCode   int
		expectedStderrPart string
		expectedCalls      int
	}{
		{name: "crontab not installed", answers: []deployerScriptedAnswer{{err: &exec.Error{Name: "crontab", Err: exec.ErrNotFound}}}, expectNotFound: true, expectedCalls: 1},
		{name: "list fails with other stderr", answers: []deployerScriptedAnswer{deployerExitAnswer(1, "", "crontab: permission denied\n")}, expectedExitCode: 1, expectedStderrPart: "permission denied", expectedCalls: 1},
		{name: "long stderr is cut", answers: []deployerScriptedAnswer{deployerExitAnswer(2, "", longStderr)}, expectedExitCode: 2, expectedStderrPart: "xxxx", expectedCalls: 1},
		{name: "write fails (finder E09)", answers: []deployerScriptedAnswer{deployerExitAnswer(0, "0 1 * * * /bin/backup\n", ""), deployerExitAnswer(1, "", "crontab: bad minute\n")}, expectedExitCode: 1, expectedStderrPart: "bad minute", expectedCalls: 2},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			backupPath := deployerBackupPath(t)
			processRunner := &deployerScriptedProcessRunner{answers: testCase.answers}
			deployer := deployadapters.NewCrontabDeployer("crontab", processRunner, backupPath)

			err := deployer.Install(context.Background(), deployerExampleEntry())

			if len(processRunner.requests) != testCase.expectedCalls {
				t.Errorf("expected %d program calls, got %q", testCase.expectedCalls, processRunner.commands())
			}
			if testCase.expectNotFound {
				if !errors.Is(err, exec.ErrNotFound) {
					t.Errorf("expected the start error unchanged, got %v", err)
				}
				return
			}
			var programError *deployadapters.SchedulerProgramError
			if !errors.As(err, &programError) {
				t.Fatalf("expected a SchedulerProgramError, got %v", err)
			}
			if programError.Program != "crontab" || programError.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected crontab with exit %d, got %+v", testCase.expectedExitCode, programError)
			}
			if len(programError.Stderr) > 200 || !strings.Contains(programError.Stderr, testCase.expectedStderrPart) {
				t.Errorf("expected at most 200 characters of stderr holding %q, got %q", testCase.expectedStderrPart, programError.Stderr)
			}
			if testCase.expectedCalls == 2 {
				backupData, readError := os.ReadFile(backupPath)
				if readError != nil || string(backupData) != "0 1 * * * /bin/backup\n" {
					t.Errorf("expected the backup to stay after a failed write, got %q (%v)", backupData, readError)
				}
			}
		})
	}
}

// T10 (R16; E40): uninstall removes only our block and keeps the rest; with no block (or no crontab) it writes nothing
// and returns nil; a broken block is refused without a write.
func TestCrontabDeployerUninstallRemovesOnlyOurBlock(t *testing.T) {
	userLines := "MAILTO=\"\"\n0 1 * * * /bin/backup\n"
	testCases := []struct {
		name          string
		listAnswer    deployerScriptedAnswer
		expectedStdin string
		expectWrite   bool
		expectBroken  bool
	}{
		{name: "block between user lines", listAnswer: deployerExitAnswer(0, "MAILTO=\"\"\n"+deployerExampleBlock()+"0 1 * * * /bin/backup\n", ""), expectedStdin: userLines, expectWrite: true},
		{name: "block already gone (E40)", listAnswer: deployerExitAnswer(0, userLines, ""), expectWrite: false},
		{name: "no crontab at all", listAnswer: deployerExitAnswer(1, "", deployerNoCrontabStderr), expectWrite: false},
		{name: "broken block", listAnswer: deployerExitAnswer(0, userLines+deployerExampleBeginMarker+"\n", ""), expectBroken: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			processRunner := &deployerScriptedProcessRunner{answers: []deployerScriptedAnswer{testCase.listAnswer, deployerExitAnswer(0, "", "")}}
			deployer := deployadapters.NewCrontabDeployer("crontab", processRunner, deployerBackupPath(t))

			err := deployer.Uninstall(context.Background(), deployerExampleEntryID)

			if testCase.expectBroken {
				if !errors.Is(err, deployadapters.ErrManagedBlockBroken) || len(processRunner.requests) != 1 {
					t.Errorf("expected ErrManagedBlockBroken and no write, got %v and %q", err, processRunner.commands())
				}
				return
			}
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if !testCase.expectWrite {
				if len(processRunner.requests) != 1 {
					t.Errorf("expected only crontab -l, got %q", processRunner.commands())
				}
				return
			}
			if !reflect.DeepEqual(processRunner.commands(), [][]string{deployerCrontabListCommand, deployerCrontabWriteCommand}) {
				t.Fatalf("expected crontab -l then crontab -, got %q", processRunner.commands())
			}
			if string(processRunner.requests[1].Stdin) != testCase.expectedStdin {
				t.Errorf("expected stdin %q, got %q", testCase.expectedStdin, processRunner.requests[1].Stdin)
			}
		})
	}
}

// T51 (R16, §4.3 program calls; finder E07): removing the only block writes an empty crontab through `crontab -` with
// empty stdin; Forge never runs `crontab -r`.
func TestCrontabDeployerUninstallOfTheOnlyBlockWritesAnEmptyCrontab(t *testing.T) {
	processRunner := &deployerScriptedProcessRunner{answers: []deployerScriptedAnswer{deployerExitAnswer(0, deployerExampleBlock(), ""), deployerExitAnswer(0, "", "")}}
	deployer := deployadapters.NewCrontabDeployer("crontab", processRunner, deployerBackupPath(t))

	err := deployer.Uninstall(context.Background(), deployerExampleEntryID)

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if !reflect.DeepEqual(processRunner.commands(), [][]string{deployerCrontabListCommand, deployerCrontabWriteCommand}) {
		t.Fatalf("expected crontab -l then crontab - (never -r), got %q", processRunner.commands())
	}
	if len(processRunner.requests[1].Stdin) != 0 {
		t.Errorf("expected empty stdin, got %q", processRunner.requests[1].Stdin)
	}
}

// T52 (R10, D21; finder E08): when the backup cannot be written, install fails before `crontab -` runs, so the crontab
// is never changed without a backup.
func TestCrontabDeployerInstallStopsWhenTheBackupCannotBeWritten(t *testing.T) {
	blockingFile := filepath.Join(t.TempDir(), "not-a-folder")
	if err := os.WriteFile(blockingFile, []byte("x"), 0o600); err != nil {
		t.Fatalf("could not write the blocking file: %v", err)
	}
	backupPath := filepath.Join(blockingFile, "deploy", "crontab.backup")
	processRunner := &deployerScriptedProcessRunner{answers: []deployerScriptedAnswer{deployerExitAnswer(0, "0 1 * * * /bin/backup\n", ""), deployerExitAnswer(0, "", "")}}
	deployer := deployadapters.NewCrontabDeployer("crontab", processRunner, backupPath)

	err := deployer.Install(context.Background(), deployerExampleEntry())

	if err == nil {
		t.Fatalf("expected an error when the backup cannot be written")
	}
	if !reflect.DeepEqual(processRunner.commands(), [][]string{deployerCrontabListCommand}) {
		t.Errorf("expected only crontab -l before the failed backup, got %q", processRunner.commands())
	}
}
