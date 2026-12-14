package config

import (
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/types"
)

// Core names FORGE_CORE accepts.
const (
	CoreSidecarTypeScript = "sidecar-ts"
	CoreSidecarPython     = "sidecar-py"
	CoreScripted          = "scripted"
)

// Environment variable names and defaults for the agent core.
const (
	CoreEnvName         = "FORGE_CORE"
	CoreScriptEnvName   = "FORGE_CORE_SCRIPT"
	BuilderModelEnvName = "FORGE_BUILDER_MODEL"
	HelperModelEnvName  = "FORGE_HELPER_MODEL"
	DefaultCore         = CoreSidecarTypeScript
	DefaultBuilderModel = "claude-opus-5-5"
	DefaultHelperModel  = "claude-haiku-5-5"
)

// coreScriptRequiredReason is the reason given when the scripted core has no script.
const coreScriptRequiredReason = "is required when FORGE_CORE is scripted"

// allowedCores lists every value FORGE_CORE may have.
var allowedCores = []string{CoreSidecarTypeScript, CoreSidecarPython, CoreScripted}

// LoadCoreConfig reads the core settings from the environment.
// The script file itself is read later, by the scripted core, not here.
func LoadCoreConfig() (types.CoreConfig, error) {
	core, err := ReadChoiceEnvOrDefault(CoreEnvName, DefaultCore, allowedCores)
	if err != nil {
		return types.CoreConfig{}, err
	}

	coreConfig := types.CoreConfig{
		Core:         core,
		ScriptPath:   readEnvOrDefault(CoreScriptEnvName, ""),
		BuilderModel: readEnvOrDefault(BuilderModelEnvName, DefaultBuilderModel),
		HelperModel:  readEnvOrDefault(HelperModelEnvName, DefaultHelperModel),
	}

	if coreConfig.Core == CoreScripted && strings.TrimSpace(coreConfig.ScriptPath) == "" {
		return types.CoreConfig{}, sharederrors.NewErrInvalidInput(CoreScriptEnvName, coreScriptRequiredReason)
	}
	return coreConfig, nil
}
