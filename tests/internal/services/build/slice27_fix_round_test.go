package build_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/designerrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Fix 8/minor: node body schema allows unknown with a reason and the builder plan; Go checks both.
func TestSlice27FixNodeBodyAcceptsUnknownAndChecksPlan(t *testing.T) {
	schemaText := string(assets.NodeBodySchemaJSON)
	if !strings.Contains(schemaText, `"unknown"`) || !strings.Contains(schemaText, `"plan"`) {
		t.Errorf("expected unknown escape and plan in node_body schema, got %s", schemaText)
	}
	node := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindTransform}
	raw := json.RawMessage(`{"node_id":"draft","body_ts":"export function run(input) { return input; }\n","prompt_md":"","notes":"ok","unknown":"the page was not available"}`)
	output, err := build.ParseNodeBodyOutput(raw, node)
	if err != nil {
		t.Fatalf("expected legal unknown with a reason accepted, got %v", err)
	}
	if output.Unknown != "the page was not available" {
		t.Errorf("unknown reason = %q", output.Unknown)
	}
	badUnknown := json.RawMessage(`{"node_id":"draft","body_ts":"body","prompt_md":"","notes":"ok","unknown":""}`)
	if _, err := build.ParseNodeBodyOutput(badUnknown, node); err == nil {
		t.Errorf("expected blank unknown reason refused")
	}
	validJSON := `{"node_id":"draft","body_ts":"body","prompt_md":"","notes":"ok","plan":{"plan":[{"step":"x","serves":["R1"],"because":"writes the function"}],"conflicts":[],"missing":[]}}`
	if _, err := build.ParseNodeBodyOutput(json.RawMessage(`{"node_id":"draft","body_ts":"body","prompt_md":"","notes":"ok"}`), node); err == nil || !strings.Contains(err.Error(), "plan is required") {
		t.Errorf("expected missing plan refused for a custom-code answer, got %v", err)
	}
	if _, err := build.ParseNodeBodyOutput(json.RawMessage(validJSON), node); err != nil {
		t.Errorf("expected valid plan accepted, got %v", err)
	}
	badPlan := json.RawMessage(`{"node_id":"draft","body_ts":"body","prompt_md":"","notes":"ok","plan":{"plan":[{"step":"x","serves":["R1"],"because":"one two three four five six seven eight nine ten eleven twelve thirteen fourteen fifteen sixteen"}],"conflicts":[],"missing":[]}}`)
	if _, err := build.ParseNodeBodyOutput(badPlan, node); err == nil || !strings.Contains(err.Error(), "limit is 15") {
		t.Errorf("expected invalid plan refused by Go, got %v", err)
	}
}

// M3: legal unknown with empty body/prompt is parsed as unknown, and the build stops with a typed block, no write.
func TestSlice27FixUnknownStopsBuildTypedAndWritesNothing(t *testing.T) {
	node := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM}
	for _, raw := range []string{
		`{"body_ts":"","prompt_md":"","notes":"ok","unknown":"no page"}`,
		`{"body_ts":"// body","prompt_md":"","notes":"ok","unknown":"no page"}`,
	} {
		output, err := build.ParseNodeBodyOutput(json.RawMessage(raw), node)
		if err != nil {
			t.Fatalf("expected legal unknown accepted by parser, got %v", err)
		}
		if output.Unknown != "no page" {
			t.Errorf("unknown reason = %q", output.Unknown)
		}
	}
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	unknownAnswer := buildServiceCoreAnswer{structuredOutput: json.RawMessage(`{"body_ts":"","prompt_md":"","notes":"ok","unknown":"no page"}`), stopReason: "completed"}
	fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{unknownAnswer, unknownAnswer, unknownAnswer}

	_, err := fixture.run()

	var unknownError *builderrors.ErrBuilderUnknown
	if !errors.As(err, &unknownError) {
		t.Fatalf("expected typed ErrBuilderUnknown, got %v", err)
	}
	if unknownError.NodeID != "draft" || !strings.Contains(unknownError.Reason, "no page") {
		t.Errorf("unexpected unknown error %+v", unknownError)
	}
	if len(fixture.coreAdapter.requests) != 2 {
		t.Errorf("expected one retry for unknown, got %d builder runs", len(fixture.coreAdapter.requests))
	}
	bodyBytes, _ := fixture.memoryStore.ReadFile("src/nodes/draft/body.ts")
	if strings.Contains(string(bodyBytes), "forge:builder") {
		t.Errorf("unknown must not write the builder body, got %q", bodyBytes)
	}
	if len(fixture.recordingStore.writtenPaths) != 0 {
		t.Errorf("unknown must not write files, got %v", fixture.recordingStore.writtenPaths)
	}
}

