package shared

import (
	"encoding/json"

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
