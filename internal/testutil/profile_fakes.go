package testutil

import (
	"testing/fstest"

	"harness_cli/internal/models"
)

// testProfileModel is the model every TestAgentProfile uses.
const testProfileModel = "claude-opus-5-5"

// testProfileMaxTurns and testProfileTokenBudget are small valid budgets for test profiles.
const (
	testProfileMaxTurns    = 10
	testProfileTokenBudget = 1000
)

// testProfileFilesDirectory is the folder TestProfileFiles puts every file in, like the embedded assets.
const testProfileFilesDirectory = "profiles/"

// TestToolCatalog returns the same tools as the embedded catalog.
func TestToolCatalog() models.ToolCatalog {
	return models.ToolCatalog{
		SchemaVersion: models.CurrentToolCatalogSchemaVersion,
		Tools: []models.ToolDefinition{
			{Name: "Read", Effect: models.EffectRead, PathField: "file_path"},
			{Name: "Glob", Effect: models.EffectRead, PathField: "path", PathOptional: true, PatternFields: []string{"pattern"}},
			{Name: "Grep", Effect: models.EffectRead, PathField: "path", PathOptional: true, PatternFields: []string{"glob"}},
			{Name: "WebSearch", Effect: models.EffectRead},
			{Name: "WebFetch", Effect: models.EffectRead},
			{Name: "Write", Effect: models.EffectWrite, PathField: "file_path"},
			{Name: "Edit", Effect: models.EffectWrite, PathField: "file_path"},
			{Name: "NotebookEdit", Effect: models.EffectWrite, PathField: "notebook_path"},
		},
	}
}

// TestAgentProfile returns a valid profile with the given name, mode and lists, for decision tables.
// External writes are denied; set ExternalWrites on the result to test another policy.
func TestAgentProfile(name string, mode string, allowedTools []string, writeAllowlist []string, readDenylist []string) models.AgentProfile {
	return models.AgentProfile{
		SchemaVersion:    models.CurrentAgentProfileSchemaVersion,
		Name:             name,
		Model:            testProfileModel,
		SystemPromptFile: name + ".md",
		Mode:             mode,
		AllowedTools:     allowedTools,
		WriteAllowlist:   writeAllowlist,
		ReadDenylist:     readDenylist,
		MaxTurns:         testProfileMaxTurns,
		TokenBudget:      testProfileTokenBudget,
		ExternalWrites:   models.ExternalWritesDeny,
		Source:           models.ProfileSourceEmbedded,
	}
}

// TestProfileFiles returns an in-memory embedded-files tree (profiles/<name>.yaml, .md, tools.yaml) built from the given YAML texts.
// Each key is a file name such as "builder.yaml", "builder.md" or "tools.yaml"; it is stored under profiles/.
func TestProfileFiles(filesByName map[string]string) fstest.MapFS {
	files := fstest.MapFS{}
	for fileName, text := range filesByName {
		files[testProfileFilesDirectory+fileName] = &fstest.MapFile{Data: []byte(text)}
	}
	return files
}

// AllowAllToolCallDecider answers every tool call with an allow (for S17 adapter tests).
type AllowAllToolCallDecider struct{}

// DecideToolCall allows the call.
func (AllowAllToolCallDecider) DecideToolCall(request models.ToolCallRequest) models.ToolCallDecision {
	return models.ToolCallDecision{
		Allow:  true,
		Rule:   models.RuleAllowed,
		Reason: request.ToolName + " allowed by AllowAllToolCallDecider",
	}
}

// DenyAllToolCallDecider answers every tool call with a deny (for S17 adapter tests).
type DenyAllToolCallDecider struct{}

// DecideToolCall denies the call.
func (DenyAllToolCallDecider) DecideToolCall(request models.ToolCallRequest) models.ToolCallDecision {
	return models.ToolCallDecision{
		Allow:  false,
		Rule:   models.RuleToolNotAllowed,
		Reason: request.ToolName + " denied by DenyAllToolCallDecider",
	}
}
