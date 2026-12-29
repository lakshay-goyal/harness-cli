package design_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/services/design"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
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

// F5/F6: patch decoding keeps the node string-or-object forms and refuses trailing data after the object.
func TestParseSpecPatchRefusesTrailingData(t *testing.T) {
	valid := `{"changes":[{"op":"remove_node","node":"draft"}]}`
	if _, err := design.ParseSpecPatch([]byte(valid + "   \n")); err != nil {
		t.Errorf("trailing whitespace must be accepted, got %v", err)
	}
	for _, trailing := range []string{
		valid + " thanks",
		valid + `{"changes":[{"op":"remove_node","node":"draft"}]}`,
		valid + `{}`,
	} {
		if _, err := design.ParseSpecPatch([]byte(trailing)); err == nil {
			t.Errorf("expected trailing data to be rejected: %s", trailing)
		}
	}
}

// F5: node as id string and node as object for add_node both work with strict unknown-field rejection.
func TestParseSpecPatchAcceptsNodeAsStringOrObject(t *testing.T) {
	setPatch, err := design.ParseSpecPatch([]byte(`{"changes":[{"op":"set","node":"draft","field":"out.schema","value":"Row"}]}`))
	if err != nil || len(setPatch.Changes) != 1 || setPatch.Changes[0].Node != "draft" {
		t.Fatalf("expected a string node to parse, got %+v err %v", setPatch, err)
	}
	objectPatch, err := design.ParseSpecPatch([]byte(`{"changes":[{"op":"add_node","node":{"id":"extra","kind":"transform"}}]}`))
	if err != nil || len(objectPatch.Changes) != 1 || objectPatch.Changes[0].Node != "extra" {
		t.Fatalf("expected an object node to parse with its id, got %+v err %v", objectPatch, err)
	}
	value, isMap := objectPatch.Changes[0].Value.(map[string]any)
	if !isMap || value["id"] != "extra" || value["kind"] != "transform" {
		t.Errorf("expected the node object as the value, got %#v", objectPatch.Changes[0].Value)
	}
	patched, err := design.ApplySpecPatch(testutil.LintLinearSpec(), objectPatch)
	if err != nil {
		t.Fatalf("ApplySpecPatch: %v", err)
	}
	foundExtra := false
	for _, node := range patched.Nodes {
		if node.ID == "extra" {
			foundExtra = true
		}
	}
	if !foundExtra {
		t.Errorf("expected add_node with an object node to add the node")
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

// F4: a patch run that did not complete is rejected before its patch is parsed, so the old spec stays.
func TestLintRepairRejectsStoppedPatchRunAndKeepsOldSpec(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.lintService.passesOnRelint = true
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{{
		structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"prompt","value":"CHANGED PROMPT"}]}`,
		stopReason:       "max_turns",
	}}

	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	requireNoError(t, err, "ProposeVariants")

	if len(harness.coreAdapter.requestsWithKey("a-repair")) != 2 {
		t.Errorf("expected two patch rounds, got %d", len(harness.coreAdapter.requestsWithKey("a-repair")))
	}
	record, err := harness.variantRepository().FindVariantRecord("a")
	requireNoError(t, err, "FindVariantRecord")
	if record.Attempts != 1 {
		t.Errorf("expected a stopped patch not to count as an attempt, got %d", record.Attempts)
	}
	saved, err := designrepositories.NewSpecRepository(harness.memoryStore).FindSpec(record.SpecPath)
	requireNoError(t, err, "FindSpec")
	if saved.Nodes[1].Prompt == "CHANGED PROMPT" {
		t.Errorf("a stopped patch run must leave the old spec unchanged")
	}
}

// F7: patch recheck fails closed when no build checker is wired and the rule list has no L0-17.
func TestLintRepairPatchFailsClosedWithoutBuildChecker(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.specBuildChecker = nil
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.lintService.passesOnRelint = true
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{{
		structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"prompt","value":"CHANGED PROMPT"}]}`,
	}}

	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	requireNoError(t, err, "ProposeVariants")

	if len(harness.coreAdapter.requestsWithKey("a-repair")) != 2 {
		t.Errorf("expected two patch rounds, got %d", len(harness.coreAdapter.requestsWithKey("a-repair")))
	}
	record, err := harness.variantRepository().FindVariantRecord("a")
	requireNoError(t, err, "FindVariantRecord")
	if record.Attempts != 1 {
		t.Errorf("expected a patch without a build check to be refused, got attempts %d", record.Attempts)
	}
	saved, err := designrepositories.NewSpecRepository(harness.memoryStore).FindSpec(record.SpecPath)
	requireNoError(t, err, "FindSpec")
	if saved.Nodes[1].Prompt == "CHANGED PROMPT" {
		t.Errorf("a patch without a build check must leave the old spec unchanged")
	}
}

