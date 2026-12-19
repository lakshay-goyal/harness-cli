package compiletarget

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// minimumNodeVersion is the oldest node that runs generated TypeScript with type stripping by default.
const minimumNodeVersion = "22.18.0"

// DefaultNodeProgramName names node in errors when the failure does not say which program it tried.
const DefaultNodeProgramName = "node"

// compileCheckArguments is how the compile check runs the compiled project: node src/main.ts --check.
var compileCheckArguments = []string{"src/main.ts", "--check"}

// pythonCheckArguments is how the compile check runs an exported Python project: python main.py --check.
var pythonCheckArguments = []string{"main.py", "--check"}

// Reasons NewCompileService gives for a bad target list.
const (
	blankTargetNameReason      = "a target has a blank name"
	duplicateTargetReasonStart = "duplicate target "
)

// UnknownErrorCode is logged for a failure that carries no error code (for example a cancelled context).
const UnknownErrorCode = "internal_error"

type compileService struct {
	specService      types.SpecService
	intentService    types.IntentService
	targetsByName    map[string]types.CompileTarget
	targetNames      []string
	projectFileStore types.FileStore
	openOutputStore  func(directory string) types.FileStore
	nodeRunner       types.NodeRunner
	pythonCheck      types.PythonCheckSettings
	checkTimeout     time.Duration
	logger           *slog.Logger
}

// NewCompileService builds the compile service. Every target must have a name no other target has.
func NewCompileService(specService types.SpecService, intentService types.IntentService, targets []types.CompileTarget,
	projectFileStore types.FileStore, openOutputStore func(directory string) types.FileStore,
	nodeRunner types.NodeRunner, pythonCheck types.PythonCheckSettings, checkTimeout time.Duration, logger *slog.Logger) (types.CheckingCompileService, error) {
	targetsByName := map[string]types.CompileTarget{}
	targetNames := []string{}
	for _, target := range targets {
		name := target.Name()
		if strings.TrimSpace(name) == "" {
			return nil, sharederrors.NewErrInvalidInput("targets", blankTargetNameReason)
		}
		if _, alreadyRegistered := targetsByName[name]; alreadyRegistered {
			return nil, sharederrors.NewErrInvalidInput("targets", duplicateTargetReasonStart+name)
		}
		targetsByName[name] = target
		targetNames = append(targetNames, name)
	}
	sort.Strings(targetNames)
	return &compileService{
		specService:      specService,
		intentService:    intentService,
		targetsByName:    targetsByName,
		targetNames:      targetNames,
		projectFileStore: projectFileStore,
		openOutputStore:  openOutputStore,
		nodeRunner:       nodeRunner,
		pythonCheck:      pythonCheck,
		checkTimeout:     checkTimeout,
		logger:           logger,
	}, nil
}

// TargetNames returns the registered target names in byte order.
func (service *compileService) TargetNames() []string {
	return append([]string{}, service.targetNames...)
}

// Compile compiles spec.yaml into a project with one target and checks that the project loads.
func (service *compileService) Compile(ctx context.Context, targetName string, outDirectory string) (buildmodels.CompileResult, error) {
	// 1. Find the target; "" means typescript.
	target, err := service.findTarget(targetName)
	if err != nil {
		return service.compileFailed(targetName, err)
	}
	// 2. Check --out and open the store the project is written into.
	if err := service.guardOutDirectory(outDirectory); err != nil {
		return service.compileFailed(target.Name(), err)
	}
	outputStore := service.outputStoreFor(target, outDirectory)
	// 3. TypeScript needs node 22.18 or newer: check it before anything is read or written.
	nodeVersion, err := service.checkNodeBeforeCompiling(ctx, target)
	if err != nil {
		return service.compileFailed(target.Name(), err)
	}
	// 4. Load spec.yaml; the spec rules must all pass.
	spec, err := service.specService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return service.compileFailed(target.Name(), err)
	}
	if err := guardSpecHasNoProblems(service.findSpecRuleProblems(spec)); err != nil {
		return service.compileFailed(target.Name(), err)
	}
	// 5. Load the intent (it gives the owner's time zone).
	intent, err := service.intentService.GetIntent()
	if err != nil {
		return service.compileFailed(target.Name(), err)
	}
	// 6. Compile: the target writes every file of the project.
	result, err := target.Compile(spec, intent, outputStore)
	if err != nil {
		return service.compileFailed(target.Name(), explainMissedRefusal(target, spec, intent, err))
	}
	result.Warnings, err = service.warningTexts(spec, intent)
	if err != nil {
		return service.compileFailed(target.Name(), err)
	}
	// 7. The project must load: `node src/main.ts --check` for TypeScript, `python3 main.py --check` for the
	//    python family; the other targets have no load check.
	result, err = service.checkProjectLoads(ctx, target, outputStore, result, nodeVersion)
	if err != nil {
		return service.compileFailed(target.Name(), err)
	}
	// 8. Log the success and say what was written.
	service.logger.Info("compile finished", "target", result.Target, "files", len(result.Files),
		"templated_files", result.TemplatedFiles, "llm_files", result.LLMFiles, "kept_files", len(result.KeptFiles))
	return result, nil
}

