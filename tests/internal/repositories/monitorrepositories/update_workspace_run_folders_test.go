package monitorrepositories_test

import (
	"testing"

	monitorrepositories "harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/storage"
)

// B5: update copies and installs the new-layout work of a real run id, not only runs/current.
func TestUpdateWorkspaceCopiesAndInstallsRealRunWork(t *testing.T) {
	forgeStore := storage.NewMemoryFileStore()
	projectStore := storage.NewMemoryFileStore()
	const runID = "run-20261201T090000-a1b2c3"
	liveForge := map[string]string{
		"state.json":  `{"schema_version":2}`,
		"intent.yaml": "intent: live",
		"spec.yaml":   "id: live",
		"runs/" + runID + "/work/research/claims.jsonl":                `{"id":"C1"}` + "\n",
		"runs/" + runID + "/work/research/reference.json":              `{"schema_version":1,"steps":[]}`,
		"runs/" + runID + "/work/research/gaps.json":                   `{"schema_version":1,"gaps":[]}`,
		"runs/" + runID + "/work/research/facet_outputs/platform.json": `{"schema_version":1}`,
		"runs/" + runID + "/work/variants/a/spec.yaml":                 "version: 1",
		"runs/" + runID + "/work/variants/b/spec.yaml":                 "version: 1",
		"runs/" + runID + "/work/variants/c/spec.yaml":                 "version: 1",
		"runs/" + runID + "/work/traceability.json":                    `{"schema_version":1,"criteria":[]}`,
		"runs/" + runID + "/work/data_handling.json":                   `{"schema_version":1}`,
	}
	for path, content := range liveForge {
		updateWorkspaceTestWrite(t, forgeStore, path, content)
	}
	updateWorkspaceTestWrite(t, projectStore, "package.json", `{"name":"x"}`)
	repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, projectStore)
	workspace := updateWorkspaceTestCandidate()
	prefix := updateWorkspaceTestCandidateForge + "/"
	updateWorkspaceTestWrite(t, forgeStore, prefix+"runs/"+runID+"/work/leftover.txt", "left")
	updateWorkspaceTestWrite(t, forgeStore, prefix+"runs/current/work/research/claims.jsonl", `{"id":"OLD"}`+"\n")

	workspace, err := repository.CopyLive(workspace, nil)
	if err != nil {
		t.Fatalf("CopyLive: %v", err)
	}
	for path, content := range liveForge {
		if path == "state.json" || path == "intent.yaml" || path == "spec.yaml" {
			continue
		}
		if got := updateWorkspaceTestRead(t, forgeStore, prefix+path); got != content {
			t.Errorf("workspace %s = %q, want %q", path, got, content)
		}
	}
	if got := updateWorkspaceTestRead(t, forgeStore, prefix+"runs/"+runID+"/work/leftover.txt"); got != "<missing>" {
		t.Errorf("leftover run work = %q, want swept", got)
	}
	if got := updateWorkspaceTestRead(t, forgeStore, prefix+"runs/current/work/research/claims.jsonl"); got != "<missing>" {
		t.Errorf("old current work = %q, want swept", got)
	}

	// Candidate changes traceability and data handling; install should replace the live files under the real run id.
	updateWorkspaceTestWrite(t, forgeStore, prefix+"runs/"+runID+"/work/traceability.json", `{"schema_version":1,"criteria":[1]}`)
	updateWorkspaceTestWrite(t, forgeStore, prefix+"runs/"+runID+"/work/data_handling.json", `{"schema_version":1,"changed":true}`)
	if err := repository.InstallIntoLive(workspace, nil, nil, ""); err != nil {
		t.Fatalf("InstallIntoLive: %v", err)
	}
	if got := updateWorkspaceTestRead(t, forgeStore, "runs/"+runID+"/work/traceability.json"); got != `{"schema_version":1,"criteria":[1]}` {
		t.Errorf("live traceability = %q, want candidate copy", got)
	}
	if got := updateWorkspaceTestRead(t, forgeStore, "runs/"+runID+"/work/data_handling.json"); got != `{"schema_version":1,"changed":true}` {
		t.Errorf("live data handling = %q, want candidate copy", got)
	}
}
