package shared_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// testGateSettings is a project in /proj with its forge folder at /proj/.forge.
var testGateSettings = types.ToolGateSettings{ProjectDirectory: "/proj", ForgeDirectory: "/proj/.forge"}

// errResolverFailed is the failure the fake symlink resolver returns.
var errResolverFailed = errors.New("resolver failed")

// fakeProfileService serves fixed profiles and the test catalog, or fails the way a test asks.
type fakeProfileService struct {
	profilesByName   map[string]sharedmodels.AgentProfile
	profileError     error
	returnNilProfile bool
	catalogError     error
	returnNilCatalog bool
}

func (service fakeProfileService) GetProfile(name string) (*sharedmodels.AgentProfile, error) {
	if service.profileError != nil {
		return nil, service.profileError
	}
	if service.returnNilProfile {
		return nil, nil
	}
	profile, found := service.profilesByName[name]
	if !found {
		return nil, sharederrors.NewErrProfileNotFound(name)
	}
	return &profile, nil
}

func (service fakeProfileService) ListProfiles() ([]sharedmodels.AgentProfile, error) {
	return nil, nil
}

func (service fakeProfileService) GetSystemPrompt(sharedmodels.AgentProfile) (string, error) {
	return "", nil
}

func (service fakeProfileService) GetToolCatalog() (*sharedmodels.ToolCatalog, error) {
	if service.catalogError != nil {
		return nil, service.catalogError
	}
	if service.returnNilCatalog {
		return nil, nil
	}
	catalog := testutil.TestToolCatalog()
	return &catalog, nil
}

// builderProfileForTest has the embedded builder's values (spec §4.4).
func builderProfileForTest() sharedmodels.AgentProfile {
	profile := testutil.TestAgentProfile(sharedmodels.ProfileBuilder, sharedmodels.ProfileModeBuild,
		[]string{"Read", "Glob", "Grep", "Write", "Edit"},
		[]string{"src/nodes/*/body.ts", "prompts/**"},
		[]string{".forge/judge/**", ".forge/acceptance/**", ".forge/sessions/**", "evals/**"})
	profile.ExternalWrites = sharedmodels.ExternalWritesCapture
	return profile
}

// standardProfileServiceForTest serves builder, researcher, verifier and judge with their embedded values.
func standardProfileServiceForTest() fakeProfileService {
	standardDenylist := []string{".forge/judge/**", ".forge/sessions/**"}
	return fakeProfileService{profilesByName: map[string]sharedmodels.AgentProfile{
		sharedmodels.ProfileBuilder: builderProfileForTest(),
		sharedmodels.ProfileResearcher: testutil.TestAgentProfile(sharedmodels.ProfileResearcher, sharedmodels.ProfileModePlan,
			[]string{"WebSearch", "WebFetch", "Read", "Glob", "Grep", "Write", "Edit"}, []string{".forge/research/**"}, standardDenylist),
		sharedmodels.ProfileVerifier: testutil.TestAgentProfile(sharedmodels.ProfileVerifier, sharedmodels.ProfileModeReadonly,
			[]string{"Read", "Glob", "Grep"}, nil, standardDenylist),
		sharedmodels.ProfileJudge: testutil.TestAgentProfile(sharedmodels.ProfileJudge, sharedmodels.ProfileModeReadonly,
			[]string{"Read", "Glob", "Grep"}, nil, []string{".forge/sessions/**"}),
	}}
}

// singleProfileServiceForTest serves one profile under its own name.
func singleProfileServiceForTest(profile sharedmodels.AgentProfile) fakeProfileService {
	return fakeProfileService{profilesByName: map[string]sharedmodels.AgentProfile{profile.Name: profile}}
}

// identityResolverForTest says no path goes through a symbolic link.
func identityResolverForTest(absolutePath string) (string, error) {
	return absolutePath, nil
}

// prefixResolverForTest returns a resolver that rewrites paths under writtenPrefix to realPrefix, like a symlink.
func prefixResolverForTest(writtenPrefix string, realPrefix string) func(string) (string, error) {
	return func(absolutePath string) (string, error) {
		if absolutePath == writtenPrefix || strings.HasPrefix(absolutePath, writtenPrefix+"/") {
			return realPrefix + strings.TrimPrefix(absolutePath, writtenPrefix), nil
		}
		return absolutePath, nil
	}
}

// failingResolverForTest fails for every path that starts with failingPrefix.
func failingResolverForTest(failingPrefix string) func(string) (string, error) {
	return func(absolutePath string) (string, error) {
		if strings.HasPrefix(absolutePath, failingPrefix) {
			return "", errResolverFailed
		}
		return absolutePath, nil
	}
}

// toolCallForTest builds a request; an empty inputJSON leaves InputJSON nil.
func toolCallForTest(phase string, profileName string, toolName string, inputJSON string) sharedmodels.ToolCallRequest {
	request := sharedmodels.ToolCallRequest{Phase: phase, ProfileName: profileName, ToolName: toolName}
	if inputJSON != "" {
		request.InputJSON = json.RawMessage(inputJSON)
	}
	return request
}

// withTargetPath and withEffectClass set the optional request fields.
func withTargetPath(request sharedmodels.ToolCallRequest, targetPath string) sharedmodels.ToolCallRequest {
	request.TargetPath = targetPath
	return request
}

func withEffectClass(request sharedmodels.ToolCallRequest, effectClass string) sharedmodels.ToolCallRequest {
	request.EffectClass = effectClass
	return request
}

