package builderrors

import (
	"fmt"

	"harness_cli/internal/apperrors/sharederrors"
)

// ErrBuildMisconfigured means a build setting (the project folder, the random source) cannot be used.
type ErrBuildMisconfigured struct {
	Setting string
	Reason  string
}

// NewErrBuildMisconfigured creates an ErrBuildMisconfigured.
func NewErrBuildMisconfigured(setting string, reason string) error {
	return &ErrBuildMisconfigured{Setting: setting, Reason: reason}
}

func (e *ErrBuildMisconfigured) Error() string {
	return fmt.Sprintf("cannot build: %s %s", e.Setting, e.Reason)
}

func (e *ErrBuildMisconfigured) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrBuildMisconfigured) ErrorCode() string { return "build_misconfigured" }

// ErrBuildWriteNotAllowed means the build would write a path the builder profile's write allowlist does not match.
type ErrBuildWriteNotAllowed struct {
	Path string
}

// NewErrBuildWriteNotAllowed creates an ErrBuildWriteNotAllowed.
func NewErrBuildWriteNotAllowed(path string) error {
	return &ErrBuildWriteNotAllowed{Path: path}
}

func (e *ErrBuildWriteNotAllowed) Error() string {
	return fmt.Sprintf("the builder may not write %s (check the builder profile's write_allowlist)", e.Path)
}

func (e *ErrBuildWriteNotAllowed) ExitCode() int     { return sharederrors.ExitCodeInvalidInput }
func (e *ErrBuildWriteNotAllowed) ErrorCode() string { return "build_write_not_allowed" }

// ErrPreparingBuild means something a builder run needs (its run id) could not be made.
type ErrPreparingBuild struct {
	Err error
}

// NewErrPreparingBuild creates an ErrPreparingBuild.
func NewErrPreparingBuild(err error) error {
	return &ErrPreparingBuild{Err: err}
}

func (e *ErrPreparingBuild) Error() string {
	return fmt.Sprintf("could not prepare the build: %v", e.Err)
}

func (e *ErrPreparingBuild) Unwrap() error     { return e.Err }
func (e *ErrPreparingBuild) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrPreparingBuild) ErrorCode() string { return "build_prepare_failed" }

// ErrSavingNodeBody means a node's body.ts or prompt file could not be written.
type ErrSavingNodeBody struct {
	Path string
	Err  error
}

// NewErrSavingNodeBody creates an ErrSavingNodeBody.
func NewErrSavingNodeBody(path string, err error) error {
	return &ErrSavingNodeBody{Path: path, Err: err}
}

func (e *ErrSavingNodeBody) Error() string {
	return fmt.Sprintf("could not write %s: %v", e.Path, e.Err)
}

func (e *ErrSavingNodeBody) Unwrap() error     { return e.Err }
func (e *ErrSavingNodeBody) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrSavingNodeBody) ErrorCode() string { return "node_body_save_failed" }

// ErrLoadingNodeBody means an existing body.ts or prompt file could not be read.
type ErrLoadingNodeBody struct {
	Path string
	Err  error
}

// NewErrLoadingNodeBody creates an ErrLoadingNodeBody.
func NewErrLoadingNodeBody(path string, err error) error {
	return &ErrLoadingNodeBody{Path: path, Err: err}
}

func (e *ErrLoadingNodeBody) Error() string {
	return fmt.Sprintf("could not read %s: %v", e.Path, e.Err)
}

func (e *ErrLoadingNodeBody) Unwrap() error     { return e.Err }
func (e *ErrLoadingNodeBody) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrLoadingNodeBody) ErrorCode() string { return "node_body_load_failed" }

// ErrBuilderOutputInvalid means the builder broke an answer rule twice in a row for one node.
type ErrBuilderOutputInvalid struct {
	NodeID string
	Reason string
}

