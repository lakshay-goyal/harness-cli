package processadapters_test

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
	"unicode/utf8"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/sharederrors"
)

const (
	gitTestInsideCommand = "git rev-parse --is-inside-work-tree"
	gitTestInitCommand   = "git init"
	gitTestStderrLimit   = 500
)

// gitFakeProcessRunner records every request and answers each Run with the same result or error.
// When no error is set and the context has ended, it returns the context's error like the real runner.
type gitFakeProcessRunner struct {
	requests []processadapters.ProcessRequest
	result   processadapters.ProcessResult
	err      error
}

// Run records the request and returns the canned answer.
func (runner *gitFakeProcessRunner) Run(ctx context.Context, request processadapters.ProcessRequest) (processadapters.ProcessResult, error) {
	runner.requests = append(runner.requests, request)
	if runner.err != nil {
		return processadapters.ProcessResult{}, runner.err
	}
	if ctx.Err() != nil {
		return processadapters.ProcessResult{}, ctx.Err()
	}
	return runner.result, nil
}

// LookPath is never used by the git runner.
func (runner *gitFakeProcessRunner) LookPath(program string) (string, error) {
	return program, nil
}

// gitTestResult builds a process result from text.
func gitTestResult(exitCode int, stdout string, stderr string) processadapters.ProcessResult {
	return processadapters.ProcessResult{ExitCode: exitCode, Stdout: []byte(stdout), Stderr: []byte(stderr)}
}

// gitTestExpectCommandFailed checks that err is *ErrGitCommandFailed with the given fields and exit code 9.
func gitTestExpectCommandFailed(t *testing.T, err error, expectedCommand string, expectedExitCode int, expectedStderr string) {
	t.Helper()
	var gitError *sharederrors.ErrGitCommandFailed
	if !errors.As(err, &gitError) {
		t.Fatalf("expected *ErrGitCommandFailed, got %T (%v)", err, err)
	}
	if gitError.Command != expectedCommand {
		t.Errorf("expected command %q, got %q", expectedCommand, gitError.Command)
	}
	if gitError.ExitCode != expectedExitCode {
		t.Errorf("expected git exit code %d, got %d", expectedExitCode, gitError.ExitCode)
	}
	if gitError.Stderr != expectedStderr {
		t.Errorf("expected stderr %q, got %q", expectedStderr, gitError.Stderr)
	}
	if sharederrors.ExitCodeFor(err) != 9 {
		t.Errorf("expected Forge exit code 9, got %d", sharederrors.ExitCodeFor(err))
	}
}

// gitTestEnvironmentKey returns the name part of a NAME=value entry.
func gitTestEnvironmentKey(entry string) string {
	key, _, _ := strings.Cut(entry, "=")
	return key
}

// gitTestCountKey counts the entries of the environment with the given name.
func gitTestCountKey(environment []string, key string) int {
	count := 0
	for _, entry := range environment {
		if gitTestEnvironmentKey(entry) == key {
			count++
		}
	}
	return count
}

// gitTestContainsEntry reports whether the environment has exactly this entry.
func gitTestContainsEntry(environment []string, wanted string) bool {
	for _, entry := range environment {
		if entry == wanted {
			return true
		}
	}
	return false
}

// T01 (R02, R04, E07, E09): the request is [git rev-parse --is-inside-work-tree] in the folder with a 10 s timeout
// and LC_ALL=C in Env; stdout `true` (also trimmed) gives true.
func TestGitRunnerIsInsideRepositoryRunsRevParseInTheFolder(t *testing.T) {
	processRunner := &gitFakeProcessRunner{result: gitTestResult(0, "true\n", "")}
	gitRunner := processadapters.NewGitRunner(processRunner)

	inside, err := gitRunner.IsInsideRepository(context.Background(), "/work/my project")

	if err != nil || !inside {
		t.Fatalf("expected true and no error, got %v and %v", inside, err)
	}
	if len(processRunner.requests) != 1 {
		t.Fatalf("expected one process run, got %d", len(processRunner.requests))
	}
	request := processRunner.requests[0]
	if !reflect.DeepEqual(request.Command, []string{"git", "rev-parse", "--is-inside-work-tree"}) {
		t.Errorf("expected [git rev-parse --is-inside-work-tree], got %q", request.Command)
	}
	if request.WorkingDirectory != "/work/my project" || request.Timeout != 10*time.Second {
		t.Errorf("expected the folder and a 10s timeout, got %q and %v", request.WorkingDirectory, request.Timeout)
	}
	if request.Env == nil || gitTestCountKey(request.Env, "LC_ALL") != 1 || !gitTestContainsEntry(request.Env, "LC_ALL=C") {
		t.Errorf("expected exactly one LC_ALL=C in Env, got %q", request.Env)
	}
}

