//go:build unix

package adapters_test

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

	"harness_cli/internal/adapters"
)

// processHelperPidFileEnvName names the file where the fake program writes its child's process id.
const processHelperPidFileEnvName = "FORGE_TEST_HELPER_PID_FILE"

// spawnSleepingChild starts a sleeping child, writes its process id to the pid file, then sleeps too.
func spawnSleepingChild() int {
	child := exec.Command(os.Args[0], processHelperRunPattern)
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

// killOwnProcess ends the fake program with SIGKILL.
func killOwnProcess() int {
	syscall.Kill(os.Getpid(), syscall.SIGKILL)
	time.Sleep(time.Second)
	return 0
}

// T07 (R04, E05): cancelling kills the whole process group, so the program's child is gone too.
func TestProcessRunnerCancelKillsTheProcessGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	request := helperRequest(processHelperModeSpawn)
	request.Env = append(request.Env, processHelperPidFileEnvName+"="+pidFile)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(700*time.Millisecond, cancel)

	_, err := adapters.NewProcessRunner().Run(ctx, request)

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
	result, err := adapters.NewProcessRunner().Run(context.Background(), helperRequest(processHelperModeSelfKill))

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if result.ExitCode != -1 {
		t.Errorf("expected exit code -1, got %d", result.ExitCode)
	}
}
