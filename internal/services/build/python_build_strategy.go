package build

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// pythonTestModeArguments run the shared node cases of one node inside the Python product.
const (
	pythonEntryFile        = "main.py"
	pythonTestNodeFlag     = "--test-node"
	pythonTestRunnerStep   = "run the Python node tests"
	pythonTestFailedAssert = "python shared cases"
	pythonBuildRunTimeout  = 5 * time.Minute
)

// pythonBuildStrategy builds one Python-family framework directly with its target and the builder.
type pythonBuildStrategy struct {
	service   *buildService
	framework string
}

// Framework returns "python", "crewai" or "langgraph".
func (strategy *pythonBuildStrategy) Framework() string {
	return strategy.framework
}

// Build runs the direct Python build in the strategy order: check framework, compile, run (slice 18 adds the
// sample-data preflight), write each part with the builder, test each part, compile again, check framework.
func (strategy *pythonBuildStrategy) Build(ctx context.Context, publicRun *types.BuildRun) (buildmodels.BuildResult, error) {
	service := strategy.service
	run := service.buildRunOf(publicRun)
	framework := strategy.framework
	// 1. Check the framework, that the profile allows every Python body path, and that a Python fits before spending.
	writer, pythonProgram, err := service.preparePythonBuild(ctx, run, framework)
	if err != nil {
		return buildmodels.BuildResult{}, err
	}
	run.productPythonProgram = pythonProgram
	// 2. Compile blocks directly for Python into exports/python (templates, runtime and body/prompt stubs).
	compileResult, err := service.compileWithoutBrokenBodies(ctx, run, framework, writer)
	if err != nil {
		return buildmodels.BuildResult{}, buildCancelledWhenContextEnded(ctx, err)
	}
	run.specHash = compileResult.SpecHash
	result := newBuildResult(run, compileResult)
	if err := service.writePythonSharedCases(run, framework); err != nil {
		return result, err
	}
	// 3. Run the whole workflow once with sample data before the builder writes any body (S06 part 3).
	if err := service.runWholeWorkflowSample(ctx, run, framework, preflightStage, allNodeIDs(run.spec)); err != nil {
		return result, err
	}
	// 4. Let the builder write every remaining part directly in Python. Python products run their shared cases
	//    through main.py; no TypeScript test files are generated in the project root.
	finished := map[string]bool{}
	if err := service.buildEveryPythonNode(ctx, run, &result, framework, writer, func(node designmodels.SpecNode) error {
		return service.runSampleAfterStep(ctx, run, &result, framework, finished, node)
	}); err != nil {
		return result, err
	}
	// 5. Compile again for the load check.
	compileResult, err = service.compileService.Compile(ctx, framework, buildCompileDefaultFolder)
	if err != nil {
		return result, buildCancelledWhenContextEnded(ctx, err)
	}
	// 6. Check the framework and say what was built and tested.
	result.Export = buildmodels.FrameworkExport{
		Framework: framework, Exported: true, Directory: compiletarget.ExportDirectoryOf(framework),
		Files: len(compileResult.Files), Checked: compileResult.Checked,
		BuiltNotRun: compileResult.BuiltNotRun, NotRunReason: compileResult.NotRunReason,
		TestedFolder: compiletarget.ExportDirectoryOf(framework), TestStatus: shared.TestStatusTested,
	}
	result.TestedFolder = compiletarget.ExportDirectoryOf(framework)
	result.TestStatus = shared.TestStatusTested
	return result, nil
}

// preparePythonBuild checks the framework, allowlist and Python environment before the build compiles anything.
func (service *buildService) preparePythonBuild(ctx context.Context, run *buildRun, framework string) (*pythonBodyWriter, string, error) {
	if err := service.exportService.CheckFrameworkCanExport(run.spec, run.intent); err != nil {
		return nil, "", err
	}
	writer := newPythonBodyWriter(service.projectFileStore, run.profile.WriteAllowlist, framework)
	if err := guardBuilderMayWriteEveryBody(writer, run.spec); err != nil {
		return nil, "", err
	}
	if err := PrepareEnvironmentOfIntent(ctx, service.environmentService, run.intent, nil); err != nil {
		return nil, "", buildCancelledWhenContextEnded(ctx, err)
	}
	pythonProgram, err := service.pythonProgramFor(ctx, framework)
	if err != nil {
		return nil, "", buildCancelledWhenContextEnded(ctx, err)
	}
	return writer, pythonProgram, nil
}

