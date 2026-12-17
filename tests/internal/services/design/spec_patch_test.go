package design_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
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

// T4: summary over the limit is cut at a sentence end in Go, the full text stays in the variant file and no second
// model call is made.
func TestLongSummaryIsShortenedWithoutASecondModelCall(t *testing.T) {
	for _, length := range []int{601, 700} {
		t.Run(fmt.Sprintf("%d chars", length), func(t *testing.T) {
			harness := newDesignTestHarness(t)
			longSummary := strings.Repeat("This is a sentence about the news email. ", 20)[:length]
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
			if len([]rune(record.Summary)) > 600 || !strings.HasSuffix(record.Summary, ".") {
				t.Errorf("expected summary cut at a sentence end within 600 runes, got %q (%d runes)", record.Summary, len([]rune(record.Summary)))
			}
			if record.Summary == longSummary {
				t.Errorf("expected the stored summary to be shortened")
			}
			if record.SummaryFull != longSummary {
				t.Errorf("expected the full summary kept in the variant file, got %q", record.SummaryFull)
			}
			rawFile, err := harness.memoryStore.ReadFile("variants/a/variant.json")
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(rawFile), longSummary) {
				t.Errorf("expected the variant file to keep the full summary text")
			}
		})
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
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{
		{structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"out.schema","value":"NoSuchSchema"}]}`},
		{structuredOutput: `{"changes":[{"op":"remove_node","node":"missing"}]}`},
	}
	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(harness.coreAdapter.requestsWithKey("a-repair")) != 2 {
		t.Errorf("expected two patch rounds, got %d", len(harness.coreAdapter.requestsWithKey("a-repair")))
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
		t.Errorf("expected attempts 1 when both patches are rejected, got %d", record.Attempts)
	}
}

// T4: two patch rounds are allowed: a rejected first patch gets a second round that fixes the spec.
func TestLintRepairAllowsTwoPatchRounds(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.lintService.passesOnRelint = true
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{
		{structuredOutput: `{"changes":[{"op":"remove_node","node":"missing"}]}`},
		{structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"out.schema","value":"DraftPost"}]}`},
	}
	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(harness.coreAdapter.requestsWithKey("a-repair")) != 2 {
		t.Errorf("expected two patch rounds, got %d", len(harness.coreAdapter.requestsWithKey("a-repair")))
	}
	record, err := harness.variantRepository().FindVariantRecord("a")
	if err != nil {
		t.Fatal(err)
	}
	if record.Attempts != 2 {
		t.Errorf("expected the second-round patch to be accepted with 2 attempts, got %d", record.Attempts)
	}
}

// T4: patch recheck runs the real cost rule, so an over-budget patch is refused and the old spec stays.
func TestLintRepairPatchRunsTheRealCostCheck(t *testing.T) {
	harness := newDesignTestHarness(t)
	intent := testutil.NewXPostingIntent()
	intent.Budget.LLMUSDPerMonth = 0.01
	if err := intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(intent); err != nil {
		t.Fatal(err)
	}
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.lintService.passesOnRelint = true
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{
		{structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"out.schema","value":"DraftPost"}]}`},
		{structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"out.schema","value":"DraftPost"}]}`},
	}
	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	record, err := harness.variantRepository().FindVariantRecord("a")
	if err != nil {
		t.Fatal(err)
	}
	if record.Attempts != 1 {
		t.Errorf("expected the over-budget patch to be refused, got attempts %d", record.Attempts)
	}
}

// T4: patch recheck wires the real L0-17 build check even when the rule list does not contain it.
func TestLintRepairPatchRunsL017BuildCheck(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.specBuildChecker = rejectingSpecBuildChecker{}
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.lintService.passesOnRelint = true
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{
		{structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"out.schema","value":"DraftPost"}]}`},
		{structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"out.schema","value":"DraftPost"}]}`},
	}
	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	record, err := harness.variantRepository().FindVariantRecord("a")
	if err != nil {
		t.Fatal(err)
	}
	if record.Attempts != 1 {
		t.Errorf("expected the L0-17 refusing patch to be rejected, got attempts %d", record.Attempts)
	}
}

// T5: the demo design with the demo intent passes lint with at most one patch round.
func TestDemoDesignPassesLintWithAtMostOnePatchRound(t *testing.T) {
	harness := newDesignTestHarness(t)
	intent := testutil.NewNewsEmailIntent()
	if err := intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(intent); err != nil {
		t.Fatal(err)
	}
	spec := loadTestdataSpec(t, "demo_news_email_fixed.yaml")
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == "approve" && spec.Nodes[index].Human != nil {
			spec.Nodes[index].Human.Shows = nil
		}
	}
	initial := designmodels.VariantProposal{
		SchemaVersion: 1, Variant: designmodels.VariantLetterA, Style: designmodels.VariantStyleSimplest,
		Title: "News email", Summary: "Summarise AI news every hour after approval.", Tradeoffs: []string{"needs Gmail"},
		Spec: spec,
	}
	initialJSON, err := json.Marshal(initial)
	if err != nil {
		t.Fatal(err)
	}
	harness.coreAdapter.replies[designmodels.VariantLetterA] = []designCoreReply{{structuredOutput: string(initialJSON)}}
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{{
		structuredOutput: `{"changes":[{"op":"set","node":"approve","field":"human.shows","value":["read_news.out.subject","read_news.out.body"]}]}`,
	}}
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.lintService.passesOnRelint = true

	variants, err := harness.newService().ProposeVariants(t.Context(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(harness.coreAdapter.requestsWithKey("a")) != 1 || len(harness.coreAdapter.requestsWithKey("a-repair")) != 1 {
		t.Fatalf("expected one design and one patch round, got %d and %d", len(harness.coreAdapter.requestsWithKey("a")), len(harness.coreAdapter.requestsWithKey("a-repair")))
	}
	if !variants[0].Lint.Passed || variants[0].Record.Attempts != 2 {
		t.Errorf("expected the patched demo design to pass lint in at most one patch round, got passed=%v attempts=%d", variants[0].Lint.Passed, variants[0].Record.Attempts)
	}
}

// T4: unknown fields in a patch change are refused, not silently dropped.
func TestParseSpecPatchRefusesUnknownFields(t *testing.T) {
	if _, err := design.ParseSpecPatch([]byte(`{"changes":[{"op":"set","node":"draft","field":"out.schema","value":"Row","extra":"x"}]}`)); err == nil {
		t.Errorf("expected an unknown patch field error")
	}
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.lintService.passesOnRelint = true
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{
		{structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"out.schema","value":"DraftPost","extra":"x"}]}`},
		{structuredOutput: `{"changes":[{"op":"remove_node","node":"missing"}]}`},
	}
	if _, err := harness.newService().ProposeVariants(t.Context(), 1); err != nil {
		t.Fatal(err)
	}
	record, err := harness.variantRepository().FindVariantRecord("a")
	if err != nil {
		t.Fatal(err)
	}
	if record.Attempts != 1 {
		t.Errorf("expected unknown-field patch to be refused, got attempts %d", record.Attempts)
	}
}
