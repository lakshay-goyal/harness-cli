package sharederrors

import "fmt"

// ErrFrameworkRuntimeMissing means this computer has no program version that can run the picked framework, for
// example no Python from 3.11 to below 3.14 for CrewAI. It is found before any model call, so nothing was spent.
type ErrFrameworkRuntimeMissing struct {
	Framework      string
	Reason         string
	InstallCommand string // the command, or the steps, that fix it on this computer
}

// NewErrFrameworkRuntimeMissing creates an ErrFrameworkRuntimeMissing.
func NewErrFrameworkRuntimeMissing(framework string, reason string, installCommand string) error {
	return &ErrFrameworkRuntimeMissing{Framework: framework, Reason: reason, InstallCommand: installCommand}
}

func (e *ErrFrameworkRuntimeMissing) Error() string {
	// The reason can hold a program path of the user, so control characters are replaced.
	return fmt.Sprintf("%s cannot run on this computer: %s. To fix it: %s", e.Framework, printableGitText(e.Reason), e.InstallCommand)
}

func (e *ErrFrameworkRuntimeMissing) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrFrameworkRuntimeMissing) ErrorCode() string { return "framework_runtime_missing" }