// gateDecisionCase is one row of a decision table.
type gateDecisionCase struct {
	name            string
	profileService  types.ProfileService
	settings        *types.ToolGateSettings
	resolver        func(string) (string, error)
	request         sharedmodels.ToolCallRequest
	expectedAllow   bool
	expectedCapture bool
	expectedRule    string
}

// decideForTest builds a gate from the row (defaults: standard profiles, /proj settings, identity resolver) and decides.
func decideForTest(testCase gateDecisionCase) sharedmodels.ToolCallDecision {
	profileService := testCase.profileService
	if profileService == nil {
		profileService = standardProfileServiceForTest()
	}
	settings := testGateSettings
	if testCase.settings != nil {
		settings = *testCase.settings
	}
	resolver := testCase.resolver
	if resolver == nil {
		resolver = identityResolverForTest
	}
	gate := shared.NewToolGateService(profileService, settings, resolver, testutil.DiscardLogger())
	return gate.DecideToolCall(testCase.request)
}

// assertDecisionForTest checks Allow, Capture and Rule, and that every decision explains itself.
func assertDecisionForTest(t *testing.T, decision sharedmodels.ToolCallDecision, expectedAllow bool, expectedCapture bool, expectedRule string) {
	t.Helper()
	if decision.Rule != expectedRule {
		t.Errorf("expected rule %q, got %q (reason %q)", expectedRule, decision.Rule, decision.Reason)
	}
	if decision.Allow != expectedAllow || decision.Capture != expectedCapture {
		t.Errorf("expected allow=%v capture=%v, got allow=%v capture=%v", expectedAllow, expectedCapture, decision.Allow, decision.Capture)
	}
	if decision.Capture && decision.Allow {
		t.Error("capture must never come with allow")
	}
	if strings.TrimSpace(decision.Reason) == "" {
		t.Error("expected a reason")
	}
}