// T01 (R02, R03, E07): variants of a successful answer, and answers that are not exactly "true".
func TestGitRunnerIsInsideRepositoryRunsRevParseInTheFolderAnswerVariants(t *testing.T) {
	testCases := []struct {
		name           string
		result         processadapters.ProcessResult
		expectedInside bool
		expectedStderr string // the stderr text the error must carry; only used when an error is expected
		expectError    bool
		expectedExit   int
	}{
		{name: "true with newline", result: gitTestResult(0, "true\n", ""), expectedInside: true},
		{name: "true with CRLF", result: gitTestResult(0, "true\r\n", ""), expectedInside: true},
		{name: "true with a leading space", result: gitTestResult(0, " true", ""), expectedInside: true},
		{name: "capital True is not true", result: gitTestResult(0, "True", ""), expectError: true, expectedStderr: `unexpected output "True"`},
		{name: "empty stdout with exit 0", result: gitTestResult(0, "", ""), expectError: true, expectedStderr: `unexpected output ""`},
		{name: "exit 1 with stdout true", result: gitTestResult(1, "true", ""), expectError: true, expectedExit: 1, expectedStderr: ""},
		{name: "exit 0 with only the not-a-repository text on stderr", result: gitTestResult(0, "", "fatal: not a git repository"), expectError: true, expectedStderr: `unexpected output ""`},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			processRunner := &gitFakeProcessRunner{result: testCase.result}
			gitRunner := processadapters.NewGitRunner(processRunner)

			inside, err := gitRunner.IsInsideRepository(context.Background(), "project")

			if testCase.expectError {
				if inside {
					t.Error("expected false together with an error")
				}
				gitTestExpectCommandFailed(t, err, gitTestInsideCommand, testCase.expectedExit, testCase.expectedStderr)
				return
			}
			if err != nil || inside != testCase.expectedInside {
				t.Errorf("expected %v and no error, got %v and %v", testCase.expectedInside, inside, err)
			}
		})
	}
}

// T02 (R02, E06): exit 128 with "not a git repository" gives false and no error, in any letter case,
// also after other lines and over several lines.
func TestGitRunnerIsInsideRepositoryReturnsFalseWhenGitSaysNotARepository(t *testing.T) {
	testCases := []struct {
		name   string
		stderr string
	}{
		{name: "english message", stderr: "fatal: not a git repository (or any of the parent directories): .git\n"},
		{name: "other letter case", stderr: "fatal: Not a Git Repository\n"},
		{name: "upper case", stderr: "FATAL: NOT A GIT REPOSITORY"},
		{name: "after another line", stderr: "warning: something odd\nfatal: not a git repository\n"},
		{name: "several lines", stderr: "hint: one\nhint: two\nfatal: not a git repository (or any parent)\nhint: three\n"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			processRunner := &gitFakeProcessRunner{result: gitTestResult(128, "", testCase.stderr)}
			gitRunner := processadapters.NewGitRunner(processRunner)

			inside, err := gitRunner.IsInsideRepository(context.Background(), "project")

			if err != nil || inside {
				t.Errorf("expected false and no error, got %v and %v", inside, err)
			}
		})
	}
}

