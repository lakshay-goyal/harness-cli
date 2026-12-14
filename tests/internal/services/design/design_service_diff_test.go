package design_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
)

// designSaveVariantWithSpec saves a variant whose spec was edited by change before its files were written.
func designSaveVariantWithSpec(t *testing.T, harness *designTestHarness, letter string, total float64, change func(spec *designmodels.WorkflowSpec)) {
	t.Helper()

	spec := designTestSpec(t, letter)
	change(spec)
	requireNoError(t, designrepositories.NewSpecRepository(harness.memoryStore).SaveSpec("variants/"+letter+"/spec.yaml", spec), "arrange spec")
	harness.saveVariantFilesForSpec(t, letter, total, 0)
}

// designDiffDifferentSpecs changes b against a: draft's prompt, publish's human and rate_limit,
// record removed and monitor_replies added after publish.
func designDiffDifferentSpecs(spec *designmodels.WorkflowSpec) {
	spec.Nodes[1].Prompt = "prompts/draft.md@4"
	spec.Nodes[4].Human = &designmodels.HumanGate{When: "run_index < 10", Channel: "email", Timeout: "4h"}
	spec.Nodes[4].RateLimit = "research://claims/C9"
	spec.Nodes = append(spec.Nodes[:5], designmodels.SpecNode{ID: "monitor_replies", Kind: designmodels.NodeKindCheck, Rules: []string{"reply_rate"}})
	spec.Edges = [][2]string{{"next_post", "draft"}, {"draft", "guard"}, {"guard", "approve"}, {"approve", "publish"}, {"publish", "monitor_replies"}}
}

// T37 (R22, E40, E41, edge cases E-49, E-50): diff lists node and edge differences in spec order with sorted field names.
func TestDiffVariantsListsNodeAndEdgeDifferences(t *testing.T) {
	t.Run("different specs", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		harness.saveVariant(t, designmodels.VariantLetterA, 0.81, 0)
		designSaveVariantWithSpec(t, harness, designmodels.VariantLetterB, 0.88, designDiffDifferentSpecs)

		diff, err := harness.newService().DiffVariants(designmodels.VariantLetterA, designmodels.VariantLetterB)

		requireNoError(t, err, "DiffVariants")
		if diff.Left.Record.Letter != "a" || diff.Right.Record.Letter != "b" || diff.Left.Spec == nil || diff.Right.Score.Total != 0.88 {
			t.Errorf("expected both variants loaded completely, got %+v and %+v", diff.Left.Record, diff.Right.Record)
		}
		if strings.Join(diff.NodesOnlyInLeft, ",") != "record" || strings.Join(diff.NodesOnlyInRight, ",") != "monitor_replies" {
			t.Errorf("unexpected node lists %v and %v", diff.NodesOnlyInLeft, diff.NodesOnlyInRight)
		}
		expectedChanges := []designmodels.NodeFieldChange{{NodeID: "draft", Fields: []string{"prompt"}}, {NodeID: "publish", Fields: []string{"human", "rate_limit"}}}
		if len(diff.ChangedNodes) != len(expectedChanges) {
			t.Fatalf("expected changes %+v, got %+v", expectedChanges, diff.ChangedNodes)
		}
		for index, expected := range expectedChanges {
			actual := diff.ChangedNodes[index]
			if actual.NodeID != expected.NodeID || strings.Join(actual.Fields, ",") != strings.Join(expected.Fields, ",") {
				t.Errorf("change %d: expected %+v, got %+v", index, expected, actual)
			}
		}
		if strings.Join(diff.EdgesOnlyInLeft, ",") != "publish->record" || strings.Join(diff.EdgesOnlyInRight, ",") != "publish->monitor_replies" {
			t.Errorf("unexpected edge lists %v and %v", diff.EdgesOnlyInLeft, diff.EdgesOnlyInRight)
		}
		if harness.touches != 0 || len(harness.callOrder) != 0 {
			t.Errorf("expected diff to change no file and no phase, got %d writes and %q", harness.touches, harness.callOrder)
		}
	})

	t.Run("equal specs", func(t *testing.T) {
		harness := newDesignTestHarness(t)
		harness.saveVariant(t, designmodels.VariantLetterA, 0.81, 0)
		harness.saveVariant(t, designmodels.VariantLetterB, 0.88, 0)

		diff, err := harness.newService().DiffVariants(designmodels.VariantLetterA, designmodels.VariantLetterB)

		requireNoError(t, err, "DiffVariants")
		encoded, err := json.Marshal(diff)
		requireNoError(t, err, "marshal diff")
		for _, field := range []string{"nodes_only_in_left", "nodes_only_in_right", "changed_nodes", "edges_only_in_left", "edges_only_in_right"} {
			if !strings.Contains(string(encoded), `"`+field+`":[]`) {
				t.Errorf("expected %s to be an empty list, got %s", field, encoded)
			}
		}
	})
}

// T38 (R22, E39, E31, edge cases E-47, E-48): the same letter twice, a bad letter or a missing variant is refused.
func TestDiffVariantsRejectsSameOrMissingLetters(t *testing.T) {
	testCases := []struct {
		name         string
		left         string
		right        string
		exitCode     int
		errorCode    string
		invalidField string
		expectedPath string
	}{
		{name: "same letter", left: "a", right: "a", exitCode: sharederrors.ExitCodeInvalidInput, errorCode: "invalid_input", invalidField: "variants"},
		{name: "bad left letter", left: "d", right: "a", exitCode: sharederrors.ExitCodeInvalidInput, errorCode: "invalid_input", invalidField: "variant"},
		{name: "bad right letter", left: "a", right: "B", exitCode: sharederrors.ExitCodeInvalidInput, errorCode: "invalid_input", invalidField: "variant"},
		{name: "missing c", left: "a", right: "c", exitCode: sharederrors.ExitCodeNotFound, errorCode: "variant_not_found", expectedPath: "variants/c/variant.json"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			harness.saveVariant(t, designmodels.VariantLetterA, 0.81, 0)
			harness.saveVariant(t, designmodels.VariantLetterB, 0.88, 0)

			_, err := harness.newService().DiffVariants(testCase.left, testCase.right)

			assertExitCodeAndErrorCode(t, err, testCase.exitCode, testCase.errorCode)
			if testCase.invalidField != "" {
				_ = requireInvalidInputField(t, err, testCase.invalidField)
			}
			designRequirePathInError(t, err, testCase.expectedPath)
		})
	}
}