// T19 (R10–R19; E08–E28; finder E11, E15–E19, E21, E26, E28–E34, E37): one row per rule and edge case.
func TestDecideToolCallDecisionTable(t *testing.T) {
	relativeProject := types.ToolGateSettings{ProjectDirectory: "proj", ForgeDirectory: "/proj/.forge"}
	blankProject := types.ToolGateSettings{ProjectDirectory: "", ForgeDirectory: "/proj/.forge"}
	blankForge := types.ToolGateSettings{ProjectDirectory: "/proj", ForgeDirectory: "  "}
	relativeForge := types.ToolGateSettings{ProjectDirectory: "/proj", ForgeDirectory: ".forge"}
	separateForge := types.ToolGateSettings{ProjectDirectory: "/proj", ForgeDirectory: "/data/forge"}
	macTemporaryProject := types.ToolGateSettings{ProjectDirectory: "/var/x", ForgeDirectory: "/var/x/.forge"}

	allowingBuilder := builderProfileForTest()
	allowingBuilder.ExternalWrites = sharedmodels.ExternalWritesAllow
	selfEscalatingBuilder := builderProfileForTest()
	selfEscalatingBuilder.WriteAllowlist = []string{"src/nodes/*/body.ts", ".forge/profiles/**"}
	wideBuilder := testutil.TestAgentProfile(sharedmodels.ProfileBuilder, sharedmodels.ProfileModeBuild, []string{"Read", "Write"}, []string{"**"}, nil)
	readonlyWriter := testutil.TestAgentProfile(sharedmodels.ProfileVerifier, sharedmodels.ProfileModeReadonly, []string{"Read", "Write"}, nil, nil)

	const builderRead = `{"file_path":"src/a.ts"}`
	testCases := []gateDecisionCase{
		// 1. settings
		{name: "relative project folder (E24)", settings: &relativeProject, request: toolCallForTest("build", "builder", "Read", builderRead), expectedRule: sharedmodels.RuleGateMisconfigured},
		{name: "blank project folder", settings: &blankProject, request: toolCallForTest("build", "builder", "Read", builderRead), expectedRule: sharedmodels.RuleGateMisconfigured},
		{name: "blank forge folder", settings: &blankForge, request: toolCallForTest("build", "builder", "Read", builderRead), expectedRule: sharedmodels.RuleGateMisconfigured},
		{name: "relative forge folder", settings: &relativeForge, request: toolCallForTest("build", "builder", "Read", builderRead), expectedRule: sharedmodels.RuleGateMisconfigured},
		// 2. request shape
		{name: "blank phase (E26)", request: toolCallForTest("", "builder", "Read", builderRead), expectedRule: sharedmodels.RuleInvalidRequest},
		{name: "whitespace phase", request: toolCallForTest("  ", "builder", "Read", builderRead), expectedRule: sharedmodels.RuleInvalidRequest},
		{name: "blank profile name", request: toolCallForTest("build", "", "Read", builderRead), expectedRule: sharedmodels.RuleInvalidRequest},
		{name: "blank tool name", request: toolCallForTest("build", "builder", "", builderRead), expectedRule: sharedmodels.RuleInvalidRequest},
		{name: "effect class delete (E18)", request: withEffectClass(toolCallForTest("build", "builder", "Read", builderRead), "delete"), expectedRule: sharedmodels.RuleInvalidRequest},
		{name: "effect class in title case", request: withEffectClass(toolCallForTest("build", "builder", "Read", builderRead), "Read"), expectedRule: sharedmodels.RuleInvalidRequest},
		{name: "effect class with a space", request: withEffectClass(toolCallForTest("build", "builder", "Read", builderRead), " read"), expectedRule: sharedmodels.RuleInvalidRequest},
		{name: "effect class in upper case", request: withEffectClass(toolCallForTest("build", "builder", "Read", builderRead), "EXTERNAL_WRITE"), expectedRule: sharedmodels.RuleInvalidRequest},
		// 3. profile
		{name: "profile not found", request: toolCallForTest("build", "hacker", "Read", builderRead), expectedRule: sharedmodels.RuleUnknownProfile},
		// 4. catalog and allowed tools
		{name: "Bash is not in the catalog (E25)", request: toolCallForTest("build", "builder", "Bash", `{"command":"ls"}`), expectedRule: sharedmodels.RuleToolNotInCatalog},
		{name: "Agent is not in the catalog", request: toolCallForTest("build", "builder", "Agent", `{"prompt":"x"}`), expectedRule: sharedmodels.RuleToolNotInCatalog},
		{name: "tool name in the wrong case", request: toolCallForTest("build", "builder", "read", builderRead), expectedRule: sharedmodels.RuleToolNotInCatalog},
		{name: "readonly verifier asks for Write", request: toolCallForTest("verify", "verifier", "Write", `{"file_path":"src/a.ts"}`), expectedRule: sharedmodels.RuleToolNotAllowed},
		{name: "builder asks for WebSearch", request: toolCallForTest("build", "builder", "WebSearch", `{"query":"x"}`), expectedRule: sharedmodels.RuleToolNotAllowed},
		{name: "builder asks for NotebookEdit", request: toolCallForTest("build", "builder", "NotebookEdit", `{"notebook_path":"src/a.ipynb"}`), expectedRule: sharedmodels.RuleToolNotAllowed},
		// 5–6. effect and external writes
		{name: "request cannot weaken Write to read (E15)", request: withEffectClass(toolCallForTest("build", "builder", "Write", `{"file_path":"src/x.ts"}`), sharedmodels.EffectRead), expectedRule: sharedmodels.RuleWriteNotAllowlisted},
		{name: "Read marked external_write is captured (E16)", request: withEffectClass(toolCallForTest("build", "builder", "Read", builderRead), sharedmodels.EffectExternalWrite), expectedCapture: true, expectedRule: sharedmodels.RuleExternalWriteCaptured},
		{name: "deploy with an allow profile runs live (E17)", profileService: singleProfileServiceForTest(allowingBuilder), request: withEffectClass(toolCallForTest("deploy", "builder", "Read", builderRead), sharedmodels.EffectExternalWrite), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "allow outside deploy is captured", profileService: singleProfileServiceForTest(allowingBuilder), request: withEffectClass(toolCallForTest("build", "builder", "Read", builderRead), sharedmodels.EffectExternalWrite), expectedCapture: true, expectedRule: sharedmodels.RuleExternalWriteCaptured},
		{name: "deny profile denies an external write", request: withEffectClass(toolCallForTest("verify", "verifier", "Read", builderRead), sharedmodels.EffectExternalWrite), expectedRule: sharedmodels.RuleExternalWriteDenied},
		{name: "unknown effect class is ignored", request: withEffectClass(toolCallForTest("build", "builder", "Read", builderRead), sharedmodels.EffectUnknown), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "allow profile in deploy with a plain read", profileService: singleProfileServiceForTest(allowingBuilder), request: toolCallForTest("deploy", "builder", "Read", builderRead), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		// 7. tools without a path
		{name: "WebSearch with no input", request: toolCallForTest("research", "researcher", "WebSearch", ""), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "WebFetch input is not checked", request: toolCallForTest("research", "researcher", "WebFetch", `[]`), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		// 8. input shape
		{name: "input is an array (E19)", request: toolCallForTest("build", "builder", "Read", `[]`), expectedRule: sharedmodels.RuleInvalidInput},
		{name: "input is null (E19)", request: toolCallForTest("build", "builder", "Read", `null`), expectedRule: sharedmodels.RuleInvalidInput},
		{name: "input is not JSON (E19)", request: toolCallForTest("build", "builder", "Read", `not json`), expectedRule: sharedmodels.RuleInvalidInput},
		{name: "input is missing for a path tool", request: toolCallForTest("build", "builder", "Read", ""), expectedRule: sharedmodels.RuleInvalidInput},
		{name: "file_path is a number (E20)", request: toolCallForTest("build", "builder", "Read", `{"file_path":42}`), expectedRule: sharedmodels.RuleInvalidInput},
		{name: "Glob pattern is a number", request: toolCallForTest("build", "builder", "Glob", `{"pattern":7,"path":"src"}`), expectedRule: sharedmodels.RuleInvalidInput},
		{name: "Glob path is a boolean", request: toolCallForTest("build", "builder", "Glob", `{"pattern":"*.ts","path":true}`), expectedRule: sharedmodels.RuleInvalidInput},
		{name: "Grep glob is a list", request: toolCallForTest("build", "builder", "Grep", `{"pattern":"x","path":"src","glob":["*.ts"]}`), expectedRule: sharedmodels.RuleInvalidInput},
		// 9. target path
		{name: "required path missing", request: toolCallForTest("build", "builder", "Read", `{}`), expectedRule: sharedmodels.RuleMissingTargetPath},
		{name: "required path empty", request: toolCallForTest("build", "builder", "Read", `{"file_path":""}`), expectedRule: sharedmodels.RuleMissingTargetPath},
		{name: "required path only spaces", request: toolCallForTest("build", "builder", "Write", `{"file_path":"   "}`), expectedRule: sharedmodels.RuleMissingTargetPath},
		{name: "target path disagrees (E21)", request: withTargetPath(toolCallForTest("build", "builder", "Read", `{"file_path":"src/b.ts"}`), "src/a.ts"), expectedRule: sharedmodels.RuleTargetPathMismatch},
		{name: "target path agrees after cleaning", request: withTargetPath(toolCallForTest("build", "builder", "Read", `{"file_path":"src/a.ts"}`), "./src/a.ts"), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "target path relative while input is absolute", request: withTargetPath(toolCallForTest("build", "builder", "Read", `{"file_path":"/proj/src/a.ts"}`), "src/a.ts"), expectedRule: sharedmodels.RuleTargetPathMismatch},
		{name: "write to a system file (E11)", request: toolCallForTest("build", "builder", "Write", `{"file_path":"/etc/passwd"}`), expectedRule: sharedmodels.RulePathOutsideProject},
		{name: "read outside with dot dot (E11)", request: toolCallForTest("build", "builder", "Read", `{"file_path":"../other/x"}`), expectedRule: sharedmodels.RulePathOutsideProject},
		{name: "project .forge while the forge folder is elsewhere (E23)", settings: &separateForge, request: toolCallForTest("build", "builder", "Read", `{"file_path":"/proj/.forge/x"}`), expectedRule: sharedmodels.RulePathOutsideProject},
		{name: "NUL byte in the path (E27)", request: toolCallForTest("build", "builder", "Read", `{"file_path":"src/a\u0000.ts"}`), expectedRule: sharedmodels.RulePathOutsideProject},
		{name: "read of an SSH key in the home folder", request: toolCallForTest("build", "builder", "Read", `{"file_path":"~/.ssh/id_rsa"}`), expectedRule: sharedmodels.RulePathOutsideProject},
		{name: "read in another user's home folder", request: toolCallForTest("build", "builder", "Read", `{"file_path":"~root/.ssh/id_rsa"}`), expectedRule: sharedmodels.RulePathOutsideProject},
		{name: "Glob over the home folder", request: toolCallForTest("build", "builder", "Glob", `{"pattern":"**","path":"~"}`), expectedRule: sharedmodels.RulePathOutsideProject},
		{name: "wide allowlist write into the home folder", profileService: singleProfileServiceForTest(wideBuilder), request: toolCallForTest("build", "builder", "Write", `{"file_path":"~/x"}`), expectedRule: sharedmodels.RulePathOutsideProject},
		{name: "absolute path inside the project", request: toolCallForTest("build", "builder", "Write", `{"file_path":"/proj/src/nodes/a/body.ts"}`), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "dot dot cleaned into state.json (E10)", request: toolCallForTest("build", "builder", "Write", `{"file_path":"src/nodes/../../.forge/state.json"}`), expectedRule: sharedmodels.RuleProtectedPath},
		// 10. symbolic links
		{name: "node folder links to the judge folder (E12)", resolver: prefixResolverForTest("/proj/src/nodes/a", "/proj/.forge/judge"), request: toolCallForTest("build", "builder", "Write", `{"file_path":"src/nodes/a/body.ts"}`), expectedRule: sharedmodels.RulePathThroughSymlink},
		{name: "project under /var resolves to /private/var (E13)", settings: &macTemporaryProject, resolver: prefixResolverForTest("/var", "/private/var"), request: toolCallForTest("build", "builder", "Write", `{"file_path":"src/nodes/a/body.ts"}`), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "link inside the project to another project folder", resolver: prefixResolverForTest("/proj/src/nodes/link", "/proj/src/nodes/real"), request: toolCallForTest("build", "builder", "Write", `{"file_path":"src/nodes/link/body.ts"}`), expectedRule: sharedmodels.RulePathThroughSymlink},
		// 11. pattern fields
		{name: "Glob pattern climbs out (E14)", request: toolCallForTest("build", "builder", "Glob", `{"pattern":"../.forge/**","path":"src"}`), expectedRule: sharedmodels.RulePatternEscapes},
		{name: "Glob pattern is absolute", request: toolCallForTest("build", "builder", "Glob", `{"pattern":"/etc/*","path":"src"}`), expectedRule: sharedmodels.RulePatternEscapes},
		{name: "Glob pattern starts at the home folder", request: toolCallForTest("build", "builder", "Glob", `{"pattern":"~/x","path":"src"}`), expectedRule: sharedmodels.RulePatternEscapes},
		{name: "Grep glob climbs out", request: toolCallForTest("build", "builder", "Grep", `{"pattern":"x","path":"src","glob":"../x"}`), expectedRule: sharedmodels.RulePatternEscapes},
		{name: "brace alternative climbs out first", request: toolCallForTest("build", "builder", "Glob", `{"pattern":"{..,src}/x","path":"src"}`), expectedRule: sharedmodels.RulePatternEscapes},
		{name: "brace alternative climbs out later", request: toolCallForTest("build", "builder", "Glob", `{"pattern":"src/{a,..}/x","path":"src"}`), expectedRule: sharedmodels.RulePatternEscapes},
		{name: "Glob inside src is fine", request: toolCallForTest("build", "builder", "Glob", `{"pattern":"**/*.ts","path":"src"}`), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		// 12. read denylist
		{name: "Grep with no path covers the judge folder (E08)", request: toolCallForTest("build", "builder", "Grep", `{"pattern":"TODO"}`), expectedRule: sharedmodels.RuleReadDenied},
		{name: "upper-case judge file (E09)", request: toolCallForTest("build", "builder", "Read", `{"file_path":".FORGE/Judge/cases.json"}`), expectedRule: sharedmodels.RuleReadDenied},
		{name: "Grep over the forge folder", request: toolCallForTest("build", "builder", "Grep", `{"pattern":"x","path":".forge"}`), expectedRule: sharedmodels.RuleReadDenied},
		{name: "Glob over the acceptance folder", request: toolCallForTest("build", "builder", "Glob", `{"pattern":"*","path":".forge/acceptance"}`), expectedRule: sharedmodels.RuleReadDenied},
		{name: "builder reads evals", request: toolCallForTest("build", "builder", "Read", `{"file_path":"evals/case.json"}`), expectedRule: sharedmodels.RuleReadDenied},
		{name: "builder writes into the judge folder", request: toolCallForTest("build", "builder", "Write", `{"file_path":".forge/judge/x.md"}`), expectedRule: sharedmodels.RuleReadDenied},
		{name: "builder writes the folder above the judge folder", request: toolCallForTest("build", "builder", "Write", `{"file_path":".forge"}`), expectedRule: sharedmodels.RuleReadDenied},
		{name: "long s folds to s like APFS", request: toolCallForTest("build", "builder", "Read", `{"file_path":".forge/ſessions/s.json"}`), expectedRule: sharedmodels.RuleReadDenied},
		// 13. reads
		{name: "builder reads a source file", request: toolCallForTest("build", "builder", "Read", builderRead), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		// 14. writes
		{name: "readonly profile with a write tool (E28)", profileService: singleProfileServiceForTest(readonlyWriter), request: toolCallForTest("verify", "verifier", "Write", `{"file_path":"src/a.ts"}`), expectedRule: sharedmodels.RuleReadonlyModeWrite},
		{name: "allowlisted profile file is still protected (E22)", profileService: singleProfileServiceForTest(selfEscalatingBuilder), request: toolCallForTest("build", "builder", "Write", `{"file_path":".forge/profiles/builder.yaml"}`), expectedRule: sharedmodels.RuleProtectedPath},
		{name: "protected state.json", profileService: singleProfileServiceForTest(wideBuilder), request: toolCallForTest("build", "builder", "Write", `{"file_path":".forge/state.json"}`), expectedRule: sharedmodels.RuleProtectedPath},
		{name: "protected audit.jsonl", profileService: singleProfileServiceForTest(wideBuilder), request: toolCallForTest("build", "builder", "Write", `{"file_path":".forge/audit.jsonl"}`), expectedRule: sharedmodels.RuleProtectedPath},
		{name: "protected events.jsonl", profileService: singleProfileServiceForTest(wideBuilder), request: toolCallForTest("build", "builder", "Write", `{"file_path":".forge/events.jsonl"}`), expectedRule: sharedmodels.RuleProtectedPath},
		{name: "protected sessions", profileService: singleProfileServiceForTest(wideBuilder), request: toolCallForTest("build", "builder", "Write", `{"file_path":".forge/sessions/s.json"}`), expectedRule: sharedmodels.RuleProtectedPath},
		{name: "protected judge in another case", profileService: singleProfileServiceForTest(wideBuilder), request: toolCallForTest("build", "builder", "Write", `{"file_path":".forge/Judge/x.json"}`), expectedRule: sharedmodels.RuleProtectedPath},
		{name: "protected state.json in another case", profileService: singleProfileServiceForTest(wideBuilder), request: toolCallForTest("build", "builder", "Write", `{"file_path":".FORGE/state.json"}`), expectedRule: sharedmodels.RuleProtectedPath},
		{name: "protected profiles folder itself", profileService: singleProfileServiceForTest(wideBuilder), request: toolCallForTest("build", "builder", "Write", `{"file_path":".forge/profiles"}`), expectedRule: sharedmodels.RuleProtectedPath},
		{name: "wide allowlist still writes the spec", profileService: singleProfileServiceForTest(wideBuilder), request: toolCallForTest("build", "builder", "Write", `{"file_path":".forge/spec.yaml"}`), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "plan profile writes outside .forge", request: toolCallForTest("research", "researcher", "Write", `{"file_path":"src/x.ts"}`), expectedRule: sharedmodels.RulePlanModeWriteOutsideForge},
		{name: "plan profile writes its research", request: toolCallForTest("research", "researcher", "Write", `{"file_path":".forge/research/notes.md"}`), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "plan profile writes another forge file", request: toolCallForTest("research", "researcher", "Edit", `{"file_path":".forge/spec.yaml"}`), expectedRule: sharedmodels.RuleWriteNotAllowlisted},
		{name: "builder writes docs", request: toolCallForTest("build", "builder", "Write", `{"file_path":"docs/x.md"}`), expectedRule: sharedmodels.RuleWriteNotAllowlisted},
		{name: "allowlist keeps case", request: toolCallForTest("build", "builder", "Write", `{"file_path":"SRC/nodes/a/body.ts"}`), expectedRule: sharedmodels.RuleWriteNotAllowlisted},
		{name: "write to the project root", request: toolCallForTest("build", "builder", "Write", `{"file_path":"."}`), expectedRule: sharedmodels.RuleReadDenied},
		{name: "builder writes a node body", request: toolCallForTest("build", "builder", "Write", `{"file_path":"src/nodes/a/body.ts"}`), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "builder edits a prompt", request: toolCallForTest("build", "builder", "Edit", `{"file_path":"prompts/a/b.md","old_string":"x","new_string":"y"}`), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			decision := decideForTest(testCase)

			assertDecisionForTest(t, decision, testCase.expectedAllow, testCase.expectedCapture, testCase.expectedRule)
		})
	}
}

// T20 (R13; D08; finder E36, E38): outside the deploy phase no profile and no policy ever runs an external write live.
func TestDecideToolCallNeverAllowsLiveExternalWriteOutsideDeploy(t *testing.T) {
	phases := []string{"intake", "research", "design", "build", "verify", "simulate", "Deploy", "DEPLOY", " deploy", "deploy "}
	profileNames := []string{"interviewer", "researcher", "architect", "builder", "verifier", "judge", "spec_reviewer"}
	policies := []string{sharedmodels.ExternalWritesDeny, sharedmodels.ExternalWritesCapture, sharedmodels.ExternalWritesAllow}
	requests := []sharedmodels.ToolCallRequest{
		withEffectClass(toolCallForTest("", "", "Read", `{"file_path":"src/a.ts"}`), sharedmodels.EffectExternalWrite),
		withEffectClass(toolCallForTest("", "", "WebFetch", `{"url":"https://example.com","prompt":"x"}`), sharedmodels.EffectExternalWrite),
	}

	for _, profileName := range profileNames {
		for _, policy := range policies {
			profile := testutil.TestAgentProfile(profileName, sharedmodels.ProfileModeReadonly, []string{"Read", "WebFetch"}, nil, nil)
			profile.ExternalWrites = policy
			gate := shared.NewToolGateService(singleProfileServiceForTest(profile), testGateSettings, identityResolverForTest, testutil.DiscardLogger())
			expectedRule := sharedmodels.RuleExternalWriteCaptured
			if policy == sharedmodels.ExternalWritesDeny {
				expectedRule = sharedmodels.RuleExternalWriteDenied
			}

			for _, phase := range phases {
				for _, request := range requests {
					request.Phase = phase
					request.ProfileName = profileName

					decision := gate.DecideToolCall(request)

					if decision.Allow {
						t.Errorf("%s/%s/%q/%s: external write allowed live outside deploy", profileName, policy, phase, request.ToolName)
					}
					if decision.Rule != expectedRule {
						t.Errorf("%s/%s/%q/%s: expected rule %q, got %q", profileName, policy, phase, request.ToolName, expectedRule, decision.Rule)
					}
				}
			}
		}
	}
}

// T21 (R11, E07; finder E39): when the profile service fails, the gate denies with the matching rule and logs at error level.
func TestDecideToolCallDeniesWhenProfileServiceFails(t *testing.T) {
	failingRepositoryService := newTestProfileService(unreadableOverrideFileStore{})
	testCases := []struct {
		name           string
		profileService types.ProfileService
		expectedRule   string
	}{
		{name: "catalog cannot load", profileService: fakeProfileService{catalogError: sharederrors.NewErrLoadingToolCatalog(testutil.ErrDiskFull)}, expectedRule: sharedmodels.RuleCatalogUnavailable},
		{name: "catalog is nil without an error", profileService: fakeProfileService{returnNilCatalog: true}, expectedRule: sharedmodels.RuleCatalogUnavailable},
		{name: "profile not found", profileService: fakeProfileService{profileError: sharederrors.NewErrProfileNotFound("builder")}, expectedRule: sharedmodels.RuleUnknownProfile},
		{name: "profile cannot load", profileService: fakeProfileService{profileError: sharederrors.NewErrLoadingProfile("builder", testutil.ErrDiskFull)}, expectedRule: sharedmodels.RuleProfileUnavailable},
		{name: "profile is invalid", profileService: fakeProfileService{profileError: sharederrors.NewErrInvalidProfile("builder", ".forge/profiles/builder.yaml", []string{"max_turns must be > 0"})}, expectedRule: sharedmodels.RuleProfileUnavailable},
		{name: "profile is nil without an error", profileService: fakeProfileService{returnNilProfile: true}, expectedRule: sharedmodels.RuleProfileUnavailable},
		{name: "real service on failing storage (E07)", profileService: failingRepositoryService, expectedRule: sharedmodels.RuleProfileUnavailable},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			logger, logBuffer := newBufferLoggerForTest()
			gate := shared.NewToolGateService(testCase.profileService, testGateSettings, identityResolverForTest, logger)

			decision := gate.DecideToolCall(toolCallForTest("build", "builder", "Read", `{"file_path":"src/a.ts"}`))

			assertDecisionForTest(t, decision, false, false, testCase.expectedRule)
			if !strings.Contains(logBuffer.String(), "level=ERROR") {
				t.Errorf("expected the cause logged at error level, got %q", logBuffer.String())
			}
		})
	}
}

// T22 (R15): when the symlink resolver fails, for the root or for the target, the gate denies path_unresolvable.
func TestDecideToolCallDeniesWhenResolverFails(t *testing.T) {
	testCases := []gateDecisionCase{
		{name: "resolver fails for every path", resolver: failingResolverForTest("/"), request: toolCallForTest("build", "builder", "Write", `{"file_path":"src/nodes/a/body.ts"}`), expectedRule: sharedmodels.RulePathUnresolvable},
		{name: "resolver fails only for the target", resolver: failingResolverForTest("/proj/src"), request: toolCallForTest("build", "builder", "Write", `{"file_path":"src/nodes/a/body.ts"}`), expectedRule: sharedmodels.RulePathUnresolvable},
		{name: "resolver fails for a read", resolver: failingResolverForTest("/proj/src"), request: toolCallForTest("build", "builder", "Read", `{"file_path":"src/a.ts"}`), expectedRule: sharedmodels.RulePathUnresolvable},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			decision := decideForTest(testCase)

			assertDecisionForTest(t, decision, false, false, testCase.expectedRule)
		})
	}
}