// checkProjectLoads runs the target's load check, if it has one, and marks the result checked.
func (service *compileService) checkProjectLoads(ctx context.Context, target types.CompileTarget, outputStore types.FileStore, result buildmodels.CompileResult, nodeVersion string) (buildmodels.CompileResult, error) {
	if targetNeedsNode(target) {
		return service.checkNodeProjectLoads(ctx, target, outputStore, result, nodeVersion)
	}
	if intake.IsPythonFamilyFramework(target.Name()) {
		return service.checkPythonProjectRuns(ctx, outputStore, result)
	}
	return result, nil
}

// checkNodeProjectLoads runs the Node load check and, for Agent SDK, checks that its packages are installed.
func (service *compileService) checkNodeProjectLoads(ctx context.Context, target types.CompileTarget, outputStore types.FileStore, result buildmodels.CompileResult, nodeVersion string) (buildmodels.CompileResult, error) {
	if target.Name() == FrameworkAgentSDK && !resultHasFile(result, "src/workflow.ts") {
		// The old single-agent project keeps its simple shape and no node load check.
		return result, nil
	}
	if err := service.checkCompiledProject(ctx, target, outputStore, result); err != nil {
		return result, err
	}
	result.Checked = true
	result.NodeVersion = nodeVersion
	if target.Name() != FrameworkAgentSDK {
		return result, nil
	}
	installed, reason := agentSDKPackageInstalled(outputStore)
	if installed {
		return result, nil
	}
	result.Checked = false
	result.BuiltNotRun = true
	result.NotRunReason = notCheckedReasonPrefix + reason
	return result, nil
}

// FrameworkAgentSDK is the compile target name of the Claude Agent SDK engine project.
const FrameworkAgentSDK = "agent-sdk"

