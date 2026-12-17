package adapters

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/adapters/scriptedadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/config"
	"harness_cli/internal/sidecar"
	"harness_cli/internal/types"
)

// Where the sidecar hosts live inside SidecarConfig.Home, and how each one is started (D15).
const (
	typeScriptFolderName     = "typescript"
	pythonFolderName         = "python"
	nodeProgram              = "node"
	systemPythonProgram      = "python3"
	pythonModuleFlag         = "-m"
	pythonSidecarModule      = "forge_sidecar"
	toolCallDeciderField     = "tool_call_decider"
	anyCoreReason            = "must be sidecar-ts, sidecar-py or scripted"
	sidecarCoreReason        = "must be sidecar-ts or sidecar-py"
	coreScriptReason         = "is required when FORGE_CORE is scripted"
	sidecarDeciderReason     = "is required for a sidecar core"
	openRouterKeySourceField = "openrouter_api_key_source"
	sidecarKeySourceReason   = "is required for a sidecar core"
	missingEntryReasonText   = "%s does not exist (check FORGE_SIDECAR_HOME)"
)

// NewCoreAdapterFromConfig builds the core FORGE_CORE names. A sidecar core starts on first use and sends every
// model call to OpenRouter with the user's own key, so it needs a saved key; the scripted core calls no model.
func NewCoreAdapterFromConfig(coreConfig types.CoreConfig, sidecarConfig types.SidecarConfig,
	decider types.ToolCallDecider, openRouterAPIKey types.OpenRouterAPIKeySource, logger *slog.Logger) (types.ClosableCoreAdapter, error) {
	return NewPricedCoreAdapterFromConfig(coreConfig, sidecarConfig, decider, openRouterAPIKey, nil, logger)
}

// NewPricedCoreAdapterFromConfig is NewCoreAdapterFromConfig with the pricer a sidecar core uses to work out what every
// run cost. A nil pricer leaves the sidecar's own cost figure.
func NewPricedCoreAdapterFromConfig(coreConfig types.CoreConfig, sidecarConfig types.SidecarConfig,
	decider types.ToolCallDecider, openRouterAPIKey types.OpenRouterAPIKeySource, pricer types.RunUsagePricer,
	logger *slog.Logger) (types.ClosableCoreAdapter, error) {
	switch coreConfig.Core {
	case config.CoreScripted:
		return newScriptedClosableCoreAdapter(coreConfig.ScriptPath)
	case config.CoreSidecarTypeScript, config.CoreSidecarPython:
		return newPricedLazySidecarCoreAdapter(coreConfig.Core, sidecarConfig, decider, openRouterAPIKey, pricer, logger)
	}
	return nil, sharederrors.NewErrInvalidInput(config.CoreEnvName, anyCoreReason)
}

// SidecarProcessSpecFor returns how to start the host for core sidecar-ts or sidecar-py.
func SidecarProcessSpecFor(core string, sidecarConfig types.SidecarConfig, logger *slog.Logger) (types.ProcessSpec, error) {
	entryPath, err := SidecarEntryPathFor(core, sidecarConfig)
	if err != nil {
		return types.ProcessSpec{}, err
	}
	return ProcessSpecWithEntryPath(core, entryPath, sidecarConfig, logger), nil
}

// ProcessSpecWithEntryPath builds the start spec of a sidecar core whose entry path is already known.
func ProcessSpecWithEntryPath(core string, entryPath string, sidecarConfig types.SidecarConfig, logger *slog.Logger) types.ProcessSpec {
	spec := types.ProcessSpec{HandshakeTimeout: sidecarConfig.HandshakeTimeout, Logger: logger}
	if core == config.CoreSidecarTypeScript {
		spec.Language = sidecar.LanguageTypeScript
		spec.Command = []string{nodeProgram, entryPath}
		spec.WorkingDirectory = filepath.Join(sidecarConfig.Home, typeScriptFolderName)
		return spec
	}
	spec.Language = sidecar.LanguagePython
	spec.Command = []string{pythonProgramFor(sidecarConfig.Home), pythonModuleFlag, pythonSidecarModule}
	spec.WorkingDirectory = filepath.Join(sidecarConfig.Home, pythonFolderName)
	return spec
}

// SidecarEntryPathFor returns the file that must exist before the host can start.
func SidecarEntryPathFor(core string, sidecarConfig types.SidecarConfig) (string, error) {
	switch core {
	case config.CoreSidecarTypeScript:
		return filepath.Join(sidecarConfig.Home, typeScriptFolderName, "bin", "forge-sidecar.mjs"), nil
	case config.CoreSidecarPython:
		return filepath.Join(sidecarConfig.Home, pythonFolderName, pythonSidecarModule, "__main__.py"), nil
	}
	return "", sharederrors.NewErrInvalidInput(config.CoreEnvName, sidecarCoreReason)
}

// NewProcessSidecarStarter returns a starter that checks entryPath exists, then calls sidecar.Start.
func NewProcessSidecarStarter(spec types.ProcessSpec, entryPath string) types.SidecarStarter {
	return &processSidecarStarter{spec: spec, entryPath: entryPath}
}

// processSidecarStarter starts a real sidecar process.
type processSidecarStarter struct {
	spec      types.ProcessSpec
	entryPath string
}

// Language returns the language of the host it starts.
func (starter *processSidecarStarter) Language() string {
	return starter.spec.Language
}

