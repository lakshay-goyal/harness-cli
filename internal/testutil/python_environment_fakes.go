package testutil

import (
	"context"

	"harness_cli/internal/types"
)

// FakePythonFinder returns one fixed answer and keeps the frameworks it was asked for.
type FakePythonFinder struct {
	Found types.FoundPython
	Error error
	Asked []string
}

// FindPythonFor records the framework and returns the fixed answer.
func (finder *FakePythonFinder) FindPythonFor(_ context.Context, framework string) (types.FoundPython, error) {
	finder.Asked = append(finder.Asked, framework)
	return finder.Found, finder.Error
}

// FakeProductEnvironmentService returns one fixed answer and keeps what it was called with.
type FakeProductEnvironmentService struct {
	Error      error
	Frameworks []string
	Prompters  []types.Prompter
	OnPrepare  func() // runs on every call; nil does nothing
}

// PrepareProductEnvironment records the call and returns the fixed error.
func (service *FakeProductEnvironmentService) PrepareProductEnvironment(_ context.Context, framework string, prompter types.Prompter) (types.ProductEnvironment, error) {
	service.Frameworks = append(service.Frameworks, framework)
	service.Prompters = append(service.Prompters, prompter)
	if service.OnPrepare != nil {
		service.OnPrepare()
	}
	return types.ProductEnvironment{Status: types.ProductEnvironmentNotInstalled}, service.Error
}