// agentSDKPackageInstalled reports whether the product's own node_modules holds the pinned Agent SDK package.
func agentSDKPackageInstalled(outputStore types.FileStore) (bool, string) {
	packagePath := "node_modules/@anthropic-ai/claude-agent-sdk/package.json"
	installed, err := outputStore.FileExists(packagePath)
	if err != nil {
		return false, "the Agent SDK package could not be checked: " + err.Error()
	}
	if !installed {
		return false, "its packages are not installed: " + packagePath + " is missing; npm ci in exports/agent-sdk installs them after a recorded yes"
	}
	pinned, err := shared.FrameworkVersionOf("agent-sdk")
	if err != nil {
		return false, "the pinned Agent SDK version cannot be read: " + err.Error()
	}
	content, err := outputStore.ReadFile(packagePath)
	if err != nil {
		return false, "the Agent SDK package manifest cannot be read: " + err.Error()
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(content, &manifest); err != nil || manifest.Version != pinned.Version {
		return false, fmt.Sprintf("the Agent SDK package is not the pinned version %s: install the pinned packages with npm ci in exports/agent-sdk", pinned.Version)
	}
	return true, ""
}

// resultHasFile reports whether a compile result lists a path.
func resultHasFile(result buildmodels.CompileResult, wanted string) bool {
	for _, filePath := range result.Files {
		if filePath == wanted {
			return true
		}
	}
	return false
}

// checkPythonProjectRuns runs the load check with the product's own Python when the product is ready. Else it runs with
// the configured Python, which is enough to load the files, and the result says why the product was built, not run.
func (service *compileService) checkPythonProjectRuns(ctx context.Context, outputStore types.FileStore, result buildmodels.CompileResult) (buildmodels.CompileResult, error) {
	environment, err := service.checkProductEnvironment(ctx, result.Target)
	if err != nil {
		return result, err
	}
	isReady := environment.Status == types.ProductEnvironmentReady
	pythonProgram := service.pythonCheck.Command
	if isReady {
		pythonProgram = environment.PythonPath
	}
	hasPinnedFramework, err := service.checkPythonProject(ctx, pythonProgram, outputStore, result)
	if err != nil {
		return result, err
	}
	result.Checked = isReady && hasPinnedFramework
	result.BuiltNotRun = !isReady || !hasPinnedFramework
	if result.BuiltNotRun {
		if !isReady {
			result.NotRunReason = notCheckedReasonPrefix + environment.Reason
		} else {
			result.NotRunReason = notCheckedReasonPrefix + pinnedFrameworkNotSeenReason
		}
	}
	return result, nil
}

// checkProductEnvironment asks the one function that knows whether a Python product can run.
func (service *compileService) checkProductEnvironment(ctx context.Context, framework string) (types.ProductEnvironment, error) {
	if service.pythonCheck.EnvironmentChecker == nil {
		return types.ProductEnvironment{Status: types.ProductEnvironmentNotAllowed, Reason: environmentNotCheckedReason}, nil
	}
	return service.pythonCheck.EnvironmentChecker.CheckProductEnvironment(ctx, types.ProductEnvironmentRequest{Framework: framework})
}

// CheckTargetCanCompile is the dry run of one target: it writes into a store that is thrown away.
func (service *compileService) CheckTargetCanCompile(targetName string, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) error {
	target, err := service.findTarget(targetName)
	if err != nil {
		_, err = service.compileFailed(targetName, err)
		return err
	}
	if _, err := target.Compile(spec, intent, storage.NewMemoryFileStore()); err != nil {
		_, err = service.compileFailed(target.Name(), explainMissedRefusal(target, spec, intent, err))
		return err
	}
	return nil
}

// findSpecRuleProblems lists every broken spec rule, each with a fix text. Compile and CheckSpecForFramework both call
// it, so lint and build say the same.
func (service *compileService) findSpecRuleProblems(spec *designmodels.WorkflowSpec) []designmodels.SpecValidationProblem {
	return definitions.WithFixTexts(service.specService.CheckSpec(spec))
}

// CheckSpecForFramework lists every part of the spec a build for this framework would refuse: broken spec rules
// first, then what the targets refuse. It only reads the spec: no file is written and no program is started.
func (service *compileService) CheckSpecForFramework(framework string, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) ([]designmodels.SpecValidationProblem, error) {
	// 1. A framework without a target cannot be checked.
	frameworkTarget, err := service.findTarget(framework)
	if err != nil {
		return nil, err
	}
	// 2. The build checks the shared spec rules before any target runs. Every framework is now built directly;
	//    n8n gets the shared checks here without the TypeScript block/language rules.
	sharedProblems := definitions.ProblemsOf(definitions.FindUnsupportedParts(spec, intent))
	problems := appendNewProblems(service.findSpecRuleProblems(spec), sharedProblems)
	problems = appendNewProblems(problems, frameworkTarget.CheckSpec(spec, intent))
	if isBuiltDirectly(frameworkTarget.Name()) {
		// TypeScript, plain Python, CrewAI, LangGraph and Agent SDK are built directly, without a TypeScript intermediate.
		return problems, nil
	}
	if frameworkTarget.Name() == intakemodels.FrameworkN8n {
		// n8n is built directly too and has its own block rules; never add the TypeScript target's rules.
		return problems, nil
	}
	// 3. A framework not named above keeps the TypeScript-first path, so a design for it must pass the TypeScript check too.
	typeScriptTarget, err := service.findTarget(buildmodels.CompileTargetTypeScript)
	if err != nil {
		return nil, err
	}
	return appendNewProblems(problems, typeScriptTarget.CheckSpec(spec, intent)), nil
}

// isBuiltDirectly reports whether a framework's build strategy no longer uses the TypeScript intermediate.
func isBuiltDirectly(framework string) bool {
	return framework == buildmodels.CompileTargetTypeScript || framework == intakemodels.FrameworkPython ||
		framework == intakemodels.FrameworkCrewAI || framework == intakemodels.FrameworkLangGraph ||
		framework == intakemodels.FrameworkAgentSDK
}

// appendNewProblems adds the problems whose path is not in the list yet, so one wrong part is reported once. A warning
// already in the list gives way to an error at the same path: the build refuses that part, so it must show as an error.
func appendNewProblems(problems []designmodels.SpecValidationProblem, moreProblems []designmodels.SpecValidationProblem) []designmodels.SpecValidationProblem {
	positionsByPath := map[string]int{}
	for position, problem := range problems {
		positionsByPath[problem.Path] = position
	}
	for _, problem := range moreProblems {
		position, isReported := positionsByPath[problem.Path]
		if !isReported {
			positionsByPath[problem.Path] = len(problems)
			problems = append(problems, problem)
			continue
		}
		if problems[position].Warning && !problem.Warning {
			problems[position] = problem
		}
	}
	return problems
}

// explainMissedRefusal marks a refusal the target's own CheckSpec did not report as a Forge bug, so nobody edits a
// good design because of it. Every other error (a disk error, a broken template) comes back unchanged.
func explainMissedRefusal(target types.CompileTarget, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, err error) error {
	if !isSpecRefusal(err) || countErrorProblems(target.CheckSpec(spec, intent)) > 0 {
		return err
	}
	return builderrors.NewErrBuildCheckMissedRefusal(target.Name(), err)
}

// warningTexts returns "<path>: <message>" for every warning of the build check for the framework of the intent. It is the
// same check lint runs, so build, lint, verify and update show the same warnings.
func (service *compileService) warningTexts(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) ([]string, error) {
	framework, err := intake.FrameworkOf(intent)
	if err != nil {
		return nil, err
	}
	problems, err := service.CheckSpecForFramework(framework, spec, intent)
	if err != nil {
		return nil, err
	}
	warnings := []string{}
	for _, problem := range problems {
		if problem.Warning {
			warnings = append(warnings, problem.Path+": "+problem.Message)
		}
	}
	return warnings, nil
}

// countErrorProblems counts the problems that are not warnings: a warning is not a refusal the check reported.
func countErrorProblems(problems []designmodels.SpecValidationProblem) int {
	count := 0
	for _, problem := range problems {
		if !problem.Warning {
			count++
		}
	}
	return count
}

// isSpecRefusal says whether an error means "this target cannot build this design".
func isSpecRefusal(err error) bool {
	var unsupportedError *builderrors.ErrCompileSpecUnsupported
	var n8nError *builderrors.ErrN8nConstructsUnsupported
	return errors.As(err, &unsupportedError) || errors.As(err, &n8nError)
}

// compileFailed logs a failed compile once, with the target and the error code, and returns the error unchanged.
func (service *compileService) compileFailed(targetName string, err error) (buildmodels.CompileResult, error) {
	errorCode := UnknownErrorCode
	var errorCoder types.ErrorCoder
	if errors.As(err, &errorCoder) {
		errorCode = errorCoder.ErrorCode()
	}
	service.logger.Error("compile failed", "target", targetNameOrDefault(targetName), "error_code", errorCode, "error", err)
	return buildmodels.CompileResult{}, err
}

// targetNameOrDefault returns the target name, or typescript for "".
func targetNameOrDefault(targetName string) string {
	if targetName == "" {
		return buildmodels.CompileTargetTypeScript
	}
	return targetName
}

// findTarget returns the registered target with that exact name; "" means typescript.
func (service *compileService) findTarget(targetName string) (types.CompileTarget, error) {
	target, isRegistered := service.targetsByName[targetNameOrDefault(targetName)]
	if !isRegistered {
		return nil, builderrors.NewErrUnknownCompileTarget(targetName, service.TargetNames())
	}
	return target, nil
}

// outputStoreFor returns the project store for "", else a store rooted at the --out folder.
func (service *compileService) outputStoreFor(target types.CompileTarget, outDirectory string) types.FileStore {
	if outDirectory == "" && (intake.IsPythonFamilyFramework(target.Name()) || target.Name() == FrameworkAgentSDK) {
		// A Python project has its own README.md and requirements.txt, and the Agent SDK product is an export:
		// written into the project root, they would replace the user's files. Without --out it goes where
		// `forge build` exports it.
		exportDirectory := filepath.Join(service.projectFileStore.RootDirectory(), filepath.FromSlash(ExportDirectoryOf(target.Name())))
		return service.openOutputStore(exportDirectory)
	}
	if outDirectory == "" {
		return service.projectFileStore
	}
	return service.openOutputStore(outDirectory)
}

// checkNodeBeforeCompiling runs `node --version` for targets that need node and returns the version.
// The runner's ErrNodeVersionUnreadable comes back unchanged; any other failure means node cannot start.
func (service *compileService) checkNodeBeforeCompiling(ctx context.Context, target types.CompileTarget) (string, error) {
	if !targetNeedsNode(target) {
		return "", nil
	}
	versionText, err := service.nodeRunner.CheckVersion(ctx)
	if err != nil {
		var unreadableError *builderrors.ErrNodeVersionUnreadable
		if errors.As(err, &unreadableError) || IsContextError(err) {
			return "", err
		}
		return "", builderrors.NewErrNodeNotInstalled(nodeProgramNameOf(err), err)
	}
	if err := GuardNodeVersion(DefaultNodeProgramName, versionText); err != nil {
		return "", err
	}
	return versionText, nil
}

// checkCompiledProject runs `node src/main.ts --check` in the output folder and checks what it printed.
// A timeout is a check that ran and failed (exit 6); a cancel comes back unchanged; anything else means node
// cannot start (exit 9).
func (service *compileService) checkCompiledProject(ctx context.Context, target types.CompileTarget, outputStore types.FileStore, result buildmodels.CompileResult) error {
	checkResult, err := service.nodeRunner.Run(ctx, types.NodeRunRequest{
		Directory: outputStore.RootDirectory(),
		Arguments: compileCheckArguments,
		Timeout:   service.checkTimeout,
	})
	if err == nil {
		return EvaluateCompileCheck(checkResult, result.NodeCount, result.SpecHash, target.Name())
	}
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return builderrors.NewErrCompileCheckFailed(timedOutExitCode, timedOutDetail(service.checkTimeout))
	}
	if IsContextError(err) {
		return err
	}
	return builderrors.NewErrNodeNotInstalled(nodeProgramNameOf(err), err)
}

