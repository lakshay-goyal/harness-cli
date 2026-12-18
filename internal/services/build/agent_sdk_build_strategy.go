package build

import (
	"context"
	"strings"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// agentSDKBuildStrategy builds the Agent SDK product directly on the shared Node engine (S01 step 5, S02 step 4).
type agentSDKBuildStrategy struct {
	service *buildService
}

// Framework returns "agent-sdk".
func (strategy *agentSDKBuildStrategy) Framework() string {
	return intakemodels.FrameworkAgentSDK
}

// Build runs the direct Agent SDK build in the shared order: check framework, compile the Node engine project
// into exports/agent-sdk, prepare its node_modules after a yes, run the whole workflow with sample data, write
// remaining bodies with the builder, test each part, compile again and check the framework.
func (strategy *agentSDKBuildStrategy) Build(ctx context.Context, publicRun *types.BuildRun) (buildmodels.BuildResult, error) {
	service := strategy.service
	run := service.buildRunOf(publicRun)
	framework := intakemodels.FrameworkAgentSDK
	run.testFolder = compiletarget.ExportDirectoryOf(framework)
	run.testFileStore = newPrefixedFileStore(service.projectFileStore, run.testFolder)
	// 1. Check the framework and that the builder may write every body path of the export.
	if err := service.exportService.CheckFrameworkCanExport(run.spec, run.intent); err != nil {
		return buildmodels.BuildResult{}, err
	}
	writer := NewPrefixedNodeBodyWriter(service.projectFileStore, run.profile.WriteAllowlist, compiletarget.ExportDirectoryOf(framework))
	if err := guardBuilderMayWriteEveryBody(writer, run.spec); err != nil {
		return buildmodels.BuildResult{}, err
	}
	// 2. Compile directly into exports/agent-sdk: the shared Node engine plus the Agent SDK step runner overlay.
	compileResult, err := service.compileService.Compile(ctx, framework, buildCompileDefaultFolder)
	if err != nil {
		return buildmodels.BuildResult{}, buildCancelledWhenContextEnded(ctx, err)
	}
	run.specHash = compileResult.SpecHash
	result := newBuildResult(run, compileResult)
	// 3. Install the product's npm packages after a recorded yes, once the package files exist. Without a yes the
	//    product is still built and its load check says "built, not run" (D71, D77).
	if service.environmentService != nil {
		environment, environmentError := service.environmentService.PrepareProductEnvironment(ctx, framework, nil)
		if environmentError != nil {
			return result, buildCancelledWhenContextEnded(ctx, environmentError)
		}
		if environment.Status == types.ProductEnvironmentReady {
			// The compile load check ran before node_modules existed; a ready environment clears built-not-run.
			compileResult.Checked = true
			compileResult.BuiltNotRun = false
			compileResult.NotRunReason = ""
		} else {
			compileResult.Checked = false
			compileResult.BuiltNotRun = true
			if !strings.HasPrefix(compileResult.NotRunReason, "not checked: ") {
				compileResult.NotRunReason = "not checked: " + environment.Reason
			}
		}
	}
	builtNotRun := compileResult.BuiltNotRun
	// 4. Run the whole workflow once with sample data before the builder writes any body (S06 part 3).
	if err := service.runWholeWorkflowSample(ctx, run, framework, "preflight", allNodeIDs(run.spec)); err != nil {
		return result, err
	}
	// 5. Generate tests, then write each non-block body with the builder and test each part. Block steps already
	//    have their generated node files; after each finished step the whole workflow runs again with that step real.
	testFiles, err := service.generateBuildNodeTests(run.spec, run.testFileStore)
	if err != nil {
		return result, err
	}
	result.TestFiles = testFiles
	writerForBuild := writer
	finished := map[string]bool{}
	if err := service.buildEveryNodeWithWriter(ctx, run, &result, writerForBuild, func(node designmodels.SpecNode) error {
		finished[node.ID] = true
		if builtNotRun {
			return nil
		}
		return service.runWholeWorkflowSample(ctx, run, framework, "after-"+node.ID, stubNodesNotFinished(run.spec, finished))
	}); err != nil {
		return result, err
	}
	// 6. Compile again for the load check with the bodies the builder wrote.
	finalCompile, err := service.compileService.Compile(ctx, framework, buildCompileDefaultFolder)
	if err != nil {
		return result, buildCancelledWhenContextEnded(ctx, err)
	}
	if service.environmentService != nil && !finalCompile.BuiltNotRun {
		environment, environmentError := service.environmentService.CheckProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: framework})
		if environmentError != nil {
			return result, buildCancelledWhenContextEnded(ctx, environmentError)
		}
		if environment.Status != types.ProductEnvironmentReady {
			finalCompile.Checked = false
			finalCompile.BuiltNotRun = true
			finalCompile.NotRunReason = "not checked: " + environment.Reason
		}
	}
	result.Export = buildmodels.FrameworkExport{
		Framework: framework, Exported: true, Directory: compiletarget.ExportDirectoryOf(framework),
		Files: len(finalCompile.Files), Checked: finalCompile.Checked,
		BuiltNotRun: finalCompile.BuiltNotRun, NotRunReason: finalCompile.NotRunReason,
		TestedFolder: compiletarget.ExportDirectoryOf(framework), TestStatus: shared.TestStatusTested,
	}
	result.TestedFolder = compiletarget.ExportDirectoryOf(framework)
	result.TestStatus = shared.TestStatusTested
	return result, nil
}

// buildEveryNodeWithWriter is buildEveryNode with a writer whose paths live under the export folder. A block node
// already has its generated node file, so no builder body is written for it.
func (service *buildService) buildEveryNodeWithWriter(ctx context.Context, run *buildRun, result *buildmodels.BuildResult, writer *NodeBodyWriter, afterNode func(designmodels.SpecNode) error) error {
	original := run.writer
	run.writer = writer
	defer func() { run.writer = original }()
	for index, node := range run.spec.Nodes {
		if ctx.Err() != nil {
			return builderrors.NewErrBuildCancelled(ctx.Err())
		}
		if node.Block != "" {
			result.Nodes[index].Action = buildmodels.NodeBuildTemplated
			if afterNode != nil {
				if sampleError := afterNode(node); sampleError != nil {
					result.FailedNodeID = node.ID
					return sampleError
				}
			}
			service.emitBuildProgress(index+1, len(run.spec.Nodes))
			continue
		}
		if nodeError := service.buildOneNode(ctx, run, node, &result.Nodes[index], result); nodeError != nil {
			result.FailedNodeID = node.ID
			return nodeError
		}
		if afterNode != nil {
			if sampleError := afterNode(node); sampleError != nil {
				result.FailedNodeID = node.ID
				return sampleError
			}
		}
		service.emitBuildProgress(index+1, len(run.spec.Nodes))
	}
	return nil
}