// buildEveryPythonNode builds and tests each body node in spec order and stops at the first failure. afterNode runs
// the whole workflow after each finished step; a body that stops the workflow is repaired.
func (service *buildService) buildEveryPythonNode(ctx context.Context, run *buildRun, result *buildmodels.BuildResult, framework string, writer *pythonBodyWriter, afterNode func(designmodels.SpecNode) error) error {
	for index, node := range run.spec.Nodes {
		if ctx.Err() != nil {
			return builderrors.NewErrBuildCancelled(ctx.Err())
		}
		if node.Block != "" || !definitions.NodeKindHasBody(node.Kind) {
			result.Nodes[index].Action = buildmodels.NodeBuildTemplated
		} else if err := service.buildOnePythonNode(ctx, run, writer, framework, node, &result.Nodes[index], result); err != nil {
			result.FailedNodeID = node.ID
			return err
		}
		if afterNode != nil {
			repairer := &pythonStepRepairer{service: service, run: run, result: result, writer: writer, framework: framework}
			if sampleError := service.runWorkflowAfterNode(ctx, run, node, &result.Nodes[index], result, afterNode, repairer); sampleError != nil {
				result.FailedNodeID = node.ID
				return sampleError
			}
		}
		service.emitBuildProgress(index+1, len(run.spec.Nodes))
	}
	return nil
}

// buildOnePythonNode builds or reuses one Python body, then runs its shared cases. A marked body whose shared
// cases fail is rebuilt with those failures quoted in the builder prompt.
func (service *buildService) buildOnePythonNode(ctx context.Context, run *buildRun, writer *pythonBodyWriter, framework string, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, result *buildmodels.BuildResult) error {
	nodeHash := NodeSpecHash(run.spec, node)
	currentBody, marked, err := writer.CurrentBody(node.ID, nodeHash)
	if err != nil {
		return err
	}
	if marked {
		return service.buildMarkedPythonNode(ctx, run, writer, framework, node, nodeHash, currentBody, record, result)
	}
	return service.buildFreshPythonNode(ctx, run, writer, framework, node, nodeHash, currentBody, record, result)
}

// buildMarkedPythonNode tests a marked body, reuses it when it passes, else rebuilds it with its failures.
func (service *buildService) buildMarkedPythonNode(ctx context.Context, run *buildRun, writer *pythonBodyWriter, framework string, node designmodels.SpecNode, nodeHash string, currentBody string, record *buildmodels.NodeBuildRecord, result *buildmodels.BuildResult) error {
	failures, testError := service.runPythonNodeCases(ctx, writer, run.productPythonProgram, node, record)
	if testError != nil {
		return testError
	}
	if len(failures) == 0 {
		record.Action = buildmodels.NodeBuildReused
		return nil
	}
	if err := service.writePythonBodyFromBuilder(ctx, run, writer, framework, node, nodeHash, currentBody, failures, record); err != nil {
		return err
	}
	if err := service.diagnosePythonProblem(ctx, run, writer, framework, node, record, result); err != nil {
		return err
	}
	record.Action = buildmodels.NodeBuildRebuilt
	return service.testPythonNode(ctx, run, writer, framework, node, record, result)
}

// buildFreshPythonNode writes a new body with the builder and tests it.
func (service *buildService) buildFreshPythonNode(ctx context.Context, run *buildRun, writer *pythonBodyWriter, framework string, node designmodels.SpecNode, nodeHash string, currentBody string, record *buildmodels.NodeBuildRecord, result *buildmodels.BuildResult) error {
	if err := service.writePythonBodyFromBuilder(ctx, run, writer, framework, node, nodeHash, currentBody, nil, record); err != nil {
		return err
	}
	if err := service.diagnosePythonProblem(ctx, run, writer, framework, node, record, result); err != nil {
		return err
	}
	record.Action = buildmodels.NodeBuildBuilt
	return service.testPythonNode(ctx, run, writer, framework, node, record, result)
}

