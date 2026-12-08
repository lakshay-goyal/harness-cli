package apperrors

import "fmt"

// ErrSpecNotFound means there is no workflow spec file at the location.
type ErrSpecNotFound struct {
	Location string
}

// NewErrSpecNotFound creates an ErrSpecNotFound.
func NewErrSpecNotFound(location string) error {
	return &ErrSpecNotFound{Location: location}
}

func (e *ErrSpecNotFound) Error() string {
	return fmt.Sprintf("no workflow spec at %s (run \"forge design\" first)", e.Location)
}

func (e *ErrSpecNotFound) ExitCode() int     { return ExitCodeNotFound }
func (e *ErrSpecNotFound) ErrorCode() string { return "spec_not_found" }

// ErrLoadingSpec wraps a lower-level failure while checking for or reading the spec file.
type ErrLoadingSpec struct {
	Err error
}

// NewErrLoadingSpec creates an ErrLoadingSpec.
func NewErrLoadingSpec(err error) error {
	return &ErrLoadingSpec{Err: err}
}

func (e *ErrLoadingSpec) Error() string {
	return fmt.Sprintf("could not load the workflow spec: %v", e.Err)
}

func (e *ErrLoadingSpec) Unwrap() error     { return e.Err }
func (e *ErrLoadingSpec) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrLoadingSpec) ErrorCode() string { return "spec_load_failed" }

// ErrSavingSpec wraps a lower-level failure while writing the spec file.
type ErrSavingSpec struct {
	Err error
}

// NewErrSavingSpec creates an ErrSavingSpec.
func NewErrSavingSpec(err error) error {
	return &ErrSavingSpec{Err: err}
}

func (e *ErrSavingSpec) Error() string {
	return fmt.Sprintf("could not save the workflow spec: %v", e.Err)
}

func (e *ErrSavingSpec) Unwrap() error     { return e.Err }
func (e *ErrSavingSpec) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrSavingSpec) ErrorCode() string { return "spec_save_failed" }

// ErrSpecMalformed means the spec file is not a YAML document this Forge can read.
type ErrSpecMalformed struct {
	Location string
	Err      error
}

// NewErrSpecMalformed creates an ErrSpecMalformed.
func NewErrSpecMalformed(location string, err error) error {
	return &ErrSpecMalformed{Location: location, Err: err}
}

func (e *ErrSpecMalformed) Error() string {
	return fmt.Sprintf("the workflow spec at %s is not valid YAML for this Forge: %v", e.Location, e.Err)
}

func (e *ErrSpecMalformed) Unwrap() error     { return e.Err }
func (e *ErrSpecMalformed) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrSpecMalformed) ErrorCode() string { return "spec_malformed" }

// ErrSpecInvalid means the spec file was read but breaks one or more validation rules.
type ErrSpecInvalid struct {
	Path         string
	ProblemCount int
}

// NewErrSpecInvalid creates an ErrSpecInvalid.
func NewErrSpecInvalid(path string, problemCount int) error {
	return &ErrSpecInvalid{Path: path, ProblemCount: problemCount}
}

func (e *ErrSpecInvalid) Error() string {
	return fmt.Sprintf("%s has %d problem(s); fix them and run \"forge spec validate\" again", e.Path, e.ProblemCount)
}

func (e *ErrSpecInvalid) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrSpecInvalid) ErrorCode() string { return "spec_invalid" }

// ErrSpecUnhashable means the spec could not be turned into canonical JSON (for example a NaN threshold).
type ErrSpecUnhashable struct {
	Err error
}

// NewErrSpecUnhashable creates an ErrSpecUnhashable.
func NewErrSpecUnhashable(err error) error {
	return &ErrSpecUnhashable{Err: err}
}

func (e *ErrSpecUnhashable) Error() string {
	return fmt.Sprintf("could not compute the spec content hash: %v", e.Err)
}

func (e *ErrSpecUnhashable) Unwrap() error     { return e.Err }
func (e *ErrSpecUnhashable) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrSpecUnhashable) ErrorCode() string { return "spec_unhashable" }
