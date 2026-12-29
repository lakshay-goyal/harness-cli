//go:build e2e

package e2e

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"harness_cli/internal/storage"
)

// SE-3 (feature 013): another Forge window works on a phase of the project all the time. forge update and its --abort
// undeploy the live workflow and deploy again, and neither may end with nothing deployed.
func TestUpdateDeploysAgainWhileAnotherWindowWorks(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveEightDeployedProjectWithProposal(t, workingDirectory)
	release, err := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge")).TryLockFile("phase.lock")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = release() })

	for _, argument := range []string{"also post to LinkedIn", "--abort"} {
		waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", argument)

		var deployment struct {
			Status string `json:"status"`
		}
		if err := json.Unmarshal(readForgeFile(t, workingDirectory, filepath.Join("deploy", "deployment.json")), &deployment); err != nil {
			t.Fatal(err)
		}
		if deployment.Status != "canary" {
			t.Errorf("after update %s: expected a canary deployment, got %q", argument, deployment.Status)
		}
	}
}