// diagnosePythonProblem verifies Python builder problem hints and diagnoses them before Python tests.
func (service *buildService) diagnosePythonProblem(ctx context.Context, run *buildRun, writer *pythonBodyWriter, framework string, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, result *buildmodels.BuildResult) error {
	verified := VerifyNodeProblems(record.Problems, node, run.spec, service.projectFileStore, sampleInputJSON(node, run.spec))
	if len(verified) == 0 {
		return nil
	}
	repair := func(repairCtx context.Context, repairRun *buildRun, repairNode designmodels.SpecNode, fix string, failures []sharedmodels.CheckFailure, repairRecord *buildmodels.NodeBuildRecord) error {
		hash := NodeSpecHash(repairRun.spec, repairNode)
		currentBody, _, bodyErr := writer.CurrentBody(repairNode.ID, hash)
		if bodyErr != nil {
			return bodyErr
		}
		return service.writePythonBodyFromBuilder(repairCtx, repairRun, writer, framework, repairNode, hash, currentBody, failures, repairRecord)
	}
	return service.applyVerifiedProblem(ctx, run, node, record, result, verified[0], repair)
}

// writePythonBodyFromBuilder asks the builder for one Python body and writes the valid answer.
func (service *buildService) writePythonBodyFromBuilder(ctx context.Context, run *buildRun, writer *pythonBodyWriter, framework string, node designmodels.SpecNode, nodeHash string, currentBody string, earlierFailures []sharedmodels.CheckFailure, record *buildmodels.NodeBuildRecord) error {
	currentPrompt, err := writer.CurrentPrompt(node.ID)
	if err != nil {
		return err
	}
	allowedPaths, err := writer.PathsFor(node)
	if err != nil {
		return err
	}
	promptInput := types.NodePromptInput{Node: node, Spec: run.spec, Intent: run.intent, CurrentBody: currentBody, CurrentPrompt: currentPrompt, EarlierFailures: earlierFailures, Repair: len(earlierFailures) > 0}
	output, err := service.askPythonBuilderForBody(ctx, run, framework, promptInput, allowedPaths, record)
	if err != nil {
		return err
	}
	record.Problems = output.Problems
	writtenPaths, err := writer.WriteNodeBody(node, output, nodeHash)
	if err != nil {
		service.logger.Error("writing a Python node body failed", "node_id", node.ID, "error", err)
		return err
	}
	record.Files = writtenPaths
	return nil
}

// askPythonBuilderForBody runs the builder, and once more with the problem quoted when the first answer breaks a rule
// or gives an unknown reason. A second unknown stops with that reason, as askBuilderForBody does for TypeScript.
func (service *buildService) askPythonBuilderForBody(ctx context.Context, run *buildRun, framework string, promptInput types.NodePromptInput, allowedPaths []string, record *buildmodels.NodeBuildRecord) (buildmodels.PythonBodyOutput, error) {
	node := promptInput.Node
	for attempt := 1; attempt <= 2; attempt++ {
		output, answerProblem, err := service.runPythonBuilderOnce(ctx, run, framework, promptInput, allowedPaths, record)
		if err != nil {
			return buildmodels.PythonBodyOutput{}, err
		}
		if output.Unknown != "" && attempt == 2 {
			service.logger.Error("the Python builder gave unknown twice", "node_id", node.ID, "reason", output.Unknown)
			return buildmodels.PythonBodyOutput{}, builderrors.NewErrBuilderUnknown(node.ID, output.Unknown)
		}
		if output.Unknown != "" {
			promptInput.AnswerProblem = "unknown: " + output.Unknown + "; write one function with a real body"
			continue
		}
		if answerProblem == "" {
			output, answerProblem = slice30CheckPythonHiding(output, node, attempt, record)
		}
		if answerProblem == "" {
			return output, nil
		}
		promptInput.AnswerProblem = answerProblem
	}
	service.logger.Error("the Python builder's answer is invalid twice", "node_id", node.ID, "reason", promptInput.AnswerProblem)
	return buildmodels.PythonBodyOutput{}, builderrors.NewErrBuilderOutputInvalid(node.ID, promptInput.AnswerProblem)
}

// slice30CheckPythonHiding sends a Python hiding error back once with its line, then reports it in the record.
func slice30CheckPythonHiding(output buildmodels.PythonBodyOutput, node designmodels.SpecNode, attempt int, record *buildmodels.NodeBuildRecord) (buildmodels.PythonBodyOutput, string) {
	problems := FindHidingProblems("python", output.BodyPy, node.Rules)
	if len(problems) == 0 {
		return output, ""
	}
	if attempt == 1 {
		return output, HidingProblemText(problems[0])
	}
	record.Warnings = append(record.Warnings, "hiding error: "+HidingProblemText(problems[0]))
	return output, ""
}