// T23 (R02, R18): the real embedded profiles, through the real profile service, give the documented permissions.
func TestEmbeddedProfilesThroughTheGate(t *testing.T) {
	profileService := newTestProfileService(storage.NewMemoryFileStore())
	testCases := []gateDecisionCase{
		{name: "researcher cannot write code", request: toolCallForTest("research", "researcher", "Write", `{"file_path":"src/x.ts"}`), expectedRule: sharedmodels.RulePlanModeWriteOutsideForge},
		{name: "researcher writes research", request: toolCallForTest("research", "researcher", "Write", `{"file_path":".forge/research/notes.md"}`), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "architect writes the spec", request: toolCallForTest("design", "architect", "Write", `{"file_path":".forge/spec.yaml"}`), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "builder writes a node body", request: toolCallForTest("build", "builder", "Write", `{"file_path":"src/nodes/a/body.ts"}`), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "builder cannot write the spec", request: toolCallForTest("build", "builder", "Write", `{"file_path":".forge/spec.yaml"}`), expectedRule: sharedmodels.RuleWriteNotAllowlisted},
		{name: "builder cannot read the rubric", request: toolCallForTest("build", "builder", "Read", `{"file_path":".forge/judge/rubric.md"}`), expectedRule: sharedmodels.RuleReadDenied},
		{name: "builder cannot read evals", request: toolCallForTest("build", "builder", "Read", `{"file_path":"evals/case.json"}`), expectedRule: sharedmodels.RuleReadDenied},
		{name: "judge cannot read builder sessions", request: toolCallForTest("verify", "judge", "Read", `{"file_path":".forge/sessions/s.json"}`), expectedRule: sharedmodels.RuleReadDenied},
		{name: "judge reads its rubric", request: toolCallForTest("verify", "judge", "Read", `{"file_path":".forge/judge/rubric.md"}`), expectedAllow: true, expectedRule: sharedmodels.RuleAllowed},
		{name: "interviewer has no tools", request: toolCallForTest("intake", "interviewer", "Read", `{"file_path":"src/a.ts"}`), expectedRule: sharedmodels.RuleToolNotAllowed},
		{name: "verifier cannot write", request: toolCallForTest("verify", "verifier", "Write", `{"file_path":"src/a.ts"}`), expectedRule: sharedmodels.RuleToolNotAllowed},
		{name: "spec reviewer only reads files", request: toolCallForTest("design", "spec_reviewer", "Glob", `{"pattern":"*","path":"src"}`), expectedRule: sharedmodels.RuleToolNotAllowed},
		{name: "builder external write is captured", request: withEffectClass(toolCallForTest("build", "builder", "Read", `{"file_path":"src/a.ts"}`), sharedmodels.EffectExternalWrite), expectedCapture: true, expectedRule: sharedmodels.RuleExternalWriteCaptured},
		{name: "builder external write in deploy is still captured", request: withEffectClass(toolCallForTest("deploy", "builder", "Read", `{"file_path":"src/a.ts"}`), sharedmodels.EffectExternalWrite), expectedCapture: true, expectedRule: sharedmodels.RuleExternalWriteCaptured},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			testCase.profileService = profileService

			decision := decideForTest(testCase)

			assertDecisionForTest(t, decision, testCase.expectedAllow, testCase.expectedCapture, testCase.expectedRule)
		})
	}
}

