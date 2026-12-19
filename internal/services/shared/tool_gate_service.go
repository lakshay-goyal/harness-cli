package shared

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// Pattern paths name the project root "." and the forge folder ".forge", wherever the forge folder lives.
const (
	projectRootPatternPath = "."
	forgePatternPath       = ".forge"
	patternSeparator       = "/"
	doubleStarSegment      = "**" // matches zero or more whole segments
	homeFolderPrefix       = "~"  // the SDK's file tools expand a leading "~" (and "~user") to a home folder
)

// toolGateService holds no mutable state and caches nothing, so several goroutines may call it at once.
type toolGateService struct {
	profileService  types.ProfileService
	settings        types.ToolGateSettings
	resolveRealPath func(absolutePath string) (string, error)
	logger          *slog.Logger
}

// toolTarget is the file or folder a tool call points at: as the agent wrote it, and as a pattern path
// ("src/a.ts", ".forge/spec.yaml", ".") that the profile patterns are matched against.
type toolTarget struct {
	writtenPath string
	patternPath string
}

// NewToolGateService is the factory for ToolGateService. resolveRealPath is ResolveExistingPath in
// production and a fake in tests, like the injected clock of the project service.
func NewToolGateService(
	profileService types.ProfileService,
	settings types.ToolGateSettings,
	resolveRealPath func(absolutePath string) (string, error),
	logger *slog.Logger,
) types.ToolGateService {
	return &toolGateService{
		profileService:  profileService,
		settings:        settings,
		resolveRealPath: resolveRealPath,
		logger:          logger,
	}
}

// DecideToolCall runs the decision steps of spec §4.10 in order; the first step that decides wins.
func (gate *toolGateService) DecideToolCall(request sharedmodels.ToolCallRequest) sharedmodels.ToolCallDecision {
	// 1. The gate must know its two folders, and the request must be well formed.
	if decision, decided := checkGateAndRequest(gate.settings, request); decided {
		return gate.finish(request, decision, "")
	}

	// 2. Load the tool catalog and the agent's profile. Any failure is a deny.
	catalog, profile, decision, decided := gate.loadCatalogAndProfile(request.ProfileName)
	if decided {
		return gate.finish(request, decision, "")
	}

	// 3. The tool must be in the catalog and in the profile's allowed tools.
	tool, decision, decided := checkToolIsAllowed(*catalog, *profile, request.ToolName)
	if decided {
		return gate.finish(request, decision, "")
	}

	// 4. The effect is the stronger of the catalog's and the request's. External writes are decided here.
	effect := strongerEffect(tool.Effect, request.EffectClass)
	if effect == sharedmodels.EffectExternalWrite {
		return gate.finish(request, decideExternalWrite(request, *profile), "")
	}

	// 5. A tool without a path (WebSearch, WebFetch) has nothing more to check.
	if tool.PathField == "" {
		return gate.finish(request, allowDecision(request.ToolName+" takes no file path"), "")
	}

	// 6. Read the path and the glob patterns from the input, and place the path in the project or forge folder.
	inputFields, decision, decided := readToolInputFields(request, tool)
	if decided {
		return gate.finish(request, decision, "")
	}
	target, targetPath, decision, decided := gate.locateAndCheckTarget(request, tool, inputFields)
	if decided {
		return gate.finish(request, decision, targetPath)
	}

	// 8. The read denylist applies to reads and writes alike.
	if decision, decided := checkReadDenylist(request.ToolName, *profile, target); decided {
		return gate.finish(request, decision, target.writtenPath)
	}
	// 8b. A per-request read allowlist limits reads to the named files (repair Read on given files only).
	if decision, decided := checkRequestReadAllowlist(request, effect, target); decided {
		return gate.finish(request, decision, target.writtenPath)
	}

	// 9. A read is allowed now; a write still has to pass the write rules.
	return gate.finish(request, decideByEffect(request.ToolName, effect, *profile, target), target.writtenPath)
}

