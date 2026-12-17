package build

import (
	"context"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// Agent SDK product package install settings.
const (
	agentSDKFrameworkName       = "agent-sdk"
	agentSDKPackageManifestPath = "exports/agent-sdk/node_modules/@anthropic-ai/claude-agent-sdk/package.json"
	agentSDKInstallTimeout      = 20 * time.Minute
)

// agentSDKInstallQuestion is the one question before npm ci runs in the product folder.
func (service *productEnvironmentService) agentSDKInstallQuestion() sharedmodels.Question {
	return sharedmodels.Question{
		ID:      pythonEnvironmentQuestionPrefix + agentSDKFrameworkName,
		Text:    "Install the Agent SDK packages of agent-sdk into exports/agent-sdk with npm ci? Your system Node and global packages are not changed.",
		Kind:    sharedmodels.QuestionKindConfirm,
		Default: sharedmodels.ConfirmAnswerNo,
		Why:     "Without them Forge can build the product, but not run it. It runs npm ci in the product's own folder.",
	}
}

// agentSDKPackageInstalled reports whether the product's own node_modules holds the pinned Agent SDK package.
func (service *productEnvironmentService) agentSDKPackageInstalled() (bool, string) {
	installed, err := service.dependencies.ProjectStore.FileExists(agentSDKPackageManifestPath)
	if err != nil {
		return false, "the Agent SDK package could not be checked: " + err.Error()
	}
	return installed, ""
}

// checkAgentSDKEnvironment answers whether the Agent SDK product can run: its node_modules holds the SDK or it
// cannot run yet. It installs and asks nothing.
func (service *productEnvironmentService) checkAgentSDKEnvironment() (types.ProductEnvironment, error) {
	installed, checkReason := service.agentSDKPackageInstalled()
	if installed {
		return types.ProductEnvironment{Status: types.ProductEnvironmentReady, Reused: true}, nil
	}
	reason := checkReason
	if reason == "" {
		reason = "its packages are not installed: exports/agent-sdk/node_modules/@anthropic-ai/claude-agent-sdk is missing"
	}
	status := types.ProductEnvironmentNotAllowed
	hasYes, err := service.hasRecordedYes(pythonEnvironmentQuestionPrefix + agentSDKFrameworkName)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	if hasYes {
		status = types.ProductEnvironmentNotReady
	}
	return types.ProductEnvironment{Status: status, Reason: reason}, nil
}

// prepareAgentSDKEnvironment runs npm ci in exports/agent-sdk after one recorded yes. Without a yes it returns the
// not-allowed answer unchanged, never an error, so the product is built but not run.
func (service *productEnvironmentService) prepareAgentSDKEnvironment(ctx context.Context, prompter types.Prompter) (types.ProductEnvironment, error) {
	installed, _ := service.agentSDKPackageInstalled()
	if installed {
		return types.ProductEnvironment{Status: types.ProductEnvironmentReady, Reused: true}, nil
	}
	question := service.agentSDKInstallQuestion()
	isAllowed, err := service.hasRecordedYes(question.ID)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	if !isAllowed {
		isAllowed, err = service.ask(question, prompter)
		if err != nil {
			return types.ProductEnvironment{}, err
		}
	}
	if !isAllowed {
		service.dependencies.Logger.Info("agent-sdk packages not installed: no recorded yes", "framework", agentSDKFrameworkName)
		return types.ProductEnvironment{Status: types.ProductEnvironmentNotAllowed,
			Reason: "its packages are not installed: exports/agent-sdk/node_modules is missing; npm ci runs after a yes"}, nil
	}
	installDirectory := compiletarget.ExportDirectoryOf(agentSDKFrameworkName)
	result, runError := service.dependencies.ProcessRunner.Run(ctx, types.ProcessRequest{
		Command:          []string{"npm", "ci"},
		WorkingDirectory: service.dependencies.ProjectStore.RootDirectory() + "/" + installDirectory,
		Env:              compiletarget.WithoutForeignPythonVariables(service.dependencies.Environment),
		Timeout:          agentSDKInstallTimeout,
	})
	if ctx.Err() != nil {
		return types.ProductEnvironment{}, ctx.Err()
	}
	if runError != nil {
		return types.ProductEnvironment{}, builderrors.NewErrPythonEnvironmentFailed(agentSDKFrameworkName, "run npm ci", runError.Error(), runError)
	}
	if result.ExitCode != 0 {
		detail := strings.TrimSpace(string(result.Stderr))
		if detail == "" {
			detail = strings.TrimSpace(string(result.Stdout))
		}
		return types.ProductEnvironment{}, builderrors.NewErrPythonEnvironmentFailed(agentSDKFrameworkName, "run npm ci", detail, nil)
	}
	installed, _ = service.agentSDKPackageInstalled()
	if !installed {
		return types.ProductEnvironment{}, builderrors.NewErrPythonEnvironmentFailed(agentSDKFrameworkName, "run npm ci",
			"npm ci ended but exports/agent-sdk/node_modules/@anthropic-ai/claude-agent-sdk is missing", nil)
	}
	return types.ProductEnvironment{Status: types.ProductEnvironmentReady}, nil
}
