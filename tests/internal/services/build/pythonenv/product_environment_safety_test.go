package pythonenv_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	build "harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

const environmentTestReadyMarkPath = "exports/crewai/.venv/forge-ready.txt"

// yesPrompter says yes to every question.
func yesPrompter() *testutil.FakeQuestionPrompter {
	return &testutil.FakeQuestionPrompter{AnswerValues: []string{sharedmodels.ConfirmAnswerYes}}
}

// closedPrompter is a terminal with nobody on the other side.
type closedPrompter struct{}

func (closedPrompter) Ask(sharedmodels.Question) (sharedmodels.Answer, error) {
	return sharedmodels.Answer{}, sharederrors.NewErrPromptInputClosed("python_environment.crewai")
}

// A closed input is not a yes: nothing is installed, and the build can go on.
func TestPrepareProductEnvironmentWithClosedInputInstallsNothing(t *testing.T) {
	fixture := newEnvironmentFixture()

	environment, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", closedPrompter{})

	if err != nil || environment.Status != types.ProductEnvironmentNotInstalled {
		t.Errorf("environment = %+v, err = %v; want not installed", environment, err)
	}
	fixture.requireNothingChanged(t)
}

// An installer that exits with 0 but leaves a package out gives an error and no ready mark.
func TestPrepareProductEnvironmentWithAMissingPackageIsNotReady(t *testing.T) {
	fixture := newEnvironmentFixture()
	fixture.runner.Handler = func(request types.ProcessRequest) *testutil.FakeAnswer {
		for _, word := range request.Command {
			if word == "freeze" {
				return &testutil.FakeAnswer{Result: types.ProcessResult{Stdout: []byte("mcp==1.30.0\n")}}
			}
		}
		return fixture.answer(request)
	}

	_, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter())

	var failedError *builderrors.ErrPythonEnvironmentFailed
	if !errors.As(err, &failedError) {
		t.Errorf("err = %v, want ErrPythonEnvironmentFailed", err)
	}
	if isMarked, _ := fixture.projectStore.FileExists(environmentTestReadyMarkPath); isMarked {
		t.Errorf("an environment without a pinned package must not be marked ready")
	}
}

// New pins in a later Forge make the environment again, with the yes that is already recorded.
func TestPrepareProductEnvironmentWithOldPinsIsMadeAgainWithoutAsking(t *testing.T) {
	fixture := newEnvironmentFixture()
	if _, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", yesPrompter()); err != nil {
		t.Fatalf("the first build failed: %v", err)
	}
	if err := fixture.projectStore.WriteFile(environmentTestReadyMarkPath, []byte("crewai==1.0.0\nmcp==1.30.0\n")); err != nil {
		t.Fatal(err)
	}

	environment, err := fixture.service().PrepareProductEnvironment(context.Background(), "crewai", nil)

	if err != nil || environment.Status != types.ProductEnvironmentReady || environment.Reused || fixture.createdCounter != 2 {
		t.Errorf("environment = %+v, err = %v, created %d times; want it made again", environment, err, fixture.createdCounter)
	}
}

// A canary or live deployment starts the python of this environment, so it is never emptied under a schedule.
func TestPrepareProductEnvironmentNeverChangesTheOneALiveDeploymentRuns(t *testing.T) {
	fixture := newEnvironmentFixture()
	deploymentRepository := deployrepositories.NewDeploymentRepository(fixture.forgeStore)
	deployment := &deploymodels.Deployment{SchemaVersion: 1, Status: deploymodels.DeploymentStatusLive, Framework: "crewai"}
	if err := deploymentRepository.SaveDeployment(deployment); err != nil {
		t.Fatalf("could not save the deployment: %v", err)
	}
	service := build.NewProductEnvironmentService(types.ProductEnvironmentDependencies{
		PythonFinder: fixture.finder, ProcessRunner: fixture.runner, ProjectStore: fixture.projectStore,
		Config:               shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fixture.forgeStore), testutil.DiscardLogger(), testutil.FixedClock()),
		DeploymentRepository: deploymentRepository, Logger: testutil.DiscardLogger(),
	})

	_, err := service.PrepareProductEnvironment(context.Background(), "crewai", yesPrompter())

	var immutableError *deployerrors.ErrDeployedWorkflowImmutable
	if !errors.As(err, &immutableError) {
		t.Errorf("err = %v, want ErrDeployedWorkflowImmutable", err)
	}
	fixture.requireNothingChanged(t)
}