// NewErrBuilderOutputInvalid creates an ErrBuilderOutputInvalid.
func NewErrBuilderOutputInvalid(nodeID string, reason string) error {
	return &ErrBuilderOutputInvalid{NodeID: nodeID, Reason: reason}
}

func (e *ErrBuilderOutputInvalid) Error() string {
	return fmt.Sprintf("the builder's answer for node %q is invalid twice: %s", e.NodeID, e.Reason)
}

func (e *ErrBuilderOutputInvalid) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrBuilderOutputInvalid) ErrorCode() string { return "builder_output_invalid" }

// ErrBuilderFailed means a builder run failed for a node (an error stop or an untyped core error).
type ErrBuilderFailed struct {
	NodeID string
	Err    error
}

// NewErrBuilderFailed creates an ErrBuilderFailed.
func NewErrBuilderFailed(nodeID string, err error) error {
	return &ErrBuilderFailed{NodeID: nodeID, Err: err}
}

func (e *ErrBuilderFailed) Error() string {
	return fmt.Sprintf("the builder failed on node %q: %v", e.NodeID, e.Err)
}

func (e *ErrBuilderFailed) Unwrap() error     { return e.Err }
func (e *ErrBuilderFailed) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrBuilderFailed) ErrorCode() string { return "builder_failed" }

// ErrBuilderTurnLimit means a builder run used all its turns before it answered.
type ErrBuilderTurnLimit struct {
	NodeID string
}

// NewErrBuilderTurnLimit creates an ErrBuilderTurnLimit.
func NewErrBuilderTurnLimit(nodeID string) error {
	return &ErrBuilderTurnLimit{NodeID: nodeID}
}

func (e *ErrBuilderTurnLimit) Error() string {
	return fmt.Sprintf("the builder used all its turns on node %q", e.NodeID)
}

func (e *ErrBuilderTurnLimit) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrBuilderTurnLimit) ErrorCode() string { return "builder_turn_limit" }

// ErrBuilderBudgetExhausted means a builder run spent its token budget before it answered.
type ErrBuilderBudgetExhausted struct {
	NodeID string
}

// NewErrBuilderBudgetExhausted creates an ErrBuilderBudgetExhausted.
func NewErrBuilderBudgetExhausted(nodeID string) error {
	return &ErrBuilderBudgetExhausted{NodeID: nodeID}
}

func (e *ErrBuilderBudgetExhausted) Error() string {
	return fmt.Sprintf("the builder's token budget ran out on node %q", e.NodeID)
}

func (e *ErrBuilderBudgetExhausted) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrBuilderBudgetExhausted) ErrorCode() string { return "builder_budget_exhausted" }

// ErrBuildCancelled means the user stopped the build, or a builder run was aborted.
type ErrBuildCancelled struct {
	Err error
}

// NewErrBuildCancelled creates an ErrBuildCancelled.
func NewErrBuildCancelled(err error) error {
	return &ErrBuildCancelled{Err: err}
}

func (e *ErrBuildCancelled) Error() string {
	return fmt.Sprintf("build cancelled: %v", e.Err)
}

func (e *ErrBuildCancelled) Unwrap() error     { return e.Err }
func (e *ErrBuildCancelled) ExitCode() int     { return sharederrors.ExitCodeCancelled }
func (e *ErrBuildCancelled) ErrorCode() string { return "build_cancelled" }

// ErrExampleRun means one check example step could not run through the product runtime.
type ErrExampleRun struct {
	NodeID string
	Reason string
	Err    error
}

// NewErrExampleRun creates an ErrExampleRun.
func NewErrExampleRun(nodeID string, reason string, err error) error {
	return &ErrExampleRun{NodeID: nodeID, Reason: reason, Err: err}
}

func (e *ErrExampleRun) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("could not derive a check example on node %q: %s: %v", e.NodeID, e.Reason, e.Err)
	}
	return fmt.Sprintf("could not derive a check example on node %q: %s", e.NodeID, e.Reason)
}