// T03 (R03, E04, E05, E12): an unclear answer is *ErrGitCommandFailed with git's exit code and stderr, exit code 9.
func TestGitRunnerIsInsideRepositoryReturnsErrorForAnUnclearAnswer(t *testing.T) {
	longStdout := strings.Repeat("x", 600)
	testCases := []struct {
		name             string
		result           processadapters.ProcessResult
		expectedExitCode int
		expectedStderr   string
	}{
		{name: "exit 0 with false", result: gitTestResult(0, "false\n", ""), expectedExitCode: 0, expectedStderr: `unexpected output "false"`},
		{name: "dubious ownership", result: gitTestResult(128, "", "fatal: detected dubious ownership in repository\n"), expectedExitCode: 128, expectedStderr: "fatal: detected dubious ownership in repository"},
		{name: "translated message", result: gitTestResult(128, "", "fatal: Kein Git-Repository\n"), expectedExitCode: 128, expectedStderr: "fatal: Kein Git-Repository"},
		{name: "silent exit 1", result: gitTestResult(1, "", ""), expectedExitCode: 1, expectedStderr: ""},
		{name: "exit code minus one is carried", result: gitTestResult(-1, "", "killed by signal"), expectedExitCode: -1, expectedStderr: "killed by signal"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			processRunner := &gitFakeProcessRunner{result: testCase.result}
			gitRunner := processadapters.NewGitRunner(processRunner)

			inside, err := gitRunner.IsInsideRepository(context.Background(), "project")

			if inside {
				t.Error("expected false together with the error, never a guess of true")
			}
			gitTestExpectCommandFailed(t, err, gitTestInsideCommand, testCase.expectedExitCode, testCase.expectedStderr)
		})
	}

	t.Run("exit 0 with a 600-character stdout is cut to 500 characters", func(t *testing.T) {
		processRunner := &gitFakeProcessRunner{result: gitTestResult(0, longStdout, "")}
		gitRunner := processadapters.NewGitRunner(processRunner)

		_, err := gitRunner.IsInsideRepository(context.Background(), "project")

		var gitError *sharederrors.ErrGitCommandFailed
		if !errors.As(err, &gitError) {
			t.Fatalf("expected *ErrGitCommandFailed, got %v", err)
		}
		if utf8.RuneCountInString(gitError.Stderr) != gitTestStderrLimit {
			t.Errorf("expected Stderr cut to %d characters, got %d", gitTestStderrLimit, utf8.RuneCountInString(gitError.Stderr))
		}
		if !strings.HasPrefix(gitError.Stderr, `unexpected output "xxx`) {
			t.Errorf("expected the unexpected-output text to start the Stderr, got %.40q", gitError.Stderr)
		}
	})
}

// T04 (R03, E02, E03): a start error, DeadlineExceeded and Canceled pass through both methods unchanged;
// a cancelled context also passes through unchanged.
func TestGitRunnerReturnsProcessErrorsUnchanged(t *testing.T) {
	startError := &exec.Error{Name: "git", Err: exec.ErrNotFound}
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()
	testCases := []struct {
		name          string
		ctx           context.Context
		runError      error
		expectedError error
	}{
		{name: "start error", ctx: context.Background(), runError: startError, expectedError: startError},
		{name: "deadline exceeded", ctx: context.Background(), runError: context.DeadlineExceeded, expectedError: context.DeadlineExceeded},
		{name: "canceled from the runner", ctx: context.Background(), runError: context.Canceled, expectedError: context.Canceled},
		{name: "cancelled context", ctx: cancelledContext, runError: nil, expectedError: context.Canceled},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			processRunner := &gitFakeProcessRunner{result: gitTestResult(0, "true", ""), err: testCase.runError}
			gitRunner := processadapters.NewGitRunner(processRunner)

			inside, insideError := gitRunner.IsInsideRepository(testCase.ctx, "project")
			initError := gitRunner.InitRepository(testCase.ctx, "project")

			for methodName, err := range map[string]error{"IsInsideRepository": insideError, "InitRepository": initError} {
				if err != testCase.expectedError || !errors.Is(err, testCase.expectedError) { //nolint:errorlint // the test checks the process error is returned unwrapped
					t.Errorf("%s: expected the error unchanged (%v), got %v", methodName, testCase.expectedError, err)
				}
				var gitError *sharederrors.ErrGitCommandFailed
				if errors.As(err, &gitError) {
					t.Errorf("%s: expected a process error not to become ErrGitCommandFailed", methodName)
				}
			}
			if inside {
				t.Error("expected false together with the error")
			}
		})
	}
}

// T05 (R01, R04): InitRepository runs [git init] in the folder with a 10 s timeout and LC_ALL=C; exit 0 gives nil.
func TestGitRunnerInitRepositoryRunsGitInitInTheFolder(t *testing.T) {
	processRunner := &gitFakeProcessRunner{result: gitTestResult(0, "Initialized empty Git repository\n", "")}
	gitRunner := processadapters.NewGitRunner(processRunner)

	err := gitRunner.InitRepository(context.Background(), "/work/my project")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if len(processRunner.requests) != 1 {
		t.Fatalf("expected one process run, got %d", len(processRunner.requests))
	}
	request := processRunner.requests[0]
	if !reflect.DeepEqual(request.Command, []string{"git", "init"}) {
		t.Errorf("expected [git init], got %q", request.Command)
	}
	if request.WorkingDirectory != "/work/my project" || request.Timeout != 10*time.Second {
		t.Errorf("expected the folder and a 10s timeout, got %q and %v", request.WorkingDirectory, request.Timeout)
	}
	if request.Env == nil || gitTestCountKey(request.Env, "LC_ALL") != 1 || !gitTestContainsEntry(request.Env, "LC_ALL=C") {
		t.Errorf("expected exactly one LC_ALL=C in Env, got %q", request.Env)
	}
}

