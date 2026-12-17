//go:build unix

package processadapters_test

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"harness_cli/internal/adapters/processadapters"
)

// processHelperPidFileEnvName names the file where the fake program writes its child's process id.
const processHelperPidFileEnvName = "FORGE_TEST_HELPER_PID_FILE"

// processHelperSpawnSleepingChild starts a sleeping child, writes its process id to the pid file, then sleeps too.
func processHelperSpawnSleepingChild() int {
	child := exec.CommandContext(context.Background(), os.Args[0], processHelperRunPattern)
	child.Env = append(os.Environ(), processHelperModeEnvName+"="+processHelperModeSleep)
	if err := child.Start(); err != nil {
		return 98
	}
	pidText := strconv.Itoa(child.Process.Pid)
	if err := os.WriteFile(os.Getenv(processHelperPidFileEnvName), []byte(pidText), 0o600); err != nil {
		return 97
	}
	time.Sleep(processHelperSleepSeconds * time.Second)
	return 0
}

// processHelperExitLeavingChild starts a sleeping child that shares stdout, prints, and exits 0 at once.
func processHelperExitLeavingChild() int {
	child := exec.CommandContext(context.Background(), os.Args[0], processHelperRunPattern)
	child.Env = append(os.Environ(), processHelperModeEnvName+"="+processHelperModeSleep)
	child.Stdout = os.Stdout
	if err := child.Start(); err != nil {
		return 98
	}
	os.Stdout.WriteString("parent done\n")
	return 0
}

// processHelperKillOwnProcess ends the fake program with SIGKILL.
func processHelperKillOwnProcess() int {
	_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
	time.Sleep(time.Second)
	return 0
}

// processHelperCancelWhenFileExists calls cancel once the file exists, or after 5 seconds at the latest.
func processHelperCancelWhenFileExists(path string, cancel context.CancelFunc) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	cancel()
}

// T07 (R04, E05): cancelling kills the whole process group, so the program's child is gone too.
func TestProcessRunnerCancelKillsTheProcessGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	request := processHelperRequest(processHelperModeSpawn)
	request.Env = append(request.Env, processHelperPidFileEnvName+"="+pidFile)
	ctx, cancel := context.WithCancel(context.Background())
	go processHelperCancelWhenFileExists(pidFile, cancel)

	_, err := processadapters.NewProcessRunner().Run(ctx, request)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	pidBytes, readError := os.ReadFile(pidFile)
	if readError != nil {
		t.Fatalf("the program never wrote its child's pid: %v", readError)
	}
	childPid, _ := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if syscall.Kill(childPid, 0) != nil {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Errorf("the child process %d is still alive", childPid)
}

// T31 (R02, E07): a program killed by a signal has exit code -1 and no error.
func TestProcessRunnerSignalKilledProgramHasExitCodeMinusOne(t *testing.T) {
	result, err := processadapters.NewProcessRunner().Run(context.Background(), processHelperRequest(processHelperModeSelfKill))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.ExitCode != -1 {
		t.Errorf("expected exit code -1, got %d", result.ExitCode)
	}
}

// T07 (R04, D13): a program that exits 0 but leaves a child holding stdout is still a finished run.
// Run stops waiting after the wait delay and keeps the exit code and the output.
func TestProcessRunnerExitLeavingChildKeepsResultAndReturnsSoon(t *testing.T) {
	startedAt := time.Now()

	result, err := processadapters.NewProcessRunner().Run(context.Background(), processHelperRequest(processHelperModeLeaveKid))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.ExitCode != 0 || !strings.Contains(string(result.Stdout), "parent done") {
		t.Errorf("expected exit 0 and the parent's output, got %+v", result)
	}
	if time.Since(startedAt) > 6*time.Second {
		t.Errorf("Run waited %v for the leftover child", time.Since(startedAt))
	}
}

// N5: the lock of an install counts only while its process lives. This process does; one that ended does not, and 0 and
// negative numbers name no process.
func TestIsProcessRunningSeesOnlyLivingProcesses(t *testing.T) {
	endedProgram := exec.CommandContext(context.Background(), "true")
	if err := endedProgram.Run(); err != nil {
		t.Fatal(err)
	}

	if !processadapters.IsProcessRunning(os.Getpid()) {
		t.Error("this process runs")
	}
	for _, processID := range []int{endedProgram.Process.Pid, 0, -1} {
		if processadapters.IsProcessRunning(processID) {
			t.Errorf("process %d does not run", processID)
		}
	}
}