func (e *ErrExampleRun) Unwrap() error     { return e.Err }
func (e *ErrExampleRun) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrExampleRun) ErrorCode() string { return "check_example_run_failed" }

// ErrBuildForgeBug means the same failure happens with the stub step, so the template or harness is wrong.
type ErrBuildForgeBug struct {
	NodeID   string
	Evidence string
}

// NewErrBuildForgeBug creates an ErrBuildForgeBug.
func NewErrBuildForgeBug(nodeID string, evidence string) error {
	return &ErrBuildForgeBug{NodeID: nodeID, Evidence: evidence}
}

func (e *ErrBuildForgeBug) Error() string {
	return fmt.Sprintf("the build stopped at node %q: this is a Forge bug (template): %s", e.NodeID, e.Evidence)
}

func (e *ErrBuildForgeBug) ExitCode() int     { return sharederrors.ExitCodeInternalError }
func (e *ErrBuildForgeBug) ErrorCode() string { return "build_forge_bug" }

// ErrBuildNodeFailed means a node's L1 tests failed, so the build stopped at that node.
type ErrBuildNodeFailed struct {
	NodeID    string
	Assertion string
	Message   string
	Diagnosis *FailureDiagnosis
}

// FailureDiagnosis is the diagnosis fields kept on a node failure error.
type FailureDiagnosis struct {
	Cause    string
	NodeID   string
	Evidence string
	Fix      string
}

// NewErrBuildNodeFailed creates an ErrBuildNodeFailed.
func NewErrBuildNodeFailed(nodeID string, assertion string, message string) error {
	return &ErrBuildNodeFailed{NodeID: nodeID, Assertion: assertion, Message: message}
}

func (e *ErrBuildNodeFailed) Error() string {
	base := fmt.Sprintf("node %q failed its L1 tests: %s: %s", e.NodeID, e.Assertion, e.Message)
	if e.Diagnosis != nil {
		base += fmt.Sprintf(" (node %s; cause %s; evidence %s; fix %s)", e.Diagnosis.NodeID, e.Diagnosis.Cause, e.Diagnosis.Evidence, e.Diagnosis.Fix)
	}
	return base
}

func (e *ErrBuildNodeFailed) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrBuildNodeFailed) ErrorCode() string { return "build_node_failed" }

// ErrBuildInconclusive means a node's L1 result was unknown or skipped, so nothing proves the node works.
type ErrBuildInconclusive struct {
	NodeID string
	Reason string
}

// NewErrBuildInconclusive creates an ErrBuildInconclusive.
func NewErrBuildInconclusive(nodeID string, reason string) error {
	return &ErrBuildInconclusive{NodeID: nodeID, Reason: reason}
}

func (e *ErrBuildInconclusive) Error() string {
	return fmt.Sprintf("node %q has no usable L1 result: %s", e.NodeID, e.Reason)
}

func (e *ErrBuildInconclusive) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrBuildInconclusive) ErrorCode() string { return "build_inconclusive" }

// ErrBuildInfrastructure means a node's L1 tests could not run (error_infra); a retry may work.
type ErrBuildInfrastructure struct {
	NodeID string
	Reason string
}

// NewErrBuildInfrastructure creates an ErrBuildInfrastructure.
func NewErrBuildInfrastructure(nodeID string, reason string) error {
	return &ErrBuildInfrastructure{NodeID: nodeID, Reason: reason}
}

func (e *ErrBuildInfrastructure) Error() string {
	return fmt.Sprintf("node %q could not be tested: %s (retry)", e.NodeID, e.Reason)
}

func (e *ErrBuildInfrastructure) ExitCode() int     { return sharederrors.ExitCodeDependencyUnavailable }
func (e *ErrBuildInfrastructure) ErrorCode() string { return "build_infra_error" }

// ErrBuildPreflightFailed means the whole-workflow sample run before or after the builder failed.
type ErrBuildPreflightFailed struct {
	Stage  string
	Detail string
	Step   FailedWorkflowStep
}