// runPythonBuilderOnce runs one builder call for a Python body. The answer's problem comes back for the retry.
func (service *buildService) runPythonBuilderOnce(ctx context.Context, run *buildRun, framework string, input types.NodePromptInput, allowedPaths []string, record *buildmodels.NodeBuildRecord) (buildmodels.PythonBodyOutput, string, error) {
	runID, err := service.newBuildRunID()
	if err != nil {
		return buildmodels.PythonBodyOutput{}, "", err
	}
	request := service.builderRequest(run, runID, buildPythonNodePromptWithLogger(framework, input, service.logger), allowedPaths, input.Repair, input.Node.ID)
	request.OutputSchemaJSON = assets.PythonBodySchemaJSON
	runResult, runError := shared.RunModelCall(ctx, service.coreAdapter, request, types.ModelRoleBuildNode,
		shared.ThinkingTaskSmallFunction, service.eventSink, service.currentTime, service.phaseService, service.logger)
	record.BuilderRuns++
	record.CostUSD += runResult.Usage.CostUSD
	record.UnknownCostTokens += shared.UnknownCostTokensOf(runResult.Usage)
	record.CostQuality = shared.MergeCostQuality(record.CostQuality, shared.CostQualityOf(runResult.Usage))
	if err := guardBuilderRunFinished(ctx, input.Node.ID, runResult, runError); err != nil {
		return buildmodels.PythonBodyOutput{}, "", err
	}
	output, problem := ParsePythonBodyOutput(runResult.StructuredOutputJSON, input.Node)
	if problem != nil {
		return buildmodels.PythonBodyOutput{}, problem.Error(), nil //nolint:nilerr // invalid answer is retried
	}
	return output, "", nil
}

// testPythonNode runs the node's shared cases and repairs a failure by its diagnosed cause (S07 step 3).
func (service *buildService) testPythonNode(ctx context.Context, run *buildRun, writer *pythonBodyWriter, framework string, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, result *buildmodels.BuildResult) error {
	lastSignature := ""
	for {
		failures, err := service.runPythonNodeCases(ctx, writer, run.productPythonProgram, node, record)
		if err != nil {
			return err
		}
		if len(failures) == 0 {
			return nil
		}
		signature, stop, stopErr := service.handlePythonNodeFailure(ctx, run, writer, framework, node, record, result, failures, lastSignature)
		if stop {
			return stopErr
		}
		lastSignature = signature
	}
}

// handlePythonNodeFailure diagnoses and repairs one Python node failure, reporting done when the loop stops.
func (service *buildService) handlePythonNodeFailure(ctx context.Context, run *buildRun, writer *pythonBodyWriter, framework string, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, result *buildmodels.BuildResult, failures []sharedmodels.CheckFailure, lastSignature string) (string, bool, error) {
	failure := failures[0]
	signature := failure.Assertion + "\x00" + failure.Message
	if signature == lastSignature && run.repairsByNode[node.ID] > 0 {
		return "", true, service.stopPythonNodeFailure(node, failure)
	}
	if !service.repairAllowedForRun(run, node.ID) && !service.canEscalateToStronger(ctx, run, node) {
		return "", true, service.stopPythonNodeFailure(node, failure)
	}
	input := service.failureInputForNode(run, node, failures)
	input.RecordUsage = recordUsageFunc(record)
	diagnosis := DiagnoseFailure(ctx, input, service.causeChooser)
	result.Failure = &diagnosis
	service.logger.Info("diagnosed Python node failure", "node_id", node.ID, "cause", diagnosis.Cause, "evidence", diagnosis.Evidence)
	if err := service.applyPythonDiagnosis(ctx, run, writer, framework, node, record, failure, failures, diagnosis); err != nil {
		return "", true, err
	}
	return signature, false, nil
}

// applyPythonDiagnosis performs the repair for one diagnosed Python node failure.
func (service *buildService) applyPythonDiagnosis(ctx context.Context, run *buildRun, writer *pythonBodyWriter, framework string, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, failure sharedmodels.CheckFailure, failures []sharedmodels.CheckFailure, diagnosis FailureDiagnosis) error {
	switch diagnosis.Cause {
	case CauseTest:
		return service.applyPythonTestDiagnosis(run, node, framework, diagnosis)
	case CauseSpec:
		return service.changeDesign(ctx, run, node, diagnosis)
	case CauseTemplate:
		return builderrors.NewErrBuildForgeBug(node.ID, diagnosis.Evidence)
	case CauseEnvironment:
		return service.applyPythonEnvironmentDiagnosis(run, node, failure, diagnosis)
	case CauseCode:
		return service.applyPythonCodeDiagnosis(ctx, run, writer, framework, node, record, failures, diagnosis)
	default:
		return service.stopPythonNodeFailure(node, failure)
	}
}

