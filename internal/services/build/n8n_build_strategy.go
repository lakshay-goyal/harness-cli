package build

import (
	"context"
	"errors"

	compiletarget "harness_cli/compile-target"
	n8ntarget "harness_cli/compile-target/n8n"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// n8nProductFiles are the five product files a direct n8n build writes into exports/n8n/: the four n8n files and SETUP.md.
var n8nProductFiles = []string{
	"SETUP.md",
	n8ntarget.N8nWorkflowPath,
	n8ntarget.N8nMockWorkflowPath,
	n8ntarget.N8nLabelPath,
	n8ntarget.N8nReportPath,
}

// n8nBuildStrategy builds the n8n workflow directly: no TypeScript project is compiled or exported first.
type n8nBuildStrategy struct {
	service *buildService
}

// Framework returns "n8n".
func (strategy *n8nBuildStrategy) Framework() string {
	return intakemodels.FrameworkN8n
}

// Build checks the framework and spec, compiles the n8n target once and places its five files directly in exports/n8n.
func (strategy *n8nBuildStrategy) Build(ctx context.Context, publicRun *types.BuildRun) (buildmodels.BuildResult, error) {
	service := strategy.service
	run := service.buildRunOf(publicRun)
	// 1. Check the framework and that the n8n target accepts this spec before writing anything.
	framework, err := intake.FrameworkOf(run.intent)
	if err != nil {
		return buildmodels.BuildResult{}, err
	}
	if framework != intakemodels.FrameworkN8n {
		return buildmodels.BuildResult{}, builderrors.NewErrN8nConstructsUnsupported([]string{"the n8n strategy received the framework " + framework})
	}
	if err := service.exportService.CheckFrameworkCanExport(run.spec, run.intent); err != nil {
		return buildmodels.BuildResult{}, err
	}
	// 2. Compile the blocks directly for n8n (no TypeScript target, no builder runs).
	compileResult, err := service.compileService.Compile(ctx, intakemodels.FrameworkN8n, buildCompileDefaultFolder)
	if err != nil {
		return buildmodels.BuildResult{}, buildCancelledWhenContextEnded(ctx, err)
	}
	run.specHash = compileResult.SpecHash
	result := newBuildResult(run, compileResult)
	for index := range result.Nodes {
		result.Nodes[index].Action = buildmodels.NodeBuildTemplated
	}
	// 3. Move the four n8n files from the target's n8n/ folder and SETUP.md into exports/n8n/ directly (S02 step 8).
	exportDirectory := compiletarget.ExportDirectoryOf(framework)
	if err := service.moveN8nProductFiles(exportDirectory); err != nil {
		return result, err
	}
	// 4. Say what was built. The import check has not run, so no tested status or folder is claimed yet.
	testStatus, testedFolder := "", ""
	if compileResult.Checked {
		testStatus, testedFolder = shared.TestStatusTested, exportDirectory
	}
	result.Export = buildmodels.FrameworkExport{
		Framework: framework, Exported: true, Directory: exportDirectory, Files: len(n8nProductFiles),
		Checked: compileResult.Checked, BuiltNotRun: false,
		TestedFolder: testedFolder, TestStatus: testStatus,
	}
	result.TestedFolder = testedFolder
	result.TestStatus = testStatus
	return result, nil
}

// moveN8nProductFiles copies the n8n target's four files into exportDirectory and removes the old n8n/ copies.
func (service *buildService) moveN8nProductFiles(exportDirectory string) error {
	if err := service.copyN8nProductFiles(exportDirectory); err != nil {
		return err
	}
	if err := service.removeN8nSourceFiles(); err != nil {
		return err
	}
	return service.removeLegacyN8nCopies(exportDirectory)
}

// copyN8nProductFiles copies each n8n product file to its new export location.
func (service *buildService) copyN8nProductFiles(exportDirectory string) error {
	for _, sourcePath := range n8nProductFiles {
		content, err := service.projectFileStore.ReadFile(sourcePath)
		if err != nil {
			return builderrors.NewErrLoadingNodeBody(sourcePath, err)
		}
		targetPath := exportDirectory + "/" + n8nFileName(sourcePath)
		if err := service.projectFileStore.WriteFile(targetPath, content); err != nil {
			return builderrors.NewErrWritingCompiledProject(targetPath, err)
		}
	}
	return nil
}

// removeN8nSourceFiles deletes the temporary source copies after they are moved.
func (service *buildService) removeN8nSourceFiles() error {
	for _, sourcePath := range n8nProductFiles {
		if err := service.projectFileStore.DeleteFile(sourcePath); err != nil {
			return builderrors.NewErrWritingCompiledProject(sourcePath, errors.Join(errors.New("removing the temporary n8n file"), err))
		}
	}
	return nil
}

// removeLegacyN8nCopies removes the old one-level-deeper copies from a build before slice 19, so the detector
// cannot prefer them.
func (service *buildService) removeLegacyN8nCopies(exportDirectory string) error {
	for _, name := range []string{"workflow.json", "workflow.mock.json", "compile-report.json", "forge_workflow.json"} {
		legacyPath := exportDirectory + "/n8n/" + name
		exists, existsErr := service.projectFileStore.FileExists(legacyPath)
		if existsErr != nil {
			return builderrors.NewErrWritingCompiledProject(legacyPath, existsErr)
		}
		if !exists {
			continue
		}
		if deleteErr := service.projectFileStore.DeleteFile(legacyPath); deleteErr != nil {
			return builderrors.NewErrWritingCompiledProject(legacyPath, deleteErr)
		}
	}
	return nil
}

// n8nFileName returns the part of an n8n target path after "n8n/".
func n8nFileName(targetPath string) string {
	const prefix = "n8n/"
	if len(targetPath) > len(prefix) && targetPath[:len(prefix)] == prefix {
		return targetPath[len(prefix):]
	}
	return targetPath
}
