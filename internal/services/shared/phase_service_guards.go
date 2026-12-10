package shared

import (
	"fmt"
	"math"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models"
)

// The latest-decision words ErrGateNotApproved uses when no approval counts.
const (
	LatestDecisionNone              = "none"
	latestDecisionApprovedBeforeRun = "approved before this run started"
)

// The reasons ErrInvalidInput gives for a bad gate record or cost.
const (
	gateDecisionReason = "must be approved or rejected"
	gateDeciderReason  = "must be user or verifier"
	buildCostReason    = "must be a finite amount of 0 or more"
)

// guardProjectExists makes sure there is a project before any phase work.
func (service *phaseService) guardProjectExists() error {
	exists, err := service.projectRepository.ProjectStateExists()
	if err != nil {
		service.logger.Error("checking for an existing project failed", "error", err)
		return sharederrors.NewErrLoadingProject(err)
	}
	if !exists {
		return sharederrors.NewErrProjectNotFound(service.projectRepository.StorageLocation())
	}
	return nil
}

// guardKnownPhase accepts only the eight pipeline phases, spelled exactly.
func guardKnownPhase(phase models.ProjectPhase) error {
	if phaseIndexOf(phase) < 0 {
		return sharederrors.NewErrInvalidInput("phase", fmt.Sprintf("unknown phase %q", string(phase)))
	}
	return nil
}

// guardPreviousPhasePassed lets a phase start only when the phase before it passed (D08).
// Intake has no phase before it. A stale earlier phase is not passed.
func guardPreviousPhasePassed(state *models.ProjectState, phase models.ProjectPhase) error {
	phaseIndex := phaseIndexOf(phase)
	if phaseIndex <= 0 {
		return nil
	}
	previousPhase := models.PipelinePhases()[phaseIndex-1].Phase
	previousRecord := PhaseRecordOf(state, previousPhase)
	if previousRecord.Status != models.PhaseStatusPassed {
		return sharederrors.NewErrPhaseOutOfOrder(string(phase), string(previousPhase), string(previousRecord.Status))
	}
	return nil
}

// guardPhaseRunning makes sure the phase is running right now.
func guardPhaseRunning(state *models.ProjectState, phase models.ProjectPhase) error {
	record := PhaseRecordOf(state, phase)
	if record.Status != models.PhaseStatusRunning {
		return sharederrors.NewErrPhaseNotRunning(string(phase), string(record.Status))
	}
	return nil
}

// guardGateApprovedForCurrentRun checks that the newest record of the phase's gate is an
// approval made at or after the start of the current run (D11). Monitor has no gate (D20).
// A running phase without a start time (a hand edit) accepts any approval.
func guardGateApprovedForCurrentRun(state *models.ProjectState, phase models.ProjectPhase) error {
	gate := gateOfPhase(phase)
	if gate == "" {
		return nil
	}
	latest, found := LatestGateRecord(state, gate)
	if !found {
		return sharederrors.NewErrGateNotApproved(string(gate), string(phase), LatestDecisionNone)
	}
	if latest.Decision != models.GateDecisionApproved {
		return sharederrors.NewErrGateNotApproved(string(gate), string(phase), latest.Decision)
	}
	startedAt := PhaseRecordOf(state, phase).StartedAt
	if startedAt != nil && latest.DecidedAt.Before(*startedAt) {
		return sharederrors.NewErrGateNotApproved(string(gate), string(phase), latestDecisionApprovedBeforeRun)
	}
	return nil
}

// guardValidGateRecord checks the gate name, the decision and who decided, spelled exactly.
func guardValidGateRecord(gate models.GateRecord) error {
	if phaseOfGate(gate.Gate) == "" {
		return sharederrors.NewErrInvalidInput("gate", fmt.Sprintf("unknown gate %q", string(gate.Gate)))
	}
	if gate.Decision != models.GateDecisionApproved && gate.Decision != models.GateDecisionRejected {
		return sharederrors.NewErrInvalidInput("decision", gateDecisionReason)
	}
	if gate.DecidedBy != models.GateDeciderUser && gate.DecidedBy != models.GateDeciderVerifier {
		return sharederrors.NewErrInvalidInput("decided_by", gateDeciderReason)
	}
	return nil
}

// guardValidBuildCost accepts a finite amount of 0 or more (negative zero counts as 0).
func guardValidBuildCost(costUSD float64) error {
	if math.IsNaN(costUSD) || math.IsInf(costUSD, 0) || costUSD < 0 {
		return sharederrors.NewErrInvalidInput("cost_usd", buildCostReason)
	}
	return nil
}
