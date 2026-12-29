package designerrors

import (
	"fmt"
	"strings"
	"unicode"

	"harness_cli/internal/apperrors/sharederrors"
)

// dataHandlingFileName is the file the data-handling errors talk about.
const dataHandlingFileName = "data_handling.json"

// dataHandlingControlReplacement stands in for a control character in shown node ids.
const dataHandlingControlReplacement = "?"

// ErrDataHandlingUndeclared means a variant has nodes that send data out without saying where.
type ErrDataHandlingUndeclared struct {
	Letter  string
	NodeIDs []string
}

// NewErrDataHandlingUndeclared creates an ErrDataHandlingUndeclared. Control characters in node ids are shown as "?".
func NewErrDataHandlingUndeclared(letter string, nodeIDs []string) error {
	shownIDs := make([]string, 0, len(nodeIDs))
	for _, nodeID := range nodeIDs {
		shownIDs = append(shownIDs, dataHandlingPrintableText(nodeID))
	}
	return &ErrDataHandlingUndeclared{Letter: letter, NodeIDs: shownIDs}
}

func (e *ErrDataHandlingUndeclared) Error() string {
	return fmt.Sprintf("variant %q cannot be picked: node(s) send data off the machine without declaring where (%s); ask Forge in the chat to design again and name where that data goes (run_design)",
		e.Letter, strings.Join(e.NodeIDs, ", "))
}

func (e *ErrDataHandlingUndeclared) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrDataHandlingUndeclared) ErrorCode() string { return "data_handling_undeclared" }

// ErrDataHandlingNotRecorded means the picked spec has no data-handling record.
type ErrDataHandlingNotRecorded struct{}

// NewErrDataHandlingNotRecorded creates an ErrDataHandlingNotRecorded.
func NewErrDataHandlingNotRecorded() error {
	return &ErrDataHandlingNotRecorded{}
}

func (e *ErrDataHandlingNotRecorded) Error() string {
	return "no data-handling record for the picked spec; ask Forge in the chat to run the design again (run_design)"
}

func (e *ErrDataHandlingNotRecorded) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrDataHandlingNotRecorded) ErrorCode() string { return "data_handling_not_recorded" }

// ErrDataHandlingStale means the record describes another spec than spec.yaml.
type ErrDataHandlingStale struct {
	RecordedHash string
	SpecHash     string
}

// NewErrDataHandlingStale creates an ErrDataHandlingStale.
func NewErrDataHandlingStale(recordedHash string, specHash string) error {
	return &ErrDataHandlingStale{RecordedHash: recordedHash, SpecHash: specHash}
}

func (e *ErrDataHandlingStale) Error() string {
	return "the data-handling record does not match spec.yaml; ask Forge in the chat to run the design again (run_design)"
}

func (e *ErrDataHandlingStale) ExitCode() int     { return sharederrors.ExitCodeConflict }
func (e *ErrDataHandlingStale) ErrorCode() string { return "data_handling_stale" }

// ErrDataHandlingFileCorrupt means data_handling.json exists but cannot be used.
type ErrDataHandlingFileCorrupt struct {
	Path   string
	Reason string
	Err    error
}

// NewErrDataHandlingFileCorrupt creates an ErrDataHandlingFileCorrupt. err may be nil.
func NewErrDataHandlingFileCorrupt(path string, reason string, err error) error {
	return &ErrDataHandlingFileCorrupt{Path: path, Reason: reason, Err: err}
}

func (e *ErrDataHandlingFileCorrupt) Error() string {
	return fmt.Sprintf("%s cannot be used: %s; ask Forge in the chat to run the design again (run_design)", e.Path, e.Reason)
}

func (e *ErrDataHandlingFileCorrupt) Unwrap() error     { return e.Err }
func (e *ErrDataHandlingFileCorrupt) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrDataHandlingFileCorrupt) ErrorCode() string { return "data_handling_file_corrupt" }

// ErrLoadingDataHandling means data_handling.json could not be read for a reason other than "missing" or "corrupt".
type ErrLoadingDataHandling struct {
	Err error
}

// NewErrLoadingDataHandling creates an ErrLoadingDataHandling.
func NewErrLoadingDataHandling(err error) error {
	return &ErrLoadingDataHandling{Err: err}
}

func (e *ErrLoadingDataHandling) Error() string {
	return fmt.Sprintf("cannot read %s: %v", dataHandlingFileName, e.Err)
}

func (e *ErrLoadingDataHandling) Unwrap() error     { return e.Err }
func (e *ErrLoadingDataHandling) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingDataHandling) ErrorCode() string { return "data_handling_load_failed" }

// ErrSavingDataHandling means data_handling.json could not be written.
type ErrSavingDataHandling struct {
	Err error
}

// NewErrSavingDataHandling creates an ErrSavingDataHandling.
func NewErrSavingDataHandling(err error) error {
	return &ErrSavingDataHandling{Err: err}
}

func (e *ErrSavingDataHandling) Error() string {
	return fmt.Sprintf("cannot save %s: %v", dataHandlingFileName, e.Err)
}

func (e *ErrSavingDataHandling) Unwrap() error     { return e.Err }
func (e *ErrSavingDataHandling) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingDataHandling) ErrorCode() string { return "data_handling_save_failed" }

// dataHandlingPrintableText replaces every control character with "?" so spec text cannot rewrite the terminal.
func dataHandlingPrintableText(text string) string {
	var builder strings.Builder
	for _, character := range text {
		if unicode.IsControl(character) {
			builder.WriteString(dataHandlingControlReplacement)
			continue
		}
		builder.WriteRune(character)
	}
	return builder.String()
}
