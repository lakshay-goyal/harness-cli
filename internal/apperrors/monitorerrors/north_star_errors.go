package monitorerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrNorthStarProjectNotFound means a folder given to `forge metrics north-star` has no forge project.
type ErrNorthStarProjectNotFound struct {
	Directory string
}

// NewErrNorthStarProjectNotFound creates an ErrNorthStarProjectNotFound.
func NewErrNorthStarProjectNotFound(directory string) error {
	return &ErrNorthStarProjectNotFound{Directory: directory}
}

func (e *ErrNorthStarProjectNotFound) Error() string {
	return fmt.Sprintf("no forge project found in %s (expected %s/.forge/state.json)", e.Directory, e.Directory)
}

func (e *ErrNorthStarProjectNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrNorthStarProjectNotFound) ErrorCode() string { return "north_star_project_not_found" }

// ErrReadingNorthStarProject wraps a storage failure while checking a measured project folder.
type ErrReadingNorthStarProject struct {
	Directory string
	Err       error
}

// NewErrReadingNorthStarProject creates an ErrReadingNorthStarProject.
func NewErrReadingNorthStarProject(directory string, err error) error {
	return &ErrReadingNorthStarProject{Directory: directory, Err: err}
}

func (e *ErrReadingNorthStarProject) Error() string {
	return fmt.Sprintf("could not read the forge project in %s: %v", e.Directory, e.Err)
}

func (e *ErrReadingNorthStarProject) Unwrap() error     { return e.Err }
func (e *ErrReadingNorthStarProject) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrReadingNorthStarProject) ErrorCode() string { return "north_star_read_failed" }

// ErrNorthStarReadOnly means something tried to write into a measured project.
type ErrNorthStarReadOnly struct {
	Path string
}

// NewErrNorthStarReadOnly creates an ErrNorthStarReadOnly.
func NewErrNorthStarReadOnly(path string) error {
	return &ErrNorthStarReadOnly{Path: path}
}

func (e *ErrNorthStarReadOnly) Error() string {
	return fmt.Sprintf("refusing to write %s: the north-star metric only reads projects", e.Path)
}

func (e *ErrNorthStarReadOnly) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrNorthStarReadOnly) ErrorCode() string { return "north_star_read_only" }

// ErrNorthStarNoDeployedAt means deployment.json does not say when the workflow was deployed.
type ErrNorthStarNoDeployedAt struct{}

// NewErrNorthStarNoDeployedAt creates an ErrNorthStarNoDeployedAt.
func NewErrNorthStarNoDeployedAt() error {
	return &ErrNorthStarNoDeployedAt{}
}

func (e *ErrNorthStarNoDeployedAt) Error() string {
	return "deployment.json has no deployed_at"
}

func (e *ErrNorthStarNoDeployedAt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrNorthStarNoDeployedAt) ErrorCode() string { return "north_star_no_deployed_at" }