// T06 (R03, E10, E11): a failing git init is *ErrGitCommandFailed{Command: "git init"} with the exit code and the
// trimmed stderr, cut to 500 characters without breaking a multi-byte character.
func TestGitRunnerInitRepositoryReturnsErrGitCommandFailedOnNonZeroExit(t *testing.T) {
	testCases := []struct {
		name             string
		exitCode         int
		stderr           string
		expectedStderr   string
		expectedMaxRunes int // when not 0, only the length is checked
	}{
		{name: "trimmed stderr", exitCode: 128, stderr: "  fatal: cannot mkdir\n\n", expectedStderr: "fatal: cannot mkdir"},
		{name: "empty stderr", exitCode: 1, stderr: "", expectedStderr: ""},
		{name: "exactly 500 characters is kept whole", exitCode: 1, stderr: strings.Repeat("x", 500), expectedStderr: strings.Repeat("x", 500)},
		{name: "501 characters is cut to 500", exitCode: 1, stderr: strings.Repeat("x", 501), expectedStderr: strings.Repeat("x", 500)},
		{name: "trimmed before it is cut", exitCode: 1, stderr: "   " + strings.Repeat("x", 600) + "\n", expectedStderr: strings.Repeat("x", 500)},
		{name: "trailing newline after 500 characters", exitCode: 1, stderr: strings.Repeat("x", 500) + "\n", expectedStderr: strings.Repeat("x", 500)},
		{name: "two-byte characters are cut by character", exitCode: 1, stderr: strings.Repeat("é", 501), expectedStderr: strings.Repeat("é", 500)},
		{name: "400 two-byte characters stay whole", exitCode: 1, stderr: strings.Repeat("é", 400), expectedStderr: strings.Repeat("é", 400)},
		{name: "four-byte characters are cut by character", exitCode: 1, stderr: strings.Repeat("\U0001F600", 501), expectedStderr: strings.Repeat("\U0001F600", 500)},
		{name: "invalid UTF-8 bytes do not break the cut", exitCode: 1, stderr: "bad \xff\xfe bytes " + strings.Repeat("\xff", 600), expectedMaxRunes: 500},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			processRunner := &gitFakeProcessRunner{result: gitTestResult(testCase.exitCode, "", testCase.stderr)}
			gitRunner := processadapters.NewGitRunner(processRunner)

			err := gitRunner.InitRepository(context.Background(), "project")

			if testCase.expectedMaxRunes != 0 {
				var gitError *sharederrors.ErrGitCommandFailed
				if !errors.As(err, &gitError) {
					t.Fatalf("expected *ErrGitCommandFailed, got %v", err)
				}
				if gitError.Command != gitTestInitCommand || gitError.ExitCode != testCase.exitCode {
					t.Errorf("expected git init and exit %d, got %q and %d", testCase.exitCode, gitError.Command, gitError.ExitCode)
				}
				if utf8.RuneCountInString(gitError.Stderr) > testCase.expectedMaxRunes {
					t.Errorf("expected at most %d characters, got %d", testCase.expectedMaxRunes, utf8.RuneCountInString(gitError.Stderr))
				}
				return
			}
			gitTestExpectCommandFailed(t, err, gitTestInitCommand, testCase.exitCode, testCase.expectedStderr)
			if !utf8.ValidString(testCase.expectedStderr) {
				t.Error("test setup: expected stderr must be valid UTF-8")
			}
		})
	}
}

