package processadapters_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/sharederrors"
)

// The helper-process pattern: the test binary starts itself again and plays one small program.
const (
	processHelperModeEnvName   = "FORGE_TEST_HELPER_MODE"
	processHelperValueEnvName  = "FORGE_TEST_HELPER_VALUE"
	processHelperRunPattern    = "-test.run=^TestCodexJudgeHelperProcess$"
	processHelperModeExitThree = "exit_three"
	processHelperModeEcho      = "echo_stdin"
	processHelperModeSleep     = "sleep"
	processHelperModeBigOut    = "big_stdout"
	processHelperModeBigBoth   = "big_both"
	processHelperModeShowEnv   = "show_env"
	processHelperModeExitNow   = "exit_now"
	processHelperModeSpawn     = "spawn_child"
	processHelperModeSelfKill  = "self_kill"
	processHelperModeLeaveKid  = "exit_leaving_child"
	processHelperBigByteCount  = 1024 * 1024
	processHelperSleepSeconds  = 10
)

// TestCodexJudgeHelperProcess is not a real test: it is the body of the fake program.
// In a normal test run the mode variable is empty and it returns at once.
func TestCodexJudgeHelperProcess(t *testing.T) {
	mode := os.Getenv(processHelperModeEnvName)
	if mode == "" {
		return
	}
	os.Exit(runCodexJudgeHelperProgram(mode))
}

// runCodexJudgeHelperProgram plays one mode and returns the exit code of the fake program.
func runCodexJudgeHelperProgram(mode string) int {
	switch mode {
	case processHelperModeExitThree:
		os.Stderr.WriteString("boom\n")
		return 3
	case processHelperModeEcho:
		return processHelperEchoStandardInput()
	case processHelperModeSleep:
		time.Sleep(processHelperSleepSeconds * time.Second)
		return 0
	case processHelperModeBigOut:
		os.Stdout.WriteString(strings.Repeat("a", processHelperBigByteCount))
		return 0
	case processHelperModeBigBoth:
		os.Stdout.WriteString(strings.Repeat("o", processHelperBigByteCount))
		os.Stderr.WriteString(strings.Repeat("e", processHelperBigByteCount))
		return 0
	case processHelperModeShowEnv:
		workingDirectory, _ := os.Getwd()
		os.Stdout.WriteString(workingDirectory + "\n" + os.Getenv(processHelperValueEnvName))
		return 0
	case processHelperModeExitNow:
		return 0
	case processHelperModeSpawn:
		return processHelperSpawnSleepingChild()
	case processHelperModeSelfKill:
		return processHelperKillOwnProcess()
	case processHelperModeLeaveKid:
		return processHelperExitLeavingChild()
	}
	return 99
}

// processHelperEchoStandardInput copies everything read on standard input to standard output.
func processHelperEchoStandardInput() int {
	buffer := make([]byte, 4096)
	for {
		readCount, readError := os.Stdin.Read(buffer)
		os.Stdout.Write(buffer[:readCount])
		if readError != nil {
			return 0
		}
	}
}

// processHelperRequest builds a request that runs this test binary in one helper mode.
func processHelperRequest(mode string) processadapters.ProcessRequest {
	return processadapters.ProcessRequest{
		Command: []string{os.Args[0], processHelperRunPattern},
		Env:     append(os.Environ(), processHelperModeEnvName+"="+mode),
	}
}

// T04 (R06, E01 plus whitespace edge case): an empty or blank command is ErrInvalidInput naming command.
func TestProcessRunnerWithEmptyCommandReturnsInvalidInput(t *testing.T) {
	testCases := []struct {
		name    string
		command []string
	}{
		{name: "nil command", command: nil},
		{name: "empty command", command: []string{}},
		{name: "empty program", command: []string{""}},
		{name: "spaces-only program", command: []string{"   ", "arg"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			runner := processadapters.NewProcessRunner()

			result, err := runner.Run(context.Background(), processadapters.ProcessRequest{Command: testCase.command})

			var invalidInput *sharederrors.ErrInvalidInput
			if !errors.As(err, &invalidInput) || invalidInput.Field != "command" {
				t.Fatalf("expected ErrInvalidInput for command, got %v", err)
			}
			if len(result.Stdout) != 0 || result.ExitCode != 0 {
				t.Errorf("expected an empty result, got %+v", result)
			}
		})
	}
}

