package build

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"strconv"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/types"
)

// Agent SDK product package install settings.
const (
	agentSDKFrameworkName       = "agent-sdk"
	agentSDKInstallDirectory    = "exports/agent-sdk"
	agentSDKPackageManifestPath = agentSDKInstallDirectory + "/node_modules/@anthropic-ai/claude-agent-sdk/package.json"
	agentSDKOwnerMarkPath       = agentSDKInstallDirectory + "/forge-made.txt"
	agentSDKReadyMarkPath       = agentSDKInstallDirectory + "/forge-ready.txt"
	agentSDKInstallTimeout      = 20 * time.Minute
	agentSDKLoadTimeout         = time.Minute
	agentSDKLoadCheckScript     = `import("@anthropic-ai/claude-agent-sdk").then(() => console.log("ok"), (error) => { console.error(error instanceof Error ? error.message : String(error)); process.exit(1); })`
	agentSDKInstallStep         = "run npm ci"
	agentSDKMarkStep            = "mark the Agent SDK packages ready"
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

// agentSDKPinnedVersion returns the one Agent SDK version this Forge pins.
func agentSDKPinnedVersion() (string, error) {
	version, err := shared.FrameworkVersionOf(agentSDKFrameworkName)
	if err != nil {
		return "", err
	}
	return version.Version, nil
}

// agentSDKPackageInstalled reports whether the export holds the pinned Agent SDK package and it loads.
func (service *productEnvironmentService) agentSDKPackageInstalled(ctx context.Context) (bool, string, error) {
	content, err := service.dependencies.ProjectStore.ReadFile(agentSDKPackageManifestPath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, "its packages are not installed: " + agentSDKPackageManifestPath + " is missing", nil
	}
	if err != nil {
		return false, "the Agent SDK package could not be checked: " + err.Error(), nil //nolint:nilerr // a read failure is reported as the package check reason
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(content, &manifest); err != nil {
		return false, "the Agent SDK package manifest could not be read: " + err.Error(), nil //nolint:nilerr // an unreadable manifest is reported as the package check reason
	}
	pinned, err := agentSDKPinnedVersion()
	if err != nil {
		return false, err.Error(), nil //nolint:nilerr // a missing pinned version is reported as the package check reason
	}
	if manifest.Version != pinned {
		return false, "its packages are the wrong version: exports/agent-sdk holds Agent SDK " + manifest.Version + ", not the pinned " + pinned, nil
	}
	loadReason, loadError := service.agentSDKPackageLoads(ctx)
	if loadError != nil {
		return false, "", loadError
	}
	if loadReason != "" {
		return false, loadReason, nil
	}
	return true, "", nil
}

// agentSDKPackageLoads runs a short real node start that imports the SDK from the export folder. It returns why the
// package does not load, or "" when it loads; a cancelled context is returned as its error.
func (service *productEnvironmentService) agentSDKPackageLoads(ctx context.Context) (string, error) {
	if service.dependencies.ProcessRunner == nil {
		return "the Agent SDK package could not be loaded: no process runner", nil
	}
	result, runError := service.dependencies.ProcessRunner.Run(ctx, types.ProcessRequest{
		Command:          []string{"node", "-e", agentSDKLoadCheckScript},
		WorkingDirectory: service.dependencies.ProjectStore.RootDirectory() + "/" + agentSDKInstallDirectory,
		Env:              compiletarget.WithoutForeignPythonVariables(service.dependencies.Environment),
		Timeout:          agentSDKLoadTimeout,
	})
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if runError != nil {
		return "its packages are installed but the Agent SDK does not load: " + runError.Error(), nil //nolint:nilerr // a load failure is reported as the load check reason
	}
	if result.ExitCode != 0 {
		detail := strings.TrimSpace(string(result.Stderr))
		if detail == "" {
			detail = strings.TrimSpace(string(result.Stdout))
		}
		if detail == "" {
			detail = "node exited with code " + strconv.Itoa(result.ExitCode)
		}
		return "its packages are installed but the Agent SDK does not load: " + detail, nil
	}
	return "", nil
}

// checkAgentSDKEnvironment answers whether the Agent SDK product can run: its node_modules holds the SDK or it
// cannot run yet. It installs and asks nothing.
func (service *productEnvironmentService) checkAgentSDKEnvironment(ctx context.Context) (types.ProductEnvironment, error) {
	if ctx.Err() != nil {
		return types.ProductEnvironment{}, ctx.Err()
	}
	installed, checkReason, checkError := service.agentSDKPackageInstalled(ctx)
	if checkError != nil {
		return types.ProductEnvironment{}, checkError
	}
	if installed {
		return types.ProductEnvironment{Status: types.ProductEnvironmentReady, Reused: true}, nil
	}
	reason := checkReason
	if reason == "" {
		reason = "its packages are not installed: exports/agent-sdk/node_modules/@anthropic-ai/claude-agent-sdk is missing"
	}
	if ctx.Err() != nil {
		return types.ProductEnvironment{}, ctx.Err()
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
	installDirectory := compiletarget.ExportDirectoryOf(agentSDKFrameworkName)
	if err := service.guardFolderInstallUsesNoLink(agentSDKFrameworkName, installDirectory, ""); err != nil {
		return types.ProductEnvironment{}, err
	}
	ready, err := service.agentSDKAlreadyInstalled(ctx)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	if ready {
		return types.ProductEnvironment{Status: types.ProductEnvironmentReady, Reused: true}, nil
	}
	allowed, err := service.recordOrAskAgentSDKInstall(prompter)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	if !allowed {
		service.dependencies.Logger.Info("agent-sdk packages not installed: no recorded yes", "framework", agentSDKFrameworkName)
		return types.ProductEnvironment{Status: types.ProductEnvironmentNotAllowed,
			Reason: "its packages are not installed: exports/agent-sdk/node_modules is missing; npm ci runs after a yes"}, nil
	}
	// Only one Forge at a time installs into this project.
	lockContent, err := service.takeInstallLock(agentSDKFrameworkName)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	defer service.releaseInstallLock(lockContent)
	// Another Forge may have finished this install while the person was asked.
	ready, err = service.agentSDKAlreadyInstalled(ctx)
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	if ready {
		return types.ProductEnvironment{Status: types.ProductEnvironmentReady, Reused: true}, nil
	}
	return service.installAgentSDK(ctx, installDirectory)
}

// agentSDKAlreadyInstalled reports whether the export already holds the pinned package that loads.
func (service *productEnvironmentService) agentSDKAlreadyInstalled(ctx context.Context) (bool, error) {
	installed, _, checkError := service.agentSDKPackageInstalled(ctx)
	return installed, checkError
}

// recordOrAskAgentSDKInstall returns the recorded yes, else asks the one Agent SDK install question.
func (service *productEnvironmentService) recordOrAskAgentSDKInstall(prompter types.Prompter) (bool, error) {
	question := service.agentSDKInstallQuestion()
	isAllowed, err := service.hasRecordedYes(question.ID)
	if err != nil {
		return false, err
	}
	if isAllowed {
		return true, nil
	}
	return service.ask(question, prompter)
}

// installAgentSDK runs npm ci in exports/agent-sdk after the guards and writes the ready mark.
func (service *productEnvironmentService) installAgentSDK(ctx context.Context, installDirectory string) (types.ProductEnvironment, error) {
	// The folder can have become a link while the person answered. Never write through it.
	if err := service.guardFolderInstallUsesNoLink(agentSDKFrameworkName, installDirectory, pythonInstallStartsReason); err != nil {
		return types.ProductEnvironment{}, err
	}
	if err := service.writeAgentSDKMark(agentSDKOwnerMarkPath, pythonOwnerMarkText); err != nil {
		return types.ProductEnvironment{}, err
	}
	if _, err := service.runAgentSDKNpmCI(ctx, installDirectory); err != nil {
		return types.ProductEnvironment{}, err
	}
	if err := service.guardFolderInstallUsesNoLink(agentSDKFrameworkName, installDirectory, pythonInstallStartsReason); err != nil {
		return types.ProductEnvironment{}, err
	}
	installed, reason, checkError := service.agentSDKPackageInstalled(ctx)
	if checkError != nil {
		return types.ProductEnvironment{}, checkError
	}
	if !installed {
		return types.ProductEnvironment{}, builderrors.NewErrPythonEnvironmentFailed(agentSDKFrameworkName, agentSDKInstallStep, reason, nil)
	}
	pinned, err := agentSDKPinnedVersion()
	if err != nil {
		return types.ProductEnvironment{}, err
	}
	if err := service.writeAgentSDKMark(agentSDKReadyMarkPath, pinned+"\n"); err != nil {
		return types.ProductEnvironment{}, err
	}
	return types.ProductEnvironment{Status: types.ProductEnvironmentReady}, nil
}

// runAgentSDKNpmCI runs npm ci in the export folder and returns the result when it exits zero.
func (service *productEnvironmentService) runAgentSDKNpmCI(ctx context.Context, installDirectory string) (types.ProcessResult, error) {
	result, runError := service.dependencies.ProcessRunner.Run(ctx, types.ProcessRequest{
		Command:          []string{"npm", "ci"},
		WorkingDirectory: service.dependencies.ProjectStore.RootDirectory() + "/" + installDirectory,
		Env:              compiletarget.WithoutForeignPythonVariables(service.dependencies.Environment),
		Timeout:          agentSDKInstallTimeout,
	})
	if ctx.Err() != nil {
		return types.ProcessResult{}, ctx.Err()
	}
	if runError != nil {
		return types.ProcessResult{}, builderrors.NewErrPythonEnvironmentFailed(agentSDKFrameworkName, agentSDKInstallStep, runError.Error(), runError)
	}
	if result.ExitCode != 0 {
		detail := strings.TrimSpace(string(result.Stderr))
		if detail == "" {
			detail = strings.TrimSpace(string(result.Stdout))
		}
		return types.ProcessResult{}, builderrors.NewErrPythonEnvironmentFailed(agentSDKFrameworkName, agentSDKInstallStep, detail, nil)
	}
	return result, nil
}

// writeAgentSDKMark writes one Forge mark into the Agent SDK export.
func (service *productEnvironmentService) writeAgentSDKMark(markPath string, content string) error {
	if err := service.dependencies.ProjectStore.WriteFile(markPath, []byte(content)); err != nil {
		return builderrors.NewErrPythonEnvironmentFailed(agentSDKFrameworkName, agentSDKMarkStep, err.Error(), err)
	}
	return nil
}