// T07 (R03, E08, D32): both methods refuse a blank folder with ErrInvalidInput for "directory" and start no process,
// also when the context is already cancelled (the input error wins).
func TestGitRunnerRefusesABlankFolderWithoutStartingAProcess(t *testing.T) {
	cancelledContext, cancel := context.WithCancel(context.Background())
	cancel()
	blankFolders := []string{"", " ", "   ", "\t", "\n", " \t\n "}
	contexts := map[string]context.Context{"live context": context.Background(), "cancelled context": cancelledContext}
	for contextName, ctx := range contexts {
		for _, blankFolder := range blankFolders {
			t.Run(contextName+" "+blankFolder, func(t *testing.T) {
				processRunner := &gitFakeProcessRunner{result: gitTestResult(0, "true", "")}
				gitRunner := processadapters.NewGitRunner(processRunner)

				inside, insideError := gitRunner.IsInsideRepository(ctx, blankFolder)
				initError := gitRunner.InitRepository(ctx, blankFolder)

				if inside {
					t.Error("expected false for a blank folder")
				}
				for methodName, err := range map[string]error{"IsInsideRepository": insideError, "InitRepository": initError} {
					var invalidInput *sharederrors.ErrInvalidInput
					if !errors.As(err, &invalidInput) || invalidInput.Field != "directory" {
						t.Errorf("%s: expected ErrInvalidInput for directory, got %v", methodName, err)
					}
				}
				if len(processRunner.requests) != 0 {
					t.Errorf("expected no process to be started, got %d request(s)", len(processRunner.requests))
				}
			})
		}
	}
}

// T10 (R04, E14, E15, D33, D92, D34): the Env of both git calls has none of the five git variables, keeps HOME and
// look-alike names, and has exactly one LC_ALL entry, LC_ALL=C. Uses t.Setenv, so no t.Parallel.
func TestGitRunnerBuildsTheGitEnvironment(t *testing.T) {
	forbiddenNames := []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR"}
	testCases := []struct {
		name        string
		prepare     func(t *testing.T)
		keptEntries []string
	}{
		{
			name: "five variables, HOME and a German LC_ALL",
			prepare: func(t *testing.T) {
				t.Helper()

				for _, forbiddenName := range forbiddenNames {
					t.Setenv(forbiddenName, "/somewhere/else")
				}
				t.Setenv("HOME", "/home/forge-test")
				t.Setenv("LC_ALL", "de_DE.UTF-8")
			},
			keptEntries: []string{"HOME=/home/forge-test"},
		},
		{
			name: "the five variables with empty values are removed too",
			prepare: func(t *testing.T) {
				t.Helper()

				for _, forbiddenName := range forbiddenNames {
					t.Setenv(forbiddenName, "")
				}
				t.Setenv("HOME", "/home/forge-test")
			},
			keptEntries: []string{"HOME=/home/forge-test"},
		},
		{
			name: "look-alike names are kept",
			prepare: func(t *testing.T) {
				t.Helper()

				t.Setenv("GIT_DIR", "/hook/dir")
				t.Setenv("GIT_DIR_X", "1")
				t.Setenv("GIT_DIRECTORY", "2")
				t.Setenv("LC_ALLX", "3")
				t.Setenv("GIT_CEILING_DIRECTORIES", "/ceiling")
				t.Setenv("LANG", "de_DE.UTF-8")
				t.Setenv("LC_ALL", "fr_FR.UTF-8")
			},
			keptEntries: []string{"GIT_DIR_X=1", "GIT_DIRECTORY=2", "LC_ALLX=3", "GIT_CEILING_DIRECTORIES=/ceiling", "LANG=de_DE.UTF-8"},
		},
		{
			name: "an empty LC_ALL is replaced by LC_ALL=C",
			prepare: func(t *testing.T) {
				t.Helper()

				t.Setenv("LC_ALL", "")
				t.Setenv("HOME", "/home/forge-test")
			},
			keptEntries: []string{"HOME=/home/forge-test"},
		},
		{
			name: "no LC_ALL at all still gets LC_ALL=C",
			prepare: func(t *testing.T) {
				t.Helper()

				t.Setenv("LC_ALL", "placeholder")
				if err := os.Unsetenv("LC_ALL"); err != nil {
					t.Fatalf("cannot unset LC_ALL: %v", err)
				}
				t.Setenv("HOME", "/home/forge-test")
			},
			keptEntries: []string{"HOME=/home/forge-test"},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testCase.prepare(t)
			processRunner := &gitFakeProcessRunner{result: gitTestResult(0, "true\n", "")}
			gitRunner := processadapters.NewGitRunner(processRunner)

			_, insideError := gitRunner.IsInsideRepository(context.Background(), "project")
			secondInsideResult, secondInsideError := gitRunner.IsInsideRepository(context.Background(), "project")
			initError := gitRunner.InitRepository(context.Background(), "project")

			if insideError != nil || secondInsideError != nil || initError != nil || !secondInsideResult {
				t.Fatalf("expected the calls to succeed, got %v, %v, %v", insideError, secondInsideError, initError)
			}
			if len(processRunner.requests) != 3 {
				t.Fatalf("expected three process runs, got %d", len(processRunner.requests))
			}
			for requestNumber, request := range processRunner.requests {
				if request.Env == nil {
					t.Fatalf("request %d: expected Env never to be nil", requestNumber)
				}
				for _, forbiddenName := range forbiddenNames {
					if gitTestCountKey(request.Env, forbiddenName) != 0 {
						t.Errorf("request %d: expected %s to be removed", requestNumber, forbiddenName)
					}
				}
				if gitTestCountKey(request.Env, "LC_ALL") != 1 || !gitTestContainsEntry(request.Env, "LC_ALL=C") {
					t.Errorf("request %d: expected exactly one LC_ALL=C, got %d LC_ALL entries", requestNumber, gitTestCountKey(request.Env, "LC_ALL"))
				}
				for _, keptEntry := range testCase.keptEntries {
					if !gitTestContainsEntry(request.Env, keptEntry) {
						t.Errorf("request %d: expected %q to be kept", requestNumber, keptEntry)
					}
				}
			}
			if !reflect.DeepEqual(processRunner.requests[0].Env, processRunner.requests[1].Env) {
				t.Error("expected two calls in a row to get the same environment (no stacking)")
			}
		})
	}
}

