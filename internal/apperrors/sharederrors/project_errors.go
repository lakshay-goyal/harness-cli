package sharederrors

import "fmt"

// ErrProjectAlreadyInitialized means `forge init` was run in a folder that already has a project.
type ErrProjectAlreadyInitialized struct {
	Directory string
}

// NewErrProjectAlreadyInitialized creates an ErrProjectAlreadyInitialized.
func NewErrProjectAlreadyInitialized(directory string) error {
	return &ErrProjectAlreadyInitialized{Directory: directory}
}

func (e *ErrProjectAlreadyInitialized) Error() string {
	return fmt.Sprintf("a forge project already exists in %s", e.Directory)
}

func (e *ErrProjectAlreadyInitialized) ExitCode() int     { return ExitCodeConflict }
func (e *ErrProjectAlreadyInitialized) ErrorCode() string { return "project_already_initialized" }

// ErrProjectNotFound means there is no forge project in the folder yet.
type ErrProjectNotFound struct {
	Directory string
}

// NewErrProjectNotFound creates an ErrProjectNotFound.
func NewErrProjectNotFound(directory string) error {
	return &ErrProjectNotFound{Directory: directory}
}

func (e *ErrProjectNotFound) Error() string {
	return fmt.Sprintf("no forge project found in %s (run `forge init <name>` first)", e.Directory)
}

func (e *ErrProjectNotFound) ExitCode() int     { return ExitCodeNotFound }
func (e *ErrProjectNotFound) ErrorCode() string { return "project_not_found" }

// ErrSavingProject wraps a lower-level failure while writing the project state.
type ErrSavingProject struct {
	Err error
}

// NewErrSavingProject creates an ErrSavingProject.
func NewErrSavingProject(err error) error {
	return &ErrSavingProject{Err: err}
}

func (e *ErrSavingProject) Error() string {
	return fmt.Sprintf("could not save the project: %v", e.Err)
}

func (e *ErrSavingProject) Unwrap() error     { return e.Err }
func (e *ErrSavingProject) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrSavingProject) ErrorCode() string { return "project_save_failed" }

// ErrLoadingProject wraps a lower-level failure while reading the project state.
type ErrLoadingProject struct {
	Err error
}

// NewErrLoadingProject creates an ErrLoadingProject.
func NewErrLoadingProject(err error) error {
	return &ErrLoadingProject{Err: err}
}

func (e *ErrLoadingProject) Error() string {
	return fmt.Sprintf("could not load the project: %v", e.Err)
}

func (e *ErrLoadingProject) Unwrap() error     { return e.Err }
func (e *ErrLoadingProject) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrLoadingProject) ErrorCode() string { return "project_load_failed" }
