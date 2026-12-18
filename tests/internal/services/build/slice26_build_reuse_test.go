package build_test

import (
	"bytes"
	"reflect"
	"testing"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/services/build"
)

// T2: after one step of the design changes, the other steps keep the same marked code and are reused.
func TestSlice26BuildKeepsUnchangedStepCodeAfterOneNodeChanges(t *testing.T) {
	spec := buildServiceXPostingSpec()
	draftHash := build.NodeSpecHash(spec, spec.Nodes[1])
	guardHash := build.NodeSpecHash(spec, spec.Nodes[2])
	fixture := newBuildServiceFixture(t, spec)
	fixture.markBody(t, "draft", draftHash)
	fixture.markBody(t, "guard", guardHash)
	guardBefore, err := fixture.memoryStore.ReadFile(build.NodeBodyPath("guard"))
	if err != nil {
		t.Fatal(err)
	}
	spec.Nodes[1].Prompt = "prompts/draft.md@4"

	result, runErr := fixture.run()

	if runErr != nil {
		t.Fatalf("unexpected error: %v", runErr)
	}
	if !reflect.DeepEqual(fixture.coreAdapter.requestNodeIDs, []string{"draft"}) {
		t.Errorf("expected only the changed draft rebuilt, got %v", fixture.coreAdapter.requestNodeIDs)
	}
	if buildServiceNodeRecord(t, result, "guard").Action != buildmodels.NodeBuildReused {
		t.Errorf("expected the unchanged guard reused, got %+v", buildServiceNodeRecord(t, result, "guard"))
	}
	guardAfter, readErr := fixture.memoryStore.ReadFile(build.NodeBodyPath("guard"))
	if readErr != nil || !bytes.Equal(guardAfter, guardBefore) {
		t.Errorf("expected the unchanged guard file byte-for-byte the same")
	}
}
