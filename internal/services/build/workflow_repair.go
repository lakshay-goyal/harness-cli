package build

import (
	"context"
	"errors"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
)

// wholeWorkflowAssertion names the whole-workflow sample run in a failure the builder reads.
const wholeWorkflowAssertion = "the whole workflow runs with sample data"

// stepRepairer repairs, tests and forgets the body of one step in one runtime family.
type stepRepairer interface {
	// RepairBody lets the builder write the body again with the failures quoted.
	RepairBody(ctx context.Context, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, failures []sharedmodels.CheckFailure, diagnosis FailureDiagnosis) error
	// TestBody runs the step's own tests on the new body.
	TestBody(ctx context.Context, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord) error
	// RemoveMarker makes the next build write the step again; the code stays on disk.
	RemoveMarker(nodeID string) error
}

// runWorkflowAfterNode runs the whole workflow with the finished step in place. When the run stops in that step's own
// body, the builder repairs the body, its tests run again and the workflow runs again, inside the repair limits. Any
// other failure stops the build.
func (service *buildService) runWorkflowAfterNode(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord,
	result *buildmodels.BuildResult, afterNode func(designmodels.SpecNode) error, repairer stepRepairer) error {
	for {
		// 1. Run the workflow. Done when it passes; stop when the step's own body is not the cause.
		sampleError := afterNode(node)
		var workflowFailed *builderrors.ErrBuildPreflightFailed
		if !errors.As(sampleError, &workflowFailed) || !stoppedInBodyOf(node, workflowFailed.Step) {
			return sampleError
		}
		if workflowFailed.Step.NeedsInstall {
			// A new answer from the builder cannot install the package, but the next build may ask for other code.
			if err := writeBodyAgainInNextBuild(repairer, workflowFailed.Step); err != nil {
				return err
			}
			return sampleError
		}
		diagnosis := workflowFailureDiagnosis(node, workflowFailed)
		result.Failure = &diagnosis
		// 2. Give up when this step or this build used its repairs.
		if !service.repairAllowedForRun(run, node.ID) && !service.canEscalateToStronger(ctx, run, node) {
			return service.stopAfterWorkflowRepairs(run, node, repairer, workflowFailed.Step, diagnosis)
		}
		// 3. Repair the body with the error and the sample input, then run the step's own tests.
		if err := service.repairBodyAndTest(ctx, run, node, record, repairer, workflowFailed, diagnosis); err != nil {
			return err
		}
	}
}

// repairBodyAndTest is one repair of the step that stopped the workflow: the builder writes the body again with the
// error quoted, and the step's own tests run.
func (service *buildService) repairBodyAndTest(ctx context.Context, run *buildRun, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord,
	repairer stepRepairer, workflowFailed *builderrors.ErrBuildPreflightFailed, diagnosis FailureDiagnosis) error {
	if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
		return err
	}
	costBefore := record.CostUSD
	failures := []sharedmodels.CheckFailure{workflowCheckFailure(node, workflowFailed)}
	if err := repairer.RepairBody(ctx, node, record, failures, diagnosis); err != nil {
		return err
	}
	if record.Action == buildmodels.NodeBuildReused {
		record.Action = buildmodels.NodeBuildRebuilt
	}
	service.emitRepair(run, node.ID, diagnosis, record.CostUSD-costBefore)
	return repairer.TestBody(ctx, node, record)
}

// stoppedInBodyOf reports whether a sample run stopped in this step and the builder wrote the step's body.
func stoppedInBodyOf(node designmodels.SpecNode, step builderrors.FailedWorkflowStep) bool {
	builderWroteBody := node.Block == "" && NodeKindHasBody(node.Kind)
	return builderWroteBody && step.NodeID == node.ID
}

// workflowFailureDiagnosis is the code diagnosis of a step that stops the whole workflow.
func workflowFailureDiagnosis(node designmodels.SpecNode, workflowFailed *builderrors.ErrBuildPreflightFailed) FailureDiagnosis {
	evidence := firstReadableLine(FailureInput{Text: failedStepText(node.ID, workflowFailed.Detail)})
	return FailureDiagnosis{NodeID: node.ID, Evidence: evidence, Cause: CauseCode, Fix: fixBodyWithBuilder}
}

// workflowCheckFailure is what the builder reads about the failed run: the error text and the step's sample input.
func workflowCheckFailure(node designmodels.SpecNode, workflowFailed *builderrors.ErrBuildPreflightFailed) sharedmodels.CheckFailure {
	message := "the workflow stopped at this step: " + failedStepText(node.ID, workflowFailed.Detail)
	if workflowFailed.Step.InputJSON != "" {
		message += "\nthe step's input in that run (sample data Forge invented): " + workflowFailed.Step.InputJSON
	}
	return sharedmodels.CheckFailure{Assertion: wholeWorkflowAssertion, Message: cutFailureMessage(message), NodeID: node.ID}
}

// stopAfterWorkflowRepairs blocks the build phase with the reason and makes the next build write the step again.
func (service *buildService) stopAfterWorkflowRepairs(run *buildRun, node designmodels.SpecNode, repairer stepRepairer, step builderrors.FailedWorkflowStep, diagnosis FailureDiagnosis) error {
	stopError := builderrors.NewErrBuildWorkflowStepFailed(node.ID, run.repairsByNode[node.ID], diagnosis.Evidence)
	service.logger.Error("the workflow still stops at a repaired step", "node_id", node.ID, "repairs", run.repairsByNode[node.ID], "evidence", diagnosis.Evidence)
	if err := writeBodyAgainInNextBuild(repairer, step); err != nil {
		return err
	}
	if err := service.phaseService.BlockPhase(sharedmodels.PhaseBuild, stopError.Error()); err != nil {
		service.logger.Error("blocking the build phase failed", "node_id", node.ID, "error", err)
		return err
	}
	return stopError
}

