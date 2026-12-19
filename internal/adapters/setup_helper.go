package adapters

import (
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/config"
	"harness_cli/internal/sidecar"
	"harness_cli/internal/types"
)

// setupHelperEnvironment describes the AI helper for the setup check without an OpenRouter key.
type setupHelperEnvironment struct {
	coreConfig           types.CoreConfig
	sidecarConfig        types.SidecarConfig
	typeScriptSDKVersion string
	pythonSDKVersion     string
	logger               *slog.Logger
}

// NewSetupHelperEnvironment builds the helper check of the configured core. The SDK pins come from versions.json.
func NewSetupHelperEnvironment(coreConfig types.CoreConfig, sidecarConfig types.SidecarConfig,
	typeScriptSDKVersion string, pythonSDKVersion string, logger *slog.Logger) types.HelperEnvironment {
	if logger == nil {
		logger = slog.New(slog.DiscardHandler)
	}
	return &setupHelperEnvironment{coreConfig: coreConfig, sidecarConfig: sidecarConfig,
		typeScriptSDKVersion: typeScriptSDKVersion, pythonSDKVersion: pythonSDKVersion, logger: logger}
}

// Core returns the configured core name.
func (environment *setupHelperEnvironment) Core() string { return environment.coreConfig.Core }

// Language returns the helper's language.
func (environment *setupHelperEnvironment) Language() string {
	if environment.coreConfig.Core == config.CoreSidecarPython {
		return sidecar.LanguagePython
	}
	return sidecar.LanguageTypeScript
}

// EntryPath returns the file that must exist before the helper can start.
func (environment *setupHelperEnvironment) EntryPath() (string, error) {
	return SidecarEntryPathFor(environment.coreConfig.Core, environment.sidecarConfig)
}

// EntryExists reports whether the helper entry file exists.
func (environment *setupHelperEnvironment) EntryExists() (bool, error) {
	entryPath, err := environment.EntryPath()
	if err != nil {
		return false, err
	}
	info, err := os.Stat(entryPath)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return !info.IsDir(), nil
}

// Folder returns the helper folder that holds package.json or pyproject.toml.
func (environment *setupHelperEnvironment) Folder() (string, error) {
	switch environment.coreConfig.Core {
	case config.CoreSidecarTypeScript:
		return filepath.Join(environment.sidecarConfig.Home, typeScriptFolderName), nil
	case config.CoreSidecarPython:
		return filepath.Join(environment.sidecarConfig.Home, pythonFolderName), nil
	}
	return "", sharederrors.NewErrInvalidInput(config.CoreEnvName, sidecarCoreReason)
}

// PinnedSDKVersion returns the SDK version this Forge pins for the helper.
func (environment *setupHelperEnvironment) PinnedSDKVersion() string {
	if environment.coreConfig.Core == config.CoreSidecarPython {
		return environment.pythonSDKVersion
	}
	return environment.typeScriptSDKVersion
}

// VenvReady reports whether the Python helper has its own .venv; the TypeScript helper needs none.
func (environment *setupHelperEnvironment) VenvReady() bool {
	if environment.coreConfig.Core != config.CoreSidecarPython {
		return true
	}
	info, err := os.Stat(filepath.Join(environment.sidecarConfig.Home, pythonFolderName, ".venv", "bin", "python"))
	return err == nil && !info.IsDir()
}

// RepairCommand returns the full setup command for the helper folder.
func (environment *setupHelperEnvironment) RepairCommand() (string, error) {
	folder, err := environment.Folder()
	if err != nil {
		return "", err
	}
	quotedFolder := shellQuotePath(folder)
	if environment.coreConfig.Core == config.CoreSidecarPython {
		return "cd " + quotedFolder + " && python3 -m venv .venv && .venv/bin/pip install -e '.[test]'", nil
	}
	return "cd " + quotedFolder + " && npm ci", nil
}

// ReadHello starts the helper without an OpenRouter key, reads hello within timeout and stops it.
func (environment *setupHelperEnvironment) ReadHello(ctx context.Context, timeout time.Duration) (types.HelloResult, error) {
	entryPath, err := environment.EntryPath()
	if err != nil {
		return types.HelloResult{}, err
	}
	spec := ProcessSpecWithEntryPath(environment.coreConfig.Core, entryPath, environment.sidecarConfig, nil)
	spec.HandshakeTimeout = timeout
	spec.Env = helperKeylessEnvironment()
	startContext, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	client, err := NewProcessSidecarStarter(spec, entryPath).StartSidecar(startContext, types.Handlers{})
	if err != nil {
		return types.HelloResult{}, err
	}
	hello := client.Hello()
	if closeError := client.Close(context.WithoutCancel(ctx)); closeError != nil {
		environment.logger.Warn("could not close the setup helper", "language", environment.Language(), "error", closeError.Error())
	}
	return hello, nil
}

// helperKeylessEnvironment clears any model keys from the helper's environment for the setup check. Setting
// ANTHROPIC_API_KEY blank on its own would still leave a key in ANTHROPIC_AUTH_TOKEN, so both are cleared.
func helperKeylessEnvironment() []string {
	return []string{
		"ANTHROPIC_API_KEY=",
		"ANTHROPIC_AUTH_TOKEN=",
		"ANTHROPIC_BASE_URL=",
		"OPENROUTER_API_KEY=",
	}
}

// shellQuotePath single-quotes a path for a displayed shell command, escaping every single quote as '\” and
// neutralising shell expansions such as $, backticks, semicolons and ampersands.
func shellQuotePath(path string) string {
	return "'" + strings.ReplaceAll(path, "'", "'\\''") + "'"
}