// checkPythonProject runs `python main.py --check` in the output folder and checks what it printed. It returns whether the framework is installed at the pinned version. A timeout is a
// check that ran and failed (exit 6); a cancel comes back unchanged; a program that cannot start is exit 9.
func (service *compileService) checkPythonProject(ctx context.Context, pythonProgram string, outputStore types.FileStore, result buildmodels.CompileResult) (bool, error) {
	if service.pythonCheck.ProcessRunner == nil {
		return false, builderrors.NewErrPythonNotInstalled(service.pythonCheck.Command, errors.New("no process runner"))
	}
	checkResult, err := service.pythonCheck.ProcessRunner.Run(ctx, types.ProcessRequest{
		Command:          append([]string{pythonProgram}, pythonCheckArguments...),
		WorkingDirectory: outputStore.RootDirectory(),
		Env:              WithoutForeignPythonVariables(service.pythonCheck.Environment),
		Timeout:          service.checkTimeout,
	})
	if err == nil {
		return evaluatePythonCheck(result.Target, checkResult, result.NodeCount, result.SpecHash)
	}
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return false, builderrors.NewErrPythonCheckFailed(result.Target, timedOutExitCode, timedOutDetail(service.checkTimeout))
	}
	if IsContextError(err) {
		return false, err
	}
	return false, builderrors.NewErrPythonNotInstalled(pythonProgram, err)
}

// IsContextError reports whether an error is a cancelled or expired context.
func IsContextError(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

// nodeProgramNameOf returns the program a start error names, or "node" when it names none.
func nodeProgramNameOf(err error) string {
	var execError *exec.Error
	if errors.As(err, &execError) {
		return execError.Name
	}
	var pathError *fs.PathError
	if errors.As(err, &pathError) {
		return pathError.Path
	}
	return DefaultNodeProgramName
}
