package testutil

import (
	"context"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/types"
)

// FakeFrameworkChangeService answers the framework check with a fixed error and records how it was used.
type FakeFrameworkChangeService struct {
	CheckError    error
	PassingChecks int   // how many checks pass before CheckError is returned
	SpecError     error // what CheckSpecTarget returns
	SignFramework string
	// SignNotFromLogin makes FrameworkToSign say that config.json names no framework.
	SignNotFromLogin bool
	Notice           string           // what FrameworkNotice returns
	Prompters        []types.Prompter // the prompter of every check, in order; nil means nobody could be asked
	Announcements    int
	// DeployedFrameworks are the frameworks given to CheckFrameworkBeforeRun, in order.
	DeployedFrameworks []string
	// GuardCalls are the calls of GuardFrameworkMatches as "<stage> <moment>", in order (slice 5).
	GuardCalls []string
	// ContinueCalls are the stages checked by ContinueFrameworkStage, in order.
	ContinueCalls []string
	// GuardErrors holds the error GuardFrameworkMatches returns for a "<stage> <moment>" key (slice 5).
	GuardErrors map[string]error
}

// CheckFrameworkBeforeStage records the prompter and returns the fixed error.
func (service *FakeFrameworkChangeService) CheckFrameworkBeforeStage(_ context.Context, prompter types.Prompter) error {
	service.Prompters = append(service.Prompters, prompter)
	if len(service.Prompters) <= service.PassingChecks {
		return nil
	}
	return service.CheckError
}

// CheckFrameworkBeforeRun records the deployed framework; it is a check without a person.
func (service *FakeFrameworkChangeService) CheckFrameworkBeforeRun(deployedFramework string) error {
	service.DeployedFrameworks = append(service.DeployedFrameworks, deployedFramework)
	return service.CheckFrameworkBeforeStage(context.Background(), nil)
}

// CheckSpecTarget returns the fixed error.
func (service *FakeFrameworkChangeService) CheckSpecTarget() error { return service.SpecError }

// FrameworkToSign returns the fixed framework.
func (service *FakeFrameworkChangeService) FrameworkToSign(*intakemodels.IntentContract) (string, bool, error) {
	return service.SignFramework, !service.SignNotFromLogin, nil
}

// AnnounceFramework counts the calls.
func (service *FakeFrameworkChangeService) AnnounceFramework() {
	service.Announcements++
}

// FrameworkNotice returns the fixed notice.
func (service *FakeFrameworkChangeService) FrameworkNotice() string { return service.Notice }

// GuardFrameworkMatches records "<stage> <moment>", returns the error set for that key, and otherwise runs the same
// checks the real guard runs inside it: the old contract/config check and the spec target check.
func (service *FakeFrameworkChangeService) GuardFrameworkMatches(ctx context.Context, prompter types.Prompter, stage string, moment string) error {
	key := stage + " " + moment
	service.GuardCalls = append(service.GuardCalls, key)
	if err := service.GuardErrors[key]; err != nil {
		return err
	}
	if err := service.CheckFrameworkBeforeStage(ctx, prompter); err != nil {
		return err
	}
	return service.CheckSpecTarget()
}

// ContinueFrameworkStage records a continuation check without adding a start GuardCalls entry, and lets the same
// errors stop the phase.
func (service *FakeFrameworkChangeService) ContinueFrameworkStage(ctx context.Context, prompter types.Prompter, stage string) error {
	service.ContinueCalls = append(service.ContinueCalls, stage)
	key := stage + " start"
	if err := service.GuardErrors[key]; err != nil {
		return err
	}
	if err := service.CheckFrameworkBeforeStage(ctx, prompter); err != nil {
		return err
	}
	return service.CheckSpecTarget()
}