// locateAndCheckTarget places the tool's path in its folder and checks symbolic links and pattern escapes.
func (gate *toolGateService) locateAndCheckTarget(request sharedmodels.ToolCallRequest, tool sharedmodels.ToolDefinition,
	inputFields toolInputFields) (toolTarget, string, sharedmodels.ToolCallDecision, bool) {
	target, decision, decided := locateToolTarget(gate.settings, request, tool, inputFields.writtenPath)
	if decided {
		return target, inputFields.writtenPath, decision, true
	}
	decision, decided = gate.checkTargetPaths(request.ToolName, target, inputFields.patterns)
	return target, target.writtenPath, decision, decided
}

// loadCatalogAndProfile loads the tool catalog and the agent's profile. Any failure is a deny.
func (gate *toolGateService) loadCatalogAndProfile(profileName string) (*sharedmodels.ToolCatalog, *sharedmodels.AgentProfile, sharedmodels.ToolCallDecision, bool) {
	catalog, decision, decided := gate.loadToolCatalog()
	if decided {
		return nil, nil, decision, true
	}
	profile, decision, decided := gate.loadProfile(profileName)
	if decided {
		return nil, nil, decision, true
	}
	return catalog, profile, sharedmodels.ToolCallDecision{}, false
}

// checkTargetPaths denies a path that goes through a symbolic link and a glob pattern that climbs out of its folder.
func (gate *toolGateService) checkTargetPaths(toolName string, target toolTarget, patterns []string) (sharedmodels.ToolCallDecision, bool) {
	if decision, decided := gate.checkSymbolicLinks(toolName, target); decided {
		return decision, true
	}
	return checkPatternFields(toolName, patterns)
}

// finish logs the decision (deny at warn, capture at info, allow at debug) and returns it.
// The tool input is never logged: it may hold file contents or secrets.
func (gate *toolGateService) finish(request sharedmodels.ToolCallRequest, decision sharedmodels.ToolCallDecision, targetPath string) sharedmodels.ToolCallDecision {
	attributes := []any{
		"phase", request.Phase,
		"profile", request.ProfileName,
		"tool", request.ToolName,
		"rule", decision.Rule,
		"target_path", targetPath,
		LogKeyReason, decision.Reason,
	}
	if decision.Allow {
		gate.logger.Debug("tool call allowed", attributes...)
		return decision
	}
	if decision.Capture {
		gate.logger.Info("tool call captured", attributes...)
		return decision
	}
	gate.logger.Warn("tool call denied", attributes...)
	return decision
}

// loadToolCatalog loads the tool catalog; a failure is a catalog_unavailable deny, logged at error level.
func (gate *toolGateService) loadToolCatalog() (*sharedmodels.ToolCatalog, sharedmodels.ToolCallDecision, bool) {
	catalog, err := gate.profileService.GetToolCatalog()
	if err == nil && catalog == nil {
		err = errors.New("the profile service returned no tool catalog")
	}
	if err != nil {
		gate.logger.Error("tool gate could not load the tool catalog", "error", err)
		return nil, denyDecision(sharedmodels.RuleCatalogUnavailable, "the tool catalog could not be loaded"), true
	}
	return catalog, sharedmodels.ToolCallDecision{}, false
}

// loadProfile loads the agent's profile, again on every call so an edited override applies at once.
// An unknown name is an unknown_profile deny; any other failure a profile_unavailable deny.
func (gate *toolGateService) loadProfile(profileName string) (*sharedmodels.AgentProfile, sharedmodels.ToolCallDecision, bool) {
	profile, err := gate.profileService.GetProfile(profileName)
	if err == nil && profile == nil {
		err = errors.New("the profile service returned no profile")
	}
	if err == nil {
		return profile, sharedmodels.ToolCallDecision{}, false
	}

	gate.logger.Error("tool gate could not load the agent profile", "profile", profileName, "error", err)
	var notFoundError *sharederrors.ErrProfileNotFound
	if errors.As(err, &notFoundError) {
		return nil, denyDecision(sharedmodels.RuleUnknownProfile, "there is no agent profile named "+quoted(profileName)), true
	}
	return nil, denyDecision(sharedmodels.RuleProfileUnavailable, "agent profile "+quoted(profileName)+" could not be loaded"), true
}

