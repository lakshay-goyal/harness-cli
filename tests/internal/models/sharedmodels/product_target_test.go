package sharedmodels_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/storage"
)

// T1 (S01-003, 004): every file that carries the target leaves the key out when the target is empty, so an old
// file keeps its bytes (and so its hash), and writes the key when the target is set.
func TestEveryModelThatCarriesTheTargetOmitsItWhenEmpty(t *testing.T) {
	target := &sharedmodels.ProductTarget{Framework: "crewai", Hosting: "this_computer"}
	testCases := []struct {
		name         string
		withoutValue any
		withValue    any
	}{
		{"intent", intakemodels.IntentContract{}, intakemodels.IntentContract{Target: target}},
		{"workflow spec", designmodels.WorkflowSpec{}, designmodels.WorkflowSpec{Target: target}},
		{"reference workflow", researchmodels.ReferenceWorkflow{}, researchmodels.ReferenceWorkflow{Target: target}},
		{"gap list", researchmodels.GapList{}, researchmodels.GapList{Target: target}},
		{"build result", buildmodels.BuildResult{}, buildmodels.BuildResult{Target: target}},
		{"simulation run", verifymodels.SimulationRun{}, verifymodels.SimulationRun{Target: target}},
		{"simulation result", verifymodels.SimulationResult{}, verifymodels.SimulationResult{Target: target}},
		{"verify report", verifymodels.VerifyReport{}, verifymodels.VerifyReport{Target: target}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			emptyBytes, emptyErr := json.Marshal(testCase.withoutValue)
			setBytes, setErr := json.Marshal(testCase.withValue)

			if emptyErr != nil || setErr != nil {
				t.Fatalf("marshal: %v, %v", emptyErr, setErr)
			}
			if strings.Contains(string(emptyBytes), `"target"`) {
				t.Errorf("an empty target was written: %s", emptyBytes)
			}
			if !strings.Contains(string(setBytes), `"target":{"framework":"crewai","hosting":"this_computer"}`) {
				t.Errorf("a set target is missing or has the wrong shape: %s", setBytes)
			}
		})
	}
}

// T1: intent.yaml keeps no target line for an old intent, and a target survives a save and a load.
func TestIntentFileWritesTheTargetOnlyWhenItIsSet(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	repository := intakerepositories.NewIntentRepository(fileStore)
	old := &intakemodels.IntentContract{SchemaVersion: intakemodels.CurrentIntentSchemaVersion, Goal: "post"}
	if err := repository.SaveIntent(old); err != nil {
		t.Fatalf("SaveIntent: %v", err)
	}
	oldBytes, err := fileStore.ReadFile("intent.yaml")
	if err != nil {
		t.Fatalf("read: %v", err)
	}

	withTarget := &intakemodels.IntentContract{SchemaVersion: intakemodels.CurrentIntentSchemaVersion, Goal: "post",
		Target: &sharedmodels.ProductTarget{Framework: "n8n", Hosting: "n8n_self_hosted"}}
	saveErr := repository.SaveIntent(withTarget)
	loaded, loadErr := repository.FindIntent()

	if strings.Contains(string(oldBytes), "target") {
		t.Errorf("an old intent got a target line:\n%s", oldBytes)
	}
	if saveErr != nil || loadErr != nil || loaded.Target == nil || loaded.Target.Framework != "n8n" || loaded.Target.Hosting != "n8n_self_hosted" {
		t.Fatalf("loaded target = %+v, errors %v %v; want n8n kept", loaded.Target, saveErr, loadErr)
	}
}
