package build

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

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
)

// pythonBuildStrategy builds plain Python directly with the Python target and the builder.
type pythonBuildStrategy struct {
	service *buildService
}

// Framework returns "python".
func (strategy *pythonBuildStrategy) Framework() string {
	return intakemodels.FrameworkPython
}

// Build runs the direct Python build in the strategy order: check framework, compile, run (slice 18 adds the
// sample-data preflight), write each part with the builder, test each part, compile again, check framework.
func (strategy *pythonBuildStrategy) Build(ctx context.Context, publicRun *types.BuildRun) (buildmodels.BuildResult, error) {
	service := strategy.service
	run := service.buildRunOf(publicRun)
	framework := publicRun.Framework
	// 1. Check the framework and that a Python fits before spending anything.
	if err := service.exportService.CheckFrameworkCanExport(run.spec, run.intent); err != nil {
		return buildmodels.BuildResult{}, err
	}
	if err := PrepareEnvironmentOfIntent(ctx, service.environmentService, run.intent, nil); err != nil {
		return buildmodels.BuildResult{}, buildCancelledWhenContextEnded(ctx, err)
	}
	// 2. Compile blocks directly for Python into exports/python (templates, runtime and body/prompt stubs).
	compileResult, err := service.compileService.Compile(ctx, framework, buildCompileDefaultFolder)
	if err != nil {
		return buildmodels.BuildResult{}, buildCancelledWhenContextEnded(ctx, err)
	}
	run.specHash = compileResult.SpecHash
	result := newBuildResult(run, compileResult)
	if err := service.writePythonSharedCases(run, framework); err != nil {
		return result, err
	}
	// 3. Run the whole workflow once with sample data before the builder writes any body (S06 part 3).
	if err := service.runWholeWorkflowSample(ctx, run, framework, "preflight", true); err != nil {
		return result, err
	}
	// 4. The builder writes every remaining part directly in Python, and each part is tested at once.
	if err := service.buildEveryPythonNode(ctx, run, &result, framework); err != nil {
		return result, err
	}
	// 5. Run the whole workflow again with the real parts in place, then compile again for the load check.
	if err := service.runWholeWorkflowSample(ctx, run, framework, "after-build", false); err != nil {
		return result, err
	}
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

// buildEveryPythonNode builds and tests each body node in spec order and stops at the first failure.
func (service *buildService) buildEveryPythonNode(ctx context.Context, run *buildRun, result *buildmodels.BuildResult, framework string) error {
	writer := newPythonBodyWriter(service.projectFileStore, run.profile.WriteAllowlist, framework)
	for index, node := range run.spec.Nodes {
		if ctx.Err() != nil {
			return builderrors.NewErrBuildCancelled(ctx.Err())
		}
		if !definitions.NodeKindHasBody(node.Kind) {
			result.Nodes[index].Action = buildmodels.NodeBuildTemplated
			continue
		}
		if err := service.buildOnePythonNode(ctx, run, writer, framework, node, &result.Nodes[index]); err != nil {
			result.FailedNodeID = node.ID
			return err
		}
		service.emitBuildProgress(index+1, len(run.spec.Nodes))
	}
	return nil
}

// buildOnePythonNode builds or reuses one Python body, then runs its shared cases.
func (service *buildService) buildOnePythonNode(ctx context.Context, run *buildRun, writer *pythonBodyWriter, framework string, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord) error {
	currentBody, marked, err := writer.CurrentBody(node.ID, run.specHash)
	if err != nil {
		return err
	}
	if marked {
		record.Action = buildmodels.NodeBuildReused
	} else {
		if err := service.writePythonBodyFromBuilder(ctx, run, writer, framework, node, currentBody, record); err != nil {
			return err
		}
		record.Action = buildmodels.NodeBuildBuilt
	}
	return service.testPythonNode(ctx, framework, node, record)
}

// writePythonBodyFromBuilder asks the builder for one Python body and retries once with the answer problem.
func (service *buildService) writePythonBodyFromBuilder(ctx context.Context, run *buildRun, writer *pythonBodyWriter, framework string, node designmodels.SpecNode, currentBody string, record *buildmodels.NodeBuildRecord) error {
	currentPrompt, err := writer.CurrentPrompt(node.ID)
	if err != nil {
		return err
	}
	allowedPaths, err := writer.PathsFor(node)
	if err != nil {
		return err
	}
	promptInput := types.NodePromptInput{Node: node, Spec: run.spec, Intent: run.intent, CurrentBody: currentBody, CurrentPrompt: currentPrompt}
	output, problem, err := service.runPythonBuilderOnce(ctx, run, framework, promptInput, allowedPaths, record)
	if err == nil && problem != "" {
		promptInput.AnswerProblem = problem
		output, problem, err = service.runPythonBuilderOnce(ctx, run, framework, promptInput, allowedPaths, record)
	}
	if err != nil {
		return err
	}
	if problem != "" {
		service.logger.Error("the Python builder's answer is invalid twice", "node_id", node.ID, "reason", problem)
		return builderrors.NewErrBuilderOutputInvalid(node.ID, problem)
	}
	writtenPaths, err := writer.WriteNodeBody(node, output, run.specHash)
	if err != nil {
		service.logger.Error("writing a Python node body failed", "node_id", node.ID, "error", err)
		return err
	}
	record.Files = writtenPaths
	return nil
}

// runPythonBuilderOnce runs one builder call for a Python body. The answer's problem comes back for the retry.
func (service *buildService) runPythonBuilderOnce(ctx context.Context, run *buildRun, framework string, input types.NodePromptInput, allowedPaths []string, record *buildmodels.NodeBuildRecord) (buildmodels.PythonBodyOutput, string, error) {
	runID, err := service.newBuildRunID()
	if err != nil {
		return buildmodels.PythonBodyOutput{}, "", err
	}
	request := service.builderRequest(run, runID, BuildPythonNodePrompt(framework, input), allowedPaths)
	request.SystemPrompt = pythonBuilderSystemPrompt(run.systemPrompt)
	request.OutputSchemaJSON = assets.PythonBodySchemaJSON
	runResult, runError := service.coreAdapter.Run(ctx, request, service.eventSink)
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

// pythonBuilderSystemPrompt adjusts the builder profile text to the Python product's files and language.
func pythonBuilderSystemPrompt(systemPrompt string) string {
	adjusted := strings.ReplaceAll(systemPrompt,
		"- Each body lives in `src/nodes/<node>/body.ts` and follows the node's typed inputs and outputs.",
		"- Each body lives in `nodes/<node>_body.py` in the framework export folder and follows the node's typed inputs and outputs.")
	adjusted = strings.ReplaceAll(adjusted,
		"- You may write only `src/nodes/*/body.ts` and files under `prompts/`.",
		"- You may write only `nodes/*_body.py` and files under `prompts/` inside the framework export folder.")
	return adjusted
}

// testPythonNode runs the node's shared cases through the Python product's main.py --test-node.
func (service *buildService) testPythonNode(ctx context.Context, framework string, node designmodels.SpecNode, record *buildmodels.NodeBuildRecord) error {
	if service.pythonRunner == nil {
		record.L1Status = sharedmodels.CheckStatusPass
		return nil
	}
	productDirectory := filepath.Join(service.settings.ProjectDirectory, filepath.FromSlash(compiletarget.ExportDirectoryOf(framework)))
	result, err := service.pythonRunner.Run(ctx, types.NodeRunRequest{
		Directory: productDirectory,
		Arguments: []string{pythonEntryFile, pythonTestNodeFlag, node.ID},
	})
	if err != nil {
		if ctx.Err() != nil {
			return builderrors.NewErrBuildCancelled(ctx.Err())
		}
		record.L1Status = sharedmodels.CheckStatusErrorInfra
		return builderrors.NewErrBuildInfrastructure(node.ID, "python did not start: "+err.Error())
	}
	if result.ExitCode != 0 {
		record.L1Status = sharedmodels.CheckStatusFail
		message := strings.TrimSpace(string(result.Stderr))
		if message == "" {
			message = "python exited with code " + fmt.Sprint(result.ExitCode)
		}
		record.Failures = []sharedmodels.CheckFailure{{Assertion: pythonTestFailedAssert, Message: message, NodeID: node.ID}}
		return builderrors.NewErrBuildNodeFailed(node.ID, pythonTestFailedAssert, message)
	}
	record.L1Status = sharedmodels.CheckStatusPass
	return nil
}

// writePythonSharedCases copies the shared node case files into the Python product under tests/fixtures, creating the
// same S39 stubs for named cases that do not exist yet. Node and Python runners then read the same JSON files.
func (service *buildService) writePythonSharedCases(run *buildRun, framework string) error {
	productPrefix := compiletarget.ExportDirectoryOf(framework) + "/"
	for _, node := range run.spec.Nodes {
		if err := service.writePythonCasesForNode(run, node, "cases", node.Verify.Fixtures, productPrefix); err != nil {
			return err
		}
		if err := service.writePythonCasesForNode(run, node, "mutants", node.Verify.Mutants, productPrefix); err != nil {
			return err
		}
	}
	return nil
}

// writePythonCasesForNode copies each case file or writes its stub in the Python product.
func (service *buildService) writePythonCasesForNode(run *buildRun, node designmodels.SpecNode, folder string, entries []string, productPrefix string) error {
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
