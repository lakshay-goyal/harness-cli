package monitor_test

import (
	"errors"
	"testing"

	monitor "harness_cli/internal/services/monitor"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Branch review B06: a workspace folder that is blank, absolute, FORGE_DIR itself or leaves FORGE_DIR is refused
// (ErrInvalidInput, exit 2) before the candidate factory is called; a folder inside FORGE_DIR is opened.
func TestOpenWorkspaceRefusesFoldersOutsideTheForgeFolder(t *testing.T) {
	testCases := []struct {
		name            string
		forgeDirectory  string
		projectFolder   string
		expectedRefused bool
	}{
		{name: "inside", forgeDirectory: "updates/current/candidate/forge", projectFolder: "updates/current/candidate/project", expectedRefused: false},
		{name: "blank", forgeDirectory: "", projectFolder: "updates/current/candidate/project", expectedRefused: true},
		{name: "absolute", forgeDirectory: "/etc", projectFolder: "updates/current/candidate/project", expectedRefused: true},
		{name: "the Forge folder itself", forgeDirectory: "updates/current/candidate/forge", projectFolder: ".", expectedRefused: true},
		{name: "leaves the Forge folder", forgeDirectory: "updates/../../outside", projectFolder: "updates/current/candidate/project", expectedRefused: true},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			callOrder := []string{}
			factory := newUpdateFakeCandidateFactory(storage.NewMemoryFileStore(), &callOrder)
			service := &monitor.UpdateServiceImpl{Dependencies: types.UpdateDependencies{CandidateFactory: factory, Logger: testutil.DiscardLogger()}}
			workspace := monitormodels.UpdateWorkspace{Name: "candidate", ForgeDirectory: testCase.forgeDirectory, ProjectDirectory: testCase.projectFolder}

			_, err := service.OpenWorkspace(workspace, testutil.FixedClock())

			var invalidInput *sharederrors.ErrInvalidInput
			if errors.As(err, &invalidInput) != testCase.expectedRefused {
				t.Fatalf("expected refused %v, got %v", testCase.expectedRefused, err)
			}
			if testCase.expectedRefused && len(factory.opens) != 0 {
				t.Errorf("expected the factory never called, got %d opens", len(factory.opens))
			}
			if !testCase.expectedRefused && len(factory.opens) != 1 {
				t.Errorf("expected one open, got %d", len(factory.opens))
			}
		})
	}
}
