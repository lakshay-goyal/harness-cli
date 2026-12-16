package intake

import (
	"context"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// frameworkCheckedPhaseService checks the framework before every stage starts. Every stage starts through
// StartPhase, also from a command or a pipeline without a person, so no stage can miss the check.
type frameworkCheckedPhaseService struct {
	types.PhaseService
	frameworkChangeService types.FrameworkChangeService
}

// NewFrameworkCheckedPhaseService returns a PhaseService whose StartPhase refuses a stage when config.json names
// another framework than the signed contract.
func NewFrameworkCheckedPhaseService(inner types.PhaseService, frameworkChangeService types.FrameworkChangeService) types.PhaseService {
	return &frameworkCheckedPhaseService{PhaseService: inner, frameworkChangeService: frameworkChangeService}
}

// StartPhase checks the framework, starts the phase and says which framework it works for. Nobody is asked here:
// a caller with a person asks before it starts the stage. Intake writes the contract, so it is not checked.
func (service *frameworkCheckedPhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	if phase == sharedmodels.PhaseIntake {
		return service.PhaseService.StartPhase(phase)
	}
	if err := service.frameworkChangeService.CheckFrameworkBeforeStage(context.Background(), nil); err != nil {
		return err
	}
	if err := service.PhaseService.StartPhase(phase); err != nil {
		return err
	}
	service.frameworkChangeService.AnnounceFramework()
	return nil
}
