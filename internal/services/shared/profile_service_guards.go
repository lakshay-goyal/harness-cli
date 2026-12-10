package shared

import (
	"fmt"
	"path"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
)

// Names and markers the profile rules use.
const (
	profileFileExtension       = ".yaml"
	systemPromptFileExtension  = ".md"
	forgePatternPrefix         = ".forge/"
	overrideSourceFolderPrefix = ".forge/profiles/"
)

// maxDoubleStarSegments caps the "**" segments in one pattern. Each "**" makes the gate's matcher try every
// split of the path, so many of them against a deep path would stall every tool call.
const maxDoubleStarSegments = 2

// guardKnownProfileName returns ErrProfileNotFound unless name is one of the seven profile names (exact case).
func guardKnownProfileName(name string) error {
	if isKnownProfileName(name) {
		return nil
	}
	return sharederrors.NewErrProfileNotFound(name)
}

// isKnownProfileName reports whether name is one of the seven profile names.
func isKnownProfileName(name string) bool {
	for _, knownName := range sharedmodels.AgentProfileNames() {
		if name == knownName {
			return true
		}
	}
	return false
}

// guardOverrideFileNamesAreKnown returns ErrInvalidProfile for the first override file not named <profile>.yaml.
func guardOverrideFileNamesAreKnown(overrideFileNames []string) error {
	for _, fileName := range overrideFileNames {
		name := strings.TrimSuffix(fileName, profileFileExtension)
		if isKnownProfileName(name) {
			continue
		}
		problem := fmt.Sprintf("file name %q is not one of the seven profile names", fileName)
		return sharederrors.NewErrInvalidProfile(name, overrideSourceFolderPrefix+fileName, []string{problem})
	}
	return nil
}

// collectProfileProblems returns every rule of spec §4.3 the profile breaks; fileName is its file name without .yaml.
func collectProfileProblems(profile sharedmodels.AgentProfile, fileName string, catalog sharedmodels.ToolCatalog) []string {
	problems := []string{}
	problems = append(problems, collectProfileIdentityProblems(profile, fileName)...)
	problems = append(problems, collectProfileModeProblems(profile)...)
	problems = append(problems, collectAllowedToolProblems(profile, catalog)...)
	problems = append(problems, collectPatternListProblems("write_allowlist", profile.WriteAllowlist)...)
	problems = append(problems, collectPatternListProblems("read_denylist", profile.ReadDenylist)...)
	if profile.MaxTurns <= 0 {
		problems = append(problems, fmt.Sprintf("max_turns must be > 0 (got %d)", profile.MaxTurns))
	}
	if profile.TokenBudget <= 0 {
		problems = append(problems, fmt.Sprintf("token_budget must be > 0 (got %d)", profile.TokenBudget))
	}
	return problems
}

// collectProfileIdentityProblems checks the schema version, the name, the model and the prompt file name.
func collectProfileIdentityProblems(profile sharedmodels.AgentProfile, fileName string) []string {
	problems := []string{}
	if profile.SchemaVersion != sharedmodels.CurrentAgentProfileSchemaVersion {
		problems = append(problems, fmt.Sprintf("schema_version %d is not supported (want %d)",
			profile.SchemaVersion, sharedmodels.CurrentAgentProfileSchemaVersion))
	}
	if !isKnownProfileName(profile.Name) {
		problems = append(problems, fmt.Sprintf("name %q is not one of the seven profile names", profile.Name))
	}
	if profile.Name != fileName {
		problems = append(problems, fmt.Sprintf("name %q does not match file name %q", profile.Name, fileName))
	}
	if strings.TrimSpace(profile.Model) == "" {
		problems = append(problems, "model is blank")
	}
	if !isPlainMarkdownFileName(profile.SystemPromptFile) {
		problems = append(problems, fmt.Sprintf("system_prompt_file %q must be a plain file name ending in .md", profile.SystemPromptFile))
	}
	return problems
}