// StartSidecar checks the host's entry file first, so a wrong FORGE_SIDECAR_HOME gives a clear message
// instead of a crash, then starts the process (R26).
func (starter *processSidecarStarter) StartSidecar(ctx context.Context, handlers types.Handlers) (types.Client, error) {
	entryInfo, statError := os.Stat(starter.entryPath)
	if statError != nil || entryInfo.IsDir() {
		reason := fmt.Sprintf(missingEntryReasonText, starter.entryPath)
		return nil, sharederrors.NewErrSidecarUnavailable(starter.spec.Language, reason, statError)
	}
	return sidecar.Start(ctx, starter.spec, handlers)
}

// scriptedClosableCoreAdapter is the scripted core with a Close that does nothing: it owns no process.
type scriptedClosableCoreAdapter struct {
	types.CoreAdapter
}

// Close returns nil: the scripted core has nothing to stop.
func (adapter scriptedClosableCoreAdapter) Close(ctx context.Context) error {
	return nil
}

// newScriptedClosableCoreAdapter loads the script FORGE_CORE_SCRIPT names. Script errors pass through unchanged.
func newScriptedClosableCoreAdapter(scriptPath string) (types.ClosableCoreAdapter, error) {
	if strings.TrimSpace(scriptPath) == "" {
		return nil, sharederrors.NewErrInvalidInput(config.CoreScriptEnvName, coreScriptReason)
	}
	scriptedCore, err := scriptedadapters.NewScriptedCoreAdapter(scriptPath)
	if err != nil {
		return nil, err
	}
	return scriptedClosableCoreAdapter{CoreAdapter: scriptedCore}, nil
}

// NewLazySidecarCoreAdapter builds a sidecar core whose process starts on the first Run or Fork (D02). The user's
// OpenRouter key is read then too, so a command that calls no model never reads it (ADR 0008).
func NewLazySidecarCoreAdapter(core string, sidecarConfig types.SidecarConfig, decider types.ToolCallDecider,
	openRouterAPIKey types.OpenRouterAPIKeySource, logger *slog.Logger) (types.ClosableCoreAdapter, error) {
	return newPricedLazySidecarCoreAdapter(core, sidecarConfig, decider, openRouterAPIKey, nil, logger)
}

// newPricedLazySidecarCoreAdapter is NewLazySidecarCoreAdapter with the pricer of the runs (nil for none).
func newPricedLazySidecarCoreAdapter(core string, sidecarConfig types.SidecarConfig, decider types.ToolCallDecider,
	openRouterAPIKey types.OpenRouterAPIKeySource, pricer types.RunUsagePricer, logger *slog.Logger) (types.ClosableCoreAdapter, error) {
	if decider == nil {
		return nil, sharederrors.NewErrInvalidInput(toolCallDeciderField, sidecarDeciderReason)
	}
	if openRouterAPIKey == nil {
		return nil, sharederrors.NewErrInvalidInput(openRouterKeySourceField, sidecarKeySourceReason)
	}
	entryPath, err := SidecarEntryPathFor(core, sidecarConfig)
	if err != nil {
		return nil, err
	}
	starter := &OpenRouterSidecarStarter{
		Spec:             ProcessSpecWithEntryPath(core, entryPath, sidecarConfig, logger),
		EntryPath:        entryPath,
		OpenRouterAPIKey: openRouterAPIKey,
		StartProcess:     NewProcessSidecarStarter,
	}
	return coreadapters.NewSidecarCoreAdapterWithPricer(starter, decider, pricer), nil
}

// OpenRouterSidecarStarter starts a sidecar whose Agent SDK calls OpenRouter with the user's key, read at start.
type OpenRouterSidecarStarter struct {
	Spec             types.ProcessSpec
	EntryPath        string
	OpenRouterAPIKey types.OpenRouterAPIKeySource
	// startProcess makes the starter that runs the process; NewProcessSidecarStarter, or a recording fake in tests.
	StartProcess func(spec types.ProcessSpec, entryPath string) types.SidecarStarter
}

// Language returns the language of the host it starts.
func (starter *OpenRouterSidecarStarter) Language() string {
	return starter.Spec.Language
}

// Logger returns the logger of the sidecar process, for safe warnings such as a refused capability.
func (starter *OpenRouterSidecarStarter) Logger() *slog.Logger {
	return starter.Spec.Logger
}

// StartSidecar reads the key (ErrNotLoggedIn when none is saved), adds the OpenRouter variables and starts the host.
func (starter *OpenRouterSidecarStarter) StartSidecar(ctx context.Context, handlers types.Handlers) (types.Client, error) {
	apiKey, err := starter.OpenRouterAPIKey()
	if err != nil {
		return nil, err
	}
	spec := WithOpenRouterEnvironment(starter.Spec, apiKey)
	return starter.StartProcess(spec, starter.EntryPath).StartSidecar(ctx, handlers)
}

// WithOpenRouterEnvironment returns the spec with the variables that point its Agent SDK at OpenRouter with apiKey.
func WithOpenRouterEnvironment(spec types.ProcessSpec, apiKey string) types.ProcessSpec {
	spec.Env = openrouteradapters.SidecarEnvironment(apiKey)
	return spec
}

// pythonProgramFor returns the host's own virtual-environment Python when it is a file, else python3 from PATH.
func pythonProgramFor(home string) string {
	venvPythonPath := filepath.Join(home, pythonFolderName, ".venv", "bin", "python")
	venvPythonInfo, err := os.Stat(venvPythonPath)
	if err != nil || venvPythonInfo.IsDir() {
		return systemPythonProgram
	}
	return venvPythonPath
}
