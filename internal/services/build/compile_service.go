package build

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"os/exec"
	"sort"
	"strings"
	"time"

	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/storage"
)

// minimumNodeVersion is the oldest node that runs generated TypeScript with type stripping by default.
const minimumNodeVersion = "22.18.0"

// DefaultNodeProgramName names node in errors when the failure does not say which program it tried.
const DefaultNodeProgramName = "node"

// compileCheckArguments is how the compile check runs the compiled project: node src/main.ts --check.
var compileCheckArguments = []string{"src/main.ts", "--check"}

// Reasons NewCompileService gives for a bad target list.
const (
	blankTargetNameReason      = "a target has a blank name"
	duplicateTargetReasonStart = "duplicate target "
)

// UnknownErrorCode is logged for a failure that carries no error code (for example a cancelled context).
const UnknownErrorCode = "internal_error"

// CompileTarget turns a workflow spec into a runnable project inside one file store.
type CompileTarget interface {
	// Name is the --target name, for example "typescript".
	Name() string
	// Compile writes the project of the spec into out and says what it wrote.
	Compile(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract, out storage.FileStore) (buildmodels.CompileResult, error)
}

// CompileService is `forge compile`: it turns spec.yaml into a project and checks that the project loads.
type CompileService interface {
	// Compile compiles spec.yaml with one target. targetName "" means typescript; outDirectory "" means the project store.
	Compile(ctx context.Context, targetName string, outDirectory string) (buildmodels.CompileResult, error)
	// TargetNames returns the registered target names in byte order.
	TargetNames() []string
}

type compileService struct {
	specService      design.SpecService
	intentService    intake.IntentService
	targetsByName    map[string]CompileTarget
	targetNames      []string
	projectFileStore storage.FileStore
	openOutputStore  func(directory string) storage.FileStore
	nodeRunner       processadapters.NodeRunner
	checkTimeout     time.Duration
	logger           *slog.Logger
}

// NewCompileService builds the compile service. Every target must have a name no other target has.
func NewCompileService(specService design.SpecService, intentService intake.IntentService, targets []CompileTarget,
	projectFileStore storage.FileStore, openOutputStore func(directory string) storage.FileStore,
	nodeRunner processadapters.NodeRunner, checkTimeout time.Duration, logger *slog.Logger) (CompileService, error) {
	targetsByName := map[string]CompileTarget{}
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
	outputStore := service.outputStoreFor(outDirectory)
	// 3. TypeScript needs node 22.18 or newer: check it before anything is read or written.
	nodeVersion, err := service.checkNodeBeforeCompiling(ctx, target)
	if err != nil {
		return service.compileFailed(target.Name(), err)
	}
	// 4. Load spec.yaml; S05's rules must all pass.
	spec, err := service.specService.GetSpec(designmodels.DefaultSpecPath)
	if err != nil {
		return service.compileFailed(target.Name(), err)
	}
	if err := guardSpecHasNoProblems(service.specService.CheckSpec(spec)); err != nil {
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
		return service.compileFailed(target.Name(), err)
	}
	// 7. TypeScript: `node src/main.ts --check` must load the project and print the check line.
	if targetNeedsNode(target) {
		if err := service.checkCompiledProject(ctx, outputStore, result); err != nil {
			return service.compileFailed(target.Name(), err)
		}
		result.Checked = true
		result.NodeVersion = nodeVersion
	}
	// 8. Log the success and say what was written.
	service.logger.Info("compile finished", "target", result.Target, "files", len(result.Files),
		"templated_files", result.TemplatedFiles, "llm_files", result.LLMFiles, "kept_files", len(result.KeptFiles))
	return result, nil
}

// compileFailed logs a failed compile once, with the target and the error code, and returns the error unchanged.
func (service *compileService) compileFailed(targetName string, err error) (buildmodels.CompileResult, error) {
	errorCode := UnknownErrorCode
	var errorCoder sharederrors.ErrorCoder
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
func (service *compileService) findTarget(targetName string) (CompileTarget, error) {
	target, isRegistered := service.targetsByName[targetNameOrDefault(targetName)]
	if !isRegistered {
		return nil, builderrors.NewErrUnknownCompileTarget(targetName, service.TargetNames())
	}
	return target, nil
}

// outputStoreFor returns the project store for "", else a store rooted at the --out folder.
func (service *compileService) outputStoreFor(outDirectory string) storage.FileStore {
	if outDirectory == "" {
		return service.projectFileStore
	}
	return service.openOutputStore(outDirectory)
}

// checkNodeBeforeCompiling runs `node --version` for targets that need node and returns the version.
// The runner's ErrNodeVersionUnreadable comes back unchanged; any other failure means node cannot start.
func (service *compileService) checkNodeBeforeCompiling(ctx context.Context, target CompileTarget) (string, error) {
	if !targetNeedsNode(target) {
		return "", nil
	}
	versionText, err := service.nodeRunner.CheckVersion(ctx)
	if err != nil {
		var unreadableError *builderrors.ErrNodeVersionUnreadable
		if errors.As(err, &unreadableError) || isContextError(err) {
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
func (service *compileService) checkCompiledProject(ctx context.Context, outputStore storage.FileStore, result buildmodels.CompileResult) error {
	checkResult, err := service.nodeRunner.Run(ctx, processadapters.NodeRunRequest{
		Directory: outputStore.RootDirectory(),
		Arguments: compileCheckArguments,
		Timeout:   service.checkTimeout,
	})
	if err == nil {
		return evaluateCompileCheck(checkResult, result.NodeCount, result.SpecHash)
	}
	if errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil {
		return builderrors.NewErrCompileCheckFailed(timedOutExitCode, timedOutDetail(service.checkTimeout))
	}
	if isContextError(err) {
		return err
	}
	return builderrors.NewErrNodeNotInstalled(nodeProgramNameOf(err), err)
}

// isContextError reports whether an error is a cancelled or expired context.
func isContextError(err error) bool {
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
