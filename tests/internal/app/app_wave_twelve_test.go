package app_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"testing"

	app "harness_cli/internal/app"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/config"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// waveTwelveFakeDeployService is a DeployService that does nothing; the tests only look at which value is stored.
type waveTwelveFakeDeployService struct{}

// Deploy is not used by these tests.
func (waveTwelveFakeDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	return nil, errors.New("not used")
}

// Undeploy is not used by these tests.
func (waveTwelveFakeDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	return nil, errors.New("not used")
}

// StartRun is not used by these tests.
func (waveTwelveFakeDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	return deploymodels.RunOutcome{}, errors.New("not used")
}

// DecideRun is not used by these tests.
func (waveTwelveFakeDeployService) DecideRun(ctx context.Context, decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	return deploymodels.RunOutcome{}, errors.New("not used")
}

// waveTwelveRecordingProbeService is a LiveProbeService that does nothing; the test checks it is the wired value.
type waveTwelveRecordingProbeService struct{}

// ProbeLive is not used by these tests.
func (waveTwelveRecordingProbeService) ProbeLive(ctx context.Context, request requests.ProbeRequest) (*deploymodels.LiveProbeRecord, error) {
	return nil, errors.New("not used")
}

// ProbeWorkspace is not used by these tests.
func (waveTwelveRecordingProbeService) ProbeWorkspace(ctx context.Context, target deploymodels.LiveProbeTarget) (*deploymodels.LiveProbeRecord, error) {
	return nil, errors.New("not used")
}

// waveTwelveRequireBuildingError fails the test unless err is an ErrBuildingApplication (exit 1) naming wantPart.
func waveTwelveRequireBuildingError(t *testing.T, err error, wantPart string) {
	t.Helper()

	var buildingError *sharederrors.ErrBuildingApplication
	if !errors.As(err, &buildingError) {
		t.Fatalf("expected an ErrBuildingApplication, got %v", err)
	}
	if buildingError.Part != wantPart {
		t.Errorf("expected the part %q, got %q", wantPart, buildingError.Part)
	}
	if buildingError.ExitCode() != sharederrors.ExitCodeInternalError {
		t.Errorf("expected exit 1, got %d", buildingError.ExitCode())
	}
}

// S85 T14 (R13, E09): a nil monitor service makes addDeployDecorators return a building error and keeps DeployService.
func TestAddDeployDecoratorsWithoutAMonitorServiceReturnsABuildingError(t *testing.T) {
	originalDeployService := waveTwelveFakeDeployService{}
	application := &app.App{Logger: testutil.DiscardLogger(), DeployService: originalDeployService}

	err := app.AddDeployDecorators(application)

	waveTwelveRequireBuildingError(t, err, "post-run monitors")
	if application.DeployService != originalDeployService {
		t.Error("expected App.DeployService to stay unchanged after the failure")
	}
	if application.ProbeDeployService != nil {
		t.Error("expected no ProbeDeployService after the failure")
	}
}

// S85 T14a (R05, D07, E14, E39): newUpdateDependencies carries the live probe service and the App's clock.
func TestNewUpdateDependenciesCarriesTheLiveProbeService(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	projectFileStore := storage.NewMemoryFileStore()
	application, err := app.NewApplication(config.Config{}, forgeFileStore, projectFileStore, testutil.DiscardLogger(), nil, testutil.FixedClock())
	if err != nil {
		t.Fatalf("could not build the application: %v", err)
	}
	builtRepositories := app.NewRepositorySet(forgeFileStore, projectFileStore)

	dependencies := app.NewUpdateDependencies(application, builtRepositories, forgeFileStore)

	if dependencies.LiveProbeService == nil || dependencies.LiveProbeService != application.LiveProbeService {
		t.Errorf("expected the App's live probe service, got %v", dependencies.LiveProbeService)
	}
	if dependencies.CurrentTime == nil || !dependencies.CurrentTime().Equal(testutil.FixedTime) {
		t.Error("expected the update dependencies to use the App's fixed clock")
	}
	recordingProbe := waveTwelveRecordingProbeService{}
	application.LiveProbeService = recordingProbe
	if app.NewUpdateDependencies(application, builtRepositories, forgeFileStore).LiveProbeService != recordingProbe {
		t.Error("expected the field to be the recording probe service")
	}
}

