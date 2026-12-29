package sharederrors

import "fmt"

// Kinds of scripted adapter named by ErrScriptedCallUnmatched.
const (
	ScriptedKindCore  = "core"
	ScriptedKindJudge = "judge"
)

// unknownCauseText is printed when a wrapping error was built without a cause.
const unknownCauseText = "unknown cause"

// DescribeCause returns the cause's message, or "unknown cause" when there is none.
func DescribeCause(err error) string {
	if err == nil {
		return unknownCauseText
	}
	return err.Error()
}

// ErrCoreScriptInvalid means the scripted core's script file (FORGE_CORE_SCRIPT) cannot be used.
type ErrCoreScriptInvalid struct {
	Path   string
	Reason string
}

// NewErrCoreScriptInvalid creates an ErrCoreScriptInvalid.
func NewErrCoreScriptInvalid(path string, reason string) error {
	return &ErrCoreScriptInvalid{Path: path, Reason: reason}
}

func (e *ErrCoreScriptInvalid) Error() string {
	return fmt.Sprintf("core script %s is invalid: %s", e.Path, e.Reason)
}

func (e *ErrCoreScriptInvalid) ExitCode() int     { return ExitCodeInvalidInput }
func (e *ErrCoreScriptInvalid) ErrorCode() string { return "core_script_invalid" }

// ErrScriptedCallUnmatched means a scripted core or judge has no entry for the call it was given.
type ErrScriptedCallUnmatched struct {
	Path          string
	Kind          string // core or judge
	ProfileName   string
	PromptExcerpt string
}

// NewErrScriptedCallUnmatched creates an ErrScriptedCallUnmatched.
func NewErrScriptedCallUnmatched(path string, kind string, profileName string, promptExcerpt string) error {
	return &ErrScriptedCallUnmatched{Path: path, Kind: kind, ProfileName: profileName, PromptExcerpt: promptExcerpt}
}

func (e *ErrScriptedCallUnmatched) Error() string {
	if e.Kind == ScriptedKindJudge {
		return fmt.Sprintf("scripted judge has no entry for rubric %q (script %s)", e.PromptExcerpt, e.Path)
	}
	return fmt.Sprintf("scripted %s has no entry for profile %q and prompt %q (script %s)", e.Kind, e.ProfileName, e.PromptExcerpt, e.Path)
}

func (e *ErrScriptedCallUnmatched) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrScriptedCallUnmatched) ErrorCode() string { return "scripted_call_unmatched" }

// ErrCoreUpstream means the agent core (or judge) reported a failure of its own.
type ErrCoreUpstream struct {
	Message string
	// AnswerFormatFailed is true when the provider works, but the model never gave its answer in the asked JSON form.
	AnswerFormatFailed bool
}

// NewErrCoreUpstream creates an ErrCoreUpstream.
func NewErrCoreUpstream(message string) error {
	return &ErrCoreUpstream{Message: message}
}

// NewErrCoreAnswerFormat creates an ErrCoreUpstream for a model that never gave its answer in the asked JSON form.
func NewErrCoreAnswerFormat(message string) error {
	return &ErrCoreUpstream{Message: message, AnswerFormatFailed: true}
}

func (e *ErrCoreUpstream) Error() string {
	return fmt.Sprintf("the agent core failed: %s", e.Message)
}

func (e *ErrCoreUpstream) ExitCode() int     { return ExitCodeDependencyUnavailable }
func (e *ErrCoreUpstream) ErrorCode() string { return "core_upstream_error" }

// ErrInvalidEvent means an event given to the event log breaks a rule; nothing was written.
type ErrInvalidEvent struct {
	Field  string
	Reason string
}

// NewErrInvalidEvent creates an ErrInvalidEvent for one field.
func NewErrInvalidEvent(field string, reason string) error {
	return &ErrInvalidEvent{Field: field, Reason: reason}
}

func (e *ErrInvalidEvent) Error() string {
	return fmt.Sprintf("invalid event: %s %s", e.Field, e.Reason)
}

func (e *ErrInvalidEvent) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrInvalidEvent) ErrorCode() string { return "invalid_event" }

// ErrEventLogCorrupt means one line of an event log cannot be read back. A half line at the very end of a log, left by
// a Forge stopped while it wrote, is never this error: it counts as never written.
type ErrEventLogCorrupt struct {
	File       string // the log inside the Forge folder, for example runs/<run-id>/events.jsonl; "" when not known
	LineNumber int
	Reason     string
	Err        error
}

// NewErrEventLogCorrupt creates an ErrEventLogCorrupt for a log file and a 1-based line number. err may be nil.
func NewErrEventLogCorrupt(file string, lineNumber int, reason string, err error) error {
	return &ErrEventLogCorrupt{File: file, LineNumber: lineNumber, Reason: reason, Err: err}
}

