package verify_test

import (
	"context"
	"strings"
	"testing"
)

// T2: recorded judge/sim-inputs inputs that contain a secret never carry it into an eval case (D44).
func TestSimInputsSecretIsRemovedFromEvalCases(t *testing.T) {
	rig := newLabelEvalXPostingRig(t)
	rig.writeLabels(t, labelEvalLabel("S05", labelEvalFireRunID))
	secretInput := `{"row":{"row_id":"` + labelEvalVisibleRowID + `","text":"key ` + labelEvalSecret() + `","link":"https://example.com/r9","status":"queued"}}`
	rig.writeNodeInputs(t, labelEvalSimulationRunID, labelEvalFireRunID,
		labelEvalRecordedLine(labelEvalFireRunID, "draft", secretInput),
		labelEvalRecordedLine(labelEvalFireRunID, "publish", labelEvalShownOutput))

	if _, err := rig.service().ExtendEvalSets(context.Background()); err != nil {
		t.Fatalf("ExtendEvalSets: %v", err)
	}
	for _, path := range rig.writtenPaths() {
		data, readErr := rig.projectStore.MemoryFileStore.ReadFile(path)
		if readErr != nil {
			data, readErr = rig.forgeStore.MemoryFileStore.ReadFile(path)
		}
		if readErr == nil && strings.Contains(string(data), labelEvalSecret()) {
			t.Errorf("eval file %s holds the secret from sim-inputs", path)
		}
	}
	if strings.Contains(rig.logs.String(), labelEvalSecret()) {
		t.Errorf("logs hold the secret from sim-inputs: %s", rig.logs.String())
	}
}