// T05 (R01, R02, E03, E07): exit code and output come back, stdin is fed, working folder and env reach the program.
func TestProcessRunnerReturnsExitCodeOutputAndUsesStdin(t *testing.T) {
	runner := processadapters.NewProcessRunner()

	t.Run("a non-zero exit is data, not an error", func(t *testing.T) {
		result, err := runner.Run(context.Background(), processHelperRequest(processHelperModeExitThree))

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if result.ExitCode != 3 || string(result.Stderr) != "boom\n" {
			t.Errorf("expected exit 3 and stderr boom, got %+v", result)
		}
	})

	t.Run("stdin is echoed", func(t *testing.T) {
		request := processHelperRequest(processHelperModeEcho)
		request.Stdin = []byte("hello")

		result, err := runner.Run(context.Background(), request)

		if err != nil || result.ExitCode != 0 || string(result.Stdout) != "hello" {
			t.Errorf("expected hello echoed, got %+v, %v", result, err)
		}
	})

	t.Run("working folder and environment reach the program", func(t *testing.T) {
		workingFolder := t.TempDir()
		request := processHelperRequest(processHelperModeShowEnv)
		request.WorkingDirectory = workingFolder
		request.Env = append(request.Env, processHelperValueEnvName+"=from-test")

		result, err := runner.Run(context.Background(), request)

		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		lines := strings.Split(string(result.Stdout), "\n")
		realFolder, _ := processHelperEvalSymlinks(workingFolder)
		reportedFolder, _ := processHelperEvalSymlinks(lines[0])
		if reportedFolder != realFolder || lines[1] != "from-test" {
			t.Errorf("expected folder %s and value from-test, got %q", realFolder, result.Stdout)
		}
	})

	t.Run("a nil Env uses Forge's environment", func(t *testing.T) {
		t.Setenv(processHelperModeEnvName, processHelperModeShowEnv)
		t.Setenv(processHelperValueEnvName, "inherited")
		request := processadapters.ProcessRequest{Command: []string{os.Args[0], processHelperRunPattern}}

		result, err := runner.Run(context.Background(), request)

		if err != nil || !strings.HasSuffix(string(result.Stdout), "inherited") {
			t.Errorf("expected the inherited value, got %q, %v", result.Stdout, err)
		}
	})
}

// T06 (R03, E02): a missing program returns a not-found start error and an empty result.
func TestProcessRunnerWithMissingProgramReturnsNotFound(t *testing.T) {
	runner := processadapters.NewProcessRunner()

	result, err := runner.Run(context.Background(), processadapters.ProcessRequest{Command: []string{"no-such-program-xyz"}})

	if !errors.Is(err, exec.ErrNotFound) && !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("expected a not-found error, got %v", err)
	}
	if len(result.Stdout) != 0 || len(result.Stderr) != 0 {
		t.Errorf("expected an empty result, got %+v", result)
	}
}

// T07 (R04, E04): a timeout kills the program and matches DeadlineExceeded within about 2.2 seconds.
func TestProcessRunnerKillsOnTimeoutAndCancel(t *testing.T) {
	runner := processadapters.NewProcessRunner()

	t.Run("timeout", func(t *testing.T) {
		request := processHelperRequest(processHelperModeSleep)
		request.Timeout = 200 * time.Millisecond
		startedAt := time.Now()

		_, err := runner.Run(context.Background(), request)

		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("expected DeadlineExceeded, got %v", err)
		}
		if elapsed := time.Since(startedAt); elapsed > 3*time.Second {
			t.Errorf("expected to return within 3s, took %s", elapsed)
		}
	})

	t.Run("cancel", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		time.AfterFunc(200*time.Millisecond, cancel)
		startedAt := time.Now()

		_, err := runner.Run(ctx, processHelperRequest(processHelperModeSleep))

		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
		if elapsed := time.Since(startedAt); elapsed > 3*time.Second {
			t.Errorf("expected to return within 3s, took %s", elapsed)
		}
	})
}

// T08 (R05, E06): output over the cap is cut to the cap, flagged, and the program still exits 0.
func TestProcessRunnerCapsOutput(t *testing.T) {
	runner := processadapters.NewProcessRunner()
	request := processHelperRequest(processHelperModeBigOut)
	request.MaxOutputBytes = 1024

	result, err := runner.Run(context.Background(), request)

	if err != nil || result.ExitCode != 0 {
		t.Fatalf("expected exit 0 and no error, got %+v, %v", result, err)
	}
	if len(result.Stdout) != 1024 || !result.StdoutTruncated {
		t.Errorf("expected 1024 bytes and StdoutTruncated, got %d bytes, truncated %v", len(result.Stdout), result.StdoutTruncated)
	}
	if result.StderrTruncated {
		t.Errorf("expected stderr not truncated")
	}
}