// isPlainMarkdownFileName reports whether fileName is a bare *.md name: no folder, no "..", not blank.
func isPlainMarkdownFileName(fileName string) bool {
	if strings.ContainsAny(fileName, `/\`) || strings.Contains(fileName, "..") {
		return false
	}
	return len(fileName) > len(systemPromptFileExtension) && strings.HasSuffix(fileName, systemPromptFileExtension)
}

// collectProfileModeProblems checks the mode, the external-write policy and what each mode may write.
func collectProfileModeProblems(profile sharedmodels.AgentProfile) []string {
	problems := []string{}
	switch profile.Mode {
	case sharedmodels.ProfileModePlan, sharedmodels.ProfileModeBuild, sharedmodels.ProfileModeReadonly:
	default:
		problems = append(problems, fmt.Sprintf("mode %q is not one of plan, build, readonly", profile.Mode))
	}
	switch profile.ExternalWrites {
	case sharedmodels.ExternalWritesDeny, sharedmodels.ExternalWritesCapture, sharedmodels.ExternalWritesAllow:
	default:
		problems = append(problems, fmt.Sprintf("external_writes %q is not one of deny, capture, allow", profile.ExternalWrites))
	}
	if profile.Mode == sharedmodels.ProfileModeReadonly && len(profile.WriteAllowlist) > 0 {
		problems = append(problems, "readonly mode must have an empty write_allowlist")
	}
	if profile.Mode != sharedmodels.ProfileModePlan {
		return problems
	}
	for _, pattern := range profile.WriteAllowlist {
		if !strings.HasPrefix(pattern, forgePatternPrefix) {
			problems = append(problems, fmt.Sprintf("plan mode may only write under .forge/ (write_allowlist pattern %q)", pattern))
		}
	}
	return problems
}

// collectAllowedToolProblems checks that every tool is in the catalog, listed once, and not a write tool in readonly mode.
func collectAllowedToolProblems(profile sharedmodels.AgentProfile, catalog sharedmodels.ToolCatalog) []string {
	problems := []string{}
	seenToolNames := map[string]bool{}
	for _, toolName := range profile.AllowedTools {
		if seenToolNames[toolName] {
			problems = append(problems, fmt.Sprintf("allowed_tools lists %q twice", toolName))
			continue
		}
		seenToolNames[toolName] = true

		tool, found := findToolDefinition(catalog, toolName)
		if !found {
			problems = append(problems, fmt.Sprintf("allowed_tools names %q, which is not in the tool catalog", toolName))
			continue
		}
		if profile.Mode == sharedmodels.ProfileModeReadonly && tool.Effect != sharedmodels.EffectRead {
			problems = append(problems, fmt.Sprintf("readonly mode may not use the %s tool %q", tool.Effect, toolName))
		}
	}
	return problems
}

// findToolDefinition returns the catalog entry with exactly this name.
func findToolDefinition(catalog sharedmodels.ToolCatalog, toolName string) (sharedmodels.ToolDefinition, bool) {
	for _, tool := range catalog.Tools {
		if tool.Name == toolName {
			return tool, true
		}
	}
	return sharedmodels.ToolDefinition{}, false
}

// collectPatternListProblems checks every pattern of one list: non-blank, relative, no ".." or empty
// segment, every segment valid for path.Match, and at most maxDoubleStarSegments "**" segments.
func collectPatternListProblems(listName string, patterns []string) []string {
	problems := []string{}
	for _, pattern := range patterns {
		problem := describePatternProblem(pattern)
		if problem != "" {
			problems = append(problems, fmt.Sprintf("%s pattern %q %s", listName, pattern, problem))
		}
	}
	return problems
}

// describePatternProblem says what is wrong with one pattern, or "" when it is fine.
func describePatternProblem(pattern string) string {
	if strings.TrimSpace(pattern) == "" {
		return "is blank"
	}
	if strings.HasPrefix(pattern, "/") {
		return "must be relative to the project folder"
	}
	doubleStarCount := 0
	for _, segment := range strings.Split(pattern, "/") {
		if segment == "" || segment == ".." || segment == "." {
			return "must not have empty, . or .. segments"
		}
		if _, err := path.Match(segment, ""); err != nil {
			return fmt.Sprintf("has an invalid segment %q", segment)
		}
		if segment == doubleStarSegment {
			doubleStarCount++
		}
	}
	if doubleStarCount > maxDoubleStarSegments {
		return fmt.Sprintf("has more than %d ** segments", maxDoubleStarSegments)
	}
	return ""
}

// collectToolCatalogProblems returns every catalog rule of spec §4.5 the catalog breaks.
func collectToolCatalogProblems(catalog sharedmodels.ToolCatalog) []string {
	problems := []string{}
	if catalog.SchemaVersion != sharedmodels.CurrentToolCatalogSchemaVersion {
		problems = append(problems, fmt.Sprintf("schema_version %d is not supported (want %d)",
			catalog.SchemaVersion, sharedmodels.CurrentToolCatalogSchemaVersion))
	}
	seenToolNames := map[string]bool{}
	for _, tool := range catalog.Tools {
		if strings.TrimSpace(tool.Name) == "" {
			problems = append(problems, "a tool has a blank name")
			continue
		}
		if seenToolNames[tool.Name] {
			problems = append(problems, fmt.Sprintf("tool %q is listed twice", tool.Name))
		}
		seenToolNames[tool.Name] = true
		problems = append(problems, collectToolDefinitionProblems(tool)...)
	}
	return problems
}

// collectToolDefinitionProblems checks one catalog entry's effect, path field and pattern fields.
func collectToolDefinitionProblems(tool sharedmodels.ToolDefinition) []string {
	problems := []string{}
	switch tool.Effect {
	case sharedmodels.EffectRead, sharedmodels.EffectWrite, sharedmodels.EffectExternalWrite:
	default:
		problems = append(problems, fmt.Sprintf("tool %q has effect %q (want read, write or external_write)", tool.Name, tool.Effect))
	}
	if tool.Effect == sharedmodels.EffectWrite && tool.PathField == "" {
		problems = append(problems, fmt.Sprintf("write tool %q has no path_field", tool.Name))
	}
	if len(tool.PatternFields) > 0 && tool.PathField == "" {
		problems = append(problems, fmt.Sprintf("tool %q has pattern_fields but no path_field", tool.Name))
	}
	return problems
}
