package shared

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// Timings and settings of the setup check.
const (
	SetupHelperTimeout       = 10 * time.Second
	helperRepairTimeout      = 10 * time.Minute
	nodeNeededVersion        = "Node 22.18 or newer"
	helperAgentRunMethod     = "agent.run"
	defaultProgramCommand    = "forge"
	setupPythonFramework     = "python"
	setupCrewAIFramework     = "crewai"
	setupLangGraphFramework  = "langgraph"
	setupN8NFramework        = "n8n"
	setupTypeScriptFramework = "typescript"
	setupAgentSDKFramework   = "agent-sdk"
	coreTypeScript           = "sidecar-ts"
	corePython               = "sidecar-py"
	coreScripted             = "scripted"
)

type setupCheckService struct {
	dependencies types.SetupCheckDependencies
}

// NewSetupCheckService builds the setup check service. A nil logger logs nothing.
func NewSetupCheckService(dependencies types.SetupCheckDependencies) types.SetupCheckService {
	if dependencies.Logger == nil {
		dependencies.Logger = slog.New(slog.DiscardHandler)
	}
	if strings.TrimSpace(dependencies.ProgramCommand) == "" {
		dependencies.ProgramCommand = defaultProgramCommand
	}
	return &setupCheckService{dependencies: dependencies}
}

// SetupCheckIsReady reports whether every required item is ok. A not_needed item does not block.
func SetupCheckIsReady(items []types.SetupCheckItem) bool {
	return len(SetupCheckMissingItems(items)) == 0
}

// SetupCheckMissingItems returns every item that is not ok and not not_needed, in list order.
func SetupCheckMissingItems(items []types.SetupCheckItem) []types.SetupCheckItem {
	missing := []types.SetupCheckItem{}
	for _, item := range items {
		if item.Status != types.SetupStatusOK && item.Status != types.SetupStatusNotNeeded {
			missing = append(missing, item)
		}
	}
	return missing
}

// Check runs every item in a fixed order and returns the list. It never stops at the first problem.
func (service *setupCheckService) Check(ctx context.Context) []types.SetupCheckItem {
	items := []types.SetupCheckItem{}
	items = append(items, service.checkOpenRouterKey())

	core := service.helperCore()
	nodeReported := false
	var nodeItem types.SetupCheckItem
	if core != coreScripted {
		helperFolderItem := service.checkHelperFolder(core)
		items = append(items, helperFolderItem)
		nodeItem = service.checkNode(ctx)
		items = append(items, nodeItem)
		nodeReported = true
		if helperFolderItem.Status == types.SetupStatusOK && (core == corePython || nodeItem.Status == types.SetupStatusOK) {
			items = append(items, service.checkHelperSDK(ctx, core))
		}
	}

	items = append(items, service.checkProductRuntime(ctx, core, nodeItem, nodeReported))
	service.logItems(items)
	return items
}

// helperCore returns the configured core name, or "" when the helper settings are unusable.
func (service *setupCheckService) helperCore() string {
	if service.dependencies.Helper == nil {
		return ""
	}
	return service.dependencies.Helper.Core()
}

// checkOpenRouterKey checks that a key is saved. The key itself is never read into an item or a log.
func (service *setupCheckService) checkOpenRouterKey() types.SetupCheckItem {
	item := types.SetupCheckItem{Name: types.SetupItemOpenRouterKey, Needed: "an OpenRouter key", Fix: service.programCommand("login")}
	if service.dependencies.LoginService == nil {
		item.Status = types.SetupStatusUnknown
		item.Found = "could not check the saved key"
		return item
	}
	_, err := service.dependencies.LoginService.SavedOpenRouterAPIKey()
	if err == nil {
		item.Status = types.SetupStatusOK
		item.Found = "saved in .forge/credentials.json"
		item.Fix = ""
		return item
	}
	var notLoggedIn *sharederrors.ErrNotLoggedIn
	if errors.As(err, &notLoggedIn) {
		item.Status = types.SetupStatusMissing
		item.Found = "not saved"
		return item
	}
	item.Status = types.SetupStatusUnknown
	item.Found = "could not read the saved key"
	return item
}

