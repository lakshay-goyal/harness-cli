package eventadapters

import "time"

// CurrentExecResultSchemaVersion is the version of the result object.
const CurrentExecResultSchemaVersion = 1

// ExecStatusFailed is the result status when the pipeline never ran or gave no status.
// Every other status is the S69 pipeline status (finished, stopped_after, paused, stopped).
const ExecStatusFailed = "failed"

// ExecResult is the last stdout line of forge exec.
type ExecResult struct {
	SchemaVersion          int                    `json:"schema_version"`
	ExecRunID              string                 `json:"exec_run_id"`
	PipelineRunID          string                 `json:"pipeline_run_id,omitempty"`
	Status                 string                 `json:"status"` // finished | stopped_after | paused | stopped | failed
	ExitCode               int                    `json:"exit_code"`
	ErrorCode              string                 `json:"error_code,omitempty"`
	ErrorMessage           string                 `json:"error_message,omitempty"` // redacted, at most 2000 bytes
	StopAfter              string                 `json:"stop_after,omitempty"`
	LastPhase              string                 `json:"last_phase,omitempty"`
	TotalCostUSD           float64                `json:"total_cost_usd"`
	Phases                 []ExecPhaseStatus      `json:"phases"`                   // never nil
	QuestionsAsked         int                    `json:"questions_asked"`          //
	AnswersFromDefaults    int                    `json:"answers_from_defaults"`    //
	Overrides              []ExecOverride         `json:"overrides"`                // never nil
	RevealedRequirementIDs []string               `json:"revealed_requirement_ids"` // never nil; persona only
	PersonaApprovedGates   []string               `json:"persona_approved_gates"`   // never nil; persona only
	OutputSchema           *ExecOutputSchemaCheck `json:"output_schema,omitempty"`
	StartedAt              time.Time              `json:"started_at"`
	FinishedAt             time.Time              `json:"finished_at"`
}

// ExecPhaseStatus is one phase's status at the end of the run.
type ExecPhaseStatus struct {
	Phase  string `json:"phase"`
	Status string `json:"status"`
}

// Headless override rules: the reasons the headless prompter changed an answer.
const (
	ExecOverrideNeverOverrideMustGap = "never_override_must_gap"
	ExecOverrideDefaultNeverApproves = "default_never_approves"
)

// ExecOverride records one answer the headless rules changed.
type ExecOverride struct {
	QuestionID string `json:"question_id"`
	From       string `json:"from"`
	To         string `json:"to"`
	Rule       string `json:"rule"`
}

// ExecOutputSchemaCheck is the result of --output-schema.
type ExecOutputSchemaCheck struct {
	Path     string   `json:"path"`
	Valid    bool     `json:"valid"`
	Failures []string `json:"failures"`
}
