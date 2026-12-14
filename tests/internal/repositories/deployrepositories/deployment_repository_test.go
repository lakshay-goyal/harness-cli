package deployrepositories_test

import (
	"errors"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"time"

	deployrepositories "harness_cli/internal/repositories/deployrepositories"

	"harness_cli/internal/apperrors/deployerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// deployDeploymentFile is where the deployment repository keeps the deployment.
const deployDeploymentFile = "deploy/deployment.json"

// deployExampleDeployment is the §4.2 deployment.json example as a model.
func deployExampleDeployment() *deploymodels.Deployment {
	lastFireAt := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	return &deploymodels.Deployment{
		SchemaVersion:      deploymodels.CurrentDeploymentSchemaVersion,
		Target:             deploymodels.DeployTargetLocalCron,
		Scheduler:          "crontab",
		EntryID:            "forge-1a2b3c4d5e6f",
		Status:             deploymodels.DeploymentStatusCanary,
		SpecHash:           strings.Repeat("9f", 32),
		IntentHash:         strings.Repeat("4b", 32),
		Autonomy:           "L2",
		CanaryRunsRequired: 3,
		GoodCanaryRuns:     1,
		Schedule:           "0 9,13,18 * * 1-5",
		TimeZone:           "Europe/Berlin",
		ScheduleMode:       deploymodels.ScheduleModeCalendar,
		InstalledSchedule:  "0 9,13,18 * * 1-5",
		Command:            []string{"/usr/local/bin/forge", "runs", "start", "--scheduled"},
		DeployedAt:         time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC),
		LastFireAt:         &lastFireAt,
		RequiredSecrets:    []string{"ANTHROPIC_API_KEY", "X_API_TOKEN"},
	}
}

// T02 (R34, R35; finder E42): save then find gives the same deployment; a missing file is fs.ErrNotExist; bad JSON or
// a missing schema_version is ErrDeployFileCorrupt naming the file; version 2 is ErrUnsupportedDeployFileVersion;
// a failing store comes back as the raw error.
func TestDeploymentRepositoryRoundTripsAndRejectsBadFiles(t *testing.T) {
	t.Run("round trip", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		repository := deployrepositories.NewDeploymentRepository(fileStore)

		saveError := repository.SaveDeployment(deployExampleDeployment())
		foundDeployment, findError := repository.FindDeployment()

		if saveError != nil || findError != nil {
			t.Fatalf("expected no errors, got %v and %v", saveError, findError)
		}
		if !reflect.DeepEqual(foundDeployment, deployExampleDeployment()) {
			t.Errorf("expected the saved deployment back, got %+v", foundDeployment)
		}
		data, err := fileStore.ReadFile(deployDeploymentFile)
		if err != nil || !strings.Contains(string(data), `"entry_id"`) || !strings.Contains(string(data), `"schema_version"`) {
			t.Errorf("expected %s with snake_case keys, got %s (%v)", deployDeploymentFile, data, err)
		}
		if !strings.Contains(repository.StorageLocation(), deployDeploymentFile) {
			t.Errorf("expected the location to name %s, got %q", deployDeploymentFile, repository.StorageLocation())
		}
	})

	t.Run("missing", func(t *testing.T) {
		repository := deployrepositories.NewDeploymentRepository(storage.NewMemoryFileStore())

		_, err := repository.FindDeployment()

		if !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("expected fs.ErrNotExist, got %v", err)
		}
	})

	corruptCases := []struct {
		name    string
		content string
	}{
		{name: "not JSON", content: "{"},
		{name: "no schema_version", content: `{"status":"canary"}`},
		{name: "schema_version 0", content: `{"schema_version":0,"status":"canary"}`},
	}
	for _, corruptCase := range corruptCases {
		t.Run(corruptCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if err := fileStore.WriteFile(deployDeploymentFile, []byte(corruptCase.content)); err != nil {
				t.Fatalf("could not write the file: %v", err)
			}

			_, err := deployrepositories.NewDeploymentRepository(fileStore).FindDeployment()

			var corruptError *deployerrors.ErrDeployFileCorrupt
			if !errors.As(err, &corruptError) || corruptError.File != deployDeploymentFile {
				t.Fatalf("expected ErrDeployFileCorrupt naming %s, got %v", deployDeploymentFile, err)
			}
			if sharederrors.ExitCodeFor(err) != sharederrors.ExitCodeInternalError {
				t.Errorf("expected exit code 1, got %d", sharederrors.ExitCodeFor(err))
			}
		})
	}

	t.Run("newer version", func(t *testing.T) {
		fileStore := storage.NewMemoryFileStore()
		if err := fileStore.WriteFile(deployDeploymentFile, []byte(`{"schema_version":2,"status":"canary"}`)); err != nil {
			t.Fatalf("could not write the file: %v", err)
		}

		_, err := deployrepositories.NewDeploymentRepository(fileStore).FindDeployment()

		var versionError *deployerrors.ErrUnsupportedDeployFileVersion
		if !errors.As(err, &versionError) || versionError.Found != 2 || versionError.Supported != 1 {
			t.Errorf("expected ErrUnsupportedDeployFileVersion 2 > 1, got %v", err)
		}
	})

	t.Run("failing store", func(t *testing.T) {
		repository := deployrepositories.NewDeploymentRepository(testutil.FailingFileStore{})

		err := repository.SaveDeployment(deployExampleDeployment())

		if !errors.Is(err, testutil.ErrDiskFull) {
			t.Errorf("expected the raw store error, got %v", err)
		}
	})
}