// writeBodyAgainInNextBuild makes the next build write the failed step again. A body that does not load keeps its
// marker: the marker tells compileWithoutBrokenBodies that it may delete the body.
func writeBodyAgainInNextBuild(repairer stepRepairer, step builderrors.FailedWorkflowStep) error {
	if step.DoesNotLoad {
		return nil
	}
	return repairer.RemoveMarker(step.NodeID)
}

// builderBodyRemover deletes one body the builder wrote; both body writers do it.
type builderBodyRemover interface {
	RemoveBuilderBody(nodeID string) (bool, error)
}

// compileWithoutBrokenBodies is the first compile of a build. An earlier build that failed, was cancelled or was killed
// can leave a body on disk that does not load, and then no later build gets past this compile. Such a body is deleted
// and the project is compiled again, so the builder writes the step again. The compile has just written every file of
// Forge, so a body that imports a missing file or package is the cause itself.
func (service *buildService) compileWithoutBrokenBodies(ctx context.Context, run *buildRun, targetName string, remover builderBodyRemover) (buildmodels.CompileResult, error) {
	for {
		compileResult, compileError := service.compileService.Compile(ctx, targetName, buildCompileDefaultFolder)
		if !isLoadCheckFailure(compileError) {
			return compileResult, compileError
		}
		// Every round deletes one body, so this ends.
		nodeID := service.stepThatDoesNotLoad(ctx, run, targetName, compileError)
		if ctx.Err() != nil {
			return compileResult, builderrors.NewErrBuildCancelled(ctx.Err())
		}
		if nodeID == "" {
			return compileResult, compileError
		}
		removed, err := remover.RemoveBuilderBody(nodeID)
		if err != nil {
			return compileResult, err
		}
		if !removed {
			return compileResult, compileError
		}
		service.logger.Warn("a body of an earlier build does not load, so the step is written again", "node_id", nodeID, "error", compileError)
	}
}

// isLoadCheckFailure reports whether a compile wrote its files but the product did not load.
func isLoadCheckFailure(compileError error) bool {
	var nodeCheckFailed *builderrors.ErrCompileCheckFailed
	var pythonCheckFailed *builderrors.ErrPythonCheckFailed
	return errors.As(compileError, &nodeCheckFailed) || errors.As(compileError, &pythonCheckFailed)
}

// stepThatDoesNotLoad finds the step whose body stops the product from loading, or "". Python names the body in the
// load check; node's check keeps only the error line, so the whole text comes from one run with sample data.
func (service *buildService) stepThatDoesNotLoad(ctx context.Context, run *buildRun, targetName string, compileError error) string {
	if nodeID := nodeOfBrokenBody(run.spec, compileError.Error()); nodeID != "" {
		return nodeID
	}
	framework := targetName
	if framework == buildCompileDefaultTarget {
		framework = buildmodels.CompileTargetTypeScript
	}
	var workflowFailed *builderrors.ErrBuildPreflightFailed
	sampleError := service.runWholeWorkflowSample(ctx, run, framework, preflightStage, allNodeIDs(run.spec))
	if errors.As(sampleError, &workflowFailed) && workflowFailed.Step.DoesNotLoad {
		return workflowFailed.Step.NodeID
	}
	return ""
}

// typeScriptStepRepairer repairs a TypeScript body (typescript and agent-sdk).
type typeScriptStepRepairer struct {
	service *buildService
	run     *buildRun
	result  *buildmodels.BuildResult
}

// RepairBody asks the builder for a repaired TypeScript body.
func (repairer *typeScriptStepRepairer) RepairBody(ctx context.Context, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, failures []sharedmodels.CheckFailure, diagnosis FailureDiagnosis) error {
	return repairer.service.repairBodyFromBuilder(ctx, repairer.run, node, failures, diagnosis, record)
}

// TestBody runs the step's L1 tests; a kind without L1 tests has none.
func (repairer *typeScriptStepRepairer) TestBody(ctx context.Context, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord) error {
	return repairer.service.testNode(ctx, repairer.run, node, record, repairer.result)
}

// RemoveMarker takes the builder's marker off the body.
func (repairer *typeScriptStepRepairer) RemoveMarker(nodeID string) error {
	return repairer.run.writer.RemoveMarker(nodeID)
}

// pythonStepRepairer repairs a Python body (python, crewai and langgraph).
type pythonStepRepairer struct {
	service   *buildService
	run       *buildRun
	result    *buildmodels.BuildResult
	writer    *pythonBodyWriter
	framework string
}

// RepairBody asks the builder for a repaired Python body.
func (repairer *pythonStepRepairer) RepairBody(ctx context.Context, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, failures []sharedmodels.CheckFailure, _ FailureDiagnosis) error {
	nodeHash := NodeSpecHash(repairer.run.spec, node)
	currentBody, _, err := repairer.writer.CurrentBody(node.ID, nodeHash)
	if err != nil {
		return err
	}
	return repairer.service.writePythonBodyFromBuilder(ctx, repairer.run, repairer.writer, repairer.framework, node, nodeHash, currentBody, failures, record)
}

// TestBody runs the step's shared cases.
func (repairer *pythonStepRepairer) TestBody(ctx context.Context, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord) error {
	return repairer.service.testPythonNode(ctx, repairer.run, repairer.writer, repairer.framework, node, record, repairer.result)
}

// RemoveMarker takes the builder's marker off the body.
func (repairer *pythonStepRepairer) RemoveMarker(nodeID string) error {
	return repairer.writer.RemoveMarker(nodeID)
}
