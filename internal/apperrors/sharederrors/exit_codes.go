package sharederrors

import (
	"errors"
)

// Process exit codes. Scripts and CI can rely on these numbers.
const (
	ExitCodeSuccess               = 0
	ExitCodeInternalError         = 1
	ExitCodeInvalidInput          = 2
	ExitCodeNotFound              = 3
	ExitCodeConflict              = 4
	ExitCodeGateNotPassed         = 5  // phase order or a required gate is not approved yet
	ExitCodeCheckFailed           = 6  // a check ran and failed (lint, verify, monitor, A/B ship rule)
	ExitCodeBlocked               = 7  // work stopped and needs a human
	ExitCodePolicyRefused         = 8  // the use policy refuses the request (PRD §14)
	ExitCodeDependencyUnavailable = 9  // a needed tool is missing or broken (node, sidecar, codex, crontab)
	ExitCodeCancelled             = 10 // the user or a budget aborted the run
)

// ExitCodeFor asks the error which exit code it wants.
// Errors that do not say are treated as internal errors.
func ExitCodeFor(err error) int {
	if err == nil {
		return ExitCodeSuccess
	}

	var exitCoder interface{ ExitCode() int }
	if errors.As(err, &exitCoder) {
		return exitCoder.ExitCode()
	}

	return ExitCodeInternalError
}
