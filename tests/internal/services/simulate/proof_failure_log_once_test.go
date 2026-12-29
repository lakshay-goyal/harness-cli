package simulate_test

import (
	"context"
	"path/filepath"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// proofSpecWithRoutedFailureLog is the demo workflow whose failed read and failed send both go to a log.write step.
func proofSpecWithRoutedFailureLog() *designmodels.WorkflowSpec {
	spec := proofDemoSpec()
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == "fetch_news" || spec.Nodes[index].ID == "send_email" {
			spec.Nodes[index].OnFail = "route(log_failure)"
		}
	}
	spec.Nodes = append(spec.Nodes, designmodels.SpecNode{ID: "log_failure", Kind: designmodels.NodeKindAction, Block: "log.write",
		Settings: map[string]any{"message": "the news email failed", "level": "error"}},
		designmodels.SpecNode{ID: "email_sent", Kind: designmodels.NodeKindAction, Block: "log.write",
			Settings: map[string]any{"message": "the news email was sent", "level": "info"}})
	spec.Edges = append(spec.Edges, [2]string{"fetch_news", "log_failure"}, [2]string{"send_email", "log_failure"}, [2]string{"send_email", "email_sent"})
	return spec
}

// HE-7b: a failed run is logged exactly once when the person chose no failure notice, by the design's own log.write
// step when the failure is routed to it, else by the built-in log target. The demo's nothing_new step is a log.write on
// the normal path, so it does not count. The shared runtime cases cover crewai, langgraph and resumed runs.
func TestProofLogsAFailedRunOnceWithTheDefaultNotice(t *testing.T) {
	routed := proofSpecWithRoutedFailureLog()
	routed.OnError = nil
	notRouted := proofDemoSpec()
	notRouted.OnError = &designmodels.SpecErrorPolicy{Notify: "intent.failure_policy"}
	testCases := []struct {
		name      string
		framework string
		spec      *designmodels.WorkflowSpec
	}{
		{name: "routed to a log step, typescript", framework: "typescript", spec: routed},
		{name: "routed to a log step, python", framework: "python", spec: routed},
		{name: "routed to a log step, agent-sdk", framework: "agent-sdk", spec: routed},
		{name: "not routed and the design refers to the contract, typescript", framework: "typescript", spec: notRouted},
		{name: "not routed and the design refers to the contract, python", framework: "python", spec: notRouted},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			sheet := runProofWithDefaultNotice(t, testCase.framework, testCase.spec)

			for _, rowID := range []string{verifymodels.ProofRowFullRun, verifymodels.ProofRowSourceFails, verifymodels.ProofRowOutputRefused} {
				if row := proofRow(sheet, rowID); row.Status != verifymodels.ProofStatusPassed {
					t.Errorf("row %s should pass: %+v", rowID, row)
				}
			}
		})
	}
}

// runProofWithDefaultNotice compiles the design for a contract with the default failure notice and runs the real proof.
func runProofWithDefaultNotice(t *testing.T, framework string, spec *designmodels.WorkflowSpec) *verifymodels.ProofSheet {
	t.Helper()
	intent := proofDemoIntent(framework)
	intent.FailurePolicy.Notify = shared.DefaultFailureNotify
	project := compileProofSpecWithIntent(t, framework, spec, intent)
	nodeCommand, pythonProgram := "node", ""
	if framework == "python" {
		pythonProgram = proofPythonCommandOrSkip(t)
	} else {
		nodeCommand = proofNodeCommandOrSkip(t)
	}
	if framework == "agent-sdk" {
		testAgentSDKPackage(t, filepath.Join(project, "exports", framework))
	}
	service := simulate.NewProofService(types.ProofDependencies{
		SpecService:   &proofSpecFake{spec: spec},
		IntentService: &proofIntentFake{intent: intent},
		NodeRunner:    newProofNodeRunner(t, nodeCommand),
	}, types.ProofSettings{ProjectDirectory: project, PythonProgram: pythonProgram}, testutil.DiscardLogger(), testutil.FixedClock())
	sheet, err := service.RunProof(context.Background())
	if err != nil {
		t.Fatalf("%s proof service: %v", framework, err)
	}
	return sheet
}

// The proof's sample answer of a model has the length the design asks for, so a sound design does not fail its proof.
func TestProofModelAnswerHasTheLengthTheDesignAsksFor(t *testing.T) {
	shortestSummary := 60
	spec := proofDemoSpec()
	spec.Schemas = map[string]designmodels.JSONSchemaSubset{"Summary": {
		Type: "object", Required: []string{"text"},
		Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string", MinLength: &shortestSummary}},
	}}
	writers := 0
	for index := range spec.Nodes {
		if spec.Nodes[index].Block == "text.write" {
			spec.Nodes[index].Out.Schema = "Summary"
			writers++
		}
	}
	if writers == 0 {
		t.Fatal("the demo design has no text.write step")
	}
	for _, framework := range []string{"typescript", "python"} {
		t.Run(framework, func(t *testing.T) {
			sheet := runProofWithDefaultNotice(t, framework, spec)

			if row := proofRow(sheet, verifymodels.ProofRowFullRun); row.Status != verifymodels.ProofStatusPassed {
				t.Errorf("the full run should pass: %+v", row)
			}
		})
	}
}
