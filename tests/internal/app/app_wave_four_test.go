package app_test

import (
	"errors"
	"testing"

	app "harness_cli/internal/app"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/config"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// S36 R03: a bad FORGE_NODE_COMMAND stops start-up with ErrBuildingApplication (exit 1) that names the setting.
func TestWaveFourBuildAppWithBadNodeCommandReturnsErrBuildingApplication(t *testing.T) {
	t.Setenv(config.NodeCommandEnvName, "node\nrm")

	_, err := app.NewAppWithDependencies(types.Config{}, storage.NewMemoryFileStore(), storage.NewMemoryFileStore(), testutil.DiscardLogger())

	var buildingError *sharederrors.ErrBuildingApplication
	if !errors.As(err, &buildingError) {
		t.Fatalf("expected ErrBuildingApplication, got %v", err)
	}
	if buildingError.Part != config.NodeCommandEnvName {
		t.Errorf("expected part %q, got %q", config.NodeCommandEnvName, buildingError.Part)
	}
	if buildingError.ExitCode() != 1 {
		t.Errorf("expected exit code 1, got %d", buildingError.ExitCode())
	}
}