// checkHelperFolder checks that the helper entry file exists.
func (service *setupCheckService) checkHelperFolder(core string) types.SetupCheckItem {
	item := types.SetupCheckItem{Name: types.SetupItemHelperFolder, Needed: "Forge's AI helper folder"}
	if core != coreTypeScript && core != corePython || service.dependencies.Helper == nil {
		item.Status = types.SetupStatusUnknown
		item.Found = "the FORGE_CORE setting is not usable"
		item.Fix = "set FORGE_CORE to sidecar-ts or sidecar-py"
		return item
	}
	entryPath, entryError := service.dependencies.Helper.EntryPath()
	if entryError != nil {
		item.Status = types.SetupStatusUnknown
		item.Found = "could not find the helper folder"
		item.Fix = "check FORGE_SIDECAR_HOME"
		return item
	}
	exists, existsError := service.dependencies.Helper.EntryExists()
	if existsError != nil {
		item.Status = types.SetupStatusUnknown
		item.Found = "could not read the helper folder"
		item.Fix = "check the permissions of " + entryPath
		return item
	}
	if !exists {
		item.Status = types.SetupStatusMissing
		item.Found = "not found"
		item.Fix = "set FORGE_SIDECAR_HOME to the folder that holds sidecars, or reinstall Forge"
		return item
	}
	item.Status = types.SetupStatusOK
	item.Found = "found"
	return item
}

// checkNode checks the node program with the build's version rule.
func (service *setupCheckService) checkNode(ctx context.Context) types.SetupCheckItem {
	item := types.SetupCheckItem{Name: types.SetupItemNode, Needed: nodeNeededVersion,
		Fix: "install Node 22.18 or newer, or set FORGE_NODE_COMMAND"}
	if service.dependencies.NodeChecker == nil {
		item.Status = types.SetupStatusUnknown
		item.Found = "could not check node"
		return item
	}
	version, err := service.dependencies.NodeChecker.CheckNodeVersion(ctx)
	if err == nil {
		item.Status = types.SetupStatusOK
		item.Found = version
		item.Fix = ""
		return item
	}
	return nodeProblemItem(item, version, err)
}

// nodeProblemItem turns a node check error into the item status, found text and fix.
func nodeProblemItem(item types.SetupCheckItem, version string, err error) types.SetupCheckItem {
	var tooOld *builderrors.ErrNodeTooOld
	if errors.As(err, &tooOld) {
		item.Status = types.SetupStatusWrongVersion
		item.Found = tooOld.Found
		item.Needed = tooOld.Minimum + " or newer"
		return item
	}
	var notInstalled *builderrors.ErrNodeNotInstalled
	if errors.As(err, &notInstalled) {
		item.Status = types.SetupStatusMissing
		item.Found = "not found"
		return item
	}
	var unreadable *builderrors.ErrNodeVersionUnreadable
	if errors.As(err, &unreadable) {
		item.Status = types.SetupStatusUnknown
		item.Found = "could not read the node version"
		return item
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		item.Status = types.SetupStatusUnknown
		item.Found = "the node check did not answer"
		return item
	}
	item.Status = types.SetupStatusMissing
	item.Found = "not found"
	if strings.TrimSpace(version) != "" {
		item.Found = version
	}
	return item
}

// checkHelperSDK checks the helper's own runtime and hello answer, without an OpenRouter key.
func (service *setupCheckService) checkHelperSDK(ctx context.Context, core string) types.SetupCheckItem {
	repairCommand, commandError := service.helperRepairCommand()
	item := types.SetupCheckItem{Name: types.SetupItemHelperSDK, Needed: "the helper SDK " + service.pinnedHelperSDKVersion(),
		Fix: repairCommand}
	if commandError != nil {
		item.Fix = "install the helper SDK in the helper folder"
	}
	if core == corePython {
		if problem := service.pythonHelperProblem(ctx, repairCommand); problem != nil {
			item.Status = problem.status
			item.Found = problem.found
			item.Fix = problem.fix
			return item
		}
	}
	timeout := service.helperTimeout()
	hello, err := service.dependencies.Helper.ReadHello(ctx, timeout)
	if err != nil {
		return helperStartProblemItem(item, err, timeout)
	}
	return helperHelloItem(item, hello, service.pinnedHelperSDKVersion())
}

