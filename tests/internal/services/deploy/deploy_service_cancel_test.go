package deploy_test

import (
	"context"
	"testing"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// cancelCountingPhaseService counts the phases that were cancelled.
type cancelCountingPhaseService struct {
	types.PhaseService
	cancelledPhases []sharedmodels.ProjectPhase
}

// ContinuePhase changes nothing, like the real one.
func (*cancelCountingPhaseService) ContinuePhase(sharedmodels.ProjectPhase) error { return nil }

// CancelPhase records the phase and passes the call on.
func (service *cancelCountingPhaseService) CancelPhase(phase sharedmodels.ProjectPhase, reason string) error {
	service.cancelledPhases = append(service.cancelledPhases, phase)
	return service.PhaseService.CancelPhase(phase, reason)
}

// D97: Ctrl-C while the scheduler entry is installed cancels phase deploy. It did not fail. The saved phase stays
// blocked, as before feature 012.
func TestDeployCancelledDuringTheInstallCancelsThePhase(t *testing.T) {
	fixture := newDeployServiceFixture(t)
	phaseService := &cancelCountingPhaseService{PhaseService: fixture.phaseService}
	fixture.phaseService = phaseService
	ctx, cancel := context.WithCancel(context.Background())
	fixture.deployer.installError = context.Canceled
	fixture.deployer.onInstall = cancel

	_, err := fixture.build().Deploy(ctx, deploymodels.DeployTargetLocalCron)

	if err == nil || len(phaseService.cancelledPhases) != 1 || phaseService.cancelledPhases[0] != sharedmodels.PhaseDeploy {
		t.Errorf("expected phase deploy cancelled with an error, got %v and %v", phaseService.cancelledPhases, err)
	}
	if status := fixture.phaseStatus(t, sharedmodels.PhaseDeploy).Status; status != sharedmodels.PhaseStatusBlocked {
		t.Errorf("expected the saved phase blocked, got %s", status)
	}
}
