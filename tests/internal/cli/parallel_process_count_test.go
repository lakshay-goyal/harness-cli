package cli_test

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"harness_cli/internal/app"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// D102 point 6: two Forge processes that work in one project at the same time lose no Codex call and no cost. Each App
// has its own store on the real folder, like its own process.
func TestParallelProcessesLoseNoCodexCallAndNoCost(t *testing.T) {
	const runsPerProcess = 25
	projectDirectory := t.TempDir()
	forgeDirectory := filepath.Join(projectDirectory, ".forge")
	newProcess := func() *app.App {
		application, err := app.NewAppWithDependencies(types.Config{ProjectDirectory: projectDirectory, ForgeDirectory: forgeDirectory},
			storage.NewLocalFileStore(forgeDirectory), storage.NewLocalFileStore(projectDirectory), testutil.DiscardLogger())
		if err != nil {
			t.Fatal(err)
		}
		return application
	}
	firstProcess := newProcess()
	if result := runForge(firstProcess, "init", "demo", "--goal", "post to X"); result.exitCode != 0 {
		t.Fatalf("init failed: %s", result.errorOutput)
	}

	var processes sync.WaitGroup
	for runID, process := range map[string]*app.App{"run-a": firstProcess, "run-b": newProcess()} {
		processes.Add(1)
		go func() {
			defer processes.Done()
			for range runsPerProcess {
				emitPaidRunAndCodexCall(t, process, runID)
			}
		}()
	}
	processes.Wait()

	status := runForge(firstProcess, "status")
	if !strings.Contains(status.standardOutput, "Build cost: $25.00\nCodex: 50 calls, 6,000 tokens, no price\n") {
		t.Errorf("expected every cost and every Codex call, got\n%s%s", status.standardOutput, status.errorOutput)
	}
}
