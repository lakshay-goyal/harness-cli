package shared

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// patternEscapeSeparators split a glob pattern into the parts that could climb out of its folder.
// Braces and commas are in the list because the SDK's glob engines expand "{..,src}", which path.Match does not.
const patternEscapeSeparators = `/\{},`

// patternWildcardCharacters mark the first segment of a pattern that is no longer a fixed folder name.
const patternWildcardCharacters = `*?[\`

// toolInputFields are the parts of a tool input the gate checks: the path and the glob patterns.
type toolInputFields struct {
	writtenPath string
	patterns    []string
}

// protectedWritePatterns are written to by no profile, ever (spec §4.6): an agent must not rewrite its own
// permissions or Forge's records. They are matched without regard to letter case.
func protectedWritePatterns() []string {
	return []string{
		".forge/profiles/**",
		".forge/state.json",
		".forge/audit.jsonl",
		".forge/events.jsonl",
		".forge/sessions/**",
		".forge/judge/**",
	}
}

// allowDecision, denyDecision and captureDecision build the three kinds of answer.
func allowDecision(reason string) sharedmodels.ToolCallDecision {
	return sharedmodels.ToolCallDecision{Allow: true, Rule: sharedmodels.RuleAllowed, Reason: reason}
}

func denyDecision(rule string, reason string) sharedmodels.ToolCallDecision {
	return sharedmodels.ToolCallDecision{Rule: rule, Reason: reason}
}

func captureDecision(reason string) sharedmodels.ToolCallDecision {
	return sharedmodels.ToolCallDecision{Capture: true, Rule: sharedmodels.RuleExternalWriteCaptured, Reason: reason}
}

// checkGateAndRequest denies every call of a misconfigured gate, then a malformed request.
func checkGateAndRequest(settings types.ToolGateSettings, request sharedmodels.ToolCallRequest) (sharedmodels.ToolCallDecision, bool) {
	if decision, decided := checkGateSettings(settings); decided {
		return decision, true
	}
	return checkRequestShape(request)
}

// checkGateSettings denies every call when either folder is blank or not absolute (gate_misconfigured).
func checkGateSettings(settings types.ToolGateSettings) (sharedmodels.ToolCallDecision, bool) {
	for _, directory := range []string{settings.ProjectDirectory, settings.ForgeDirectory} {
		if strings.TrimSpace(directory) == "" || !filepath.IsAbs(directory) {
			return denyDecision(sharedmodels.RuleGateMisconfigured, "the tool gate's project or forge folder is blank or not absolute"), true
		}
	}
	return sharedmodels.ToolCallDecision{}, false
}

// checkRequestShape denies a request with a blank phase, profile or tool, or an unknown effect class (invalid_request).
func checkRequestShape(request sharedmodels.ToolCallRequest) (sharedmodels.ToolCallDecision, bool) {
	for _, requiredValue := range []string{request.Phase, request.ProfileName, request.ToolName} {
		if strings.TrimSpace(requiredValue) == "" {
			return denyDecision(sharedmodels.RuleInvalidRequest, "the tool call has a blank phase, profile_name or tool_name"), true
		}
	}
	switch request.EffectClass {
	case "", sharedmodels.EffectUnknown, sharedmodels.EffectRead, sharedmodels.EffectWrite, sharedmodels.EffectExternalWrite:
		return sharedmodels.ToolCallDecision{}, false
	}
	return denyDecision(sharedmodels.RuleInvalidRequest, "effect_class "+quoted(request.EffectClass)+" is not empty, unknown, read, write or external_write"), true
}

// checkToolIsAllowed finds the tool in the catalog (tool_not_in_catalog) and in the profile (tool_not_allowed).
func checkToolIsAllowed(catalog sharedmodels.ToolCatalog, profile sharedmodels.AgentProfile, toolName string) (sharedmodels.ToolDefinition, sharedmodels.ToolCallDecision, bool) {
	tool, found := findToolDefinition(catalog, toolName)
	if !found {
		return tool, denyDecision(sharedmodels.RuleToolNotInCatalog, quoted(toolName)+" is not in the tool catalog"), true
	}
	for _, allowedToolName := range profile.AllowedTools {
		if allowedToolName == toolName {
			return tool, sharedmodels.ToolCallDecision{}, false
		}
	}
	return tool, denyDecision(sharedmodels.RuleToolNotAllowed, "profile "+profile.Name+" may not use "+toolName), true
}

// strongerEffect returns the stronger of the catalog's effect and the requested one (read < write < external_write).
// An empty or "unknown" request effect never changes the catalog's effect.
func strongerEffect(catalogEffect string, requestedEffect string) string {
	if effectStrength(requestedEffect) > effectStrength(catalogEffect) {
		return requestedEffect
	}
	return catalogEffect
}

// effectStrength ranks an effect class; anything that is not a real effect ranks lowest.
func effectStrength(effect string) int {
	switch effect {
	case sharedmodels.EffectRead:
		return 1
	case sharedmodels.EffectWrite:
		return 2
	case sharedmodels.EffectExternalWrite:
		return 3
	}
	return 0
}

// decideExternalWrite runs an external write live only in the deploy phase with an "allow" profile;
// a "deny" profile denies it, and every other case captures it instead of running it.
func decideExternalWrite(request sharedmodels.ToolCallRequest, profile sharedmodels.AgentProfile) sharedmodels.ToolCallDecision {
	inDeployPhase := request.Phase == string(sharedmodels.PhaseDeploy)
	if inDeployPhase && profile.ExternalWrites == sharedmodels.ExternalWritesAllow {
		return allowDecision(request.ToolName + " may make a live external write in the deploy phase")
	}
	if profile.ExternalWrites == sharedmodels.ExternalWritesCapture || profile.ExternalWrites == sharedmodels.ExternalWritesAllow {
		return captureDecision(request.ToolName + " has an external effect, so it is captured instead of run")
	}
	return denyDecision(sharedmodels.RuleExternalWriteDenied, request.ToolName+" has an external effect and profile "+profile.Name+" denies external writes")
}

// readToolInputFields reads the path field and the pattern fields from the tool input. The input must be a
// JSON object, and each of those fields, when present, a string (invalid_input).
func readToolInputFields(request sharedmodels.ToolCallRequest, tool sharedmodels.ToolDefinition) (toolInputFields, sharedmodels.ToolCallDecision, bool) {
	inputFields := toolInputFields{}
	var fieldsByName map[string]json.RawMessage
	if err := json.Unmarshal(request.InputJSON, &fieldsByName); err != nil || fieldsByName == nil {
		return inputFields, denyDecision(sharedmodels.RuleInvalidInput, tool.Name+" input is not a JSON object"), true
	}

	writtenPath, present, isString := readStringField(fieldsByName, tool.PathField)
	if present && !isString {
		return inputFields, denyDecision(sharedmodels.RuleInvalidInput, tool.Name+" input field "+tool.PathField+" is not a string"), true
	}
	inputFields.writtenPath = writtenPath

	for _, patternField := range tool.PatternFields {
		pattern, present, isString := readStringField(fieldsByName, patternField)
		if present && !isString {
			return inputFields, denyDecision(sharedmodels.RuleInvalidInput, tool.Name+" input field "+patternField+" is not a string"), true
		}
		if present {
			inputFields.patterns = append(inputFields.patterns, pattern)
		}
	}
	return inputFields, sharedmodels.ToolCallDecision{}, false
}

// readStringField returns one field of a JSON object, whether it is there, and whether it is a string.
func readStringField(fieldsByName map[string]json.RawMessage, fieldName string) (value string, present bool, isString bool) {
	rawValue, present := fieldsByName[fieldName]
	if !present {
		return "", false, false
	}
	var decodedValue any
	if err := json.Unmarshal(rawValue, &decodedValue); err != nil {
		return "", true, false
	}
	text, isString := decodedValue.(string)
	return text, true, isString
}

// locateToolTarget finds the target: a missing optional path is the project folder, a missing required
// path is missing_target_path, a disagreeing target_path is target_path_mismatch, and a path outside the
// project and forge folders is path_outside_project.
func locateToolTarget(settings types.ToolGateSettings, request sharedmodels.ToolCallRequest, tool sharedmodels.ToolDefinition, writtenPath string) (toolTarget, sharedmodels.ToolCallDecision, bool) {
	if strings.TrimSpace(writtenPath) == "" {
		if !tool.PathOptional {
			return toolTarget{}, denyDecision(sharedmodels.RuleMissingTargetPath, tool.Name+" needs a path in "+tool.PathField), true
		}
		writtenPath = projectRootPatternPath
	}
	if request.TargetPath != "" && filepath.Clean(request.TargetPath) != filepath.Clean(writtenPath) {
		return toolTarget{}, denyDecision(sharedmodels.RuleTargetPathMismatch, tool.Name+" target_path "+quoted(request.TargetPath)+" does not match its input path "+quoted(writtenPath)), true
	}
	patternPath, inside := ClassifyTargetPath(settings, writtenPath)
	if !inside {
		return toolTarget{}, denyDecision(sharedmodels.RulePathOutsideProject, tool.Name+" path "+quoted(writtenPath)+" is outside the project folder"), true
	}
	return toolTarget{writtenPath: writtenPath, patternPath: patternPath}, sharedmodels.ToolCallDecision{}, false
}

// checkPatternFields denies a glob pattern that is absolute, starts at the home folder ("~") or has a ".." part (pattern_escapes).
func checkPatternFields(toolName string, patterns []string) (sharedmodels.ToolCallDecision, bool) {
	for _, pattern := range patterns {
		absolute := strings.HasPrefix(pattern, "/") || strings.HasPrefix(pattern, `\`) || filepath.IsAbs(pattern)
		if absolute || strings.HasPrefix(pattern, homeFolderPrefix) || hasParentPart(pattern) {
			return denyDecision(sharedmodels.RulePatternEscapes, toolName+" pattern "+quoted(pattern)+" climbs out of its folder"), true
		}
	}
	return sharedmodels.ToolCallDecision{}, false
}

// hasParentPart reports whether any part of a glob pattern, split at slashes, braces and commas, is "..".
func hasParentPart(pattern string) bool {
	normalizedPattern := pattern
	for _, separator := range patternEscapeSeparators {
		normalizedPattern = strings.ReplaceAll(normalizedPattern, string(separator), patternSeparator)
	}
	for _, part := range strings.Split(normalizedPattern, patternSeparator) {
		if part == ".." {
			return true
		}
	}
	return false
}

// checkReadDenylist denies a target that matches a read_denylist pattern, ignoring letter case (read_denied).
// A read or write of a folder that holds a denied pattern's fixed prefix (".", ".forge" for ".forge/judge/**")
// is denied too (spec R17), because listing, searching or replacing that folder would reach the denied files.
func checkReadDenylist(toolName string, profile sharedmodels.AgentProfile, target toolTarget) (sharedmodels.ToolCallDecision, bool) {
	for _, pattern := range profile.ReadDenylist {
		matches := MatchPathPattern(pattern, target.patternPath, true)
		coversDeniedFolder := isFolderAbovePattern(target.patternPath, pattern)
		if matches || coversDeniedFolder {
			reason := toolName + " of " + target.patternPath + " is denied by read_denylist " + pattern +
				". Search a folder instead: `src/`, `prompts/`, `tests/`."
			return denyDecision(sharedmodels.RuleReadDenied, reason), true
		}
	}
	return sharedmodels.ToolCallDecision{}, false
}

// isFolderAbovePattern reports whether patternPath is "." or a folder prefix of the pattern's fixed part
// (the segments before the first wildcard), compared without regard to letter case.
func isFolderAbovePattern(patternPath string, pattern string) bool {
	if patternPath == projectRootPatternPath {
		return true
	}
	fixedSegments := []string{}
	for _, segment := range strings.Split(pattern, patternSeparator) {
		if strings.ContainsAny(segment, patternWildcardCharacters) {
			break
		}
		fixedSegments = append(fixedSegments, segment)
	}
	pathSegments := strings.Split(patternPath, patternSeparator)
	if len(pathSegments) > len(fixedSegments) {
		return false
	}
	for segmentIndex, pathSegment := range pathSegments {
		if foldCase(pathSegment) != foldCase(fixedSegments[segmentIndex]) {
			return false
		}
	}
	return true
}

// checkRequestReadAllowlist denies a read outside the per-request read allowlist patterns.
func checkRequestReadAllowlist(request sharedmodels.ToolCallRequest, effect string, target toolTarget) (sharedmodels.ToolCallDecision, bool) {
	if effect != sharedmodels.EffectRead || len(request.ReadAllowlist) == 0 {
		return sharedmodels.ToolCallDecision{}, false
	}
	for _, pattern := range request.ReadAllowlist {
		if MatchPathPattern(pattern, target.patternPath, false) {
			return sharedmodels.ToolCallDecision{}, false
		}
	}
	return denyDecision(sharedmodels.RuleReadNotAllowlisted, request.ToolName+" of "+target.patternPath+" is not in this repair's Read allowlist"), true
}

// decideByEffect allows a read that passed every earlier check, and sends a write through the write rules.
func decideByEffect(toolName string, effect string, profile sharedmodels.AgentProfile, target toolTarget) sharedmodels.ToolCallDecision {
	if effect == sharedmodels.EffectRead {
		return allowDecision(toolName + " of " + target.patternPath + " is allowed")
	}
	return decideWrite(toolName, profile, target)
}

// decideWrite applies the write rules in order: readonly mode, protected paths, plan mode, then the allowlist.
func decideWrite(toolName string, profile sharedmodels.AgentProfile, target toolTarget) sharedmodels.ToolCallDecision {
	if profile.Mode == sharedmodels.ProfileModeReadonly {
		return denyDecision(sharedmodels.RuleReadonlyModeWrite, "profile "+profile.Name+" is readonly and may not write "+target.patternPath)
	}
	for _, protectedPattern := range protectedWritePatterns() {
		if MatchPathPattern(protectedPattern, target.patternPath, true) {
			return denyDecision(sharedmodels.RuleProtectedPath, toolName+" to "+target.patternPath+" is a protected path")
		}
	}
	if profile.Mode == sharedmodels.ProfileModePlan && !strings.HasPrefix(target.patternPath, forgePatternPrefix) {
		return denyDecision(sharedmodels.RulePlanModeWriteOutsideForge, "profile "+profile.Name+" is in plan mode and may only write under .forge/, not "+target.patternPath)
	}
	for _, allowedPattern := range profile.WriteAllowlist {
		if MatchPathPattern(allowedPattern, target.patternPath, false) {
			return allowDecision(toolName + " to " + target.patternPath + " matches write allowlist " + allowedPattern)
		}
	}
	return denyDecision(sharedmodels.RuleWriteNotAllowlisted, toolName+" to "+target.patternPath+" matches no write_allowlist pattern of profile "+profile.Name)
}
