package sharederrors

import (
	"fmt"
	"strings"
)

// ErrRequestRefused means the use policy refuses to build a workflow for the goal (PRD §14).
// It carries the permitted alternatives so the user knows what Forge can do instead.
type ErrRequestRefused struct {
	Category     string
	RuleIDs      []string
	Reasons      []string
	Alternatives []string
}

// NewErrRequestRefused creates an ErrRequestRefused.
func NewErrRequestRefused(category string, ruleIDs, reasons, alternatives []string) error {
	return &ErrRequestRefused{Category: category, RuleIDs: ruleIDs, Reasons: reasons, Alternatives: alternatives}
}

func (e *ErrRequestRefused) Error() string {
	return fmt.Sprintf("the request was refused by the use policy (%s): %s. Permitted alternatives: %s",
		e.Category, strings.Join(e.Reasons, "; "), strings.Join(e.Alternatives, " | "))
}

func (e *ErrRequestRefused) ExitCode() int     { return ExitCodePolicyRefused }
func (e *ErrRequestRefused) ErrorCode() string { return "request_refused" }

// ErrPolicyClassifierFailed means the use-policy classifier could not give a usable answer.
// Forge fails closed: nothing is built when the check cannot run.
type ErrPolicyClassifierFailed struct {
	Reason string
	Err    error
}

// NewErrPolicyClassifierFailed creates an ErrPolicyClassifierFailed. err may be nil.
func NewErrPolicyClassifierFailed(reason string, err error) error {
	return &ErrPolicyClassifierFailed{Reason: reason, Err: err}
}

func (e *ErrPolicyClassifierFailed) Error() string {
	message := fmt.Sprintf("the use-policy check could not run (%s), so nothing will be built", e.Reason)
	if e.Err == nil {
		return message
	}
	return fmt.Sprintf("%s: %v", message, e.Err)
}

func (e *ErrPolicyClassifierFailed) Unwrap() error     { return e.Err }
func (e *ErrPolicyClassifierFailed) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrPolicyClassifierFailed) ErrorCode() string { return "policy_classifier_failed" }

// ErrPolicyCheckCancelled means the caller cancelled the use-policy check before it finished.
type ErrPolicyCheckCancelled struct {
	Err error
}

// NewErrPolicyCheckCancelled creates an ErrPolicyCheckCancelled.
func NewErrPolicyCheckCancelled(err error) error {
	return &ErrPolicyCheckCancelled{Err: err}
}

func (e *ErrPolicyCheckCancelled) Error() string {
	return "the use-policy check was cancelled, so nothing will be built"
}

func (e *ErrPolicyCheckCancelled) Unwrap() error     { return e.Err }
func (e *ErrPolicyCheckCancelled) ExitCode() int     { return ExitCodeCancelled }
func (e *ErrPolicyCheckCancelled) ErrorCode() string { return "policy_check_cancelled" }

// ErrPolicyRulesInvalid means the embedded use-policy rule file cannot be used. Problem names the first problem.
type ErrPolicyRulesInvalid struct {
	Problem string
	Err     error
}

// NewErrPolicyRulesInvalid creates an ErrPolicyRulesInvalid. err may be nil.
func NewErrPolicyRulesInvalid(problem string, err error) error {
	return &ErrPolicyRulesInvalid{Problem: problem, Err: err}
}

func (e *ErrPolicyRulesInvalid) Error() string {
	return fmt.Sprintf("the embedded use-policy rules are invalid: %s", e.Problem)
}

func (e *ErrPolicyRulesInvalid) Unwrap() error     { return e.Err }
func (e *ErrPolicyRulesInvalid) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrPolicyRulesInvalid) ErrorCode() string { return "policy_rules_invalid" }

// ErrRegulatedAutonomyTooHigh means an intent in a regulated domain asks for more autonomy than L1.
type ErrRegulatedAutonomyTooHigh struct {
	Domain   string
	Autonomy string
}

// NewErrRegulatedAutonomyTooHigh creates an ErrRegulatedAutonomyTooHigh.
func NewErrRegulatedAutonomyTooHigh(domain, autonomy string) error {
	return &ErrRegulatedAutonomyTooHigh{Domain: domain, Autonomy: autonomy}
}

func (e *ErrRegulatedAutonomyTooHigh) Error() string {
	return fmt.Sprintf("autonomy %q is not allowed for the regulated domain %s; the use policy allows at most L1 (approve every external effect)",
		e.Autonomy, e.Domain)
}

func (e *ErrRegulatedAutonomyTooHigh) ExitCode() int     { return ExitCodePolicyRefused }
func (e *ErrRegulatedAutonomyTooHigh) ErrorCode() string { return "regulated_autonomy_too_high" }
