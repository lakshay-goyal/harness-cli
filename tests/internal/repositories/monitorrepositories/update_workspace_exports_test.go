package monitorrepositories_test

import (
	"testing"

	monitorrepositories "harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/storage"
)

// D88: installing a candidate mirrors the product code in exports/ into live, deletes old product files, and keeps
// the live environment (.venv, node_modules) that belongs to this computer.
func TestUpdateInstallMirrorsExportCodeAndKeepsLiveEnvironment(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	projectStore := storage.NewMemoryFileStore()
	workspace := updateWorkspaceTestCandidate()
	repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, projectStore)
	updateWorkspaceTestWrite(t, forgeStore, workspace.ProjectDirectory+"/exports/python/main.py", "# new main\n")
	updateWorkspaceTestWrite(t, forgeStore, workspace.ProjectDirectory+"/exports/python/nodes/draft_body.py", "# new draft\n")
	updateWorkspaceTestWrite(t, forgeStore, workspace.ProjectDirectory+"/exports/python/.venv/bin/python", "candidate env")
	updateWorkspaceTestWrite(t, projectStore, "exports/python/main.py", "# old main\n")
	updateWorkspaceTestWrite(t, projectStore, "exports/python/nodes/old_body.py", "# old node\n")
	updateWorkspaceTestWrite(t, projectStore, "exports/python/.venv/bin/python", "live env")
	updateWorkspaceTestWrite(t, projectStore, "exports/python/.venv/forge-ready.txt", "crewai==1.15.52\n")

	if err := repository.InstallIntoLive(workspace, []string{"draft"}, nil, ""); err != nil {
		t.Fatalf("could not install the candidate: %v", err)
	}
	if got := updateWorkspaceTestRead(t, projectStore, "exports/python/main.py"); got != "# new main\n" {
		t.Errorf("expected the new product code in live, got %q", got)
	}
	if got := updateWorkspaceTestRead(t, projectStore, "exports/python/nodes/draft_body.py"); got != "# new draft\n" {
		t.Errorf("expected the new node body in live, got %q", got)
	}
	if got := updateWorkspaceTestRead(t, projectStore, "exports/python/nodes/old_body.py"); got != "<missing>" {
		t.Errorf("expected the old node body removed, got %q", got)
	}
	if got := updateWorkspaceTestRead(t, projectStore, "exports/python/.venv/bin/python"); got != "live env" {
		t.Errorf("expected the live environment kept, got %q", got)
	}
	if got := updateWorkspaceTestRead(t, projectStore, "exports/python/.venv/forge-ready.txt"); got != "crewai==1.15.52\n" {
		t.Errorf("expected the live ready mark kept, got %q", got)
	}
}
