package sharederrors

import (
	"errors"
	"fmt"
	"io/fs"
	"time"
)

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
	return fmt.Sprintf("no forge project found in %s; tell Forge your goal in the chat to start one (start_project)", e.Directory)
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

// ErrProjectInitCancelled means the user cancelled forge init after the git step; nothing else was written.
type ErrProjectInitCancelled struct {
	Err error
}

// NewErrProjectInitCancelled creates an ErrProjectInitCancelled from the context's error.
func NewErrProjectInitCancelled(err error) error {
	return &ErrProjectInitCancelled{Err: err}
}

func (e *ErrProjectInitCancelled) Error() string {
	return fmt.Sprintf("project creation cancelled after the git step; nothing else was written: %v", e.Err)
}

func (e *ErrProjectInitCancelled) Unwrap() error     { return e.Err }
func (e *ErrProjectInitCancelled) ExitCode() int     { return ExitCodeCancelled }
func (e *ErrProjectInitCancelled) ErrorCode() string { return "project_init_cancelled" }

// ErrProjectBusy means that another Forge process held the project's state for the whole wait, so nothing was changed.
type ErrProjectBusy struct {
	Waited time.Duration
}

// NewErrProjectBusy creates an ErrProjectBusy.
func NewErrProjectBusy(waited time.Duration) error {
	return &ErrProjectBusy{Waited: waited}
}

func (e *ErrProjectBusy) Error() string {
	return fmt.Sprintf("another Forge process holds this project, and it did not let go for %d seconds. "+
		"Look for a Forge that you stopped with Ctrl-Z: go on with it (fg) or end it. Then run this command again", int(e.Waited.Seconds()))
}

func (e *ErrProjectBusy) ExitCode() int     { return ExitCodeConflict }
func (e *ErrProjectBusy) ErrorCode() string { return "project_busy" }

// ErrProjectInUse means that another Forge process works on a phase of this project now, so this one started nothing.
type ErrProjectInUse struct{}

// NewErrProjectInUse creates an ErrProjectInUse.
func NewErrProjectInUse() error {
	return &ErrProjectInUse{}
}

func (e *ErrProjectInUse) Error() string {
	return "another Forge window is working in this project, so nothing was started here. " +
		"Wait until it is done or close it, then try again. Reading and chatting still work here"
}

func (e *ErrProjectInUse) ExitCode() int     { return ExitCodeConflict }
func (e *ErrProjectInUse) ErrorCode() string { return "project_in_use" }

// ErrLockingProject wraps a lower-level failure while taking the lock of the project's state.
type ErrLockingProject struct {
	Folder string
	Err    error
}

// NewErrLockingProject creates an ErrLockingProject.
func NewErrLockingProject(folder string, err error) error {
	return &ErrLockingProject{Folder: folder, Err: err}
}

func (e *ErrLockingProject) Error() string {
	if errors.Is(e.Err, fs.ErrPermission) {
		return fmt.Sprintf("Forge may not read the folder %s, so it cannot lock the project. Give yourself the right to read it: chmod u+r %q", e.Folder, e.Folder)
	}
	return fmt.Sprintf("could not lock the project folder %s: %v", e.Folder, e.Err)
}

func (e *ErrLockingProject) Unwrap() error     { return e.Err }
func (e *ErrLockingProject) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrLockingProject) ErrorCode() string { return "project_lock_failed" }
