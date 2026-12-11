package processadapters

import (
	"context"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"harness_cli/internal/apperrors/sharederrors"
)

// gitCommand is the program name, looked up on PATH.
const gitCommand = "git"

// gitCallTimeout is the limit of each git call.
const gitCallTimeout = 10 * time.Second

// gitNotARepositoryText is what git says on stderr when the folder is not inside a repository.
const gitNotARepositoryText = "not a git repository"

// gitInsideWorkTreeAnswer is what git prints on stdout when the folder is inside a work tree.
const gitInsideWorkTreeAnswer = "true"

// gitStderrLimit is the most characters of git's text kept in an error.
const gitStderrLimit = 500

// gitLocaleSetting is added to the environment of every git call, so git's messages are English.
const gitLocaleSetting = "LC_ALL=C"

// gitLocaleVariable is removed from the inherited environment before gitLocaleSetting is added.
const gitLocaleVariable = "LC_ALL"

// gitRevParseCommandName and gitInitCommandName name the two calls in errors.
const (
	gitRevParseCommandName = "git rev-parse --is-inside-work-tree"
	gitInitCommandName     = "git init"
)

// gitLocalEnvironmentVariables point git at one repository. A git hook sets them, so they are removed
// and git answers about the folder it was given.
var gitLocalEnvironmentVariables = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY", "GIT_COMMON_DIR"}

// GitRunner runs the two git commands forge init needs. It holds no business rules (like NodeRunner).
type GitRunner interface {
	// IsInsideRepository runs `git rev-parse --is-inside-work-tree` in directory.
	IsInsideRepository(ctx context.Context, directory string) (bool, error)
	// InitRepository runs `git init` in directory; a non-zero exit is *sharederrors.ErrGitCommandFailed.
	InitRepository(ctx context.Context, directory string) error
}

// processGitRunner is the GitRunner that uses a ProcessRunner.
type processGitRunner struct {
	processRunner ProcessRunner
}

// NewGitRunner returns a GitRunner that starts git through processRunner.
func NewGitRunner(processRunner ProcessRunner) GitRunner {
	return &processGitRunner{processRunner: processRunner}
}

// IsInsideRepository says whether directory is inside a git work tree (a parent repository counts).
func (runner *processGitRunner) IsInsideRepository(ctx context.Context, directory string) (bool, error) {
	if err := checkGitDirectory(directory); err != nil {
		return false, err
	}
	processResult, err := runner.runGit(ctx, directory, "rev-parse", "--is-inside-work-tree")
	if err != nil {
		return false, err
	}
	stdoutText := strings.TrimSpace(string(processResult.Stdout))
	if processResult.ExitCode == 0 && stdoutText == gitInsideWorkTreeAnswer {
		return true, nil
	}
	failureText := strings.TrimSpace(string(processResult.Stderr))
	if processResult.ExitCode != 0 && strings.Contains(strings.ToLower(failureText), gitNotARepositoryText) {
		return false, nil
	}
	if processResult.ExitCode == 0 {
		failureText = `unexpected output "` + stdoutText + `"`
	}
	return false, sharederrors.NewErrGitCommandFailed(gitRevParseCommandName, processResult.ExitCode, firstGitCharacters(failureText, gitStderrLimit))
}

// InitRepository runs `git init` in directory.
func (runner *processGitRunner) InitRepository(ctx context.Context, directory string) error {
	if err := checkGitDirectory(directory); err != nil {
		return err
	}
	processResult, err := runner.runGit(ctx, directory, "init")
	if err != nil {
		return err
	}
	if processResult.ExitCode == 0 {
		return nil
	}
	stderrText := firstGitCharacters(strings.TrimSpace(string(processResult.Stderr)), gitStderrLimit)
	return sharederrors.NewErrGitCommandFailed(gitInitCommandName, processResult.ExitCode, stderrText)
}

// runGit starts git with the given arguments in directory, with the time limit and the git environment.
func (runner *processGitRunner) runGit(ctx context.Context, directory string, arguments ...string) (ProcessResult, error) {
	return runner.processRunner.Run(ctx, ProcessRequest{
		Command:          append([]string{gitCommand}, arguments...),
		WorkingDirectory: directory,
		Env:              gitEnvironment(),
		Timeout:          gitCallTimeout,
	})
}

// checkGitDirectory refuses a blank folder, because the process runner would then use Forge's own folder.
func checkGitDirectory(directory string) error {
	if strings.TrimSpace(directory) == "" {
		return sharederrors.NewErrInvalidInput("directory", "must not be blank")
	}
	return nil
}

// gitEnvironment returns Forge's environment without the git repository variables and without LC_ALL,
// plus exactly one LC_ALL=C.
func gitEnvironment() []string {
	environment := []string{}
	for _, entry := range os.Environ() {
		if isGitRemovedVariable(entry) {
			continue
		}
		environment = append(environment, entry)
	}
	return append(environment, gitLocaleSetting)
}

// isGitRemovedVariable says whether an "NAME=value" entry must not reach git.
func isGitRemovedVariable(entry string) bool {
	name, _, _ := strings.Cut(entry, "=")
	if name == gitLocaleVariable {
		return true
	}
	for _, removedName := range gitLocalEnvironmentVariables {
		if name == removedName {
			return true
		}
	}
	return false
}

// firstGitCharacters returns at most limit characters of text, never cutting a character in half.
func firstGitCharacters(text string, limit int) string {
	if utf8.RuneCountInString(text) <= limit {
		return text
	}
	return string([]rune(text)[:limit])
}
