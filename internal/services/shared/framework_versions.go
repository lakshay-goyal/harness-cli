package shared

import (
	"encoding/json"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/types"
)

// FrameworkVersionOf returns the pinned version and the Python or Node range of one entry of versions.json, the one
// list of the framework versions Forge builds for.
func FrameworkVersionOf(name string) (types.FrameworkVersion, error) {
	versions, err := ReadFrameworkVersions()
	if err != nil {
		return types.FrameworkVersion{}, err
	}
	version, isListed := versions.Frameworks[name]
	if !isListed {
		return types.FrameworkVersion{}, sharederrors.NewErrFrameworkVersionMissing(name, nil)
	}
	return version, nil
}

// ReadFrameworkVersions reads the embedded versions.json.
func ReadFrameworkVersions() (types.FrameworkVersions, error) {
	var versions types.FrameworkVersions
	if err := json.Unmarshal(assets.FrameworkVersionsJSON, &versions); err != nil {
		return types.FrameworkVersions{}, sharederrors.NewErrFrameworkVersionMissing("", err)
	}
	return versions, nil
}

// GuardFrameworkVersionUpdate checks a framework pin change. Forge pins one exact version and changes it only when
// every shared block case passes (S02 decisions).
func GuardFrameworkVersionUpdate(framework string, newVersion string, sharedCasesPassed bool) error {
	allowed := false
	for _, name := range []string{"crewai", "langgraph", "mcp", "agent-sdk", "agent-sdk-python", "n8n"} {
		if name == framework {
			allowed = true
			break
		}
	}
	if !allowed {
		return sharederrors.NewErrInvalidInput("framework", framework+" has no pinned framework version to update")
	}
	trimmed := strings.TrimSpace(newVersion)
	if trimmed == "" || strings.ContainsAny(trimmed, "<>=~^* ") {
		return sharederrors.NewErrInvalidInput("version", "a framework pin must be one exact version such as "+newVersion)
	}
	if !sharedCasesPassed {
		return sharederrors.NewErrInvalidInput("shared_cases", "update a framework pin only after all shared block cases pass")
	}
	return nil
}