// T24 (R20): a deny logs at warn, a capture at info, an allow at debug, with phase, profile, tool, rule and
// target path; the tool input is never logged.
func TestDecideToolCallLogsDecisionWithoutInput(t *testing.T) {
	const secretContent = "sk-live-NOT-A-REAL-SECRET-0123456789"
	testCases := []struct {
		name               string
		request            sharedmodels.ToolCallRequest
		expectedLevel      string
		expectedRule       string
		expectedTargetPath string
	}{
		{name: "deny logs at warn", request: toolCallForTest("verify", "builder", "Write", `{"file_path":"docs/x.md","content":"`+secretContent+`"}`), expectedLevel: "level=WARN", expectedRule: sharedmodels.RuleWriteNotAllowlisted, expectedTargetPath: "docs/x.md"},
		{name: "capture logs at info", request: withEffectClass(toolCallForTest("verify", "builder", "Read", `{"file_path":"src/a.ts","note":"`+secretContent+`"}`), sharedmodels.EffectExternalWrite), expectedLevel: "level=INFO", expectedRule: sharedmodels.RuleExternalWriteCaptured},
		{name: "allow logs at debug", request: toolCallForTest("verify", "builder", "Write", `{"file_path":"src/nodes/a/body.ts","content":"`+secretContent+`"}`), expectedLevel: "level=DEBUG", expectedRule: sharedmodels.RuleAllowed, expectedTargetPath: "src/nodes/a/body.ts"},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			logger, logBuffer := newBufferLoggerForTest()
			gate := shared.NewToolGateService(standardProfileServiceForTest(), testGateSettings, identityResolverForTest, logger)

			decision := gate.DecideToolCall(testCase.request)

			logText := logBuffer.String()
			if decision.Rule != testCase.expectedRule {
				t.Fatalf("expected rule %q, got %q", testCase.expectedRule, decision.Rule)
			}
			if !strings.Contains(logText, testCase.expectedLevel) {
				t.Errorf("expected %s, got %q", testCase.expectedLevel, logText)
			}
			for _, expectedValue := range []string{"verify", "builder", testCase.request.ToolName, testCase.expectedRule, testCase.expectedTargetPath} {
				if !strings.Contains(logText, expectedValue) {
					t.Errorf("expected the log to contain %q, got %q", expectedValue, logText)
				}
			}
			if strings.Contains(logText, secretContent) || strings.Contains(decision.Reason, secretContent) {
				t.Errorf("the tool input leaked into the log or reason: %q / %q", logText, decision.Reason)
			}
		})
	}
}

