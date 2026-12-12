package pipeline

import (
	"fmt"
	"strings"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/apperrors/pipelineerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/pipelinemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/validators"
)

// pipelineMaxGoalRunes is the longest goal `forge new` accepts, the same limit as the init and intake goals.
const pipelineMaxGoalRunes = 500

// The hints printed when the pipeline pauses at a phase (spec S69 §4.5).
const (
	pipelinePlainResumeHint    = `run "forge resume"`
	pipelineIntakeResumeHint   = `sign the intent with "forge intent sign", then run "forge resume"`
	pipelineResearchResumeHint = `decide the open gaps with "forge gaps decide", then run "forge resume"`
	pipelineDesignResumeHint   = `pick a variant with "forge design pick <a|b|c>", then run "forge resume"`
	pipelineSimulateResumeHint = `review the samples with "forge accept", then run "forge resume"`
	// pipelineSecretsResumeHintFormat names the secrets still empty; never a value (feature 006).
	pipelineSecretsResumeHintFormat = `fill in %s in .env (the names are listed in .env.example), then run "forge resume"`
)

// guardPipelineRequest checks the shape of a pipeline run before anything is written (R01).
// The checks run in a fixed order: mode, goal, stop_after, prompter, sink.
func guardPipelineRequest(request pipelinemodels.PipelineRequest, prompter shared.Prompter, sink eventadapters.EventSink) error {
	if !isPipelineMode(request.Mode) {
		return sharederrors.NewErrInvalidInput("mode", `must be "new", "resume" or "research"`)
	}
	if err := guardPipelineGoal(request); err != nil {
		return err
	}
	if request.StopAfter != "" && !isPipelineStepPhase(request.StopAfter) {
		return sharederrors.NewErrInvalidInput("stop_after", "must be one of intake, research, design, build, verify, simulate")
	}
	if prompter == nil {
		return sharederrors.NewErrInvalidInput("prompter", "is required")
	}
	if sink == nil {
		return sharederrors.NewErrInvalidInput("sink", "is required")
	}
	return nil
}

// guardPipelineGoal checks the goal of `forge new`: not blank and at most 500 runes. Other modes take no goal.
func guardPipelineGoal(request pipelinemodels.PipelineRequest) error {
	if request.Mode != pipelinemodels.PipelineModeNew {
		return nil
	}
	if err := validators.RequireNotBlank("goal", request.Goal); err != nil {
		return err
	}
	return validators.RequireMaxLength("goal", request.Goal, pipelineMaxGoalRunes)
}

// isPipelineMode reports whether the mode is one of the three commands that run the pipeline.
func isPipelineMode(mode pipelinemodels.PipelineMode) bool {
	return mode == pipelinemodels.PipelineModeNew || mode == pipelinemodels.PipelineModeResume || mode == pipelinemodels.PipelineModeResearch
}

// isPipelineStepPhase reports whether the phase is one of the six phases the pipeline runs (exact match).
func isPipelineStepPhase(phase sharedmodels.ProjectPhase) bool {
	return pipelineStepNumber(phase) > 0
}

// guardPipelineNotStarted stops `forge new` on a project where any pipeline phase is no longer pending (R03).
// forge resume and forge research are meant for a started project, and a missing state (no project yet) has
// not started.
func guardPipelineNotStarted(mode pipelinemodels.PipelineMode, state *sharedmodels.ProjectState) error {
	if mode != pipelinemodels.PipelineModeNew || state == nil {
		return nil
	}
	for _, phase := range pipelinemodels.PipelineStepPhases() {
		status := state.Phases[phase].Status
		if status != sharedmodels.PhaseStatusPending {
			return pipelineerrors.NewErrPipelineAlreadyStarted(string(phase), string(status))
		}
	}
	return nil
}