// applyPythonTestDiagnosis rewrites the shared cases after a test diagnosis.
func (service *buildService) applyPythonTestDiagnosis(run *buildRun, node designmodels.SpecNode, framework string, diagnosis FailureDiagnosis) error {
	if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
		return err
	}
	if err := service.writePythonSharedCases(run, framework); err != nil {
		return err
	}
	service.emitRepair(run, node.ID, diagnosis, 0)
	return nil
}

// applyPythonEnvironmentDiagnosis retries a transient environment failure once, else stops.
func (service *buildService) applyPythonEnvironmentDiagnosis(run *buildRun, node designmodels.SpecNode, failure sharedmodels.CheckFailure, diagnosis FailureDiagnosis) error {
	if !DiagnosisAllowsEnvironmentRetry(diagnosis) || run.environmentRetried[node.ID] {
		return service.stopPythonNodeFailure(node, failure)
	}
	if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
		return err
	}
	run.environmentRetried[node.ID] = true
	service.emitRepair(run, node.ID, diagnosis, 0)
	return nil
}

// applyPythonCodeDiagnosis asks the builder for a repaired Python body.
func (service *buildService) applyPythonCodeDiagnosis(ctx context.Context, run *buildRun, writer *pythonBodyWriter, framework string, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord, failures []sharedmodels.CheckFailure, diagnosis FailureDiagnosis) error {
	if err := service.beginRepair(run, node.ID, diagnosis); err != nil {
		return err
	}
	costBefore := record.CostUSD
	nodeHash := NodeSpecHash(run.spec, node)
	currentBody, _, bodyErr := writer.CurrentBody(node.ID, nodeHash)
	if bodyErr != nil {
		return bodyErr
	}
	if err := service.writePythonBodyFromBuilder(ctx, run, writer, framework, node, nodeHash, currentBody, failures, record); err != nil {
		return err
	}
	service.emitRepair(run, node.ID, diagnosis, record.CostUSD-costBefore)
	return nil
}

// stopPythonNodeFailure blocks the phase and returns the typed node failure of a Python step.
func (service *buildService) stopPythonNodeFailure(node designmodels.SpecNode, failure sharedmodels.CheckFailure) error {
	reason := "node " + node.ID + " failed L1: " + failure.Assertion
	if err := service.phaseService.BlockPhase(sharedmodels.PhaseBuild, reason); err != nil {
		service.logger.Error("blocking the build phase failed", "node_id", node.ID, "error", err)
		return err
	}
	return builderrors.NewErrBuildNodeFailed(node.ID, failure.Assertion, failure.Message)
}

// runPythonNodeCases runs one node's shared cases and returns its failures; error is only infra or cancel.
func (service *buildService) runPythonNodeCases(ctx context.Context, writer *pythonBodyWriter, pythonProgram string, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord) ([]sharedmodels.CheckFailure, error) {
	if service.pythonRunner == nil {
		record.L1Status = sharedmodels.CheckStatusPass
		record.Failures = nil
		return nil, nil
	}
	productDirectory := filepath.Join(service.settings.ProjectDirectory, filepath.FromSlash(compiletarget.ExportDirectoryOf(writer.framework)))
	result, err := service.pythonRunner.Run(ctx, types.NodeRunRequest{
		Program:     pythonProgram,
		Directory:   productDirectory,
		Arguments:   []string{pythonEntryFile, pythonTestNodeFlag, node.ID},
		Environment: service.pythonBuildEnvironment(writer.framework),
		Timeout:     pythonBuildRunTimeout,
	})
	if err != nil {
		return nil, service.pythonNodeRunError(ctx, writer, node.ID, record, err)
	}
	if result.ExitCode != 0 {
		record.L1Status = sharedmodels.CheckStatusFail
		message := strings.TrimSpace(string(result.Stderr))
		if message == "" {
			message = "python exited with code " + fmt.Sprint(result.ExitCode)
		}
		record.Failures = []sharedmodels.CheckFailure{{Assertion: pythonTestFailedAssert, Message: message, NodeID: node.ID}}
		return record.Failures, nil
	}
	record.L1Status = sharedmodels.CheckStatusPass
	record.Failures = nil
	return nil, nil
}

