//go:build e2e

package e2e

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/app"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// D112 (2A-1): while a whole `forge update` runs, another process counts a cost and a Codex call. After the install, and
// after the abort, state.json has both, and every model call of the update itself.
func TestUpdateKeepsEveryCostWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := waveEightDeployedProjectWithProposal(t, workingDirectory)
	forgeDirectory := filepath.Join(workingDirectory, ".forge")
	before := readProjectState(t, forgeDirectory)
	liveEventsBefore := costOfEventLog(t, forgeDirectory)

	counted := make(chan error, 1)
	go func() { counted <- countWhileUpdateBuilds(workingDirectory) }()
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", "also post to LinkedIn")
	if err := <-counted; err != nil {
		t.Fatal(err)
	}

	// The candidate writes its own event log, so the update's model calls are in two files.
	candidateDirectory := filepath.Join(forgeDirectory, "updates", "current", "candidate", "project", ".forge")
	updateCost := costOfEventLog(t, forgeDirectory) - liveEventsBefore + costOfEventLog(t, candidateDirectory)
	if costOfEventLog(t, candidateDirectory) == 0 {
		t.Fatal("expected the candidate's builder to cost something, or this test proves nothing")
	}
	expectedCost := before.BuildCostUSD + 1 + updateCost
	for _, command := range []string{"install", "--abort"} {
		if command == "--abort" {
			waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", "--abort")
		}
		after := readProjectState(t, forgeDirectory)
		if math.Abs(after.BuildCostUSD-expectedCost) > 0.000001 || after.CodexCalls != before.CodexCalls+1 || after.CodexTokens != before.CodexTokens+300 {
			t.Errorf("after %s: expected $%f, %d Codex calls and %d tokens, got $%f, %d and %d", command, expectedCost,
				before.CodexCalls+1, before.CodexTokens+300, after.BuildCostUSD, after.CodexCalls, after.CodexTokens)
		}
	}
}

// countWhileUpdateBuilds waits until the update builds its candidate and then counts $1.00 and one Codex call, with the
// store and the services of a second process.
func countWhileUpdateBuilds(workingDirectory string) error {
	forgeDirectory := filepath.Join(workingDirectory, ".forge")
	deadline := time.Now().Add(5 * time.Minute)
	for !updateHasStatus(forgeDirectory, "building", "verifying") {
		if time.Now().After(deadline) {
			return errors.New("the update never built its candidate")
		}
		time.Sleep(5 * time.Millisecond)
	}
	otherProcess, err := app.NewAppWithDependencies(types.Config{ProjectDirectory: workingDirectory, ForgeDirectory: forgeDirectory},
		storage.NewLocalFileStore(forgeDirectory), storage.NewLocalFileStore(workingDirectory), testutil.DiscardLogger())
	if err != nil {
		return err
	}
	if err := otherProcess.PhaseService.AddBuildCost(1, false); err != nil {
		return err
	}
	return otherProcess.PhaseService.AddCodexUsage(300)
}

// updateHasStatus reports whether the running update has one of the statuses.
func updateHasStatus(forgeDirectory string, statuses ...string) bool {
	record, err := os.ReadFile(filepath.Join(forgeDirectory, "updates", "current", "update.json"))
	if err != nil {
		return false // it has not started yet
	}
	for _, status := range statuses {
		if strings.Contains(string(record), `"status": "`+status+`"`) {
			return true
		}
	}
	return false
}

// readProjectState loads state.json of a Forge folder.
func readProjectState(t *testing.T, forgeDirectory string) *sharedmodels.ProjectState {
	t.Helper()
	state, err := sharedrepositories.NewProjectRepository(storage.NewLocalFileStore(forgeDirectory)).FindProjectState()
	if err != nil {
		t.Fatal(err)
	}
	return state
}

// costOfEventLog adds the costs of every finished run in the event log of a Forge folder.
func costOfEventLog(t *testing.T, forgeDirectory string) float64 {
	t.Helper()
	events, err := sharedrepositories.NewEventRepository(storage.NewLocalFileStore(forgeDirectory)).ListEvents()
	if err != nil {
		t.Fatal(err)
	}
	total := 0.0
	for _, event := range events {
		if event.Type != eventadapters.EventTypeRunFinished {
			continue
		}
		var finishedRun types.RunFinishedData
		if err := json.Unmarshal(event.Data, &finishedRun); err != nil {
			t.Fatal(err)
		}
		total += finishedRun.Usage.CostUSD
	}
	return total
}
