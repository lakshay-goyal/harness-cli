package verify

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Test helpers copied from the shared phase tests, because a test can only use helpers of its own package.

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
	profilesByName   map[string]models.AgentProfile
	profileError     error
	returnNilProfile bool
	catalogError     error
	returnNilCatalog bool
}

func (service fakeProfileService) GetProfile(name string) (*models.AgentProfile, error) {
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

func (service fakeProfileService) ListProfiles() ([]models.AgentProfile, error) {
	return nil, nil
}

func (service fakeProfileService) GetSystemPrompt(models.AgentProfile) (string, error) {
	return "", nil
}

func (service fakeProfileService) GetToolCatalog() (*models.ToolCatalog, error) {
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
func builderProfileForTest() models.AgentProfile {
	profile := testutil.TestAgentProfile(models.ProfileBuilder, models.ProfileModeBuild,
		[]string{"Read", "Glob", "Grep", "Write", "Edit"},
		[]string{"src/nodes/*/body.ts", "prompts/**"},
		[]string{".forge/judge/**", ".forge/acceptance/**", ".forge/sessions/**", "evals/**"})
	profile.ExternalWrites = models.ExternalWritesCapture
	return profile
}

// standardProfileServiceForTest serves builder, researcher, verifier and judge with their embedded values.
func standardProfileServiceForTest() fakeProfileService {
	standardDenylist := []string{".forge/judge/**", ".forge/sessions/**"}
	return fakeProfileService{profilesByName: map[string]models.AgentProfile{
		models.ProfileBuilder: builderProfileForTest(),
		models.ProfileResearcher: testutil.TestAgentProfile(models.ProfileResearcher, models.ProfileModePlan,
			[]string{"WebSearch", "WebFetch", "Read", "Glob", "Grep", "Write", "Edit"}, []string{".forge/research/**"}, standardDenylist),
		models.ProfileVerifier: testutil.TestAgentProfile(models.ProfileVerifier, models.ProfileModeReadonly,
			[]string{"Read", "Glob", "Grep"}, nil, standardDenylist),
		models.ProfileJudge: testutil.TestAgentProfile(models.ProfileJudge, models.ProfileModeReadonly,
			[]string{"Read", "Glob", "Grep"}, nil, []string{".forge/sessions/**"}),
	}}
}

// identityResolverForTest says no path goes through a symbolic link.
func identityResolverForTest(absolutePath string) (string, error) {
	return absolutePath, nil
}

// toolCallForTest builds a request; an empty inputJSON leaves InputJSON nil.
func toolCallForTest(phase string, profileName string, toolName string, inputJSON string) models.ToolCallRequest {
	request := models.ToolCallRequest{Phase: phase, ProfileName: profileName, ToolName: toolName}
	if inputJSON != "" {
		request.InputJSON = json.RawMessage(inputJSON)
	}
	return request
}

// gateDecisionCase is one row of a decision table.
type gateDecisionCase struct {
	name           string
	profileService shared.ProfileService
	settings       *shared.ToolGateSettings
	resolver       func(string) (string, error)
	request        models.ToolCallRequest
	expectedRule   string
}

// decideForTest builds a gate from the row (defaults: standard profiles, /proj settings, identity resolver) and decides.
func decideForTest(testCase gateDecisionCase) models.ToolCallDecision {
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
func assertDecisionForTest(t *testing.T, decision models.ToolCallDecision, expectedAllow bool, expectedCapture bool, expectedRule string) {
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
