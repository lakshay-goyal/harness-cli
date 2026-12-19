package app_test

import (
	"os"
	"path/filepath"
	"testing"

	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/testutil"
)

// writeTestFile creates a file and every folder above it.
func writeTestFile(t *testing.T, path string, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("could not create the folder of %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("could not write %s: %v", path, err)
	}
}

// prepareBaselineFolders creates the baseline workspace folders with the live state copied in.
func prepareBaselineFolders(t *testing.T, forgeDirectory string) (string, string) {
	t.Helper()
	projectDirectory := filepath.Join(forgeDirectory, "updates", "current", "baseline", "project")
	workspaceForgeDirectory := filepath.Join(projectDirectory, ".forge")
	if err := os.MkdirAll(workspaceForgeDirectory, 0o755); err != nil {
		t.Fatalf("could not create the baseline folders: %v", err)
	}
	state, err := os.ReadFile(filepath.Join(forgeDirectory, "state.json"))
	if err != nil {
		t.Fatalf("could not read the live state: %v", err)
	}
	writeTestFile(t, filepath.Join(workspaceForgeDirectory, "state.json"), string(state))
	return projectDirectory, workspaceForgeDirectory
}

// F8: baseline environments are linked from live (and from the candidate when live has none), also with Windows-style
// backslash workspace paths.
func TestBaselineWorkspaceLinksEnvironmentsWithWindowsStylePaths(t *testing.T) {
	live, liveProjectDirectory := buildLiveForgeIndexApplication(t, forgeIndexLiveGoal, testutil.DiscardLogger())
	livePythonEnvironment := filepath.Join(liveProjectDirectory, "exports", "python", ".venv")
	writeTestFile(t, filepath.Join(livePythonEnvironment, "bin", "python"), "#!python\n")
	if err := os.MkdirAll(filepath.Join(liveProjectDirectory, "exports", "crewai"), 0o755); err != nil {
		t.Fatal(err)
	}
	candidateProjectDirectory := filepath.Join(live.Config.ForgeDirectory, "updates", "current", "candidate", "project")
	candidateCrewAIEnvironment := filepath.Join(candidateProjectDirectory, "exports", "crewai", ".venv")
	writeTestFile(t, filepath.Join(candidateCrewAIEnvironment, "bin", "python"), "#!python\n")
	baselineProjectDirectory, _ := prepareBaselineFolders(t, live.Config.ForgeDirectory)
	workspace := monitormodels.UpdateWorkspace{
		Name:             "baseline",
		ForgeDirectory:   `updates\current\baseline\project\.forge`,
		ProjectDirectory: `updates\current\baseline\project`,
	}

	if _, err := live.CandidateServicesFactory.OpenWorkspace(workspace, testutil.FixedClock()); err != nil {
		t.Fatalf("OpenWorkspace: %v", err)
	}

	for _, testCase := range []struct {
		name   string
		target string
		source string
	}{
		{name: "live environment", target: filepath.Join(baselineProjectDirectory, "exports", "python", ".venv"), source: livePythonEnvironment},
		{name: "candidate fallback", target: filepath.Join(baselineProjectDirectory, "exports", "crewai", ".venv"), source: candidateCrewAIEnvironment},
	} {
		linkInfo, err := os.Lstat(testCase.target)
		if err != nil || linkInfo.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("%s: expected a symlink at %s, got %v (err=%v)", testCase.name, testCase.target, linkInfo, err)
		}
		linked, err := os.Readlink(testCase.target)
		if err != nil || linked != testCase.source {
			t.Errorf("%s: link = %q, err = %v; want %s", testCase.name, linked, err, testCase.source)
		}
	}
}

// F8: a failed link is an error, not silently ignored.
func TestBaselineWorkspaceReturnsALinkError(t *testing.T) {
	live, liveProjectDirectory := buildLiveForgeIndexApplication(t, forgeIndexLiveGoal, testutil.DiscardLogger())
	writeTestFile(t, filepath.Join(liveProjectDirectory, "exports", "python", ".venv", "bin", "python"), "#!python\n")
	baselineProjectDirectory, _ := prepareBaselineFolders(t, live.Config.ForgeDirectory)
	// A file where the exports folder should be makes MkdirAll of the link target fail.
	writeTestFile(t, filepath.Join(baselineProjectDirectory, "exports", "python"), "not a folder\n")
	workspace := monitormodels.UpdateWorkspace{
		Name:             "baseline",
		ForgeDirectory:   "updates/current/baseline/project/.forge",
		ProjectDirectory: "updates/current/baseline/project",
	}

	if _, err := live.CandidateServicesFactory.OpenWorkspace(workspace, testutil.FixedClock()); err == nil {
		t.Error("OpenWorkspace returned nil error, want the link creation error")
	}
}
