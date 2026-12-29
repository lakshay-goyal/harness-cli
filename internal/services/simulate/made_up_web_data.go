package simulate

import (
	"context"
	"slices"
	"strings"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/build"
)

// madeUpWebDataRunner runs a product for the proof sheet. Forge does not know what a real web address answers, so it
// makes the answer up. A step that stops only because of that answer gives its sample output from then on, as in the
// sample runs of the build, and the sheet says that the step was not tested.
type madeUpWebDataRunner struct {
	runner        ProductRunner
	spec          *designmodels.WorkflowSpec
	isN8n         bool // an n8n workflow cannot give a sample output in place of a step
	untestedSteps []string
}

// RunOnce runs one scenario. The full run is repeated each time another step stops on made-up web data; the scenarios
// after it use the steps it found, so a step that worked there and stops on an empty feed still fails its row.
func (runner *madeUpWebDataRunner) RunOnce(ctx context.Context, scenario ProofScenario) (ProofOutcome, error) {
	if scenario.ID == proofScenarioSourceFails {
		return runner.runner.RunOnce(ctx, scenario) // every read fails here, so no answer is made up
	}
	for {
		runner.addSampleOutputs(scenario)
		outcome, err := runner.runner.RunOnce(ctx, scenario)
		if err != nil || runner.isN8n || scenario.ID != proofScenarioFullRun {
			return outcome, err
		}
		stepID := runner.stepStoppedOnMadeUpWebData(outcome)
		if stepID == "" {
			return outcome, nil
		}
		runner.untestedSteps = append(runner.untestedSteps, stepID)
	}
}

// stepStoppedOnMadeUpWebData names the step a run stopped at when only the made-up web answer is the cause, else "". A
// step that already gives its sample output is never named again.
func (runner *madeUpWebDataRunner) stepStoppedOnMadeUpWebData(outcome ProofOutcome) string {
	for _, run := range proofRunsOf(outcome) {
		isNew := !slices.Contains(runner.untestedSteps, run.FailedNode)
		if isNew && build.StoppedOnMadeUpWebData(runner.spec, run.FailedNode, run.ErrorCode) {
			return run.FailedNode
		}
	}
	return ""
}

// addSampleOutputs makes the untested steps give a sample output in this scenario.
func (runner *madeUpWebDataRunner) addSampleOutputs(scenario ProofScenario) {
	if len(runner.untestedSteps) == 0 {
		return
	}
	sampleOutputs := map[string]any{}
	for _, node := range runner.spec.Nodes {
		if slices.Contains(runner.untestedSteps, node.ID) {
			sampleOutputs[node.ID] = untestedStepOutput(runner.spec, node, scenario.ID == proofScenarioEmptyInput)
		}
	}
	scenario.Case["stub_nodes"] = runner.untestedSteps
	scenario.Case["stub_outputs"] = sampleOutputs
}

// untestedStepOutput is the sample output of one untested step: from its schema, else the example of its block.
func untestedStepOutput(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, empty bool) any {
	if _, hasSchema := spec.Schemas[node.Out.Schema]; hasSchema {
		return proofSampleOutputForNode(spec, node, empty)
	}
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		return proofSampleOutputForNode(spec, node, empty)
	}
	block, _ := catalogue.Definition(node.Block)
	return block.ExampleOut
}

// recordUntestedSteps writes the untested steps on the proof sheet.
func (runner *madeUpWebDataRunner) recordUntestedSteps(sheet *verifymodels.ProofSheet) {
	if len(runner.untestedSteps) == 0 {
		return
	}
	sheet.UntestedSteps = runner.untestedSteps
	sheet.Notes = append(sheet.Notes, untestedStepsNote(runner.untestedSteps))
}

// untestedStepsNote tells the person which steps the proof runs did not test and why.
func untestedStepsNote(stepIDs []string) string {
	return "not tested: " + strings.Join(stepIDs, ", ") + ". Forge does not know what the web address really answers, so each of these steps gave a sample output. " +
		"Check them in the first run with the real address"
}
