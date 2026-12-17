package build

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// Programs and arguments the finder starts.
const (
	uvProgramName      = "uv"
	pipName            = "pip" // the uv command and the Python module have the same name
	pythonVersionFlag  = "--version"
	uvSystemFlag       = "--system" // ignore a .venv in the current folder: it belongs to the user's own code
	pythonProbeTimeout = 30 * time.Second
)

// What ErrFrameworkRuntimeMissing tells the user to do.
const (
	pythonDownloadCommand = "uv python install 3.12"
	pythonInstallWithout  = "install Python 3.12 from https://www.python.org/downloads/, or install uv from https://docs.astral.sh/uv/ and run: " + pythonDownloadCommand
	pythonForcedFix       = "set FORGE_PYTHON_COMMAND to a Python that fits, or remove it so Forge looks for one"
)

// pythonProgramNames are the programs looked for on PATH. 3.12 comes first: every pinned package supports it.
var pythonProgramNames = []string{"python3.12", "python3.13", "python3.11", "python3"}

// pythonDownloadArguments are the words of pythonDownloadCommand.
var pythonDownloadArguments = strings.Fields(pythonDownloadCommand)

type pythonFinder struct {
	dependencies types.PythonFinderDependencies
}

// NewPythonFinder is the factory for PythonFinder.
func NewPythonFinder(dependencies types.PythonFinderDependencies) types.PythonFinder {
	return &pythonFinder{dependencies: dependencies}
}

// FindPythonFor returns the first Python on this computer whose version fits the framework. It only asks programs for
// their version: it installs nothing and writes nothing.
func (finder *pythonFinder) FindPythonFor(ctx context.Context, framework string) (types.FoundPython, error) {
	// 1. Read the range the framework needs.
	allowedRange, err := pythonRangeOf(framework)
	if err != nil {
		return types.FoundPython{}, err
	}
	// 2. FORGE_PYTHON_COMMAND wins. When it does not fit, stop and say why; never replace it silently.
	if finder.dependencies.ForcedCommand != "" {
		return finder.checkForcedCommand(ctx, framework, allowedRange)
	}
	// 3. Then the project's own environment.
	found, fits, err := finder.lookInProjectEnvironment(ctx, framework, allowedRange)
	if err != nil || fits {
		return found, err
	}
	// 4. Then the usual names on PATH.
	for _, programName := range pythonProgramNames {
		found, fits = finder.lookOnPath(ctx, programName, allowedRange)
		if fits {
			return found, nil
		}
	}
	// 5. Then the Pythons uv knows about.
	found, fits = finder.lookWithUv(ctx, allowedRange)
	if fits {
		return found, nil
	}
	// 6. A cancelled search found nothing, but that does not mean that Python is missing.
	if ctx.Err() != nil {
		return types.FoundPython{}, ctx.Err()
	}
	return types.FoundPython{}, finder.runtimeMissing(framework, allowedRange)
}

// CheckForcedPython checks only FORGE_PYTHON_COMMAND, also when the project has a working environment: the person named
// one Python, and Forge never replaces it silently (D86).
func (finder *pythonFinder) CheckForcedPython(ctx context.Context, framework string) error {
	if finder.dependencies.ForcedCommand == "" {
		return nil
	}
	allowedRange, err := pythonRangeOf(framework)
	if err != nil {
		return err
	}
	_, err = finder.checkForcedCommand(ctx, framework, allowedRange)
	return err
}

// checkForcedCommand accepts FORGE_PYTHON_COMMAND when its version fits.
func (finder *pythonFinder) checkForcedCommand(ctx context.Context, framework string, allowedRange pythonRange) (types.FoundPython, error) {
	command := finder.dependencies.ForcedCommand
	version, isReadable := finder.askVersion(ctx, command)
	if ctx.Err() != nil {
		return types.FoundPython{}, ctx.Err()
	}
	if !isReadable {
		reason := "FORGE_PYTHON_COMMAND is " + command + ", which does not start or prints no Python version"
		return types.FoundPython{}, sharederrors.NewErrFrameworkRuntimeMissing(framework, reason, pythonForcedFix)
	}
	if !allowedRange.contains(version) {
		reason := "FORGE_PYTHON_COMMAND is " + command + ", which is Python " + version.text + "; " + framework + " needs Python " + allowedRange.describe()
		return types.FoundPython{}, sharederrors.NewErrFrameworkRuntimeMissing(framework, reason, pythonForcedFix)
	}
	return types.FoundPython{Path: command, Version: version.text, Source: types.PythonSourceForcedCommand}, nil
}

