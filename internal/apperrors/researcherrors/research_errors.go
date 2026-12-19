package researcherrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrResearchFileCorrupt means a research file (or one line of it) cannot be read.
// LineNumber is 1-based; 0 means the whole file.
type ErrResearchFileCorrupt struct {
	FileName   string
	LineNumber int
	Reason     string
	Err        error
}

// NewErrResearchFileCorrupt creates an ErrResearchFileCorrupt.
func NewErrResearchFileCorrupt(fileName string, lineNumber int, reason string, err error) error {
	return &ErrResearchFileCorrupt{FileName: fileName, LineNumber: lineNumber, Reason: reason, Err: err}
}

func (e *ErrResearchFileCorrupt) Error() string {
	if e.LineNumber == 0 {
		return fmt.Sprintf("%s is corrupt: %s", e.FileName, e.Reason)
	}
	return fmt.Sprintf("%s line %d is corrupt: %s", e.FileName, e.LineNumber, e.Reason)
}

func (e *ErrResearchFileCorrupt) Unwrap() error     { return e.Err }
func (e *ErrResearchFileCorrupt) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrResearchFileCorrupt) ErrorCode() string { return "research_file_corrupt" }

// ErrUnsupportedResearchVersion means a research file was written by a newer forge.
type ErrUnsupportedResearchVersion struct {
	FileName         string
	LineNumber       int
	FoundVersion     int
	SupportedVersion int
}

// NewErrUnsupportedResearchVersion creates an ErrUnsupportedResearchVersion.
func NewErrUnsupportedResearchVersion(fileName string, lineNumber, foundVersion, supportedVersion int) error {
	return &ErrUnsupportedResearchVersion{
		FileName: fileName, LineNumber: lineNumber,
		FoundVersion: foundVersion, SupportedVersion: supportedVersion,
	}
}

func (e *ErrUnsupportedResearchVersion) Error() string {
	place := e.FileName
	if e.LineNumber > 0 {
		place = fmt.Sprintf("%s line %d", e.FileName, e.LineNumber)
	}
	return fmt.Sprintf("%s has schema_version %d, but this forge reads up to %d (upgrade forge)",
		place, e.FoundVersion, e.SupportedVersion)
}

func (e *ErrUnsupportedResearchVersion) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrUnsupportedResearchVersion) ErrorCode() string { return "research_version_unsupported" }

// ErrResearchArtifactNotFound means a research file a phase needs was never written.
type ErrResearchArtifactNotFound struct {
	FileName string
}

// NewErrResearchArtifactNotFound creates an ErrResearchArtifactNotFound.
func NewErrResearchArtifactNotFound(fileName string) error {
	return &ErrResearchArtifactNotFound{FileName: fileName}
}

func (e *ErrResearchArtifactNotFound) Error() string {
	return fmt.Sprintf("no %s yet; run the research first (run_research)", e.FileName)
}

func (e *ErrResearchArtifactNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrResearchArtifactNotFound) ErrorCode() string { return "research_artifact_not_found" }

// ErrSavingResearch wraps a lower-level failure while writing a research file.
type ErrSavingResearch struct {
	FileName string
	Err      error
}

// NewErrSavingResearch creates an ErrSavingResearch.
func NewErrSavingResearch(fileName string, err error) error {
	return &ErrSavingResearch{FileName: fileName, Err: err}
}

func (e *ErrSavingResearch) Error() string {
	return fmt.Sprintf("could not save %s: %v", e.FileName, e.Err)
}

func (e *ErrSavingResearch) Unwrap() error     { return e.Err }
func (e *ErrSavingResearch) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingResearch) ErrorCode() string { return "research_save_failed" }

// ErrLoadingResearch wraps a lower-level failure while reading a research file.
type ErrLoadingResearch struct {
	FileName string
	Err      error
}

// NewErrLoadingResearch creates an ErrLoadingResearch.
func NewErrLoadingResearch(fileName string, err error) error {
	return &ErrLoadingResearch{FileName: fileName, Err: err}
}

func (e *ErrLoadingResearch) Error() string {
	return fmt.Sprintf("could not load %s: %v", e.FileName, e.Err)
}

func (e *ErrLoadingResearch) Unwrap() error     { return e.Err }
func (e *ErrLoadingResearch) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingResearch) ErrorCode() string { return "research_load_failed" }