// helperReadProblem is a Python helper problem before the hello request.
type helperReadProblem struct {
	status string
	found  string
	fix    string
}

// pythonHelperProblem checks Python 3.11 and the helper's own .venv.
func (service *setupCheckService) pythonHelperProblem(ctx context.Context, repairCommand string) *helperReadProblem {
	if service.dependencies.Helper == nil || !service.dependencies.Helper.VenvReady() {
		return &helperReadProblem{status: types.SetupStatusMissing, found: "its .venv is missing", fix: repairCommand}
	}
	if service.dependencies.PythonFinder == nil {
		return &helperReadProblem{status: types.SetupStatusUnknown, found: "could not check the helper Python", fix: repairCommand}
	}
	_, err := service.dependencies.PythonFinder.FindPythonFor(ctx, setupPythonFramework)
	if err == nil {
		return nil
	}
	if isPythonVersionProblem(err) {
		return &helperReadProblem{status: types.SetupStatusWrongVersion, found: "Python is older than 3.11", fix: repairCommand}
	}
	return &helperReadProblem{status: types.SetupStatusMissing, found: "no Python 3.11 or newer was found", fix: repairCommand}
}

// helperStartProblemItem turns a helper start error into an item. A timeout is unknown, never a crash.
func helperStartProblemItem(item types.SetupCheckItem, err error, timeout time.Duration) types.SetupCheckItem {
	item.Status = types.SetupStatusUnknown
	if helperTimedOut(err) {
		item.Found = "the helper did not answer within " + timeout.String()
		return item
	}
	item.Found = "the helper did not start"
	return item
}

// helperTimeout returns the configured helper timeout, or the 10s default.
func (service *setupCheckService) helperTimeout() time.Duration {
	if service.dependencies.HelperTimeout > 0 {
		return service.dependencies.HelperTimeout
	}
	return SetupHelperTimeout
}

// helperTimedOut reports whether the helper start failed because the check's 10s limit passed.
func helperTimedOut(err error) bool {
	var timedOut *sharederrors.ErrSidecarCallTimedOut
	if errors.As(err, &timedOut) || errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var unavailable *sharederrors.ErrSidecarUnavailable
	return errors.As(err, &unavailable) && strings.Contains(unavailable.Reason, "did not answer")
}

// helperHelloItem turns the hello answer into the item; ready only when agent.run is announced.
func helperHelloItem(item types.SetupCheckItem, hello types.HelloResult, pinnedVersion string) types.SetupCheckItem {
	if !containsText(hello.Capabilities, helperAgentRunMethod) {
		item.Status = types.SetupStatusMissing
		item.Found = helperUnavailableText(hello)
		return item
	}
	if pinnedVersion != "" && hello.SDKVersion != pinnedVersion {
		item.Status = types.SetupStatusWrongVersion
		item.Found = "version " + printableVersion(hello.SDKVersion)
		return item
	}
	item.Status = types.SetupStatusOK
	item.Found = hello.SDKVersion
	if item.Found == "" {
		item.Found = "installed"
	}
	item.Fix = ""
	return item
}

// helperUnavailableText names the reason code in plain words; a missing field is "reason unknown".
func helperUnavailableText(hello types.HelloResult) string {
	if hello.Unavailable == nil {
		return "reason unknown"
	}
	switch hello.Unavailable.Code {
	case types.HelloUnavailableSDKNotInstalled:
		return "its package is not installed (sdk_not_installed)"
	case types.HelloUnavailableSDKIncomplete:
		return "its package is incomplete (sdk_incomplete)"
	case "":
		return "reason unknown"
	}
	return "reason unknown"
}

func printableVersion(version string) string {
	if strings.TrimSpace(version) == "" {
		return "unknown"
	}
	return version
}

