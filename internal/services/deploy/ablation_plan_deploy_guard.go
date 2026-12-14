package deploy

import (
	"context"
	"strings"

	"harness_cli/internal/apperrors/bencherrors"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// ablationGuardedGates are the gates an ablation can approve, in the order the deploy guard checks them (S75 R37).
var ablationGuardedGates = []sharedmodels.GateName{sharedmodels.GateVerifyThresholds, sharedmodels.GateGapsAcknowledged}

// ablationGuardedDeployService refuses to deploy a project whose latest verify or research approval was ablated.
type ablationGuardedDeployService struct {
	inner        types.DeployService
	phaseService types.PhaseService
}

// NewAblationGuardedDeployService returns a DeployService that refuses Deploy while an ablated gate approval is the latest (R37).
func NewAblationGuardedDeployService(inner types.DeployService, phaseService types.PhaseService) types.DeployService {
	return &ablationGuardedDeployService{inner: inner, phaseService: phaseService}
}

// Deploy checks that no ablated approval is the latest and only then lets the inner service deploy.
func (service *ablationGuardedDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	// 1. Read the gate history.
	state, err := service.phaseService.CurrentState()
	if err != nil {
		return nil, err
	}

	// 2. Refuse while an ablation decided the latest verify or research gate.
	if gate, note := latestAblatedGate(state); gate != "" {
		return nil, bencherrors.NewErrAblatedGateNotDeployable(gate, note)
	}

	// 3. Deploy as usual.
	return service.inner.Deploy(ctx, target)
}

// Undeploy goes straight to the inner service.
func (service *ablationGuardedDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	return service.inner.Undeploy(ctx)
}

// StartRun goes straight to the inner service.
func (service *ablationGuardedDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	return service.inner.StartRun(ctx, scheduled)
}

// DecideRun goes straight to the inner service.
func (service *ablationGuardedDeployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	return service.inner.DecideRun(ctx, decision)
}

// latestAblatedGate returns the first of verify_thresholds, gaps_acknowledged whose latest record's note starts with
// models.AblationNotePrefix, or "" when there is none. A nil state has no ablated gate.
func latestAblatedGate(state *sharedmodels.ProjectState) (gate string, note string) {
	if state == nil {
		return "", ""
	}
	for _, guardedGate := range ablationGuardedGates {
		latestNote, found := latestGateNote(state.Gates, guardedGate)
		if found && strings.HasPrefix(latestNote, benchmodels.AblationNotePrefix) {
			return string(guardedGate), latestNote
		}
	}
	return "", ""
}

// latestGateNote returns the note of the newest record of the gate, and false when the gate was never recorded.
func latestGateNote(gates []sharedmodels.GateRecord, gate sharedmodels.GateName) (string, bool) {
	for index := len(gates) - 1; index >= 0; index-- {
		if gates[index].Gate == gate {
			return gates[index].Note, true
		}
	}
	return "", false
}
