package shared

import (
	"encoding/json"
	"regexp"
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

// frameworkPinPattern is one exact version such as 1.15.52, 0.3.332 or 1.15.53-rc.1.
var frameworkPinPattern = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+)+(?:-[0-9A-Za-z]+(?:\.[0-9A-Za-z-]+)*)?$`)

// GuardFrameworkVersionUpdate checks a framework pin change. Forge pins one exact version and changes it only when
// every shared block case passes (S02 decisions). There is no runtime framework-pin updater: the owner edits
// versions.json in a repository change after the shared runtime cases pass and this guard accepts the new exact pin.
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
	if trimmed == "" || strings.ContainsAny(trimmed, "<>=~^* ") || !frameworkPinPattern.MatchString(trimmed) {
		return sharederrors.NewErrInvalidInput("version", "a framework pin must be one exact version such as "+newVersion)
	}
	if !sharedCasesPassed {
		return sharederrors.NewErrInvalidInput("shared_cases", "update a framework pin only after all shared block cases pass")
	}
	return nil
}