// T25 (R21): requests and decisions use the wire field names of spec §4.2, and input_json stays raw JSON.
func TestToolCallRequestAndDecisionUseWireFieldNames(t *testing.T) {
	const requestJSON = `{"phase":"build","profile_name":"builder","tool_name":"Write","input_json":{"file_path":"src/nodes/draft_post/body.ts","content":"…"}}`
	const decisionJSON = `{"allow":true,"capture":false,"rule":"allowed","reason":"Write to src/nodes/draft_post/body.ts matches write allowlist src/nodes/*/body.ts"}`

	var request sharedmodels.ToolCallRequest
	requestError := json.Unmarshal([]byte(requestJSON), &request)
	encodedRequest, encodeRequestError := json.Marshal(request)
	var decision sharedmodels.ToolCallDecision
	decisionError := json.Unmarshal([]byte(decisionJSON), &decision)
	encodedDecision, encodeDecisionError := json.Marshal(decision)
	optionalFields, optionalError := json.Marshal(sharedmodels.ToolCallRequest{Phase: "build", TargetPath: "src/a.ts", EffectClass: sharedmodels.EffectWrite})

	if requestError != nil || encodeRequestError != nil || decisionError != nil || encodeDecisionError != nil || optionalError != nil {
		t.Fatalf("unexpected errors: %v %v %v %v %v", requestError, encodeRequestError, decisionError, encodeDecisionError, optionalError)
	}
	if request.Phase != "build" || request.ProfileName != "builder" || request.ToolName != "Write" {
		t.Errorf("unexpected request fields: %+v", request)
	}
	if string(request.InputJSON) != `{"file_path":"src/nodes/draft_post/body.ts","content":"…"}` {
		t.Errorf("expected input_json kept as raw JSON, got %q", string(request.InputJSON))
	}
	if string(encodedRequest) != requestJSON {
		t.Errorf("expected the request to round-trip:\n%s\ngot\n%s", requestJSON, encodedRequest)
	}
	if !decision.Allow || decision.Capture || decision.Rule != sharedmodels.RuleAllowed {
		t.Errorf("unexpected decision fields: %+v", decision)
	}
	if string(encodedDecision) != decisionJSON {
		t.Errorf("expected the decision to round-trip:\n%s\ngot\n%s", decisionJSON, encodedDecision)
	}
	if !strings.Contains(string(optionalFields), `"target_path":"src/a.ts"`) || !strings.Contains(string(optionalFields), `"effect_class":"write"`) {
		t.Errorf("expected target_path and effect_class keys, got %s", optionalFields)
	}
}

