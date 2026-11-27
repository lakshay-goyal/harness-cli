package apperrors

import "errors"

// Process exit codes. Scripts and CI can rely on these numbers.
const (
	ExitCodeSuccess       = 0
	ExitCodeInternalError = 1
	ExitCodeInvalidInput  = 2
	ExitCodeNotFound      = 3
	ExitCodeConflict      = 4
)

// ExitCodeFor asks the error which exit code it wants.
// Errors that do not say are treated as internal errors.
func ExitCodeFor(err error) int {
	if err == nil {
		return ExitCodeSuccess
	}

	var exitCoder ExitCoder
	if errors.As(err, &exitCoder) {
		return exitCoder.ExitCode()
	}

	return ExitCodeInternalError
}