// NextPipelinePhase returns the first phase of PipelineStepPhases whose status is not passed, and false when all
// passed. A nil state, a missing record or a status Forge does not know never counts as passed.
func NextPipelinePhase(state *sharedmodels.ProjectState) (sharedmodels.ProjectPhase, bool) {
	for _, phase := range pipelinemodels.PipelineStepPhases() {
		if pipelinePhaseStatus(state, phase) != sharedmodels.PhaseStatusPassed {
			return phase, true
		}
	}
	return "", false
}

// checkPhaseAfterStep applies R14–R16 to a step that returned no error: passed goes on, running or pending is a
// pause at the phase's user gate, and blocked, stale or any other status stops the run (fail closed, D03).
func checkPhaseAfterStep(phase sharedmodels.ProjectPhase, state *sharedmodels.ProjectState) error {
	status := pipelinePhaseStatus(state, phase)
	if status == sharedmodels.PhaseStatusPassed {
		return nil
	}
	if status == sharedmodels.PhaseStatusRunning || status == sharedmodels.PhaseStatusPending {
		return pipelineerrors.NewErrPipelinePaused(string(phase), string(pipelineGateOfPhase(phase)), PipelineResumeHint(phase))
	}
	reason := ""
	if state != nil {
		reason = state.Phases[phase].BlockedReason
	}
	return pipelineerrors.NewErrPipelinePhaseBlocked(string(phase), string(status), reason)
}

// guardSecretsFilled pauses at the phase while any secret name has no value yet. The pause names the secrets,
// never a value, and waits at the phase's own gate so forge resume starts the phase again (feature 006).
func guardSecretsFilled(phase sharedmodels.ProjectPhase, missingNames []string) error {
	if len(missingNames) == 0 {
		return nil
	}
	hint := fmt.Sprintf(pipelineSecretsResumeHintFormat, strings.Join(missingNames, ", "))
	return pipelineerrors.NewErrPipelinePaused(string(phase), string(pipelineGateOfPhase(phase)), hint)
}

// PipelineResumeHint returns the hint printed when a phase pauses (§4.5).
func PipelineResumeHint(phase sharedmodels.ProjectPhase) string {
	switch phase {
	case sharedmodels.PhaseIntake:
		return pipelineIntakeResumeHint
	case sharedmodels.PhaseResearch:
		return pipelineResearchResumeHint
	case sharedmodels.PhaseDesign:
		return pipelineDesignResumeHint
	case sharedmodels.PhaseSimulate:
		return pipelineSimulateResumeHint
	default:
		return pipelinePlainResumeHint
	}
}

// pipelineSignAnswerIsYes reports whether the sign question was answered with exactly one "yes" (§4.5).
// Anything else, including the default, is "no": signing must be an explicit choice (Q04).
func pipelineSignAnswerIsYes(answer sharedmodels.Answer) bool {
	return len(answer.Values) == 1 && answer.Values[0] == sharedmodels.ConfirmAnswerYes
}

// pipelinePhaseStatus returns the saved status of one phase, or "" when the state or the record is missing.
func pipelinePhaseStatus(state *sharedmodels.ProjectState, phase sharedmodels.ProjectPhase) sharedmodels.PhaseStatus {
	if state == nil {
		return ""
	}
	return state.Phases[phase].Status
}

// pipelineGateOfPhase returns the user gate of a phase from the S03 table.
func pipelineGateOfPhase(phase sharedmodels.ProjectPhase) sharedmodels.GateName {
	for _, phaseGate := range sharedmodels.PipelinePhases() {
		if phaseGate.Phase == phase {
			return phaseGate.Gate
		}
	}
	return ""
}

// pipelineStepNumber returns the 1-based position of a phase in PipelineStepPhases, or 0 when it is not one of them.
func pipelineStepNumber(phase sharedmodels.ProjectPhase) int {
	for index, stepPhase := range pipelinemodels.PipelineStepPhases() {
		if stepPhase == phase {
			return index + 1
		}
	}
	return 0
}