// T10 (R04): building the environment must not change Forge's own environment.
func TestGitRunnerLeavesForgesOwnEnvironmentUntouched(t *testing.T) {
	t.Setenv("LC_ALL", "de_DE.UTF-8")
	t.Setenv("GIT_DIR", "/hook/dir")
	gitRunner := processadapters.NewGitRunner(&gitFakeProcessRunner{result: gitTestResult(0, "true", "")})

	_, err := gitRunner.IsInsideRepository(context.Background(), "project")

	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if os.Getenv("LC_ALL") != "de_DE.UTF-8" || os.Getenv("GIT_DIR") != "/hook/dir" {
		t.Errorf("expected Forge's own environment to stay as it was, got LC_ALL=%q GIT_DIR=%q", os.Getenv("LC_ALL"), os.Getenv("GIT_DIR"))
	}
}

// T09 (R01, R02, E01, E13): with real git, a plain folder is not a repository, InitRepository creates .git,
// then the folder and a sub-folder are inside, and a second InitRepository is not an error.
func TestGitRunnerWithRealGitInitializesAndDetectsARepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("NOT RUN (git missing)")
	}
	projectFolder, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatalf("cannot resolve the temp folder: %v", err)
	}
	t.Setenv("GIT_CEILING_DIRECTORIES", filepath.Dir(projectFolder))
	gitRunner := processadapters.NewGitRunner(processadapters.NewProcessRunner())
	subFolder := filepath.Join(projectFolder, "sub", "deeper")
	if err := os.MkdirAll(subFolder, 0o755); err != nil {
		t.Fatalf("cannot create the sub-folder: %v", err)
	}

	insideBefore, beforeError := gitRunner.IsInsideRepository(context.Background(), projectFolder)
	initError := gitRunner.InitRepository(context.Background(), projectFolder)
	_, statError := os.Stat(filepath.Join(projectFolder, ".git"))
	insideAfter, afterError := gitRunner.IsInsideRepository(context.Background(), projectFolder)
	insideSubFolder, subFolderError := gitRunner.IsInsideRepository(context.Background(), subFolder)
	secondInitError := gitRunner.InitRepository(context.Background(), projectFolder)

	if beforeError != nil || insideBefore {
		t.Errorf("expected a plain folder to be outside, got %v and %v", insideBefore, beforeError)
	}
	if initError != nil || statError != nil {
		t.Errorf("expected git init to create .git, got %v and %v", initError, statError)
	}
	if afterError != nil || !insideAfter {
		t.Errorf("expected the folder to be inside after init, got %v and %v", insideAfter, afterError)
	}
	if subFolderError != nil || !insideSubFolder {
		t.Errorf("expected the sub-folder to be inside, got %v and %v", insideSubFolder, subFolderError)
	}
	if secondInitError != nil {
		t.Errorf("expected a second git init to return nil, got %v", secondInitError)
	}
}
