package coreadapters

// The reasons a run can stop. A sidecar core maps the agent SDK's result subtypes onto them:
// success → completed, error_max_turns → max_turns, error_max_budget_usd → budget,
// an abort → aborted, any other error subtype → error.
const (
	StopReasonCompleted = "completed"
	StopReasonMaxTurns  = "max_turns"
	StopReasonBudget    = "budget"
	StopReasonAborted   = "aborted"
	StopReasonError     = "error"
	// StopReasonLength is a model answer cut at the output limit (finish_reason length). It is checked by the
	// shared thinking helper as "thought too long" when the answer is empty, not as a format error.
	StopReasonLength = "length"
)

// StopReasons lists every valid stop reason (used by checks).
// It is a shared helper, not part of the spec's adapter contract; callers should not depend on it.
var StopReasons = []string{StopReasonCompleted, StopReasonMaxTurns, StopReasonBudget, StopReasonAborted, StopReasonError, StopReasonLength}

// CurrentSessionRecordSchemaVersion is the version of sessions/<id>.json.
const CurrentSessionRecordSchemaVersion = 1
