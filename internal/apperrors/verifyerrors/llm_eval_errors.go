package verifyerrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrEvalNodeNotFound means the spec has no node with the id an eval was asked for.
type ErrEvalNodeNotFound struct {
	NodeID string
}

// NewErrEvalNodeNotFound creates an ErrEvalNodeNotFound.
func NewErrEvalNodeNotFound(nodeID string) error {
	return &ErrEvalNodeNotFound{NodeID: nodeID}
}

func (e *ErrEvalNodeNotFound) Error() string {
	return fmt.Sprintf("no node %q in spec.yaml", e.NodeID)
}

func (e *ErrEvalNodeNotFound) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrEvalNodeNotFound) ErrorCode() string { return "eval_node_not_found" }

// ErrEvalNodeKindUnsupported means the node is not an llm node, so llm evals cannot run on it.
type ErrEvalNodeKindUnsupported struct {
	NodeID string
	Kind   string
}

// NewErrEvalNodeKindUnsupported creates an ErrEvalNodeKindUnsupported.
func NewErrEvalNodeKindUnsupported(nodeID string, kind string) error {
	return &ErrEvalNodeKindUnsupported{NodeID: nodeID, Kind: kind}
}

func (e *ErrEvalNodeKindUnsupported) Error() string {
	return fmt.Sprintf("node %q is kind %q; llm evals need kind llm", e.NodeID, e.Kind)
}

func (e *ErrEvalNodeKindUnsupported) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrEvalNodeKindUnsupported) ErrorCode() string { return "eval_node_kind_unsupported" }

// ErrEvalInputMissing means a file the eval needs (such as intent.yaml) does not exist.
type ErrEvalInputMissing struct {
	File string
}

// NewErrEvalInputMissing creates an ErrEvalInputMissing.
func NewErrEvalInputMissing(file string) error {
	return &ErrEvalInputMissing{File: file}
}

func (e *ErrEvalInputMissing) Error() string {
	return fmt.Sprintf("cannot evaluate: %s does not exist", e.File)
}

func (e *ErrEvalInputMissing) ExitCode() int     { return sharederrors.ExitCodeNotFound }
func (e *ErrEvalInputMissing) ErrorCode() string { return "eval_input_missing" }

// ErrEvalSetCorrupt means one line of an eval set file is not a valid eval case.
type ErrEvalSetCorrupt struct {
	Path   string
	Line   int
	Reason string
}

// NewErrEvalSetCorrupt creates an ErrEvalSetCorrupt for one line of one file.
func NewErrEvalSetCorrupt(path string, line int, reason string) error {
	return &ErrEvalSetCorrupt{Path: path, Line: line, Reason: reason}
}

func (e *ErrEvalSetCorrupt) Error() string {
	return fmt.Sprintf("eval set %s line %d: %s", e.Path, e.Line, e.Reason)
}

func (e *ErrEvalSetCorrupt) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrEvalSetCorrupt) ErrorCode() string { return "eval_set_corrupt" }

// ErrLoadingEvalInputs wraps a storage failure while reading the intent, claims, eval set or rubric.
type ErrLoadingEvalInputs struct {
	Err error
}

// NewErrLoadingEvalInputs creates an ErrLoadingEvalInputs.
func NewErrLoadingEvalInputs(err error) error {
	return &ErrLoadingEvalInputs{Err: err}
}

func (e *ErrLoadingEvalInputs) Error() string {
	return fmt.Sprintf("could not read eval inputs: %v", e.Err)
}

func (e *ErrLoadingEvalInputs) Unwrap() error     { return e.Err }
func (e *ErrLoadingEvalInputs) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingEvalInputs) ErrorCode() string { return "eval_load_failed" }

// ErrSavingEvalResults wraps a storage failure while saving eval files (results, eval sets, case files).
type ErrSavingEvalResults struct {
	Err error
}

// NewErrSavingEvalResults creates an ErrSavingEvalResults.
func NewErrSavingEvalResults(err error) error {
	return &ErrSavingEvalResults{Err: err}
}

func (e *ErrSavingEvalResults) Error() string {
	return fmt.Sprintf("could not save eval files: %v", e.Err)
}

func (e *ErrSavingEvalResults) Unwrap() error     { return e.Err }
func (e *ErrSavingEvalResults) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingEvalResults) ErrorCode() string { return "eval_save_failed" }

// ErrGoldenCasesUnavailable means the core could not write golden cases (an error, a stop or no output).
type ErrGoldenCasesUnavailable struct {
	NodeID string
	Reason string
}

// NewErrGoldenCasesUnavailable creates an ErrGoldenCasesUnavailable.
func NewErrGoldenCasesUnavailable(nodeID string, reason string) error {
	return &ErrGoldenCasesUnavailable{NodeID: nodeID, Reason: reason}
}

func (e *ErrGoldenCasesUnavailable) Error() string {
	return fmt.Sprintf("could not generate golden cases for %q: %s", e.NodeID, e.Reason)
}

func (e *ErrGoldenCasesUnavailable) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrGoldenCasesUnavailable) ErrorCode() string { return "golden_cases_unavailable" }

// ErrNoValidGoldenCases means the core answered, but none of its golden cases fit the node.
type ErrNoValidGoldenCases struct {
	NodeID    string
	Generated int
}

// NewErrNoValidGoldenCases creates an ErrNoValidGoldenCases.
func NewErrNoValidGoldenCases(nodeID string, generated int) error {
	return &ErrNoValidGoldenCases{NodeID: nodeID, Generated: generated}
}

func (e *ErrNoValidGoldenCases) Error() string {
	return fmt.Sprintf("none of %d generated golden cases for %q were valid", e.Generated, e.NodeID)
}

func (e *ErrNoValidGoldenCases) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrNoValidGoldenCases) ErrorCode() string { return "no_valid_golden_cases" }

// ErrEvalCancelled means the context was cancelled while a node was being evaluated.
type ErrEvalCancelled struct {
	NodeID string
	Err    error
}

// NewErrEvalCancelled creates an ErrEvalCancelled.
func NewErrEvalCancelled(nodeID string, err error) error {
	return &ErrEvalCancelled{NodeID: nodeID, Err: err}
}

func (e *ErrEvalCancelled) Error() string {
	return fmt.Sprintf("eval of %q was cancelled", e.NodeID)
}

func (e *ErrEvalCancelled) Unwrap() error     { return e.Err }
func (e *ErrEvalCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrEvalCancelled) ErrorCode() string { return "eval_cancelled" }