// checkProductRuntime checks the runtime of the framework fixed in config.json.
func (service *setupCheckService) checkProductRuntime(ctx context.Context, core string, nodeItem types.SetupCheckItem, nodeReported bool) types.SetupCheckItem {
	framework := service.fixedFramework()
	item := types.SetupCheckItem{Name: types.SetupItemProductRuntime}
	if framework == setupN8NFramework {
		item.Status = types.SetupStatusNotNeeded
		item.Needed = "none"
		return item
	}
	if framework == setupTypeScriptFramework || framework == setupAgentSDKFramework {
		if core == coreScripted {
			item.Status = types.SetupStatusNotNeeded
			item.Found = "scripted mode"
			item.Needed = "none"
			return item
		}
		return service.checkNodeRuntime(ctx, item, nodeItem, nodeReported)
	}
	if framework == setupPythonFramework || framework == setupCrewAIFramework || framework == setupLangGraphFramework {
		return service.checkPythonRuntime(ctx, framework, item)
	}
	item.Status = types.SetupStatusNotNeeded
	item.Found = "no runtime check for " + framework
	item.Needed = "none"
	return item
}

// checkNodeRuntime uses the node item when it was already checked, so one Node problem gives one item.
func (service *setupCheckService) checkNodeRuntime(ctx context.Context, item types.SetupCheckItem, nodeItem types.SetupCheckItem, nodeReported bool) types.SetupCheckItem {
	item.Needed = nodeNeededVersion
	item.Fix = "install Node 22.18 or newer, or set FORGE_NODE_COMMAND"
	if !nodeReported {
		nodeResult := service.checkNode(ctx)
		nodeResult.Name = types.SetupItemProductRuntime
		return nodeResult
	}
	if nodeItem.Status != types.SetupStatusOK {
		item.Status = types.SetupStatusNotNeeded
		item.Found = "the Node item above shows the problem"
		item.Fix = ""
		return item
	}
	item.Status = types.SetupStatusOK
	item.Found = nodeItem.Found
	item.Fix = ""
	return item
}

// checkPythonRuntime finds a Python that fits the chosen Python framework.
func (service *setupCheckService) checkPythonRuntime(ctx context.Context, framework string, item types.SetupCheckItem) types.SetupCheckItem {
	item.Needed = pythonNeededText(framework)
	if service.dependencies.PythonFinder == nil {
		item.Status = types.SetupStatusUnknown
		item.Found = "could not check Python"
		item.Fix = "check Python yourself: run python3 --version"
		return item
	}
	found, err := service.dependencies.PythonFinder.FindPythonFor(ctx, framework)
	if err == nil {
		item.Status = types.SetupStatusOK
		item.Found = "Python " + found.Version
		return item
	}
	return pythonProblemItem(item, err)
}

// pythonProblemItem turns a finder error into the item status and the S01 fix.
func pythonProblemItem(item types.SetupCheckItem, err error) types.SetupCheckItem {
	var missing *sharederrors.ErrFrameworkRuntimeMissing
	if errors.As(err, &missing) {
		item.Status = types.SetupStatusMissing
		item.Found = "no fitting Python was found"
		if isPythonVersionProblem(err) {
			item.Status = types.SetupStatusWrongVersion
			item.Found = missing.Reason
		}
		item.Fix = missing.InstallCommand
		return item
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		item.Status = types.SetupStatusUnknown
		item.Found = "the Python check did not answer"
	} else {
		item.Status = types.SetupStatusUnknown
		item.Found = "could not check Python"
	}
	item.Fix = "check Python yourself: run python3 --version"
	return item
}

// pythonNeededText describes the Python range from versions.json, or the minimum alone.
func pythonNeededText(framework string) string {
	version, err := FrameworkVersionOf(framework)
	if err != nil || version.PythonMin == "" {
		return "Python 3.11 or newer"
	}
	text := "Python " + version.PythonMin + " or newer"
	if version.PythonBelow != "" {
		text += " and below " + version.PythonBelow
	}
	return text
}

// isPythonVersionProblem reports whether a finder error says a found Python does not fit.
func isPythonVersionProblem(err error) bool {
	var missing *sharederrors.ErrFrameworkRuntimeMissing
	return errors.As(err, &missing) && strings.Contains(missing.Reason, "is Python")
}

