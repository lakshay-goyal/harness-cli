package builderrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// maxN8nProblemsInMessage is how many problems the unsupported-constructs message lists before "and N more".
const maxN8nProblemsInMessage = 10

// ErrN8nConstructsUnsupported means the spec holds constructs that cannot become an n8n workflow.
type ErrN8nConstructsUnsupported struct {
	Problems []string // every problem, in the order the target found them
}

// NewErrN8nConstructsUnsupported creates an ErrN8nConstructsUnsupported.
func NewErrN8nConstructsUnsupported(problems []string) error {
	return &ErrN8nConstructsUnsupported{Problems: problems}
}

func (e *ErrN8nConstructsUnsupported) Error() string {
	listed := e.Problems
	if len(listed) > maxN8nProblemsInMessage {
		listed = listed[:maxN8nProblemsInMessage]
	}
	message := "cannot compile to n8n: " + strings.Join(listed, "; ")
	if len(e.Problems) > maxN8nProblemsInMessage {
		message += fmt.Sprintf("; and %d more", len(e.Problems)-maxN8nProblemsInMessage)
	}
	return message
}

func (e *ErrN8nConstructsUnsupported) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrN8nConstructsUnsupported) ErrorCode() string { return "n8n_constructs_unsupported" }

// ErrN8nNodeTypesInvalid means the embedded n8n node-type catalog is broken.
type ErrN8nNodeTypesInvalid struct {
	Reason string
}

// NewErrN8nNodeTypesInvalid creates an ErrN8nNodeTypesInvalid.
func NewErrN8nNodeTypesInvalid(reason string) error {
	return &ErrN8nNodeTypesInvalid{Reason: reason}
}

func (e *ErrN8nNodeTypesInvalid) Error() string {
	return "the embedded n8n node-type catalog is broken: " + e.Reason
}

func (e *ErrN8nNodeTypesInvalid) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrN8nNodeTypesInvalid) ErrorCode() string { return "n8n_node_types_invalid" }

// ErrN8nImportFailed means the n8n import check failed: the workflow file does not import, has an empty setting or
// a node that needs setup.
type ErrN8nImportFailed struct {
	Reason string
}

// NewErrN8nImportFailed creates an ErrN8nImportFailed.
func NewErrN8nImportFailed(reason string) error {
	return &ErrN8nImportFailed{Reason: reason}
}

func (e *ErrN8nImportFailed) Error() string {
	if strings.TrimSpace(e.Reason) == "" {
		return "the n8n workflow failed its import check"
	}
	return "the n8n workflow failed its import check: " + e.Reason
}

func (e *ErrN8nImportFailed) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrN8nImportFailed) ErrorCode() string { return "n8n_import_failed" }
