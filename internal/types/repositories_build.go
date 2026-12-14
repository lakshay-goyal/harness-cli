package types

import (
	"harness_cli/internal/models/buildmodels"
)

// SecretEnvFileRepository reads and writes the project's .env and .env.example files.
type SecretEnvFileRepository interface {
	// FindEnvEntries reads .env. A missing file gives no entries and no error.
	FindEnvEntries() ([]buildmodels.SecretEnvEntry, error)
	// AppendEnvNames adds "NAME=" for each name to the end of .env, creating it when missing. Lines already in the
	// file are kept byte for byte. The file is readable by its owner only.
	AppendEnvNames(names []string) error
	// SaveEnvExample writes .env.example with "NAME=" for each name.
	SaveEnvExample(names []string) error
	// IgnoreEnvFileInGit adds ".env" to the project's .gitignore when the line is not there yet.
	IgnoreEnvFileInGit() error
	// EnvFilePath and EnvExamplePath say where the files are kept (used in messages).
	EnvFilePath() string
	EnvExamplePath() string
}