// checkSymbolicLinks denies a path whose real location differs from its written location, which means
// a symbolic link on the way (path_through_symlink), or whose real location cannot be found (path_unresolvable).
func (gate *toolGateService) checkSymbolicLinks(toolName string, target toolTarget) (sharedmodels.ToolCallDecision, bool) {
	absolutePath := absoluteTargetPath(gate.settings, target.writtenPath)
	rootDirectory := targetRootDirectory(gate.settings, target.patternPath)
	writtenRelativePath, err := filepath.Rel(rootDirectory, absolutePath)
	if err != nil {
		return denyDecision(sharedmodels.RulePathUnresolvable, toolName+" path "+target.patternPath+" cannot be resolved"), true
	}

	realRootDirectory, rootError := gate.resolveRealPath(rootDirectory)
	realTargetPath, targetError := gate.resolveRealPath(absolutePath)
	if rootError != nil || targetError != nil {
		gate.logger.Error("tool gate could not resolve a path", "root_error", rootError, "target_error", targetError)
		return denyDecision(sharedmodels.RulePathUnresolvable, toolName+" path "+target.patternPath+" cannot be resolved"), true
	}

	realRelativePath, err := filepath.Rel(realRootDirectory, realTargetPath)
	if err != nil || realRelativePath != writtenRelativePath {
		return denyDecision(sharedmodels.RulePathThroughSymlink, toolName+" path "+target.patternPath+" goes through a symbolic link"), true
	}
	return sharedmodels.ToolCallDecision{}, false
}

// ClassifyTargetPath turns a written path into its pattern path: "." and "src/a.ts" for the project
// folder, ".forge/…" for the forge folder. inside is false for anything outside both, for a NUL byte,
// for a path that starts with "~" (the tool would read the home folder instead), and for a ".forge"
// first segment (any case) in the project while the forge folder lives elsewhere.
func ClassifyTargetPath(settings types.ToolGateSettings, targetPath string) (patternPath string, inside bool) {
	if strings.ContainsRune(targetPath, 0) || strings.HasPrefix(targetPath, homeFolderPrefix) {
		return "", false
	}
	projectDirectory := filepath.Clean(settings.ProjectDirectory)
	forgeDirectory := filepath.Clean(settings.ForgeDirectory)
	absolutePath := absoluteTargetPath(settings, targetPath)

	if belowForge, insideForge := relativePathInside(forgeDirectory, absolutePath); insideForge {
		if belowForge == projectRootPatternPath {
			return forgePatternPath, true
		}
		return forgePatternPath + patternSeparator + belowForge, true
	}

	belowProject, insideProject := relativePathInside(projectDirectory, absolutePath)
	if !insideProject {
		return "", false
	}
	forgeIsNested := forgeDirectory == filepath.Join(projectDirectory, forgePatternPath)
	firstSegment := strings.Split(belowProject, patternSeparator)[0]
	if !forgeIsNested && strings.EqualFold(firstSegment, forgePatternPath) {
		return "", false
	}
	return belowProject, true
}

// absoluteTargetPath joins a relative path to the project folder and cleans the result.
func absoluteTargetPath(settings types.ToolGateSettings, targetPath string) string {
	if filepath.IsAbs(targetPath) {
		return filepath.Clean(targetPath)
	}
	return filepath.Join(filepath.Clean(settings.ProjectDirectory), targetPath)
}

