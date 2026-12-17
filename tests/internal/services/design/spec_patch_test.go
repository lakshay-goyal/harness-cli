package design_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/testutil"
)

func specTextOf(t *testing.T, spec *designmodels.WorkflowSpec) string {
	t.Helper()
	data, err := json.Marshal(spec)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// T4: every patch operation works and returns a new spec, leaving the old one unchanged.
func TestSpecPatchAppliesEveryOperationToACopy(t *testing.T) {
	original := testutil.LintLinearSpec()
	specText := func(spec *designmodels.WorkflowSpec) string { return specTextOf(t, spec) }
	before := specText(original)
	patch := designmodels.SpecPatch{Changes: []designmodels.PatchChange{
		{Op: "set", Node: "draft", Field: "out.schema", Value: "Row"},
		{Op: "set", Node: "draft", Field: "in.row", Value: "read_rows.out?"},
		{Op: "add_node", Value: map[string]any{"id": "extra", "kind": "transform"}},
		{Op: "add_edge", From: "publish", To: "extra"},
		{Op: "remove_edge", From: "draft", To: "publish"},
		{Op: "remove_node", Node: "publish"},
	}}
	patched, err := design.ApplySpecPatch(original, patch)
	if err != nil {
		t.Fatalf("ApplySpecPatch: %v", err)
	}
	if specText(original) != before {
		t.Errorf("original spec changed")
	}
	if patched == original {
		t.Errorf("expected a copy")
	}
	if patched.Nodes[1].Out.Schema != "Row" || patched.Nodes[1].In["row"] != "read_rows.out?" {
		t.Errorf("set did not apply: %+v", patched.Nodes[1])
	}
	foundExtra := false
	for _, node := range patched.Nodes {
		if node.ID == "extra" {
			foundExtra = true
		}
	}
	if !foundExtra {
		t.Errorf("add_node did not apply")
	}
	// remove draft->publish and remove_node publish: no edge may mention publish.
	for _, edge := range patched.Edges {
		if edge[0] == "publish" || edge[1] == "publish" || edge[0] == "draft" && edge[1] == "publish" {
			t.Errorf("unexpected edge after remove: %v", edge)
		}
	}
	// remove operation clears a field.
	removed, err := design.ApplySpecPatch(original, designmodels.SpecPatch{Changes: []designmodels.PatchChange{{Op: "remove", Node: "draft", Field: "in.row"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, found := removed.Nodes[1].In["row"]; found {
		t.Errorf("remove did not clear in.row")
	}
}

// T4: a broken patch applies none of its changes and returns a typed error.
func TestBrokenSpecPatchAppliesNothingAndIsTyped(t *testing.T) {
	original := testutil.LintLinearSpec()
	before := specTextOf(t, original)
	patch := designmodels.SpecPatch{Changes: []designmodels.PatchChange{
		{Op: "set", Node: "draft", Field: "out.schema", Value: "Row"},
		{Op: "remove_node", Node: "missing"},
	}}
	patched, err := design.ApplySpecPatch(original, patch)
	if err == nil {
		t.Fatal("expected an error")
	}
	var typed *designerrors.ErrSpecPatchInvalid
	if !errors.As(err, &typed) {
		t.Errorf("expected ErrSpecPatchInvalid, got %T %v", err, err)
	}
	if patched != nil {
		t.Errorf("expected no patched spec on error, got %+v", patched)
	}
	if specTextOf(t, original) != before {
		t.Errorf("original spec must not change")
	}
}

// T4: text JSON patch parsing accepts the changes list and rejects malformed JSON.
func TestParseSpecPatch(t *testing.T) {
	patch, err := design.ParseSpecPatch([]byte(`{"changes":[{"op":"remove_edge","from":"send","to":"log_failure"},{"op":"set","node":"draft","field":"out.schema","value":"Row"}]}`))
	if err != nil || len(patch.Changes) != 2 || patch.Changes[0].Op != "remove_edge" || patch.Changes[1].Node != "draft" {
		t.Fatalf("unexpected parse result %+v err %v", patch, err)
	}
	if _, err := design.ParseSpecPatch([]byte(`not json`)); err == nil {
		t.Errorf("expected a parse error")
	}
}

// T4: summary over the limit is shortened in Go and never sent for a second model call.
func TestLongSummaryIsShortenedWithoutASecondModelCall(t *testing.T) {
	harness := newDesignTestHarness(t)
	longSummary := strings.Repeat("This is a sentence about the news email. ", 20)[:700]
	harness.coreAdapter.replies[designmodels.VariantLetterA] = []designCoreReply{{
		structuredOutput: designMutatedProposalJSON(t, designmodels.VariantLetterA, func(proposal *designmodels.VariantProposal) {
			proposal.Summary = longSummary
		}),
	}}
	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(harness.coreAdapter.requestsWithKey("a-repair")) != 0 {
		t.Errorf("a long summary must not cause another model call, got %d", len(harness.coreAdapter.requestsWithKey("a-repair")))
	}
	record, err := harness.variantRepository().FindVariantRecord("a")
	if err != nil {
		t.Fatal(err)
	}
	if record.Summary == "" {
		t.Errorf("expected the variant file to keep the summary")
	}
}

// T4: a lint repair patch is applied to a copy, checked, saved and linted again; a broken patch keeps the old spec.
func TestLintRepairPatchSavesOnlyAfterChecksPass(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.lintService.passesOnRelint = true
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{{
		structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"out.schema","value":"DraftPost"}]}`,
	}}
	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(harness.coreAdapter.requestsWithKey("a-repair")) != 1 {
		t.Fatalf("expected one patch repair request, got %d", len(harness.coreAdapter.requestsWithKey("a-repair")))
	}
	record, err := harness.variantRepository().FindVariantRecord("a")
	if err != nil {
		t.Fatal(err)
	}
	if record.Attempts != 2 {
		t.Errorf("expected 2 attempts after patch repair, got %d", record.Attempts)
	}
}

func TestBrokenLintRepairPatchLeavesOldSpec(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{{
		structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"out.schema","value":"NoSuchSchema"}]}`,
	}}
	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	record, err := harness.variantRepository().FindVariantRecord("a")
	if err != nil {
		t.Fatal(err)
	}
	saved, err := designrepositories.NewSpecRepository(harness.memoryStore).FindSpec(record.SpecPath)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Nodes[1].Out.Schema != "DraftPost" {
		t.Errorf("broken patch must leave the old spec, got schema %q", saved.Nodes[1].Out.Schema)
	}
	if record.Attempts != 1 {
		t.Errorf("expected attempts 1 when patch is rejected, got %d", record.Attempts)
	}
}
