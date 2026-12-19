package shared

import (
	"fmt"
	"math"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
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
func guardKnownPhase(phase sharedmodels.ProjectPhase) error {
	if phaseIndexOf(phase) < 0 {
		return sharederrors.NewErrInvalidInput("phase", fmt.Sprintf("unknown phase %q", string(phase)))
	}
	return nil
}

// guardPreviousPhasePassed lets a phase start only when the phase before it passed (D08).
// Intake has no phase before it. A stale earlier phase is not passed.
func guardPreviousPhasePassed(state *sharedmodels.ProjectState, phase sharedmodels.ProjectPhase) error {
	phaseIndex := phaseIndexOf(phase)
	if phaseIndex <= 0 {
		return nil
	}
	previousPhase := sharedmodels.PipelinePhases()[phaseIndex-1].Phase
	previousRecord := PhaseRecordOf(state, previousPhase)
	if previousRecord.Status != sharedmodels.PhaseStatusPassed {
		return sharederrors.NewErrPhaseOutOfOrder(string(phase), string(previousPhase), string(previousRecord.Status))
	}
	return nil
}

// GuardPhaseCanStart checks that a phase may start without starting it: the phase name is known and the phase before it
// passed (D08). A caller that asks a person something before StartingPhase checks this first (D115 F11).
func GuardPhaseCanStart(state *sharedmodels.ProjectState, phase sharedmodels.ProjectPhase) error {
	if err := guardKnownPhase(phase); err != nil {
		return err
	}
	return guardPreviousPhasePassed(state, phase)
}

// guardPhaseRunning makes sure the phase is running right now.
func guardPhaseRunning(state *sharedmodels.ProjectState, phase sharedmodels.ProjectPhase) error {
	record := PhaseRecordOf(state, phase)
	if record.Status != sharedmodels.PhaseStatusRunning {
		return sharederrors.NewErrPhaseNotRunning(string(phase), string(record.Status))
	}
	return nil
}

// guardGateApprovedForCurrentRun checks that the newest record of the phase's gate (or of either design gate
// after a repair) is an approval made at or after the start of the current run (D11). Monitor has no gate (D20).
// A running phase without a start time (a hand edit) accepts any approval.
func guardGateApprovedForCurrentRun(state *sharedmodels.ProjectState, phase sharedmodels.ProjectPhase) error {
	gates := completionGatesOfPhase(phase)
	if len(gates) == 0 {
		return nil
	}
	latest, found := latestGateRecordOfAny(state, gates)
	if !found {
		return sharederrors.NewErrGateNotApproved(string(gates[0]), string(phase), LatestDecisionNone)
	}
	if latest.Decision != sharedmodels.GateDecisionApproved {
		return sharederrors.NewErrGateNotApproved(string(latest.Gate), string(phase), latest.Decision)
	}
	startedAt := PhaseRecordOf(state, phase).StartedAt
	if startedAt != nil && latest.DecidedAt.Before(*startedAt) {
		return sharederrors.NewErrGateNotApproved(string(latest.Gate), string(phase), latestDecisionApprovedBeforeRun)
	}
	return nil
}

// completionGatesOfPhase lists the gates that can complete a phase. A design rerun after repair_spec completes
// with spec_repaired, while a normal design run completes with variant_picked.
func completionGatesOfPhase(phase sharedmodels.ProjectPhase) []sharedmodels.GateName {
	if phase == sharedmodels.PhaseDesign {
		return []sharedmodels.GateName{sharedmodels.GateVariantPicked, sharedmodels.GateSpecRepaired}
	}
	gate := gateOfPhase(phase)
	if gate == "" {
		return nil
	}
	return []sharedmodels.GateName{gate}
}

// latestGateRecordOfAny returns the newest record of any of the given gates, in append order.
func latestGateRecordOfAny(state *sharedmodels.ProjectState, gates []sharedmodels.GateName) (latest sharedmodels.GateRecord, found bool) {
	for _, gateRecord := range state.Gates {
		for _, gate := range gates {
			if gateRecord.Gate == gate {
				latest = gateRecord
				found = true
				break
			}
		}
	}
	return latest, found
}

// guardValidGateRecord checks the gate name, the decision and who decided, spelled exactly.
func guardValidGateRecord(gate sharedmodels.GateRecord) error {
	if phaseOfGate(gate.Gate) == "" {
		return sharederrors.NewErrInvalidInput("gate", fmt.Sprintf("unknown gate %q", string(gate.Gate)))
	}
	if gate.Decision != sharedmodels.GateDecisionApproved && gate.Decision != sharedmodels.GateDecisionRejected {
		return sharederrors.NewErrInvalidInput("decision", gateDecisionReason)
	}
	if gate.DecidedBy != sharedmodels.GateDeciderUser && gate.DecidedBy != sharedmodels.GateDeciderVerifier {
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

// guardValidTokenCount accepts a token count of 0 or more.
func guardValidTokenCount(tokens int) error {
	if tokens < 0 {
		return sharederrors.NewErrInvalidInput("tokens", "must be 0 or more")
	}
	return nil
}
