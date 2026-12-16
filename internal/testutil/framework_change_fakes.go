package testutil

import (
	"context"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/types"
)

// FakeFrameworkChangeService answers the framework check with a fixed error and records how it was used.
type FakeFrameworkChangeService struct {
	CheckError    error
	SignFramework string
	Prompters     []types.Prompter // the prompter of every check, in order; nil means nobody could be asked
	Announcements int
}

// CheckFrameworkBeforeStage records the prompter and returns the fixed error.
func (service *FakeFrameworkChangeService) CheckFrameworkBeforeStage(_ context.Context, prompter types.Prompter) error {
	service.Prompters = append(service.Prompters, prompter)
	return service.CheckError
}

// FrameworkToSign returns the fixed framework.
func (service *FakeFrameworkChangeService) FrameworkToSign(*intakemodels.IntentContract) (string, error) {
	return service.SignFramework, nil
}

// AnnounceFramework counts the calls.
func (service *FakeFrameworkChangeService) AnnounceFramework() {
	service.Announcements++
}
