package designerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrDiagramSpecInvalid means the spec has a shape that cannot be drawn (no nodes, a repeated id, an edge to nowhere).
type ErrDiagramSpecInvalid struct {
	Problem string
}

// NewErrDiagramSpecInvalid creates an ErrDiagramSpecInvalid.
func NewErrDiagramSpecInvalid(problem string) error {
	return &ErrDiagramSpecInvalid{Problem: problem}
}

func (e *ErrDiagramSpecInvalid) Error() string {
	return fmt.Sprintf("the spec cannot be drawn: %s", e.Problem)
}

func (e *ErrDiagramSpecInvalid) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrDiagramSpecInvalid) ErrorCode() string { return "diagram_spec_invalid" }

// ErrSavingDiagram wraps a lower-level failure while writing the diagram file.
type ErrSavingDiagram struct {
	Path string
	Err  error
}

// NewErrSavingDiagram creates an ErrSavingDiagram.
func NewErrSavingDiagram(path string, err error) error {
	return &ErrSavingDiagram{Path: path, Err: err}
}

func (e *ErrSavingDiagram) Error() string {
	return fmt.Sprintf("could not save the diagram %s: %v", e.Path, e.Err)
}

func (e *ErrSavingDiagram) Unwrap() error     { return e.Err }
func (e *ErrSavingDiagram) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingDiagram) ErrorCode() string { return "diagram_save_failed" }
