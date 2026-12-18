package testutil

import (
	"testing/fstest"

	"harness_cli/internal/models/sharedmodels"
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
func TestToolCatalog() sharedmodels.ToolCatalog {
	return sharedmodels.ToolCatalog{
		SchemaVersion: sharedmodels.CurrentToolCatalogSchemaVersion,
		Tools: []sharedmodels.ToolDefinition{
			{Name: "Read", Effect: sharedmodels.EffectRead, PathField: "file_path"},
			{Name: "Glob", Effect: sharedmodels.EffectRead, PathField: "path", PathOptional: true, PatternFields: []string{"pattern"}},
			{Name: "Grep", Effect: sharedmodels.EffectRead, PathField: "path", PathOptional: true, PatternFields: []string{"glob"}},
			{Name: "WebSearch", Effect: sharedmodels.EffectRead},
			{Name: "WebFetch", Effect: sharedmodels.EffectRead},
			{Name: "read_page", Effect: sharedmodels.EffectRead},
			{Name: "search_web", Effect: sharedmodels.EffectRead},
			{Name: "Write", Effect: sharedmodels.EffectWrite, PathField: "file_path"},
			{Name: "Edit", Effect: sharedmodels.EffectWrite, PathField: "file_path"},
			{Name: "NotebookEdit", Effect: sharedmodels.EffectWrite, PathField: "notebook_path"},
		},
	}
}

// TestAgentProfile returns a valid profile with the given name, mode and lists, for decision tables.
// External writes are denied; set ExternalWrites on the result to test another policy.
func TestAgentProfile(name string, mode string, allowedTools []string, writeAllowlist []string, readDenylist []string) sharedmodels.AgentProfile {
	return sharedmodels.AgentProfile{
		SchemaVersion:    sharedmodels.CurrentAgentProfileSchemaVersion,
		Name:             name,
		Model:            testProfileModel,
		SystemPromptFile: name + ".md",
		Mode:             mode,
		AllowedTools:     allowedTools,
		WriteAllowlist:   writeAllowlist,
		ReadDenylist:     readDenylist,
		MaxTurns:         testProfileMaxTurns,
		TokenBudget:      testProfileTokenBudget,
		ExternalWrites:   sharedmodels.ExternalWritesDeny,
		Source:           sharedmodels.ProfileSourceEmbedded,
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
func (AllowAllToolCallDecider) DecideToolCall(request sharedmodels.ToolCallRequest) sharedmodels.ToolCallDecision {
	return sharedmodels.ToolCallDecision{
		Allow:  true,
		Rule:   sharedmodels.RuleAllowed,
		Reason: request.ToolName + " allowed by AllowAllToolCallDecider",
	}
}

// DenyAllToolCallDecider answers every tool call with a deny (for S17 adapter tests).
type DenyAllToolCallDecider struct{}

// DecideToolCall denies the call.
func (DenyAllToolCallDecider) DecideToolCall(request sharedmodels.ToolCallRequest) sharedmodels.ToolCallDecision {
	return sharedmodels.ToolCallDecision{
		Allow:  false,
		Rule:   sharedmodels.RuleToolNotAllowed,
		Reason: request.ToolName + " denied by DenyAllToolCallDecider",
	}
}
