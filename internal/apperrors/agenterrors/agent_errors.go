package agenterrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrCallingModel wraps a failed call to the agent's model on OpenRouter.
type ErrCallingModel struct {
	Model string
	Err   error
}

// NewErrCallingModel creates an ErrCallingModel.
func NewErrCallingModel(model string, err error) error {
	return &ErrCallingModel{Model: model, Err: err}
}

func (e *ErrCallingModel) Error() string {
	return fmt.Sprintf("the agent's call to %s failed: %v", e.Model, e.Err)
}

func (e *ErrCallingModel) Unwrap() error     { return e.Err }
func (e *ErrCallingModel) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrCallingModel) ErrorCode() string { return "agent_model_call_failed" }

// ErrTooManyAgentSteps means the agent kept calling tools past its step limit in one turn.
type ErrTooManyAgentSteps struct {
	MaxSteps int
}

// NewErrTooManyAgentSteps creates an ErrTooManyAgentSteps.
func NewErrTooManyAgentSteps(maxSteps int) error {
	return &ErrTooManyAgentSteps{MaxSteps: maxSteps}
}

func (e *ErrTooManyAgentSteps) Error() string {
	return fmt.Sprintf("the agent stopped after %d steps in one turn; type \"continue\" to let it go on", e.MaxSteps)
}

func (e *ErrTooManyAgentSteps) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrTooManyAgentSteps) ErrorCode() string { return "agent_too_many_steps" }

// ErrAgentTurnCancelled means the user interrupted the agent (Esc or Ctrl-C).
type ErrAgentTurnCancelled struct{}

// NewErrAgentTurnCancelled creates an ErrAgentTurnCancelled.
func NewErrAgentTurnCancelled() error {
	return &ErrAgentTurnCancelled{}
}

func (e *ErrAgentTurnCancelled) Error() string     { return "interrupted by the user" }
func (e *ErrAgentTurnCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrAgentTurnCancelled) ErrorCode() string { return "agent_turn_cancelled" }

// ErrUnknownAgentTool means the model asked for a tool the agent does not have.
type ErrUnknownAgentTool struct {
	ToolName string
}

// NewErrUnknownAgentTool creates an ErrUnknownAgentTool.
func NewErrUnknownAgentTool(toolName string) error {
	return &ErrUnknownAgentTool{ToolName: toolName}
}

func (e *ErrUnknownAgentTool) Error() string {
	return fmt.Sprintf("there is no tool named %q", e.ToolName)
}

func (e *ErrUnknownAgentTool) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrUnknownAgentTool) ErrorCode() string { return "agent_unknown_tool" }

// ErrInvalidToolArguments means the model sent tool arguments that are not the JSON the tool expects.
type ErrInvalidToolArguments struct {
	ToolName string
	Err      error
}

// NewErrInvalidToolArguments creates an ErrInvalidToolArguments.
func NewErrInvalidToolArguments(toolName string, err error) error {
	return &ErrInvalidToolArguments{ToolName: toolName, Err: err}
}

func (e *ErrInvalidToolArguments) Error() string {
	return fmt.Sprintf("the arguments of %s are not valid: %v", e.ToolName, e.Err)
}

func (e *ErrInvalidToolArguments) Unwrap() error     { return e.Err }
func (e *ErrInvalidToolArguments) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrInvalidToolArguments) ErrorCode() string { return "agent_invalid_tool_arguments" }

// ErrProjectFileRefused means the agent asked to read a file it may not read: outside the project, a secret
// file, or too large.
type ErrProjectFileRefused struct {
	Path   string
	Reason string
}

// NewErrProjectFileRefused creates an ErrProjectFileRefused.
func NewErrProjectFileRefused(path string, reason string) error {
	return &ErrProjectFileRefused{Path: path, Reason: reason}
}

func (e *ErrProjectFileRefused) Error() string {
	return fmt.Sprintf("cannot read %s: %s", e.Path, e.Reason)
}

func (e *ErrProjectFileRefused) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrProjectFileRefused) ErrorCode() string { return "agent_file_refused" }

// ErrInvalidSearchPattern means grep_project or list_project_files got a regular expression or a file-name glob
// that cannot be used.
type ErrInvalidSearchPattern struct {
	Pattern string
	Err     error
}

// NewErrInvalidSearchPattern creates an ErrInvalidSearchPattern.
func NewErrInvalidSearchPattern(pattern string, err error) error {
	return &ErrInvalidSearchPattern{Pattern: pattern, Err: err}
}

func (e *ErrInvalidSearchPattern) Error() string {
	return fmt.Sprintf("the search pattern %q is not valid: %v", e.Pattern, e.Err)
}

func (e *ErrInvalidSearchPattern) Unwrap() error     { return e.Err }
func (e *ErrInvalidSearchPattern) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrInvalidSearchPattern) ErrorCode() string { return "agent_invalid_search_pattern" }

// ErrResearchStepFailed means one step of run_research failed; it says what is already done and what to do.
type ErrResearchStepFailed struct {
	FacetsDone  bool
	ClaimsSaved int
	FailedStep  string // "research facets", "quote check" or "gap analysis"
	Advice      string
	Err         error
}

// NewErrResearchStepFailed creates an ErrResearchStepFailed.
func NewErrResearchStepFailed(facetsDone bool, claimsSaved int, failedStep string, advice string, err error) error {
	return &ErrResearchStepFailed{FacetsDone: facetsDone, ClaimsSaved: claimsSaved, FailedStep: failedStep, Advice: advice, Err: err}
}

func (e *ErrResearchStepFailed) Error() string {
	if !e.FacetsDone {
		return fmt.Sprintf("the research facets failed: %v. %s", e.Err, e.Advice)
	}
	return fmt.Sprintf("research facets are done and %d claims are saved; the %s failed: %v. %s", e.ClaimsSaved, e.FailedStep, e.Err, e.Advice)
}

func (e *ErrResearchStepFailed) Unwrap() error     { return e.Err }
func (e *ErrResearchStepFailed) ExitCode() int     { return sharederrors.ExitCodeFor(e.Err) }
func (e *ErrResearchStepFailed) ErrorCode() string { return "research_step_failed" }

// ErrIntentReopenUnfinished means start_project reopened the signed contract, then the intake failed (cancelled, a
// model call failed …). The contract is no longer signed; SignedCopy is where its signed version is kept.
type ErrIntentReopenUnfinished struct {
	SignedCopy string
	Err        error
}

// NewErrIntentReopenUnfinished creates an ErrIntentReopenUnfinished around the intake's failure.
func NewErrIntentReopenUnfinished(signedCopy string, err error) error {
	return &ErrIntentReopenUnfinished{SignedCopy: signedCopy, Err: err}
}

func (e *ErrIntentReopenUnfinished) Error() string {
	return fmt.Sprintf("%v. The signed intent contract was reopened for this change and is no longer signed (the signed version "+
		"is kept at %s); call start_project again to finish the changes, then sign_intent", e.Err, e.SignedCopy)
}

func (e *ErrIntentReopenUnfinished) Unwrap() error     { return e.Err }
func (e *ErrIntentReopenUnfinished) ExitCode() int     { return sharederrors.ExitCodeFor(e.Err) }
func (e *ErrIntentReopenUnfinished) ErrorCode() string { return "intent_reopen_unfinished" }
