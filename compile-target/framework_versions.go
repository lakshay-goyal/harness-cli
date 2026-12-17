package compiletarget

import (
	"encoding/json"
	"errors"
	"strings"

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

// requirementsCommentStart starts a comment line in a requirements.txt.
const requirementsCommentStart = "#"

// FrameworkVersionOf returns the pinned version and the Python or Node range of one entry of versions.json.
func FrameworkVersionOf(name string) (types.FrameworkVersion, error) {
	versions, err := readFrameworkVersions()
	if err != nil {
		return types.FrameworkVersion{}, err
	}
	version, isListed := versions.Frameworks[name]
	if !isListed {
		return types.FrameworkVersion{}, builderrors.NewErrRenderingTemplate(frameworkVersionsName, errors.New("no entry for "+name))
	}
	return version, nil
}

// readFrameworkVersions reads the embedded versions.json.
func readFrameworkVersions() (types.FrameworkVersions, error) {
	var versions types.FrameworkVersions
	if err := json.Unmarshal(assets.FrameworkVersionsJSON, &versions); err != nil {
		return types.FrameworkVersions{}, builderrors.NewErrRenderingTemplate(frameworkVersionsName, err)
	}
	return versions, nil
}

// VersionOfPackage returns the versions.json entry of a package line such as "crewai==1.15.52". A package that is not
// listed there gives an empty entry: nobody knows its module or its size.
func VersionOfPackage(packageLine string) (types.FrameworkVersion, error) {
	versions, err := readFrameworkVersions()
	if err != nil {
		return types.FrameworkVersion{}, err
	}
	packageName, _, _ := strings.Cut(packageLine, pinnedVersionSeparator)
	for _, version := range versions.Frameworks {
		if packageName != "" && version.Package == packageName {
			return version, nil
		}
	}
	return types.FrameworkVersion{}, nil
}

// ReadPinnedPackages reads a requirements.txt that Forge wrote. It returns false when a line names no exact version:
// an older Forge wrote that file, and nobody can say what it installed.
func ReadPinnedPackages(requirements string) ([]string, bool) {
	packages := []string{}
	for _, line := range strings.Split(requirements, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, requirementsCommentStart) {
			continue
		}
		if !strings.Contains(line, pinnedVersionSeparator) {
			return nil, false
		}
		packages = append(packages, line)
	}
	return packages, true
}

// PythonRequirementsFile lists the packages of a Python export, one pinned package per line.
const PythonRequirementsFile = "requirements.txt"

// PinnedPythonPackages returns what the export of one Python framework installs, for example
// ["crewai==1.15.52", "mcp==1.30.0"]. Plain python has no framework package. A framework always gets the MCP client,
// because it is small next to the framework; plain python gets it only when the product uses a connector.
func PinnedPythonPackages(framework string, usesConnectors bool) ([]string, error) {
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
	if frameworkVersion.Package != "" || usesConnectors {
		pinnedPackages = append(pinnedPackages, mcpVersion.Package+pinnedVersionSeparator+mcpVersion.Version)
	}
	return pinnedPackages, nil
}