// T31 (D16; finder E40): the gate holds no state, so many calls at once give the same answers (run with -race).
func TestDecideToolCallIsSafeForConcurrentCalls(t *testing.T) {
	const callCount = 64
	const workerLimit = 8
	gate := shared.NewToolGateService(newTestProfileService(storage.NewMemoryFileStore()), testGateSettings, identityResolverForTest, testutil.DiscardLogger())
	allowedRequest := toolCallForTest("build", "builder", "Write", `{"file_path":"src/nodes/a/body.ts"}`)
	deniedRequest := toolCallForTest("build", "builder", "Read", `{"file_path":".forge/judge/rubric.md"}`)
	tasks := []func(context.Context) error{}
	for callIndex := 0; callIndex < callCount; callIndex++ {
		request, expectedRule := allowedRequest, sharedmodels.RuleAllowed
		if callIndex%2 == 1 {
			request, expectedRule = deniedRequest, sharedmodels.RuleReadDenied
		}
		tasks = append(tasks, func(context.Context) error {
			decision := gate.DecideToolCall(request)
			if decision.Rule != expectedRule {
				return errors.New("expected " + expectedRule + ", got " + decision.Rule)
			}
			return nil
		})
	}

	taskErrors := shared.RunBounded(context.Background(), tasks, workerLimit)

	for taskIndex, taskError := range taskErrors {
		if taskError != nil {
			t.Errorf("call %d: %v", taskIndex, taskError)
		}
	}
}

// T32 (D16; finder E40): the gate re-reads the profile on every call, so an edited override applies at once.
func TestDecideToolCallRereadsTheProfileOnEveryCall(t *testing.T) {
	forgeFileStore := storage.NewMemoryFileStore()
	gate := shared.NewToolGateService(newTestProfileService(forgeFileStore), testGateSettings, identityResolverForTest, testutil.DiscardLogger())
	request := toolCallForTest("build", "builder", "Write", `{"file_path":"docs/x.md"}`)
	widerBuilderYAML := replaceProfileLine(validBuilderProfileYAML, "write_allowlist", "write_allowlist: [docs/**]")

	decisionBefore := gate.DecideToolCall(request)
	if err := forgeFileStore.WriteFile("profiles/builder.yaml", []byte(widerBuilderYAML)); err != nil {
		t.Fatalf("arrange: %v", err)
	}
	decisionAfter := gate.DecideToolCall(request)

	assertDecisionForTest(t, decisionBefore, false, false, sharedmodels.RuleWriteNotAllowlisted)
	assertDecisionForTest(t, decisionAfter, true, false, sharedmodels.RuleAllowed)
}
