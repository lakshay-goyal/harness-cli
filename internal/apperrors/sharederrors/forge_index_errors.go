package sharederrors

import "fmt"

// ErrWritingForgeIndex wraps a lower-level failure while writing FORGE.md.
type ErrWritingForgeIndex struct {
	Path string
	Err  error
}

// NewErrWritingForgeIndex creates an ErrWritingForgeIndex for the FORGE.md at path.
func NewErrWritingForgeIndex(path string, err error) error {
	return &ErrWritingForgeIndex{Path: path, Err: err}
}

func (e *ErrWritingForgeIndex) Error() string {
	return fmt.Sprintf("could not write FORGE.md at %s: %v", e.Path, e.Err)
}

func (e *ErrWritingForgeIndex) Unwrap() error     { return e.Err }
func (e *ErrWritingForgeIndex) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrWritingForgeIndex) ErrorCode() string { return "forge_index_write_failed" }

// ErrReadingForgeIndex wraps a lower-level failure while reading FORGE.md, a symbolic link included.
type ErrReadingForgeIndex struct {
	Path string
	Err  error
}

// NewErrReadingForgeIndex creates an ErrReadingForgeIndex for the FORGE.md at path.
func NewErrReadingForgeIndex(path string, err error) error {
	return &ErrReadingForgeIndex{Path: path, Err: err}
}

func (e *ErrReadingForgeIndex) Error() string {
	return fmt.Sprintf("could not read FORGE.md at %s: %v", e.Path, e.Err)
}

func (e *ErrReadingForgeIndex) Unwrap() error     { return e.Err }
func (e *ErrReadingForgeIndex) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrReadingForgeIndex) ErrorCode() string { return "forge_index_read_failed" }