// fixedFramework returns the framework saved by login, or typescript when none is saved.
func (service *setupCheckService) fixedFramework() string {
	if service.dependencies.LoginService == nil {
		return setupTypeScriptFramework
	}
	return service.dependencies.LoginService.SavedFramework()
}

// pinnedHelperSDKVersion returns the pinned helper SDK version, if the helper knows it.
func (service *setupCheckService) pinnedHelperSDKVersion() string {
	if service.dependencies.Helper == nil {
		return ""
	}
	return service.dependencies.Helper.PinnedSDKVersion()
}

// helperRepairCommand returns the full setup command for the helper folder.
func (service *setupCheckService) helperRepairCommand() (string, error) {
	if service.dependencies.Helper == nil {
		return "", sharederrors.NewErrInvalidInput("helper", "is not configured")
	}
	return service.dependencies.Helper.RepairCommand()
}

// programCommand returns the running program with arguments.
func (service *setupCheckService) programCommand(arguments string) string {
	if service.dependencies.ProgramCommand == "" {
		return defaultProgramCommand + " " + arguments
	}
	if arguments == "" {
		return service.dependencies.ProgramCommand
	}
	return service.dependencies.ProgramCommand + " " + arguments
}

// CanRepairHelper reports whether npm ci can run in the TypeScript helper folder now.
func (service *setupCheckService) CanRepairHelper() bool {
	if service.helperCore() != coreTypeScript || service.dependencies.Helper == nil || service.dependencies.ProcessRunner == nil {
		return false
	}
	folder, err := service.dependencies.Helper.Folder()
	if err != nil || folder == "" {
		return false
	}
	info, err := os.Stat(folder)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0o200 == 0 {
		return false
	}
	_, err = service.dependencies.ProcessRunner.LookPath("npm")
	return err == nil
}

// RepairHelper runs npm ci in the real helper folder. The caller has already asked the user.
func (service *setupCheckService) RepairHelper(ctx context.Context) error {
	if !service.CanRepairHelper() {
		return sharederrors.NewErrHelperRepairFailed("the helper folder cannot be repaired here; run the printed command yourself", nil)
	}
	folder, err := service.dependencies.Helper.Folder()
	if err != nil {
		service.dependencies.Logger.Error("helper repair failed", "core", coreTypeScript, "reason", "the helper folder is unknown")
		return sharederrors.NewErrHelperRepairFailed("the helper folder is unknown", err)
	}
	result, err := service.dependencies.ProcessRunner.Run(ctx, types.ProcessRequest{
		Command: []string{"npm", "ci"}, WorkingDirectory: folder, Timeout: helperRepairTimeout,
	})
	if err != nil {
		service.dependencies.Logger.Error("helper repair failed", "core", coreTypeScript, "reason", "npm ci could not start")
		return sharederrors.NewErrHelperRepairFailed("npm ci could not start", err)
	}
	if result.ExitCode != 0 {
		service.dependencies.Logger.Error("helper repair failed", "core", coreTypeScript, "reason", "npm ci exited non-zero", "exit_code", result.ExitCode)
		return sharederrors.NewErrHelperRepairFailed(fmt.Sprintf("npm ci exited with code %d", result.ExitCode), nil)
	}
	service.dependencies.Logger.Info("helper SDK installed", "core", coreTypeScript)
	return nil
}

// logItems writes only item names and statuses, never a key, a path or the fix text.
func (service *setupCheckService) logItems(items []types.SetupCheckItem) {
	for _, item := range items {
		if item.Status == types.SetupStatusOK || item.Status == types.SetupStatusNotNeeded {
			continue
		}
		service.dependencies.Logger.Warn("setup item is not ready", "name", item.Name, "status", item.Status)
	}
	service.dependencies.Logger.Info("setup check finished", "ready", SetupCheckIsReady(items), "items", len(items))
}

// containsText reports whether the list holds text.
func containsText(list []string, text string) bool {
	for _, item := range list {
		if item == text {
			return true
		}
	}
	return false
}
