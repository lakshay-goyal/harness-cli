package sharederrors

import "fmt"

// ErrBuildingApplication says a part of the application could not be built at start-up.
type ErrBuildingApplication struct {
	Part string
	Err  error
}

// NewErrBuildingApplication creates an ErrBuildingApplication naming the part that failed.
func NewErrBuildingApplication(part string, err error) error {
	return &ErrBuildingApplication{Part: part, Err: err}
}

// Error returns the message that names the part that failed to build.
func (e *ErrBuildingApplication) Error() string {
	return fmt.Sprintf("could not start forge: %s: %v", e.Part, e.Err)
}

// Unwrap returns the error that caused the build failure.
func (e *ErrBuildingApplication) Unwrap() error { return e.Err }

// ExitCode returns the internal-error exit code.
func (e *ErrBuildingApplication) ExitCode() int { return ExitCodeInternalError }

// ErrorCode returns the stable machine-readable code of this error.
func (e *ErrBuildingApplication) ErrorCode() string { return "application_build_failed" }
