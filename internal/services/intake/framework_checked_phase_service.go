package intake

import (
	"context"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// frameworkCheckedPhaseService checks the framework before every stage starts and before it is done. Every stage
// starts, goes on and ends through this service, also from a command or a pipeline without a person, so no stage can
// miss the check.
type frameworkCheckedPhaseService struct {
	types.PhaseService
	frameworkChangeService types.FrameworkChangeService
}

// NewFrameworkCheckedPhaseService returns a PhaseService that refuses to start, continue or complete a stage which is
// not for the framework of the signed contract, or whose check cannot be saved.
func NewFrameworkCheckedPhaseService(inner types.PhaseService, frameworkChangeService types.FrameworkChangeService) types.PhaseService {
	return &frameworkCheckedPhaseService{PhaseService: inner, frameworkChangeService: frameworkChangeService}
}

// StartPhase checks the framework, starts the phase and says which framework it works for. Intake writes the
// contract, so it has no check at its start.
func (service *frameworkCheckedPhaseService) StartPhase(phase sharedmodels.ProjectPhase) error {
	if phase == sharedmodels.PhaseIntake {
		return service.PhaseService.StartPhase(phase)
	}
	if err := service.guardPhase(phase, FrameworkCheckStart); err != nil {
		return err
	}
	return service.PhaseService.StartPhase(phase)
}

// ContinuePhase checks the framework like a start, without saving a second start event: a phase that goes on after a
// cancel, or in a later Forge process, may find other files than the ones it started with.
func (service *frameworkCheckedPhaseService) ContinuePhase(phase sharedmodels.ProjectPhase) error {
	if phase != sharedmodels.PhaseIntake {
		if err := service.frameworkChangeService.ContinueFrameworkStage(context.Background(), nil, FrameworkStageOfPhase(phase)); err != nil {
			return err
		}
	}
	return service.PhaseService.ContinuePhase(phase)
}

// CompletePhase checks the framework first, so a phase is never passed for another product. Intake is checked too: the
// contract is signed by then.
func (service *frameworkCheckedPhaseService) CompletePhase(phase sharedmodels.ProjectPhase) error {
	if err := service.guardPhase(phase, FrameworkCheckEnd); err != nil {
		return err
	}
	return service.PhaseService.CompletePhase(phase)
}

// guardPhase runs the framework check of the phase's stage. Nobody is asked here: a caller with a person asks before
// it starts the stage.
func (service *frameworkCheckedPhaseService) guardPhase(phase sharedmodels.ProjectPhase, moment string) error {
	return service.frameworkChangeService.GuardFrameworkMatches(context.Background(), nil, FrameworkStageOfPhase(phase), moment)
}
