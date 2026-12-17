package testutil

import (
	"context"

	"harness_cli/internal/types"
)

// FakePythonFinder returns one fixed answer and keeps the frameworks it was asked for.
type FakePythonFinder struct {
	Found       types.FoundPython
	Error       error
	ForcedError error // what CheckForcedPython returns
	Asked       []string
}

// CheckForcedPython returns the fixed error of a FORGE_PYTHON_COMMAND that does not fit.
func (finder *FakePythonFinder) CheckForcedPython(context.Context, string) error {
	return finder.ForcedError
}

// FindPythonFor records the framework and returns the fixed answer.
func (finder *FakePythonFinder) FindPythonFor(_ context.Context, framework string) (types.FoundPython, error) {
	finder.Asked = append(finder.Asked, framework)
	return finder.Found, finder.Error
}

// FakeProductEnvironmentService returns fixed answers and keeps what it was called with.
type FakeProductEnvironmentService struct {
	Error      error                    // of PrepareProductEnvironment
	Prepared   types.ProductEnvironment // answers PrepareProductEnvironment when its Status is set
	Frameworks []string
	Prompters  []types.Prompter
	OnPrepare  func() // runs on every call; nil does nothing

	// Checked answers CheckProductEnvironment. Its zero value means ready, with the Python that was deployed.
	Checked       types.ProductEnvironment
	CheckError    error
	CheckRequests []types.ProductEnvironmentRequest

	// Repaired answers RepairProductEnvironment.
	Repaired        types.ProductEnvironment
	RepairError     error
	RepairPrompters []types.Prompter
	OnRepair        func() // runs on every repair; nil does nothing

	// AllowError answers AllowInstall, GuardError answers GuardPythonCanBeUsed.
	AllowError      error
	AllowFrameworks []string
	AllowPrompters  []types.Prompter
	GuardError      error
	GuardFrameworks []string
	GuardPrompters  []types.Prompter
}

// CheckProductEnvironment records the request and returns the fixed answer.
func (service *FakeProductEnvironmentService) CheckProductEnvironment(_ context.Context, request types.ProductEnvironmentRequest) (types.ProductEnvironment, error) {
	service.CheckRequests = append(service.CheckRequests, request)
	if service.CheckError != nil || service.Checked.Status != "" {
		return service.Checked, service.CheckError
	}
	return types.ProductEnvironment{Status: types.ProductEnvironmentReady, PythonPath: request.DeployedPython}, nil
}

// RepairProductEnvironment records the prompter and returns the fixed answer.
func (service *FakeProductEnvironmentService) RepairProductEnvironment(_ context.Context, _ string, prompter types.Prompter) (types.ProductEnvironment, error) {
	service.RepairPrompters = append(service.RepairPrompters, prompter)
	if service.OnRepair != nil {
		service.OnRepair()
	}
	return service.Repaired, service.RepairError
}

// AllowInstall records the call and returns the fixed error.
func (service *FakeProductEnvironmentService) AllowInstall(_ context.Context, framework string, prompter types.Prompter) error {
	service.AllowFrameworks = append(service.AllowFrameworks, framework)
	service.AllowPrompters = append(service.AllowPrompters, prompter)
	return service.AllowError
}

// GuardPythonCanBeUsed records the call and returns the fixed error.
func (service *FakeProductEnvironmentService) GuardPythonCanBeUsed(_ context.Context, framework string, prompter types.Prompter) error {
	service.GuardFrameworks = append(service.GuardFrameworks, framework)
	service.GuardPrompters = append(service.GuardPrompters, prompter)
	return service.GuardError
}

// PrepareProductEnvironment records the call and returns the fixed error.
func (service *FakeProductEnvironmentService) PrepareProductEnvironment(_ context.Context, framework string, prompter types.Prompter) (types.ProductEnvironment, error) {
	service.Frameworks = append(service.Frameworks, framework)
	service.Prompters = append(service.Prompters, prompter)
	if service.OnPrepare != nil {
		service.OnPrepare()
	}
	if service.Prepared.Status != "" {
		return service.Prepared, service.Error
	}
	return types.ProductEnvironment{Status: types.ProductEnvironmentNotAllowed}, service.Error
}