// eventLogCorruptAdvice says what a person can do: nothing in the chat edits the event log.
const eventLogCorruptAdvice = "nothing in the chat can repair the event log, but you may move that line out of the file " +
	"into a note of your own, then ask Forge in the chat to continue"

func (e *ErrEventLogCorrupt) Error() string {
	file := "events.jsonl"
	if e.File != "" {
		file = ".forge/" + e.File
	}
	reason := e.Reason
	if e.Err != nil {
		reason = fmt.Sprintf("%s: %v", e.Reason, e.Err)
	}
	return fmt.Sprintf("line %d of the event log %s is corrupt: %s; %s", e.LineNumber, file, reason, eventLogCorruptAdvice)
}

func (e *ErrEventLogCorrupt) Unwrap() error     { return e.Err }
func (e *ErrEventLogCorrupt) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrEventLogCorrupt) ErrorCode() string { return "event_log_corrupt" }

// ErrSavingEvent wraps a lower-level failure while appending to events.jsonl.
type ErrSavingEvent struct {
	Err error
}

// NewErrSavingEvent creates an ErrSavingEvent.
func NewErrSavingEvent(err error) error {
	return &ErrSavingEvent{Err: err}
}

func (e *ErrSavingEvent) Error() string {
	return fmt.Sprintf("could not save the event: %s", DescribeCause(e.Err))
}

func (e *ErrSavingEvent) Unwrap() error     { return e.Err }
func (e *ErrSavingEvent) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrSavingEvent) ErrorCode() string { return "event_save_failed" }

// ErrLoadingEvents wraps a failure while reading events.jsonl.
type ErrLoadingEvents struct {
	Err error
}

// NewErrLoadingEvents creates an ErrLoadingEvents.
func NewErrLoadingEvents(err error) error {
	return &ErrLoadingEvents{Err: err}
}

func (e *ErrLoadingEvents) Error() string {
	return fmt.Sprintf("could not load events: %s", DescribeCause(e.Err))
}

func (e *ErrLoadingEvents) Unwrap() error     { return e.Err }
func (e *ErrLoadingEvents) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrLoadingEvents) ErrorCode() string { return "event_load_failed" }

// ErrSessionNotFound means there is no saved record for a session id.
type ErrSessionNotFound struct {
	SessionID string
}

// NewErrSessionNotFound creates an ErrSessionNotFound.
func NewErrSessionNotFound(sessionID string) error {
	return &ErrSessionNotFound{SessionID: sessionID}
}

func (e *ErrSessionNotFound) Error() string {
	return fmt.Sprintf("no session record for %q", e.SessionID)
}

func (e *ErrSessionNotFound) ExitCode() int     { return ExitCodeNotFound }
func (e *ErrSessionNotFound) ErrorCode() string { return "session_not_found" }

// ErrSavingSession wraps a lower-level failure while writing sessions/<id>.json.
type ErrSavingSession struct {
	SessionID string
	Err       error
}

// NewErrSavingSession creates an ErrSavingSession.
func NewErrSavingSession(sessionID string, err error) error {
	return &ErrSavingSession{SessionID: sessionID, Err: err}
}

func (e *ErrSavingSession) Error() string {
	return fmt.Sprintf("could not save session %q: %s", e.SessionID, DescribeCause(e.Err))
}

func (e *ErrSavingSession) Unwrap() error     { return e.Err }
func (e *ErrSavingSession) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrSavingSession) ErrorCode() string { return "session_save_failed" }

// ErrLoadingSession wraps a failure while reading or decoding sessions/<id>.json.
type ErrLoadingSession struct {
	SessionID string
	Err       error
}

// NewErrLoadingSession creates an ErrLoadingSession.
func NewErrLoadingSession(sessionID string, err error) error {
	return &ErrLoadingSession{SessionID: sessionID, Err: err}
}

func (e *ErrLoadingSession) Error() string {
	return fmt.Sprintf("could not load session %q: %s", e.SessionID, DescribeCause(e.Err))
}

func (e *ErrLoadingSession) Unwrap() error     { return e.Err }
func (e *ErrLoadingSession) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrLoadingSession) ErrorCode() string { return "session_load_failed" }

// ErrRecordingBuildCost wraps a failure while adding a run's cost to the project's build cost.
type ErrRecordingBuildCost struct {
	Err error
}

// NewErrRecordingBuildCost creates an ErrRecordingBuildCost.
func NewErrRecordingBuildCost(err error) error {
	return &ErrRecordingBuildCost{Err: err}
}

func (e *ErrRecordingBuildCost) Error() string {
	return fmt.Sprintf("could not add the run cost to the build cost: %s", DescribeCause(e.Err))
}

func (e *ErrRecordingBuildCost) Unwrap() error     { return e.Err }
func (e *ErrRecordingBuildCost) ExitCode() int     { return ExitCodeInternalError }
func (e *ErrRecordingBuildCost) ErrorCode() string { return "build_cost_record_failed" }