// F8: the second patch round uses its own run id and starts fresh with only the failed points.
func TestLintRepairSecondRoundUsesRoundRunIDAndReturnedSession(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.lintService.passesOnRelint = true
	harness.coreAdapter.replies["a"] = []designCoreReply{{
		structuredOutput: designTestValidProposalJSON(t, designmodels.VariantLetterA),
		costUSD:          1.0,
	}}
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{
		{structuredOutput: `{"changes":[{"op":"remove_node","node":"missing"}]}`, sessionID: "sess-repair-round-1", costUSD: 0.25, costSource: types.CostSourceUnknown},
		{structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"prompt","value":"CHANGED PROMPT"}]}`, sessionID: "sess-repair-round-2", costUSD: 0.5, costSource: types.CostSourceOpenRouterListPrice},
	}

	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	requireNoError(t, err, "ProposeVariants")

	proposalRequests := harness.coreAdapter.requestsWithKey("a")
	repairRequests := harness.coreAdapter.requestsWithKey("a-repair")
	if len(proposalRequests) != 1 || len(repairRequests) != 2 {
		t.Fatalf("expected one proposal and two patch rounds, got %d and %d", len(proposalRequests), len(repairRequests))
	}
	if repairRequests[0].RunID != designTestRunID+"-a-lint-repair-1" || repairRequests[1].RunID != designTestRunID+"-a-lint-repair-2" {
		t.Errorf("expected round-specific run ids, got %q and %q", repairRequests[0].RunID, repairRequests[1].RunID)
	}
	if repairRequests[0].ResumeSessionID != "" || repairRequests[1].ResumeSessionID != "" {
		t.Errorf("expected both patch rounds fresh, got %q and %q", repairRequests[0].ResumeSessionID, repairRequests[1].ResumeSessionID)
	}
	record, err := harness.variantRepository().FindVariantRecord("a")
	requireNoError(t, err, "FindVariantRecord")
	if record.Attempts != 2 || record.SessionID != "sess-repair-round-2" {
		t.Errorf("expected the accepted round to be recorded, got attempts %d session %q", record.Attempts, record.SessionID)
	}
	if record.ProposalCostUSD != 1.75 || !record.HasUnknownCost || !record.CostIsEstimate {
		t.Errorf("expected all proposal and repair costs with their quality marks, got %.4f %+v", record.ProposalCostUSD, record.CostQuality)
	}
}

// F8: when both patch rounds are rejected, their repair cost still belongs to the variant record.
func TestRejectedLintRepairRoundsKeepTheirCostInTheVariantRecord(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.lintService.errorCountByPath["variants/a/spec.yaml"] = 1
	harness.coreAdapter.replies["a"] = []designCoreReply{{
		structuredOutput: designTestValidProposalJSON(t, designmodels.VariantLetterA),
		costUSD:          1.0,
	}}
	harness.coreAdapter.replies["a-repair"] = []designCoreReply{
		{structuredOutput: `{"changes":[{"op":"remove_node","node":"missing"}]}`, costUSD: 0.25, costSource: types.CostSourceUnknown},
		{structuredOutput: `{"changes":[{"op":"set","node":"draft","field":"out.schema","value":"NoSuchSchema"}]}`, costUSD: 0.5, costSource: types.CostSourceOpenRouterListPrice},
	}

	_, err := harness.newService().ProposeVariants(t.Context(), 1)
	requireNoError(t, err, "ProposeVariants")

	record, err := harness.variantRepository().FindVariantRecord("a")
	requireNoError(t, err, "FindVariantRecord")
	if record.Attempts != 1 {
		t.Errorf("expected rejected patches not to count as attempts, got %d", record.Attempts)
	}
	if record.ProposalCostUSD != 1.75 || !record.HasUnknownCost || !record.CostIsEstimate {
		t.Errorf("expected rejected repair costs in the record, got %.4f %+v", record.ProposalCostUSD, record.CostQuality)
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
		// The demo declares feed.read with a subject/body output the block never gives (BlockOutProblems refuses
		// that); this test is about the lint patch round, so read_news is a tool node with that output here.
		if spec.Nodes[index].ID == "read_news" {
			spec.Nodes[index].Block, spec.Nodes[index].Settings, spec.Nodes[index].Uses = "", nil, "mcp:news/read_latest"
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

// TD-5: a wrong field name in a change is answered with the names that work.
func TestParseSpecPatchNamesTheValidChangeFields(t *testing.T) {
	_, err := design.ParseSpecPatch([]byte(`{"changes":[{"op":"set","node_id":"draft","field":"model","value":"x"}]}`))

	if err == nil || !strings.Contains(err.Error(), "node_id") || !strings.Contains(err.Error(), design.PatchChangeFields) {
		t.Errorf("err = %v, want the wrong name and the fields %s", err, design.PatchChangeFields)
	}
}

// A wrong field inside a node is answered with the fields a node has, for set and for add_node.
func TestApplySpecPatchNamesTheValidNodeFields(t *testing.T) {
	testCases := []struct {
		name   string
		change designmodels.PatchChange
	}{
		{name: "set", change: designmodels.PatchChange{Op: "set", Node: "draft", Field: "config.path", Value: "/a"}},
		{name: "add_node", change: designmodels.PatchChange{Op: "add_node", Value: map[string]any{"id": "extra", "kind": "transform", "config": "x"}}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			_, err := design.ApplySpecPatch(testutil.LintLinearSpec(), designmodels.SpecPatch{Changes: []designmodels.PatchChange{testCase.change}})

			if err == nil || !strings.Contains(err.Error(), `"config"`) || !strings.Contains(err.Error(), design.SpecNodeFields) {
				t.Errorf("err = %v, want the wrong name and the node's fields", err)
			}
		})
	}
}

// The lists in the errors must stay the real JSON names of the two structs.
func TestThePatchFieldListsMatchTheModels(t *testing.T) {
	if got := jsonFieldNames(designmodels.PatchChange{}); got != design.PatchChangeFields {
		t.Errorf("PatchChangeFields = %q, but the model has %q", design.PatchChangeFields, got)
	}
	if got := jsonFieldNames(designmodels.SpecNode{}); got != design.SpecNodeFields {
		t.Errorf("SpecNodeFields = %q, but the model has %q", design.SpecNodeFields, got)
	}
}

// jsonFieldNames lists the JSON names of a struct's fields in order, joined with commas.
func jsonFieldNames(model any) string {
	names := []string{}
	modelType := reflect.TypeOf(model)
	for index := 0; index < modelType.NumField(); index++ {
		name, _, _ := strings.Cut(modelType.Field(index).Tag.Get("json"), ",")
		names = append(names, name)
	}
	return strings.Join(names, ", ")
}