// pythonNodeRunError says why a step's Python tests gave no result: the build was cancelled, the tests reached their
// time limit, or Python did not start.
func (service *buildService) pythonNodeRunError(ctx context.Context, writer *pythonBodyWriter, nodeID string, record *buildmodels.NodeBuildRecord, runError error) error {
	if ctx.Err() != nil {
		return builderrors.NewErrBuildCancelled(ctx.Err())
	}
	record.L1Status = sharedmodels.CheckStatusErrorInfra
	if !errors.Is(runError, context.DeadlineExceeded) {
		return builderrors.NewErrBuildInfrastructure(nodeID, "python did not start: "+runError.Error())
	}
	reason, err := service.writeStepAgainAfterTimeLimit(writer, nodeID)
	if err != nil {
		return err
	}
	return builderrors.NewErrBuildInfrastructure(nodeID, reason)
}

// pythonProgramFor resolves the ready product Python through the one environment check; "" keeps the configured one.
func (service *buildService) pythonProgramFor(ctx context.Context, framework string) (string, error) {
	if service.environmentService == nil {
		return "", nil
	}
	environment, err := service.environmentService.CheckProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: framework})
	if err != nil {
		return "", err
	}
	if environment.Status == types.ProductEnvironmentReady && environment.PythonPath != "" {
		return environment.PythonPath, nil
	}
	return "", nil
}

// pythonBuildEnvironment is the scrubbed environment of a Python product run: no secrets, no PYTHONPATH, no .pyc and
// CrewAI's storage inside the project (D87).
func (service *buildService) pythonBuildEnvironment(framework string) []string {
	environment := compiletarget.WithoutForeignPythonVariables(service.settings.PythonCheckEnvironment)
	hasBytecodeFlag := false
	for _, entry := range environment {
		if strings.HasPrefix(entry, "PYTHONDONTWRITEBYTECODE=") {
			hasBytecodeFlag = true
		}
	}
	if !hasBytecodeFlag {
		environment = append(environment, "PYTHONDONTWRITEBYTECODE=1")
	}
	if framework != intakemodels.FrameworkCrewAI {
		return environment
	}
	storage := filepath.Join(service.settings.ProjectDirectory, filepath.FromSlash(compiletarget.CrewAIStorageDirectory))
	return append(environment, "CREWAI_STORAGE_DIR="+storage)
}

// writePythonSharedCases copies the shared node case files into the Python product under tests/fixtures, creating the
// same S39 stubs for named cases that do not exist yet. Node and Python runners then read the same JSON files.
func (service *buildService) writePythonSharedCases(run *buildRun, framework string) error {
	productPrefix := compiletarget.ExportDirectoryOf(framework) + "/"
	for _, node := range run.spec.Nodes {
		if node.Kind == designmodels.NodeKindAction && node.Block == "" {
			if err := service.writePythonActionCasesForNode(run.spec, node, productPrefix); err != nil {
				return err
			}
			continue
		}
		if node.Block == "" && !definitions.NodeKindHasBody(node.Kind) {
			continue
		}
		if err := service.writePythonCasesForNode(node, "cases", node.Verify.Fixtures, productPrefix); err != nil {
			return err
		}
		if err := service.writePythonCasesForNode(node, "mutants", node.Verify.Mutants, productPrefix); err != nil {
			return err
		}
	}
	return nil
}

// PythonActionCasePath returns the product-relative shared case path for an action node's recorded fixture entry.
// The recorded fixture path is resolved as the source; the generated case always lives under cases/ so the Python
// runner finds and runs it. It returns "" when either name is not a safe fixture path.
func PythonActionCasePath(nodeID string, entry string) string {
	source := ResolveFixtureEntry(nodeID, "recorded", entry)
	if source.Problem != "" || source.Path == "" {
		return ""
	}
	target := ResolveFixtureEntry(nodeID, "cases", source.Name)
	if target.Problem != "" || target.Path == "" {
		return ""
	}
	return target.Path
}

