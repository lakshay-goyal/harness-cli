package verify_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Test helpers copied from the shared package tests, because a test can only use helpers of its own package.

// requireNoError stops the test when a setup or action step failed.
func requireNoError(t *testing.T, err error, action string) {
	t.Helper()

	if err != nil {
		t.Fatalf("%s failed: %v", action, err)
	}
}

// requireMarshalJSON encodes a test value as JSON and stops the test when that fails.
func requireMarshalJSON(t *testing.T, value any) []byte {
	t.Helper()

	encoded, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("json.Marshal failed: %v", err)
	}
	return encoded
}

// isJSONTrue reports whether a decoded JSON value is the boolean true.
func isJSONTrue(value any) bool {
	flag, isBool := value.(bool)
	return isBool && flag
}

// isJSONFalse reports whether a decoded JSON value is the boolean false.
func isJSONFalse(value any) bool {
	flag, isBool := value.(bool)
	return isBool && !flag
}

// requireExitCode checks the exit code the CLI would use for err.
func requireExitCode(t *testing.T, err error, expectedExitCode int) {
	t.Helper()

	if sharederrors.ExitCodeFor(err) != expectedExitCode {
		t.Errorf("expected exit code %d, got %d (error: %v)", expectedExitCode, sharederrors.ExitCodeFor(err), err)
	}
}

// requireInvalidInputField fails unless err is an ErrInvalidInput for the field, with exit code 2.
func requireInvalidInputField(t *testing.T, err error, field string) *sharederrors.ErrInvalidInput {
	t.Helper()

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput for %q, got %v", field, err)
	}
	if invalidInputError.Field != field {
		t.Errorf("expected field %q, got %q", field, invalidInputError.Field)
	}
	requireExitCode(t, err, sharederrors.ExitCodeInvalidInput)
	return invalidInputError
}

// newTestProfileService builds a real profile service on the real embedded assets and a forge store.
func newTestProfileService(forgeFileStore storage.FileStore) shared.ProfileService {
	profileRepository := sharedrepositories.NewProfileRepository(forgeFileStore, assets.ProfileFiles)
	return shared.NewProfileService(profileRepository, testutil.DiscardLogger())
}

// testGateSettings is a project in /proj with its forge folder at /proj/.forge.
var testGateSettings = shared.ToolGateSettings{ProjectDirectory: "/proj", ForgeDirectory: "/proj/.forge"}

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

// identityResolverForTest says no path goes through a symbolic link.
func identityResolverForTest(absolutePath string) (string, error) {
	return absolutePath, nil
}

// toolCallForTest builds a request; an empty inputJSON leaves InputJSON nil.
func toolCallForTest(phase string, profileName string, toolName string, inputJSON string) sharedmodels.ToolCallRequest {
	request := sharedmodels.ToolCallRequest{Phase: phase, ProfileName: profileName, ToolName: toolName}
	if inputJSON != "" {
		request.InputJSON = json.RawMessage(inputJSON)
	}
	return request
}

// gateDecisionCase is one row of a decision table. It is adapted from the shared tests: the fields
// expectedAllow and expectedCapture are left out because the verify tests never set them.
type gateDecisionCase struct {
	name           string
	profileService shared.ProfileService
	settings       *shared.ToolGateSettings
	resolver       func(string) (string, error)
	request        sharedmodels.ToolCallRequest
	expectedRule   string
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
