package design_test

import (
	"context"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/design"
	"harness_cli/internal/types"
)

// PQ-4: a design with an agent step says before the build which test case file verify needs. n8n is left out: its
// workflow is checked as a whole, not step by step.
func TestDesignWarnsAboutAnAgentStepOutsideN8n(t *testing.T) {
	agentSpec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{
		{ID: "draft", Kind: designmodels.NodeKindLLM},
		{ID: "researcher", Kind: designmodels.NodeKindAgent},
	}}
	ownFileSpec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{
		{ID: "researcher", Kind: designmodels.NodeKindAgent, Verify: designmodels.NodeVerify{Evals: "tests/researcher.jsonl"}},
	}}
	testCases := []struct {
		name      string
		spec      *designmodels.WorkflowSpec
		framework string
		wantPath  string // "" means no warning
	}{
		{name: "typescript", spec: agentSpec, framework: intakemodels.FrameworkTypeScript, wantPath: "evals/researcher/cases.jsonl"},
		{name: "own case file", spec: ownFileSpec, framework: intakemodels.FrameworkPython, wantPath: "tests/researcher.jsonl"},
		{name: "n8n", spec: agentSpec, framework: intakemodels.FrameworkN8n},
		{name: "no agent step", spec: &designmodels.WorkflowSpec{Nodes: agentSpec.Nodes[:1]}, framework: intakemodels.FrameworkTypeScript},
		{name: "no spec", framework: intakemodels.FrameworkTypeScript},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			warnings := design.AgentStepWarnings(testCase.spec, testCase.framework)

			if testCase.wantPath == "" {
				if len(warnings) != 0 {
					t.Errorf("expected no warning, got %q", warnings)
				}
				return
			}
			if len(warnings) != 1 || !strings.Contains(warnings[0], testCase.wantPath) || !strings.Contains(warnings[0], `"researcher"`) {
				t.Errorf("expected one warning that names the step and %s, got %q", testCase.wantPath, warnings)
			}
		})
	}
}

// agentStepWarningReply is a proposal of the variant whose step "draft" is an AI agent.
func agentStepWarningReply(t *testing.T, letter string) []designCoreReply {
	t.Helper()

	proposal := designTestProposal(t, letter)
	for index := range proposal.Spec.Nodes {
		if proposal.Spec.Nodes[index].ID == "draft" {
			proposal.Spec.Nodes[index].Kind = designmodels.NodeKindAgent
			proposal.Spec.Nodes[index].Tools = []string{"WebSearch"}
			proposal.Spec.Nodes[index].StepCap = 5
			proposal.Spec.Nodes[index].Effects = designmodels.NodeEffectRead
		}
	}
	return []designCoreReply{{structuredOutput: designTestProposalJSON(t, proposal)}}
}

// PQ-4: the outcome of a design run warns about the design the person picked, or about every design before a pick, so
// the person reads it before the build.
func TestRunDesignOutcomeWarnsAboutTheAgentStepOfThePickedDesign(t *testing.T) {
	testCases := []struct {
		name         string
		agentLetter  string // the variant with the agent step
		variantCount int
		answers      []string // nil means no pick
		wantStart    string   // "" means no warning
	}{
		{name: "one design, no pick", agentLetter: "a", variantCount: 1, wantStart: `Step "draft"`},
		{name: "several designs, no pick", agentLetter: "b", variantCount: 3, wantStart: `Variant b: Step "draft"`},
		{name: "accepted", agentLetter: "a", variantCount: 1, answers: []string{"accept"}, wantStart: `Step "draft"`},
		{name: "an alternative with the agent step", agentLetter: "c", variantCount: 1, answers: []string{"alternatives", "c"}, wantStart: `Step "draft"`},
		{name: "an alternative without it", agentLetter: "a", variantCount: 1, answers: []string{"alternatives", "b"}},
		{name: "another of several designs", agentLetter: "a", variantCount: 3, answers: []string{"b"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			harness := newDesignTestHarness(t)
			harness.coreAdapter.replies[testCase.agentLetter] = agentStepWarningReply(t, testCase.agentLetter)
			var prompter types.Prompter
			if testCase.answers != nil {
				prompter = &designScriptedPrompter{answers: testCase.answers}
			}

			outcome, err := harness.newService().RunDesign(context.Background(), testCase.variantCount, prompter)

			requireNoError(t, err, "RunDesign")
			if testCase.wantStart == "" {
				if len(outcome.Warnings) != 0 {
					t.Errorf("expected no warning for picked design %q, got %q", outcome.Picked, outcome.Warnings)
				}
				return
			}
			if len(outcome.Warnings) != 1 || !strings.HasPrefix(outcome.Warnings[0], testCase.wantStart) ||
				!strings.Contains(outcome.Warnings[0], "tests/evals/draft.jsonl") {
				t.Errorf("expected one warning that starts with %q and names the case file, got %q", testCase.wantStart, outcome.Warnings)
			}
		})
	}
}

// PQ-4: when the person asks for alternatives and then stops, the warnings cover the new designs too.
func TestRunDesignStoppedAtThePickWarnsAboutTheAlternatives(t *testing.T) {
	harness := newDesignTestHarness(t)
	harness.coreAdapter.replies["c"] = agentStepWarningReply(t, "c")

	outcome, err := harness.newService().RunDesign(context.Background(), 1, &designScriptedPrompter{answers: []string{"alternatives", "z"}})

	if err == nil || len(outcome.Warnings) != 1 || !strings.HasPrefix(outcome.Warnings[0], "Variant c: ") {
		t.Errorf("expected an error and one warning about variant c, got err %v and %q", err, outcome.Warnings)
	}
}
