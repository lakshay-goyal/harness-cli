package agenterrors

import (
	"fmt"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
)

// What the person can do after a turn that failed. The same error is shown in the chat and by forge -p, where a run goes on
// with the chat only with --continue and no slash command exists, so each text names both ways.
const (
	GoOnAdvice             = "type \"continue\" in the chat, or run forge -p again with --continue"
	WhereToPickModelAdvice = "(/model in the chat, --model with forge -p)"
)

// The codes of the errors that refuse a tool call for its arguments, before the tool did anything.
const (
	ErrorCodeInvalidToolArguments = "agent_invalid_tool_arguments"
	ErrorCodeUnknownToolArgument  = "agent_unknown_tool_argument"
)

// ErrCallingModel wraps a failed call to the agent's model on OpenRouter.
type ErrCallingModel struct {
	Model  string
	Advice string // what the person can do next; "" when Forge has no advice
	Err    error
}

// NewErrCallingModel creates an ErrCallingModel.
func NewErrCallingModel(model string, advice string, err error) error {
	return &ErrCallingModel{Model: model, Advice: advice, Err: err}
}

func (e *ErrCallingModel) Error() string {
	message := fmt.Sprintf("the agent's call to %s failed: %v", e.Model, e.Err)
	if e.Advice == "" {
		return message
	}
	return strings.TrimRight(message, ". ") + ". " + e.Advice
}

func (e *ErrCallingModel) Unwrap() error     { return e.Err }
func (e *ErrCallingModel) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrCallingModel) ErrorCode() string { return "agent_model_call_failed" }

// ErrAgentAnswerIncomplete means the model's answer was cut or empty twice in one turn.
type ErrAgentAnswerIncomplete struct {
	WasCut bool // true when the answer hit the model's output limit, false when it was empty
}

// NewErrAgentAnswerIncomplete creates an ErrAgentAnswerIncomplete.
func NewErrAgentAnswerIncomplete(wasCut bool) error {
	return &ErrAgentAnswerIncomplete{WasCut: wasCut}
}

func (e *ErrAgentAnswerIncomplete) Error() string {
	problem := "the model gave no answer twice"
	if e.WasCut {
		problem = "the model's answer hit its output limit twice, so it is not complete"
	}
	return problem + "; " + GoOnAdvice + ", or pick another model " + WhereToPickModelAdvice
}

func (e *ErrAgentAnswerIncomplete) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrAgentAnswerIncomplete) ErrorCode() string { return "agent_answer_incomplete" }

// ErrAgentAnswerStopped means the provider ended the model's answer before it was done, for example with a content
// filter.
type ErrAgentAnswerStopped struct {
	Reason string // the finish reason the provider named
}

// NewErrAgentAnswerStopped creates an ErrAgentAnswerStopped.
func NewErrAgentAnswerStopped(reason string) error {
	return &ErrAgentAnswerStopped{Reason: reason}
}

func (e *ErrAgentAnswerStopped) Error() string {
	return fmt.Sprintf("the provider stopped the model's answer before it was done (reason: %s); %s, ask in other words, or pick another model %s",
		e.Reason, GoOnAdvice, WhereToPickModelAdvice)
}

func (e *ErrAgentAnswerStopped) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrAgentAnswerStopped) ErrorCode() string { return "agent_answer_stopped" }

// ErrTooManyAgentSteps means the agent kept calling tools past its step limit in one turn.
type ErrTooManyAgentSteps struct {
	MaxSteps int
}

// NewErrTooManyAgentSteps creates an ErrTooManyAgentSteps.
func NewErrTooManyAgentSteps(maxSteps int) error {
	return &ErrTooManyAgentSteps{MaxSteps: maxSteps}
}

func (e *ErrTooManyAgentSteps) Error() string {
	return fmt.Sprintf("the agent stopped after %d steps in one turn; %s", e.MaxSteps, GoOnAdvice)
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
func (e *ErrInvalidToolArguments) ErrorCode() string { return ErrorCodeInvalidToolArguments }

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
	nextStep := "call start_project again to finish the changes, then sign_intent"
	if sharederrors.IsMissingAnswer(e.Err) {
		nextStep = "a person must answer the open question first, then start_project can finish the changes"
	}
	return fmt.Sprintf("%v. The signed intent contract was reopened for this change and is no longer signed (the signed version "+
		"is kept at %s); %s", e.Err, e.SignedCopy, nextStep)
}

func (e *ErrIntentReopenUnfinished) Unwrap() error     { return e.Err }
func (e *ErrIntentReopenUnfinished) ExitCode() int     { return sharederrors.ExitCodeFor(e.Err) }
func (e *ErrIntentReopenUnfinished) ErrorCode() string { return "intent_reopen_unfinished" }
