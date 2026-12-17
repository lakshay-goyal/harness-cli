package compiletarget

import (
	"encoding/json"
	"errors"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/types"
)

// frameworkVersionsName names the embedded version list in errors.
const frameworkVersionsName = "frameworks/versions.json"

// mcpPackageEntry is the entry of the MCP client package, which every Python export installs.
const mcpPackageEntry = "mcp"

// pinnedVersionSeparator joins a Python package and its one exact version: crewai==1.15.52.
const pinnedVersionSeparator = "=="

// FrameworkVersionOf returns the pinned version and the Python or Node range of one entry of versions.json.
func FrameworkVersionOf(name string) (types.FrameworkVersion, error) {
	var versions types.FrameworkVersions
	if err := json.Unmarshal(assets.FrameworkVersionsJSON, &versions); err != nil {
		return types.FrameworkVersion{}, builderrors.NewErrRenderingTemplate(frameworkVersionsName, err)
	}
	version, isListed := versions.Frameworks[name]
	if !isListed {
		return types.FrameworkVersion{}, builderrors.NewErrRenderingTemplate(frameworkVersionsName, errors.New("no entry for "+name))
	}
	return version, nil
}

// PinnedPythonPackages returns what the export of one Python framework installs, for example
// ["crewai==1.15.52", "mcp==1.30.0"]. Plain python has no framework package.
func PinnedPythonPackages(framework string) ([]string, error) {
	frameworkVersion, err := FrameworkVersionOf(framework)
	if err != nil {
		return nil, err
	}
	mcpVersion, err := FrameworkVersionOf(mcpPackageEntry)
	if err != nil {
		return nil, err
	}
	pinnedPackages := []string{}
	if frameworkVersion.Package != "" {
		pinnedPackages = append(pinnedPackages, frameworkVersion.Package+pinnedVersionSeparator+frameworkVersion.Version)
	}
	return append(pinnedPackages, mcpVersion.Package+pinnedVersionSeparator+mcpVersion.Version), nil
}