// S85 T45 (R11, E06): with no home folder the contribution settings use a blank home directory.
func TestHomeDirectoryOrBlankIsBlankWhenTheHomeFolderIsUnknown(t *testing.T) {
	t.Setenv("HOME", "")

	if homeDirectory := app.HomeDirectoryOrBlank(); homeDirectory != "" {
		t.Errorf("expected a blank home directory, got %q", homeDirectory)
	}
}

// S85 T46 (R13, E09): addNotificationServices with missing repositories returns a building error naming the monitors.
func TestAddNotificationServicesWithMissingRepositoriesReturnsABuildingError(t *testing.T) {
	application := &app.App{Logger: testutil.DiscardLogger(), CurrentTime: testutil.FixedClock()}

	err := app.AddNotificationServices(application, app.RepositorySet{})

	waveTwelveRequireBuildingError(t, err, "post-run monitors")
	if application.FailureNotificationService != nil || application.FailureNotificationQueryService != nil {
		t.Error("expected no notification service after the failure")
	}
}

// S85 T47 (R13, E08, E09): addLiveProbeService with missing parts returns a building error naming the live probe.
func TestAddLiveProbeServiceWithMissingPartsReturnsABuildingError(t *testing.T) {
	application := &app.App{Logger: testutil.DiscardLogger(), CurrentTime: testutil.FixedClock()}

	err := app.AddLiveProbeService(application, app.RepositorySet{}, storage.NewMemoryFileStore())

	waveTwelveRequireBuildingError(t, err, "live probe")
	if application.LiveProbeService != nil {
		t.Error("expected no live probe service after the failure")
	}
}

// S85 T48 (R11, D14, E22, E23): the contribution task opener returns a task repository for a missing folder with
// spaces in its name, and does not create the folder.
func TestContributionTaskOpenerOpensAMissingFolderWithSpaces(t *testing.T) {
	forgeDirectory := t.TempDir() + "/my forge folder"
	opener := app.ContributionTaskOpener{ForgeDirectory: forgeDirectory}

	taskRepository := opener.Open()

	if taskRepository == nil {
		t.Fatal("expected a task repository")
	}
	if _, statError := os.Stat(forgeDirectory); !errors.Is(statError, fs.ErrNotExist) {
		t.Errorf("expected the folder not to be created, got %v", statError)
	}
}

// S85 T13 (R12, E05, D12): with a bad fix budget the plain and the no-research fix loops are the same stand-in with the same error.
func TestABadFixBudgetGivesBothFixLoopsTheSameStandIn(t *testing.T) {
	t.Setenv("FORGE_CORE", "scripted")
	t.Setenv("FORGE_DEPLOYER", "fake")
	t.Setenv("FORGE_FIX_MAX_TRIES", "99")

	application, err := app.NewApplication(config.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger(), nil, testutil.FixedClock())

	if err != nil {
		t.Fatalf("expected the application to build, got %v", err)
	}
	plainStandIn, plainIsStandIn := application.FixLoopService.(app.UnavailableFixLoopService)
	ablatedStandIn, ablatedIsStandIn := application.NoResearchServices.FixLoopService.(app.UnavailableFixLoopService)
	if !plainIsStandIn || !ablatedIsStandIn {
		t.Fatalf("expected both fix loops to be the stand-in, got %T and %T", application.FixLoopService, application.NoResearchServices.FixLoopService)
	}
	if plainStandIn.Reason == nil || ablatedStandIn.Reason == nil || plainStandIn.Reason.Error() != ablatedStandIn.Reason.Error() {
		t.Errorf("expected the same error, got %v and %v", plainStandIn.Reason, ablatedStandIn.Reason)
	}
}
