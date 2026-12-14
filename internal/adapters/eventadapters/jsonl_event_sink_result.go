package eventadapters

// CurrentExecResultSchemaVersion is the version of the result object.
const CurrentExecResultSchemaVersion = 1

// ExecStatusFailed is the result status when the pipeline never ran or gave no status.
// Every other status is the S69 pipeline status (finished, stopped_after, paused, stopped).
const ExecStatusFailed = "failed"

// Headless override rules: the reasons the headless prompter changed an answer.
const (
	ExecOverrideNeverOverrideMustGap = "never_override_must_gap"
	ExecOverrideDefaultNeverApproves = "default_never_approves"
)
