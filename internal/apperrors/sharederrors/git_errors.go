package sharederrors

import (
	"fmt"
	"strings"
	"unicode"
)

// gitControlCharacterReplacement replaces every control character in git's text, so one error stays on one line.
const gitControlCharacterReplacement = "?"

// ErrGitCommandFailed means git ran but did not give a usable answer.
//
// The field is called ExitCode (git's exit code), so the type cannot also have an ExitCode() method.
// It unwraps to gitCommandFailedProcessExit, which carries Forge's exit code 9, so ExitCodeFor still
// finds it through errors.As.
type ErrGitCommandFailed struct {
	Command  string // for example "git init"
	ExitCode int    // git's exit code
	Stderr   string // trimmed, at most 500 characters
}

// NewErrGitCommandFailed creates an ErrGitCommandFailed.
func NewErrGitCommandFailed(command string, exitCode int, stderr string) error {
	return &ErrGitCommandFailed{Command: command, ExitCode: exitCode, Stderr: stderr}
}

func (e *ErrGitCommandFailed) Error() string {
	message := fmt.Sprintf("git command failed: %s (exit %d)", e.Command, e.ExitCode)
	if e.Stderr == "" {
		return message
	}
	return message + ": " + printableGitText(e.Stderr)
}

func (e *ErrGitCommandFailed) Unwrap() error     { return GitCommandFailedProcessExit{} }
func (e *ErrGitCommandFailed) ErrorCode() string { return "git_command_failed" }

// GitCommandFailedProcessExit gives ErrGitCommandFailed its Forge exit code (9).
type GitCommandFailedProcessExit struct{}

func (GitCommandFailedProcessExit) Error() string { return "the git command failed" }
func (GitCommandFailedProcessExit) ExitCode() int { return ExitCodeDependencyUnavailable }

// printableGitText returns text with every control character replaced by "?".
func printableGitText(text string) string {
	var builder strings.Builder
	for _, character := range text {
		if unicode.IsControl(character) {
			builder.WriteString(gitControlCharacterReplacement)
			continue
		}
		builder.WriteRune(character)
	}
	return builder.String()
}
