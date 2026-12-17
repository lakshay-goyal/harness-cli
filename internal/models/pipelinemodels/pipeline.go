package pipelinemodels

import (
	"time"

	"harness_cli/internal/models/sharedmodels"
)

// PipelineMode says which command started the pipeline.
type PipelineMode string

// The commands that run the pipeline.
const (
	PipelineModeNew      PipelineMode = "new"
	PipelineModeResume   PipelineMode = "resume"
	PipelineModeResearch PipelineMode = "research"
)

// PipelineStepPhases are the phases `forge new` walks, in order. deploy and monitor are never run by the pipeline.
// It is a function, not a variable, so no caller can change the shared list, and it does not clash with
// PipelinePhases, the full eight-phase table with gates.
func PipelineStepPhases() []sharedmodels.ProjectPhase {
	return []sharedmodels.ProjectPhase{sharedmodels.PhaseIntake, sharedmodels.PhaseResearch, sharedmodels.PhaseDesign, sharedmodels.PhaseBuild, sharedmodels.PhaseVerify, sharedmodels.PhaseSimulate}
}

// Event types the pipeline emits (S07 Event.Type values).
const (
	PipelineEventTypeStep     = "pipeline_step"
	PipelineEventTypeFinished = "pipeline_finished"
)

// PipelineStepStatus is the state carried by one pipeline_step event.
type PipelineStepStatus string

// The states of one pipeline step.
const (
	PipelineStepStatusStarted PipelineStepStatus = "started"
	PipelineStepStatusPassed  PipelineStepStatus = "passed"
	PipelineStepStatusPaused  PipelineStepStatus = "paused"
	PipelineStepStatusStopped PipelineStepStatus = "stopped"
)

// PipelineStatus is how a whole pipeline run ended.
type PipelineStatus string

// The ways a pipeline run can end.
const (
	PipelineStatusFinished     PipelineStatus = "finished"
	PipelineStatusStoppedAfter PipelineStatus = "stopped_after"
	PipelineStatusPaused       PipelineStatus = "paused"
	PipelineStatusStopped      PipelineStatus = "stopped"
)

// PipelineRequest is the input of one pipeline run (S72 fills StopAfter, AnswersPath, UseDefaults).
type PipelineRequest struct {
	Mode        PipelineMode
	Goal        string                    // mode new only
	AnswersPath string                    // passed to S29's IntakeRequest; "" = terminal
	UseDefaults bool                      // passed to S29's IntakeRequest
	StopAfter   sharedmodels.ProjectPhase // "" = simulate
	// SkipSecretsWait is set by unattended runs (forge exec): nobody is there to fill .env, so the run does not
	// pause for empty secrets before verify and simulate (feature 006). forge new and forge resume leave it false.
	SkipSecretsWait bool
}

// PipelineStepData is the Data of a pipeline_step event (and of pipeline_finished, with Status a PipelineStatus).
type PipelineStepData struct {
	Step         int     `json:"step"`       // 1-based position in PipelineStepPhases
	StepCount    int     `json:"step_count"` // 6
	Phase        string  `json:"phase"`
	Status       string  `json:"status"`
	PhaseCostUSD float64 `json:"phase_cost_usd"`
	TotalCostUSD float64 `json:"total_cost_usd"`
	// Tokens without a known price; they are not in the costs above.
	PhaseUnknownCostTokens int  `json:"phase_unknown_cost_tokens,omitempty"`
	TotalUnknownCostTokens int  `json:"total_unknown_cost_tokens,omitempty"`
	PhaseHasUnknownCost    bool `json:"phase_has_unknown_cost,omitempty"`
	// Calls of the Codex judge, which has no price; they are not in the costs or the tokens above.
	PhaseCodexCalls          int    `json:"phase_codex_calls,omitempty"`
	PhaseCodexTokens         int    `json:"phase_codex_tokens,omitempty"`
	TotalCodexCalls          int    `json:"total_codex_calls,omitempty"`
	TotalCodexTokens         int    `json:"total_codex_tokens,omitempty"`
	sharedmodels.CostQuality        // of the total
	Message                  string `json:"message,omitempty"`
	Hint                     string `json:"hint,omitempty"`
	ExitCode                 int    `json:"exit_code"`
	ErrorCode                string `json:"error_code,omitempty"`
}

// PipelineResult is what RunPipeline returns.
type PipelineResult struct {
	RunID                    string
	Mode                     PipelineMode
	Status                   PipelineStatus
	LastPhase                sharedmodels.ProjectPhase
	TotalCostUSD             float64
	TotalUnknownCostTokens   int // tokens without a known price; not in TotalCostUSD
	TotalCodexCalls          int // calls of the Codex judge, which has no price
	TotalCodexTokens         int
	sharedmodels.CostQuality // of TotalCostUSD
	StartedAt                time.Time
	FinishedAt               time.Time
	Steps                    []PipelineStepData
}
