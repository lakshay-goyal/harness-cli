package testutil

import (
	"strings"

	"harness_cli/internal/types"
)

// ConfigAndCredentialsFinder is a FrameworkFinder for tests of the shared phase, which cannot import the real one
// (it lives in intake and reads the contract). It knows config.json and an old credentials.json copy only.
type ConfigAndCredentialsFinder struct {
	Config      types.ProjectConfigService
	Credentials types.CredentialsRepository
}

// FindFramework returns the framework of config.json, else the credentials.json copy.
func (finder ConfigAndCredentialsFinder) FindFramework() (types.FrameworkFinding, error) {
	config, err := finder.Config.LoadConfig()
	if err != nil {
		return types.FrameworkFinding{}, err
	}
	if config.Framework != "" {
		return types.FrameworkFinding{Framework: config.Framework, Source: types.FrameworkSourceConfig, Config: config.Framework}, nil
	}
	credentials, err := finder.Credentials.FindCredentials()
	if err != nil || strings.TrimSpace(credentials.Framework) == "" {
		return types.FrameworkFinding{}, nil //nolint:nilerr // no credentials file means no old copy
	}
	return types.FrameworkFinding{Framework: strings.ToLower(strings.TrimSpace(credentials.Framework)), Source: types.FrameworkSourceOldCopy}, nil
}