// M5 + M4: the custom-code plan is required and checked against the signed intent's requirements and fixed values.
func TestSlice27FixCodePlanCoversIntentAndFixedValues(t *testing.T) {
	spec := buildPromptTestSpec()
	node := spec.Nodes[0]
	intent := testutil.NewXPostingIntent()
	answer := func(plan string) json.RawMessage {
		return json.RawMessage(`{"node_id":"draft","body_ts":"export function run(i){return i}\n","prompt_md":"prompt","notes":"ok","plan":` + plan + `}`)
	}
	validPlan := `{"plan":[{"step":"implement","serves":["R1","R2","R3"],"because":"writes the one function"}],"conflicts":[],"missing":[]}`
	if _, err := build.ParseNodeBodyOutputWithIntent(answer(validPlan), node, intent); err != nil {
		t.Fatalf("expected valid plan serving every requirement accepted, got %v", err)
	}
	missingRequirement := `{"plan":[{"step":"implement","serves":["R1"],"because":"writes the one function"}],"conflicts":[],"missing":[]}`
	if _, err := build.ParseNodeBodyOutputWithIntent(answer(missingRequirement), node, intent); err == nil {
		t.Errorf("expected plan missing R2/R3 refused")
	}
	wrongFixed := `{"plan":[{"step":"implement","serves":["R1","R2","R3"],"because":"runs every hour"}],"conflicts":[],"missing":[]}`
	if _, err := build.ParseNodeBodyOutputWithIntent(answer(wrongFixed), node, intent); err == nil || !strings.Contains(err.Error(), "every hour") {
		t.Errorf("expected fixed schedule conflict refused, got %v", err)
	}
	inventedSource := `{"plan":[{"step":"implement","serves":["R9"],"because":"writes the one function"}],"conflicts":[],"missing":[]}`
	if _, err := build.ParseNodeBodyOutputWithIntent(answer(inventedSource), node, intent); err == nil {
		t.Errorf("expected invented requirement source refused")
	}
	prompt := build.BuildNodePrompt(types.NodePromptInput{Node: node, Spec: spec, Intent: intent, CurrentBody: "// body"})
	if !strings.Contains(prompt, "Use only these framework names: typescript") || !strings.Contains(prompt, `"unknown": "reason"`) {
		t.Errorf("expected closed framework values and unknown escape in code prompt, got %q", prompt)
	}
	blockSpec := &designmodels.WorkflowSpec{Version: 1, ID: "x", Nodes: []designmodels.SpecNode{{ID: "read", Kind: designmodels.NodeKindAction, Block: "feed.read", Model: "claude-opus-5-5"}}}
	blockPrompt := build.BuildNodePrompt(types.NodePromptInput{Node: blockSpec.Nodes[0], Spec: blockSpec, Intent: intent, CurrentBody: "// body"})
	if !strings.Contains(blockPrompt, "Use only these block names: feed.read") || !strings.Contains(blockPrompt, "Use only these model names: claude-opus-5-5") {
		t.Errorf("expected closed block and model values in code prompt, got %q", blockPrompt)
	}
	_ = intakemodels.FrameworkTypeScript
}

// Final major: a valid custom-code plan for an approval intent is not refused by the missing-approval check.
func TestSlice27FinalCodePlanKeepsRealAutonomyForFixedValues(t *testing.T) {
	intent := testutil.NewNewsEmailIntent()
	intent.Autonomy = intakemodels.AutonomyApproveEach
	intent.SuccessCriteria = append(intent.SuccessCriteria, intakemodels.SuccessCriterion{ID: "SC4", Text: "I approve each email", Check: intakemodels.CriterionCheckDeterministic})
	spec := buildPromptTestSpec()
	node := spec.Nodes[0]
	plan := `{"plan":[{"step":"implement","serves":["R1","R2","R3","R4"],"because":"writes the one function"},{"step":"approval.ask","serves":["R4"],"because":"a person approves each email"}],"conflicts":[],"missing":[]}`
	raw := json.RawMessage(`{"node_id":"draft","body_ts":"export function run(i){return i}\n","prompt_md":"prompt","notes":"ok","plan":` + plan + `}`)
	if _, err := build.ParseNodeBodyOutputWithIntent(raw, node, intent); err != nil {
		t.Fatalf("expected custom-code plan with approval wording accepted, got %v", err)
	}
	// Fixed values still use the real autonomy/trigger: a wrong schedule is refused.
	badSchedule := `{"plan":[{"step":"implement","serves":["R1","R2","R3","R4"],"because":"runs once a day"}],"conflicts":[],"missing":[]}`
	badRaw := json.RawMessage(`{"node_id":"draft","body_ts":"export function run(i){return i}\n","prompt_md":"prompt","notes":"ok","plan":` + badSchedule + `}`)
	if _, err := build.ParseNodeBodyOutputWithIntent(badRaw, node, intent); err == nil {
		t.Errorf("expected wrong schedule fixed value refused for code plan")
	}
	if _, err := build.ParseNodeBodyOutputWithIntent(raw, node, nil); err == nil || !strings.Contains(err.Error(), "plan_missing_intent") && !strings.Contains(err.Error(), "without the signed intent") {
		var missing *designerrors.ErrPlanMissingIntent
		if !errors.As(err, &missing) {
			t.Errorf("expected typed ErrPlanMissingIntent through build parser, got %v", err)
		}
	}
}