// FailedWorkflowStep is the step a whole-workflow sample run stopped at. It is empty when the run names none.
type FailedWorkflowStep struct {
	NodeID       string // the step that failed; "" when unknown
	ErrorCode    string // the short code of the step's error; "" when it has none
	InputJSON    string // the input the step got from the sample data; "" when it cannot be worked out
	TimedOut     bool   // the workflow never ended after this step was added
	DoesNotLoad  bool   // the step's body stopped the program before the workflow started
	NeedsInstall bool   // a package or a Forge runtime file is missing, so new code would not help
}

// NewErrBuildPreflightFailed creates an ErrBuildPreflightFailed.
func NewErrBuildPreflightFailed(stage string, detail string, step FailedWorkflowStep) error {
	return &ErrBuildPreflightFailed{Stage: stage, Detail: detail, Step: step}
}

func (e *ErrBuildPreflightFailed) Error() string {
	return "the whole-workflow sample run (" + e.Stage + ") failed: " + e.Detail + "; fix the design and build again"
}

func (e *ErrBuildPreflightFailed) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrBuildPreflightFailed) ErrorCode() string { return "build_preflight_failed" }

// ErrBuildWorkflowStepFailed means the whole workflow still stops at a step the builder wrote, after its repairs.
type ErrBuildWorkflowStepFailed struct {
	NodeID  string
	Repairs int
	Detail  string
}

// NewErrBuildWorkflowStepFailed creates an ErrBuildWorkflowStepFailed.
func NewErrBuildWorkflowStepFailed(nodeID string, repairs int, detail string) error {
	return &ErrBuildWorkflowStepFailed{NodeID: nodeID, Repairs: repairs, Detail: detail}
}

func (e *ErrBuildWorkflowStepFailed) Error() string {
	return fmt.Sprintf("the whole workflow stops at step %q with sample data, also after %d repairs of its code: %s; "+
		"Forge invented this sample data, so the data may be the cause and not the code; "+
		"check what the step really gets, then build again: the next build writes the step again", e.NodeID, e.Repairs, e.Detail)
}

func (e *ErrBuildWorkflowStepFailed) ExitCode() int     { return sharederrors.ExitCodeCheckFailed }
func (e *ErrBuildWorkflowStepFailed) ErrorCode() string { return "build_workflow_step_failed" }

// ErrBuildDesignChanged means the person said yes to a design change during the build, so the running build is out of
// date. BuildService.Build catches it and starts the build again; a user never sees it.
type ErrBuildDesignChanged struct {
	NodeID string
}

// NewErrBuildDesignChanged creates an ErrBuildDesignChanged naming the changed step.
func NewErrBuildDesignChanged(nodeID string) error {
	return &ErrBuildDesignChanged{NodeID: nodeID}
}

func (e *ErrBuildDesignChanged) Error() string {
	return fmt.Sprintf("the design of step %q changed during the build; build again", e.NodeID)
}

func (e *ErrBuildDesignChanged) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrBuildDesignChanged) ErrorCode() string { return "build_design_changed" }

// ErrBuilderUnknown means the builder gave a legal unknown reason instead of a body, even after one retry.
// Nothing was written for the node.
type ErrBuilderUnknown struct {
	NodeID string
	Reason string
}

// NewErrBuilderUnknown creates an ErrBuilderUnknown naming the node and the builder's reason.
func NewErrBuilderUnknown(nodeID string, reason string) error {
	return &ErrBuilderUnknown{NodeID: nodeID, Reason: reason}
}

func (e *ErrBuilderUnknown) Error() string {
	return fmt.Sprintf("the builder could not build node %q: unknown: %s", e.NodeID, e.Reason)
}

func (e *ErrBuilderUnknown) ExitCode() int     { return sharederrors.ExitCodeBlocked }
func (e *ErrBuilderUnknown) ErrorCode() string { return "builder_unknown" }
