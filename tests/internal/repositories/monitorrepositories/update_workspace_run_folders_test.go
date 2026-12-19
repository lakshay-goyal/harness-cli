package monitorrepositories_test

import (
	"path/filepath"
	"testing"

	monitorrepositories "harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/repositories/researchrepositories"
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

// The candidate keeps the live runs/index.jsonl order, so a work file's newest run is the run that wrote it last
// even when two run ids share one second and the later run's random suffix sorts first by name.
func TestUpdateWorkspaceCopyLiveKeepsRunIndexOrderForNewestWorkFile(t *testing.T) {
	root := t.TempDir()
	forgeStore := storage.NewLocalFileStore(filepath.Join(root, ".forge"))
	projectStore := storage.NewLocalFileStore(filepath.Join(root, "project"))
	earlierRunID := "run-20261201T090000-zzzzzz"
	laterRunID := "run-20261201T090000-aaaaaa"
	updateWorkspaceTestWrite(t, forgeStore, "state.json", `{"schema_version":2}`)
	updateWorkspaceTestWrite(t, forgeStore, "intent.yaml", "intent: live")
	updateWorkspaceTestWrite(t, forgeStore, "spec.yaml", "id: live")
	updateWorkspaceTestWrite(t, forgeStore, "runs/index.jsonl", earlierRunID+"\n"+laterRunID+"\n")
	updateWorkspaceTestWrite(t, forgeStore, "runs/"+earlierRunID+"/work/research/gaps.json", `{"schema_version":1,"gaps":[{"id":"G1","decision":"pending"}]}`)
	updateWorkspaceTestWrite(t, forgeStore, "runs/"+laterRunID+"/work/research/gaps.json", `{"schema_version":1,"gaps":[{"id":"G1","decision":"adopted"}]}`)
	workspace := updateWorkspaceTestCandidate()
	repository := monitorrepositories.NewUpdateWorkspaceRepository(forgeStore, projectStore)

	if _, err := repository.CopyLive(workspace, nil); err != nil {
		t.Fatalf("CopyLive: %v", err)
	}
	candidateStore := storage.NewLocalFileStore(filepath.Join(root, ".forge", workspace.ForgeDirectory))
	savedIndex, err := candidateStore.ReadFile("runs/index.jsonl")
	if err != nil || string(savedIndex) != earlierRunID+"\n"+laterRunID+"\n" {
		t.Fatalf("candidate runs/index.jsonl = %q (%v), want the live index order", savedIndex, err)
	}
	gapList, err := researchrepositories.NewResearchRepository(candidateStore, "run-20261201T100000-ffffff").FindGaps()
	if err != nil {
		t.Fatalf("FindGaps in the candidate: %v", err)
	}
	if len(gapList.Gaps) != 1 || gapList.Gaps[0].Decision != "adopted" {
		t.Fatalf("candidate gaps = %+v, want the later run's adopted gap", gapList.Gaps)
	}
}