// relativePathInside returns the slash-separated path of absolutePath below rootDirectory, and whether
// it really is below it (or is the root itself, which gives ".").
func relativePathInside(rootDirectory string, absolutePath string) (string, bool) {
	relativePath, err := filepath.Rel(rootDirectory, absolutePath)
	if err != nil {
		return "", false
	}
	if !filepath.IsLocal(relativePath) {
		return "", false
	}
	return filepath.ToSlash(relativePath), true
}

// targetRootDirectory is the folder a pattern path is relative to: the forge folder for ".forge/…", else the project.
func targetRootDirectory(settings types.ToolGateSettings, patternPath string) string {
	if patternPath == forgePatternPath || strings.HasPrefix(patternPath, forgePatternPath+patternSeparator) {
		return filepath.Clean(settings.ForgeDirectory)
	}
	return filepath.Clean(settings.ProjectDirectory)
}

// ResolveExistingPath returns the real location of absolutePath: it resolves symbolic links of the longest
// prefix that exists and joins the part that does not exist yet unchanged. A dangling link or a link loop
// is an error, because a write through it would land somewhere the written path does not say.
func ResolveExistingPath(absolutePath string) (string, error) {
	existingPrefix := filepath.Clean(absolutePath)
	missingTail := ""
	for {
		realPrefix, err := filepath.EvalSymlinks(existingPrefix)
		if err == nil {
			return filepath.Join(realPrefix, missingTail), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		// The prefix exists as an entry but does not resolve: it is (or passes) a dangling link.
		if _, statError := os.Lstat(existingPrefix); statError == nil {
			return "", err
		}
		parentDirectory := filepath.Dir(existingPrefix)
		if parentDirectory == existingPrefix {
			return "", err
		}
		missingTail = filepath.Join(filepath.Base(existingPrefix), missingTail)
		existingPrefix = parentDirectory
	}
}

// MatchPathPattern reports whether a slash-separated pattern path matches a pattern of spec D15:
// "**" matches zero or more whole segments, every other segment uses path.Match. With ignoreCase, both
// sides are case-folded first (deny and protected patterns, D14); allow patterns keep case.
func MatchPathPattern(pattern string, patternPath string, ignoreCase bool) bool {
	if ignoreCase {
		pattern = foldCase(pattern)
		patternPath = foldCase(patternPath)
	}
	return matchPatternSegments(strings.Split(pattern, patternSeparator), strings.Split(patternPath, patternSeparator))
}

// matchPatternSegments matches pattern segments against path segments, one segment at a time.
func matchPatternSegments(patternSegments []string, pathSegments []string) bool {
	if len(patternSegments) == 0 {
		return len(pathSegments) == 0
	}
	if patternSegments[0] == doubleStarSegment {
		for skippedSegments := 0; skippedSegments <= len(pathSegments); skippedSegments++ {
			if matchPatternSegments(patternSegments[1:], pathSegments[skippedSegments:]) {
				return true
			}
		}
		return false
	}
	if len(pathSegments) == 0 {
		return false
	}
	matched, err := path.Match(patternSegments[0], pathSegments[0])
	if err != nil || !matched {
		return false
	}
	return matchPatternSegments(patternSegments[1:], pathSegments[1:])
}

// foldCase replaces every letter by one fixed member of its Unicode case family, so "S", "s" and "ſ"
// (long s) all become the same letter, as on a case-insensitive disk.
func foldCase(text string) string {
	var folded strings.Builder
	for _, character := range text {
		folded.WriteRune(smallestCaseVariant(character))
	}
	return folded.String()
}

// smallestCaseVariant returns the lowest code point among the case variants of character.
func smallestCaseVariant(character rune) rune {
	smallest := character
	for variant := unicode.SimpleFold(character); variant != character; variant = unicode.SimpleFold(variant) {
		if variant < smallest {
			smallest = variant
		}
	}
	return smallest
}

// quoted puts a value in double quotes with Go escaping, so odd bytes never reach a reason unescaped.
func quoted(value string) string {
	return strconv.Quote(value)
}