// lookInProjectEnvironment tries the python of exports/<framework>/.venv.
func (finder *pythonFinder) lookInProjectEnvironment(ctx context.Context, framework string, allowedRange pythonRange) (types.FoundPython, bool, error) {
	relativePath := compiletarget.PythonEnvironmentProgramOf(framework)
	exists, err := finder.dependencies.ProjectStore.FileExists(relativePath)
	if err != nil {
		return types.FoundPython{}, false, builderrors.NewErrPythonEnvironmentFailed(framework, pythonEnvironmentLookupStep, err.Error(), err)
	}
	if !exists {
		return types.FoundPython{}, false, nil
	}
	programPath := filepath.Join(finder.dependencies.ProjectStore.RootDirectory(), filepath.FromSlash(relativePath))
	found, fits := finder.tryProgram(ctx, programPath, allowedRange, types.PythonSourceProjectEnvironment)
	return found, fits, nil
}

// lookOnPath tries one program name on PATH. A missing name is simply not a fit.
func (finder *pythonFinder) lookOnPath(ctx context.Context, programName string, allowedRange pythonRange) (types.FoundPython, bool) {
	programPath, err := finder.dependencies.ProcessRunner.LookPath(programName)
	if err != nil {
		return types.FoundPython{}, false
	}
	return finder.tryProgram(ctx, programPath, allowedRange, types.PythonSourcePath)
}

// lookWithUv asks uv for a Python in the range. uv also knows the Pythons it downloaded itself, which are not on PATH.
func (finder *pythonFinder) lookWithUv(ctx context.Context, allowedRange pythonRange) (types.FoundPython, bool) {
	if !finder.hasUv() {
		return types.FoundPython{}, false
	}
	result, err := finder.dependencies.ProcessRunner.Run(ctx, types.ProcessRequest{
		Command: []string{uvProgramName, "python", "find", allowedRange.uvRequest(), uvSystemFlag},
		Env:     compiletarget.WithoutForeignPythonVariables(finder.dependencies.Environment),
		Timeout: pythonProbeTimeout,
	})
	programPath := strings.TrimSpace(string(result.Stdout))
	if err != nil || result.ExitCode != 0 || programPath == "" {
		return types.FoundPython{}, false
	}
	return finder.tryProgram(ctx, programPath, allowedRange, types.PythonSourceUv)
}

// hasUv reports whether uv is on PATH.
func (finder *pythonFinder) hasUv() bool {
	_, err := finder.dependencies.ProcessRunner.LookPath(uvProgramName)
	return err == nil
}

// tryProgram starts one program with --version and keeps it when the version fits.
func (finder *pythonFinder) tryProgram(ctx context.Context, programPath string, allowedRange pythonRange, source string) (types.FoundPython, bool) {
	version, isReadable := finder.askVersion(ctx, programPath)
	if !isReadable || !allowedRange.contains(version) {
		return types.FoundPython{}, false
	}
	return types.FoundPython{Path: programPath, Version: version.text, Source: source}, true
}

// askVersion runs `<program> --version`. A program that cannot start or prints something else has no version.
func (finder *pythonFinder) askVersion(ctx context.Context, program string) (pythonVersion, bool) {
	result, err := finder.dependencies.ProcessRunner.Run(ctx, types.ProcessRequest{
		Command: []string{program, pythonVersionFlag},
		Env:     compiletarget.WithoutForeignPythonVariables(finder.dependencies.Environment),
		Timeout: pythonProbeTimeout,
	})
	if err != nil || result.ExitCode != 0 {
		return pythonVersion{}, false
	}
	return parsePythonVersion(string(result.Stdout))
}

// runtimeMissing says which Python is missing and what installs it on this computer, with or without uv.
func (finder *pythonFinder) runtimeMissing(framework string, allowedRange pythonRange) error {
	reason := "no Python " + allowedRange.describe() + " was found"
	if finder.hasUv() {
		return sharederrors.NewErrFrameworkRuntimeMissing(framework, reason, pythonDownloadCommand)
	}
	return sharederrors.NewErrFrameworkRuntimeMissing(framework, reason, pythonInstallWithout)
}
