package build

import (
	"context"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Runtime families of the build strategies (S01 step 4, ADR 0011).
const (
	FamilyNode   = shared.RuntimeNode
	FamilyPython = shared.RuntimePython
	FamilyN8n    = shared.RuntimeN8n
)

// FrameworkFamily returns the runtime family of one framework.
func FrameworkFamily(framework string) string {
	switch framework {
	case intakemodels.FrameworkTypeScript, intakemodels.FrameworkAgentSDK:
		return FamilyNode
	case intakemodels.FrameworkPython, intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph:
		return FamilyPython
	case intakemodels.FrameworkN8n:
		return FamilyN8n
	}
	return ""
}

// defaultBuildStrategies returns the six built-in strategies, in FrameworkOptions order.
func defaultBuildStrategies(service *buildService) []types.BuildStrategy {
	return []types.BuildStrategy{
		&typeScriptBuildStrategy{service: service},
		&pythonBuildStrategy{service: service, framework: intakemodels.FrameworkPython},
		&legacyFrameworkBuildStrategy{service: service, framework: intakemodels.FrameworkN8n},
		&pythonBuildStrategy{service: service, framework: intakemodels.FrameworkCrewAI},
		&legacyFrameworkBuildStrategy{service: service, framework: intakemodels.FrameworkLangGraph},
		&legacyFrameworkBuildStrategy{service: service, framework: intakemodels.FrameworkAgentSDK},
	}
}

// typeScriptBuildStrategy is today's build moved into the Node family unchanged.
type typeScriptBuildStrategy struct {
	service *buildService
}

// Framework returns "typescript".
func (strategy *typeScriptBuildStrategy) Framework() string {
	return intakemodels.FrameworkTypeScript
}

// Build runs the TypeScript build.
func (strategy *typeScriptBuildStrategy) Build(ctx context.Context, run *types.BuildRun) (buildmodels.BuildResult, error) {
	result, err := strategy.service.buildTypeScript(ctx, strategy.service.buildRunOf(run))
	if result.TestStatus == "" {
		result.TestedFolder = "src"
		result.TestStatus = shared.TestStatusTested
	}
	return result, err
}

// legacyFrameworkBuildStrategy keeps today's TypeScript-first path for frameworks whose direct build is a later
// slice (S01-087): LangGraph, n8n and Agent SDK. Its result is labelled "converted, not tested".
type legacyFrameworkBuildStrategy struct {
	service   *buildService
	framework string
}

// Framework returns the unfinished framework of this strategy.
func (strategy *legacyFrameworkBuildStrategy) Framework() string {
	return strategy.framework
}

// Build runs today's path and marks the result converted, not tested.
func (strategy *legacyFrameworkBuildStrategy) Build(ctx context.Context, run *types.BuildRun) (buildmodels.BuildResult, error) {
	result, err := strategy.service.buildTypeScript(ctx, strategy.service.buildRunOf(run))
	result.TestedFolder = shared.ProductProgramForResultFolder(run.Framework)
	result.TestStatus = shared.TestStatusConverted
	if result.Export.TestStatus == "" {
		result.Export.TestedFolder = result.TestedFolder
		result.Export.TestStatus = shared.TestStatusConverted
	}
	return result, err
}
