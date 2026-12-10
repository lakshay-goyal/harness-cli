package sharederrors

import "fmt"

// ErrPhaseOutOfOrder means a phase was started before the phase in front of it passed.
type ErrPhaseOutOfOrder struct {
	Phase               string
	RequiredPhase       string
	RequiredPhaseStatus string
}

// NewErrPhaseOutOfOrder creates an ErrPhaseOutOfOrder.
func NewErrPhaseOutOfOrder(phase, requiredPhase, requiredPhaseStatus string) error {
	return &ErrPhaseOutOfOrder{Phase: phase, RequiredPhase: requiredPhase, RequiredPhaseStatus: requiredPhaseStatus}
}

func (e *ErrPhaseOutOfOrder) Error() string {
	return fmt.Sprintf("cannot start phase %q: phase %q must pass first (it is %s)", e.Phase, e.RequiredPhase, e.RequiredPhaseStatus)
}

func (e *ErrPhaseOutOfOrder) ExitCode() int     { return ExitCodeGateNotPassed }
func (e *ErrPhaseOutOfOrder) ErrorCode() string { return "phase_out_of_order" }

// ErrGateNotApproved means a phase was completed without an approval of its gate for the current run.
type ErrGateNotApproved struct {
	Gate           string
	Phase          string
	LatestDecision string
}

// NewErrGateNotApproved creates an ErrGateNotApproved.
func NewErrGateNotApproved(gate, phase, latestDecision string) error {
	return &ErrGateNotApproved{Gate: gate, Phase: phase, LatestDecision: latestDecision}
}

func (e *ErrGateNotApproved) Error() string {
	return fmt.Sprintf("cannot complete phase %q: gate %q is not approved (latest decision: %s)", e.Phase, e.Gate, e.LatestDecision)
}

func (e *ErrGateNotApproved) ExitCode() int     { return ExitCodeGateNotPassed }
func (e *ErrGateNotApproved) ErrorCode() string { return "gate_not_approved" }

// ErrPhaseNotRunning means a step needed a running phase, but the phase has another status.
type ErrPhaseNotRunning struct {
	Phase  string
	Status string
}

// NewErrPhaseNotRunning creates an ErrPhaseNotRunning.
func NewErrPhaseNotRunning(phase, status string) error {
	return &ErrPhaseNotRunning{Phase: phase, Status: status}
}

func (e *ErrPhaseNotRunning) Error() string {
	return fmt.Sprintf("phase %q is not running (it is %s)", e.Phase, e.Status)
}

func (e *ErrPhaseNotRunning) ExitCode() int     { return ExitCodeGateNotPassed }
func (e *ErrPhaseNotRunning) ErrorCode() string { return "phase_not_running" }

// ErrUnsupportedProjectStateVersion means state.json was written by a newer forge.
type ErrUnsupportedProjectStateVersion struct {
	FoundVersion     int
	SupportedVersion int
}

// NewErrUnsupportedProjectStateVersion creates an ErrUnsupportedProjectStateVersion.
func NewErrUnsupportedProjectStateVersion(foundVersion, supportedVersion int) error {
	return &ErrUnsupportedProjectStateVersion{FoundVersion: foundVersion, SupportedVersion: supportedVersion}
}

func (e *ErrUnsupportedProjectStateVersion) Error() string {
	return fmt.Sprintf("state.json has schema_version %d, but this forge reads versions up to %d; install a newer forge", e.FoundVersion, e.SupportedVersion)
}

func (e *ErrUnsupportedProjectStateVersion) ExitCode() int { return ExitCodeInternalError }
func (e *ErrUnsupportedProjectStateVersion) ErrorCode() string {
	return "project_state_version_unsupported"
}

// ErrProjectStateCorrupt means state.json is not a valid state of any version forge knows.
type ErrProjectStateCorrupt struct {
	Reason string
}

// NewErrProjectStateCorrupt creates an ErrProjectStateCorrupt.
func NewErrProjectStateCorrupt(reason string) error {
	return &ErrProjectStateCorrupt{Reason: reason}
}

func (e *ErrProjectStateCorrupt) Error() string {
	return fmt.Sprintf("state.json is corrupt: %s", e.Reason)
}

func (e *ErrProjectStateCorrupt) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrProjectStateCorrupt) ErrorCode() string { return "project_state_corrupt" }

// ErrAuditCorrupt means one line of audit.jsonl is not a valid audit entry.
type ErrAuditCorrupt struct {
	LineNumber int
	Err        error
}

// NewErrAuditCorrupt creates an ErrAuditCorrupt.
func NewErrAuditCorrupt(lineNumber int, err error) error {
	return &ErrAuditCorrupt{LineNumber: lineNumber, Err: err}
}

func (e *ErrAuditCorrupt) Error() string {
	return fmt.Sprintf("audit.jsonl line %d is not a valid audit entry: %v", e.LineNumber, e.Err)
}

func (e *ErrAuditCorrupt) Unwrap() error     { return e.Err }
func (e *ErrAuditCorrupt) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrAuditCorrupt) ErrorCode() string { return "audit_corrupt" }

// ErrAuditEntryInvalid means one audit line is valid JSON but not a valid audit entry,
// for example its kind is missing. It is the cause inside ErrAuditCorrupt.
type ErrAuditEntryInvalid struct {
	Reason string
}

// NewErrAuditEntryInvalid creates an ErrAuditEntryInvalid.
func NewErrAuditEntryInvalid(reason string) error {
	return &ErrAuditEntryInvalid{Reason: reason}
}

func (e *ErrAuditEntryInvalid) Error() string {
	return e.Reason
}

func (e *ErrAuditEntryInvalid) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrAuditEntryInvalid) ErrorCode() string { return "audit_entry_invalid" }

// ErrSavingAudit wraps a lower-level failure while appending to the audit log.
type ErrSavingAudit struct {
	Err error
}

// NewErrSavingAudit creates an ErrSavingAudit.
func NewErrSavingAudit(err error) error {
	return &ErrSavingAudit{Err: err}
}

func (e *ErrSavingAudit) Error() string {
	return fmt.Sprintf("could not append to the audit log: %v", e.Err)
}

func (e *ErrSavingAudit) Unwrap() error     { return e.Err }
func (e *ErrSavingAudit) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrSavingAudit) ErrorCode() string { return "audit_save_failed" }

// ErrLoadingAudit wraps a lower-level failure while reading the audit log.
type ErrLoadingAudit struct {
	Err error
}

// NewErrLoadingAudit creates an ErrLoadingAudit.
func NewErrLoadingAudit(err error) error {
	return &ErrLoadingAudit{Err: err}
}

func (e *ErrLoadingAudit) Error() string {
	return fmt.Sprintf("could not read the audit log: %v", e.Err)
}

func (e *ErrLoadingAudit) Unwrap() error     { return e.Err }
func (e *ErrLoadingAudit) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrLoadingAudit) ErrorCode() string { return "audit_load_failed" }
