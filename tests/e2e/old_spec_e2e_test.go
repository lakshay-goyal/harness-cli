//go:build e2e

package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// oldSpecProject runs the x-posting project up to a deployed workflow. The design is an older one: it has no target, as
// before slice 4, and a schema named Record, which slice 8 made an error for a new design.
func oldSpecProject(t *testing.T, workingDirectory string) []string {
	t.Helper()

	waveSixRequireNode(t)
	environment := waveSixDesignedProject(t, workingDirectory)
	oldSpecAddRecordSchema(t, workingDirectory)
	waveSixWriteFixtures(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "build")
	waveSevenWriteDraftEvalSet(t, workingDirectory)
	waveSevenWriteVoiceRubric(t, workingDirectory)
	fixturePath := waveSevenWriteEvalFixture(t, workingDirectory)
	environment = scriptedWaveSevenEnvironment(t, workingDirectory, waveSevenVerifyScript(t), "FORGE_EVAL_LLM_FIXTURE="+fixturePath)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "verify")
	_, runID := waveSixSimulate(t, workingDirectory, environment)
	answersPath := waveFiveWriteAnswers(t, workingDirectory, "accept_answers.json", waveSixAnswersText("yes"))
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "accept", "--run", runID, "--answers", answersPath)
	environment = append(environment, "FORGE_DEPLOYER=fake")
	waveEightScriptUnchangedRecheck(t, workingDirectory)
	waveFiveRunExpecting(t, workingDirectory, environment, 0, "deploy")
	return environment
}

// oldSpecAddRecordSchema gives the picked spec a schema named Record and no target.
func oldSpecAddRecordSchema(t *testing.T, workingDirectory string) {
	t.Helper()

	specRepository := designrepositories.NewSpecRepository(storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge")))
	spec, err := specRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not read the spec: %v", err)
	}
	spec.Target = nil
	spec.Schemas["Record"] = designmodels.JSONSchemaSubset{Type: "object"}
	if err := specRepository.SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
		t.Fatalf("could not edit the spec: %v", err)
	}
}

// oldSpecLiveAfterARollback makes the project look like the state `forge rollback` leaves: spec.yaml and the deployment
// are a later design, and the live pointer names v1.0.0, the version deployed first. `forge update --reinstall` repairs it.
func oldSpecLiveAfterARollback(t *testing.T, workingDirectory string) {
	t.Helper()

	forgeFileStore := storage.NewLocalFileStore(filepath.Join(workingDirectory, ".forge"))
	specRepository := designrepositories.NewSpecRepository(forgeFileStore)
	spec, err := specRepository.FindSpec(designmodels.DefaultSpecPath)
	if err != nil {
		t.Fatalf("could not read the spec: %v", err)
	}
	for nodeIndex := range spec.Nodes {
		if spec.Nodes[nodeIndex].ID == "draft" {
			spec.Nodes[nodeIndex].Retry = &designmodels.RetryPolicy{On: []string{"429"}, Max: 2}
		}
	}
	if err := specRepository.SaveSpec(designmodels.DefaultSpecPath, spec); err != nil {
		t.Fatalf("could not save the later design: %v", err)
	}
	laterSpecHash, err := design.NewSpecService(specRepository, testutil.DiscardLogger()).SpecHash(spec)
	if err != nil {
		t.Fatalf("could not hash the later design: %v", err)
	}
	var record map[string]any
	if err := json.Unmarshal(readForgeFile(t, workingDirectory, filepath.Join("deploy", "deployment.json")), &record); err != nil {
		t.Fatalf("the deployment record is not JSON: %v", err)
	}
	record["status"] = "live"
	record["spec_hash"] = laterSpecHash
	encoded, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(workingDirectory, ".forge", "deploy", "deployment.json"), encoded, 0o644); err != nil {
		t.Fatal(err)
	}
	versionRepository := deployrepositories.NewVersionRepository(forgeFileStore, storage.NewLocalFileStore(workingDirectory))
	now := time.Now().UTC().Truncate(time.Second)
	pointer := &deploymodels.LiveVersionPointer{SchemaVersion: deploymodels.CurrentVersionStoreSchemaVersion, LiveVersion: "v1.0.0", UpdatedAt: now,
		Changes: []deploymodels.LiveVersionChange{{At: now, Kind: deploymodels.LiveVersionChangePromote, ToVersion: "v1.0.0"}}}
	if err := versionRepository.SaveLivePointer(pointer); err != nil {
		t.Fatalf("could not save the live pointer: %v", err)
	}
}

// 012 slice 8 review F01 (D59): a project designed before the target existed, with a schema named Record, built before
// slice 8 and must still build, deploy and be reinstalled after a rollback.
func TestAnOldProjectWithARecordSchemaBuildsAndReinstallsWithTheRealBinary(t *testing.T) {
	workingDirectory := t.TempDir()
	environment := oldSpecProject(t, workingDirectory)
	if specText := string(readForgeFile(t, workingDirectory, "spec.yaml")); !strings.Contains(specText, "Record:") || strings.Contains(specText, "target:") {
		t.Fatalf("the test needs an older spec with a Record schema, got:\n%s", specText)
	}
	oldSpecLiveAfterARollback(t, workingDirectory)
	entries := []map[string]any{}
	for _, node := range waveSixBodyNodes {
		entries = append(entries, waveEightBuilderEntry(node.id, node.kind, node.bodyTS, "sess-reinstall-"+node.id, 0))
	}
	waveEightAppendCoreEntries(t, workingDirectory, entries...)

	standardOutput := waveFiveRunExpecting(t, workingDirectory, environment, 0, "update", "--reinstall")

	if !strings.Contains(standardOutput, "Reinstalled v1.0.0") {
		t.Errorf("expected the reinstall of v1.0.0 in:\n%s", standardOutput)
	}
}
