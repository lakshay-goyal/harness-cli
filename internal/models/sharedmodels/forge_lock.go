package sharedmodels

// CurrentForgeLockSchemaVersion is the version of the forge.lock file format.
const CurrentForgeLockSchemaVersion = 1

// ForgeLock pins the recipe, connector and prompt versions a workflow was built with.
type ForgeLock struct {
	SchemaVersion int          `json:"schema_version" yaml:"schema_version"`
	Recipes       []LockedItem `json:"recipes" yaml:"recipes"`
	Connectors    []LockedItem `json:"connectors" yaml:"connectors"`
	Prompts       []LockedItem `json:"prompts" yaml:"prompts"`
}

// LockedItem is one pinned recipe, connector or prompt.
type LockedItem struct {
	ID      string `json:"id" yaml:"id"`
	Version string `json:"version" yaml:"version"`
	Hash    string `json:"hash" yaml:"hash"`
}