// writePythonActionCasesForNode turns an action node's recorded connector fixture into shared node cases. The
// recorded file is the one the TypeScript action test reads; the Python runner gets the same connector result as a
// small fixture context and compares it with the expected node output. Write nodes also get sampled outputs of
// earlier nodes, so an idempotency key bound to an earlier step can be resolved.
func (service *buildService) writePythonActionCasesForNode(spec *designmodels.WorkflowSpec, node designmodels.SpecNode, productPrefix string) error {
	outputs := sampleOutputsBefore(spec, node.ID)
	inputs := map[string]any{}
	if resolvedInputs, ok := resolveExampleInputs(node, outputs); ok {
		inputs = resolvedInputs
	}
	for _, entry := range node.Verify.Fixtures {
		if err := service.writeOnePythonActionCase(node, entry, productPrefix, inputs, outputs); err != nil {
			return err
		}
	}
	return nil
}

// writeOnePythonActionCase writes one action node's recorded connector fixture as a shared case.
func (service *buildService) writeOnePythonActionCase(node designmodels.SpecNode, entry string, productPrefix string, inputs map[string]any, outputs map[string]any) error {
	source := ResolveFixtureEntry(node.ID, "recorded", entry)
	casePath := PythonActionCasePath(node.ID, entry)
	if source.Problem != "" || source.Path == "" || casePath == "" {
		return nil
	}
	content, err := service.projectFileStore.ReadFile(source.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return builderrors.NewErrLoadingNodeBody(source.Path, err)
	}
	result, err := recordedConnectorResult(content, source.Path)
	if err != nil {
		return err
	}
	caseContent, err := json.MarshalIndent(map[string]any{
		"schema_version": 1, "node_id": node.ID, "name": source.Name,
		"inputs":   inputs,
		"context":  map[string]any{"connector": map[string]any{"result": result}, "outputs": outputs},
		"expected": result,
	}, "", "  ")
	if err != nil {
		return err
	}
	targetPath := productPrefix + casePath
	if err := service.projectFileStore.WriteFile(targetPath, append(caseContent, '\n')); err != nil {
		return builderrors.NewErrWritingCompiledProject(targetPath, err)
	}
	return nil
}

// recordedConnectorResult reads the first recorded connector call's result.
func recordedConnectorResult(content []byte, sourcePath string) (any, error) {
	var recorded struct {
		Calls []struct {
			Result any `json:"result"`
		} `json:"calls"`
	}
	if err := json.Unmarshal(content, &recorded); err != nil {
		return nil, builderrors.NewErrLoadingNodeBody(sourcePath, err)
	}
	if len(recorded.Calls) == 0 || recorded.Calls[0].Result == nil {
		return nil, builderrors.NewErrLoadingNodeBody(sourcePath, errors.New("recorded fixture has no result"))
	}
	return recorded.Calls[0].Result, nil
}

// sampleOutputsBefore samples the output schema of every node before nodeID in spec order. It gives action cases
// the earlier outputs that input and idempotency-key bindings name.
func sampleOutputsBefore(spec *designmodels.WorkflowSpec, nodeID string) map[string]any {
	outputs := map[string]any{}
	if spec == nil {
		return outputs
	}
	for _, node := range spec.Nodes {
		if node.ID == nodeID {
			break
		}
		if sampled := sampleNodeOutput(node, spec); sampled != nil {
			outputs[node.ID] = sampled
		}
	}
	return outputs
}

// writePythonCasesForNode copies each case file or writes its stub in the Python product.
func (service *buildService) writePythonCasesForNode(node designmodels.SpecNode, folder string, entries []string, productPrefix string) error {
	for _, entry := range entries {
		fixture := ResolveFixtureEntry(node.ID, folder, entry)
		if fixture.Problem != "" || fixture.Path == "" {
			continue
		}
		content, err := service.projectFileStore.ReadFile(fixture.Path)
		if errors.Is(err, fs.ErrNotExist) {
			if folder == "cases" {
				content = caseFixtureStub(node.ID, fixture.Name).Content
			} else {
				content = mutantFixtureStub(node.ID, fixture.Name).Content
			}
		} else if err != nil {
			return builderrors.NewErrLoadingNodeBody(fixture.Path, err)
		}
		targetPath := productPrefix + fixture.Path
		if err := service.projectFileStore.WriteFile(targetPath, content); err != nil {
			return builderrors.NewErrWritingCompiledProject(targetPath, err)
		}
	}
	return nil
}