// T09 (R07): LookPath finds a real program and returns an error for a missing one.
func TestProcessRunnerLookPathFindsAndMissesPrograms(t *testing.T) {
	runner := processadapters.NewProcessRunner()

	foundPath, err := runner.LookPath(os.Args[0])
	if err != nil || foundPath == "" {
		t.Errorf("expected the test binary to be found, got %q, %v", foundPath, err)
	}

	_, err = runner.LookPath("no-such-program-xyz")
	if err == nil {
		t.Errorf("expected an error for a missing program")
	}
}

// T26 (R04, E08): a context that is already cancelled returns context.Canceled and starts nothing.
func TestProcessRunnerWithCancelledContextStartsNothing(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	runner := processadapters.NewProcessRunner()
	request := processHelperRequest(processHelperModeSleep)
	startedAt := time.Now()

	_, err := runner.Run(ctx, request)

	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled, got %v", err)
	}
	if time.Since(startedAt) > time.Second {
		t.Errorf("expected an immediate return")
	}
}

// T27 (R04, E09): a negative Timeout is the same as no timeout.
func TestProcessRunnerWithNegativeTimeoutRunsToTheEnd(t *testing.T) {
	runner := processadapters.NewProcessRunner()
	request := processHelperRequest(processHelperModeExitThree)
	request.Timeout = -time.Second

	result, err := runner.Run(context.Background(), request)

	if err != nil || result.ExitCode != 3 {
		t.Errorf("expected exit 3 and no error, got %+v, %v", result, err)
	}
}

// T28 (R05, E10, E11): both streams are capped separately; a negative cap uses the default; a cap of 1 works.
func TestProcessRunnerCapsEachStreamAndHandlesOddCaps(t *testing.T) {
	runner := processadapters.NewProcessRunner()

	t.Run("both streams over the cap", func(t *testing.T) {
		request := processHelperRequest(processHelperModeBigBoth)
		request.MaxOutputBytes = 10

		result, err := runner.Run(context.Background(), request)

		if err != nil || len(result.Stdout) != 10 || len(result.Stderr) != 10 {
			t.Fatalf("expected 10 bytes each, got %d and %d, %v", len(result.Stdout), len(result.Stderr), err)
		}
		if !result.StdoutTruncated || !result.StderrTruncated {
			t.Errorf("expected both truncated flags")
		}
	})

	t.Run("a negative cap uses the default", func(t *testing.T) {
		request := processHelperRequest(processHelperModeBigOut)
		request.MaxOutputBytes = -5

		result, err := runner.Run(context.Background(), request)

		if err != nil || len(result.Stdout) != processHelperBigByteCount || result.StdoutTruncated {
			t.Errorf("expected the full 1 MiB, got %d bytes, truncated %v, %v", len(result.Stdout), result.StdoutTruncated, err)
		}
	})

	t.Run("a cap of one byte", func(t *testing.T) {
		request := processHelperRequest(processHelperModeBigOut)
		request.MaxOutputBytes = 1

		result, err := runner.Run(context.Background(), request)

		if err != nil || len(result.Stdout) != 1 || !result.StdoutTruncated {
			t.Errorf("expected 1 byte and truncated, got %d, %v, %v", len(result.Stdout), result.StdoutTruncated, err)
		}
	})
}

// T29 (R01, E14): a large stdin that the program never reads does not hang Run or become an error.
func TestProcessRunnerWithUnreadStdinDoesNotHang(t *testing.T) {
	runner := processadapters.NewProcessRunner()
	request := processHelperRequest(processHelperModeExitNow)
	request.Stdin = []byte(strings.Repeat("x", 8*1024*1024))
	request.Timeout = 10 * time.Second

	result, err := runner.Run(context.Background(), request)

	if err != nil || result.ExitCode != 0 {
		t.Errorf("expected exit 0 and no error, got %+v, %v", result, err)
	}
}

// T30 (R07, E03, E50): a multi-word or blank program name is one name and is not found.
func TestProcessRunnerLookPathTreatsNamesAsOneProgram(t *testing.T) {
	runner := processadapters.NewProcessRunner()

	for _, program := range []string{"npx codex", "  ", "/nonexistent/codex"} {
		if _, err := runner.LookPath(program); err == nil {
			t.Errorf("expected LookPath(%q) to fail", program)
		}
	}
}

// processHelperEvalSymlinks resolves symbolic links so macOS /var and /private/var compare equal.
func processHelperEvalSymlinks(path string) (string, error) {
	return filepath.EvalSymlinks(path)
}
