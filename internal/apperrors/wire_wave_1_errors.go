package apperrors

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

func (e *ErrBuildingApplication) Error() string {
	return fmt.Sprintf("could not start forge: %s: %v", e.Part, e.Err)
}

func (e *ErrBuildingApplication) Unwrap() error     { return e.Err }
func (e *ErrBuildingApplication) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrBuildingApplication) ErrorCode() string { return "application_build_failed" }
