package shared_test

import (
	"context"
	"strings"
	"testing"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// newLoginServiceWithConfig is the login service that also saves in .forge/config.json, on one store.
func newLoginServiceWithConfig(fileStore *storage.MemoryFileStore) types.LoginService {
	configService := newTestProjectConfigService(fileStore)
	return shared.NewLoginServiceWithConfig(sharedrepositories.NewCredentialsRepository(fileStore), testutil.AcceptingKeyChecker(), configService, testutil.DiscardLogger())
}

// T2 (S01-027, 028): the first login saves the framework in config.json; no copy goes to credentials.json.
func TestFirstLoginSavesTheFrameworkOnlyInTheConfig(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newLoginServiceWithConfig(fileStore)
	_, fixedBefore := service.FixedFramework()

	credentials, err := service.Login(context.Background(), loginRequestFor("crewai", ""))
	framework, fixedAfter := service.FixedFramework()

	if err != nil || credentials.Framework != "crewai" {
		t.Fatalf("credentials = %+v, err = %v; want crewai", credentials, err)
	}
	if fixedBefore || !fixedAfter || framework != "crewai" {
		t.Errorf("fixed before = %v, after = %v (%q); want false then true (crewai)", fixedBefore, fixedAfter, framework)
	}
	config := readConfigFile(t, fileStore)
	if config.Framework != "crewai" || config.Preferences["framework"] != "" {
		t.Errorf("config = %+v, want only the top-level framework", config)
	}
	credentialsBytes, readErr := fileStore.ReadFile(sharedrepositories.CredentialsFileName)
	if readErr != nil || strings.Contains(string(credentialsBytes), `"framework"`) {
		t.Errorf("credentials.json = %s (%v), want no framework copy", credentialsBytes, readErr)
	}
}

// T2 (S01-027): a later login keeps the framework, with Enter (blank) or with another framework, and still saves
// the key and the model. It is not an error.
func TestLaterLoginKeepsTheFrameworkAndStillSavesKeyAndModel(t *testing.T) {
	for _, requestedFramework := range []string{"", "python"} {
		t.Run("requested "+requestedFramework, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			service := newLoginServiceWithConfig(fileStore)
			if _, err := service.Login(context.Background(), loginRequestFor("crewai", "")); err != nil {
				t.Fatalf("first login: %v", err)
			}

			credentials, err := service.Login(context.Background(), requests.LoginRequest{
				APIKey: "sk-or-v1-second-key-0123456789", Model: "deepseek/deepseek-r1", Framework: requestedFramework})

			if err != nil || credentials.Framework != "crewai" {
				t.Fatalf("credentials = %+v, err = %v; want crewai kept", credentials, err)
			}
			savedKey, _ := service.SavedOpenRouterAPIKey()
			config := readConfigFile(t, fileStore)
			if savedKey != "sk-or-v1-second-key-0123456789" || config.Model != "deepseek/deepseek-r1" || config.Framework != "crewai" {
				t.Errorf("key = %q, config = %+v; want new key and model, crewai kept", savedKey, config)
			}
		})
	}
}

// T4 (S01-127): a project whose only copy is in credentials.json uses it, and reading never writes config.json (F01).
func TestFixedFrameworkFallsBackToTheOldCredentialsCopyWithoutWritingTheConfig(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	oldCredentials := `{"schema_version":1,"openrouter_api_key":"` + testutil.TestOpenRouterAPIKey + `","framework":"langgraph"}`
	if err := fileStore.WriteFile(sharedrepositories.CredentialsFileName, []byte(oldCredentials)); err != nil {
		t.Fatal(err)
	}
	service := newLoginServiceWithConfig(fileStore)

	framework, fixed := service.FixedFramework()

	if !fixed || framework != "langgraph" {
		t.Fatalf("framework = %q fixed = %v; want langgraph from the old copy", framework, fixed)
	}
	if exists, _ := fileStore.FileExists(sharedrepositories.ConfigFileName); exists {
		t.Error("reading the framework wrote config.json")
	}
}

// fakeSignedFramework says the contract is signed for one framework.
type fakeSignedFramework string

func (source fakeSignedFramework) SignedFramework() (string, bool) {
	return string(source), source != ""
}

// F01: with a blank config, the signed contract comes before the old credentials copy, for reading and for login.
func TestSignedContractComesBeforeTheOldCredentialsCopy(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	oldCredentials := `{"schema_version":1,"openrouter_api_key":"` + testutil.TestOpenRouterAPIKey + `","framework":"python"}`
	if err := fileStore.WriteFile(sharedrepositories.CredentialsFileName, []byte(oldCredentials)); err != nil {
		t.Fatal(err)
	}
	service := shared.NewLoginServiceWithSignedContract(sharedrepositories.NewCredentialsRepository(fileStore),
		testutil.AcceptingKeyChecker(), newTestProjectConfigService(fileStore), fakeSignedFramework("typescript"), testutil.DiscardLogger())

	framework, fixed := service.FixedFramework()
	if !fixed || framework != "typescript" {
		t.Fatalf("framework = %q fixed = %v; want the signed typescript", framework, fixed)
	}
	if exists, _ := fileStore.FileExists(sharedrepositories.ConfigFileName); exists {
		t.Error("reading the framework wrote config.json")
	}
	credentials, err := service.Login(context.Background(), loginRequestFor("", ""))
	if err != nil || credentials.Framework != "typescript" {
		t.Fatalf("login framework = %q, err %v; want the signed typescript", credentials.Framework, err)
	}
	if config := readConfigFile(t, fileStore); config.Framework != "typescript" {
		t.Errorf("config framework = %q, want typescript saved by the login", config.Framework)
	}
}

// T7 (S01-022, 126): a hand-edited unknown framework is refused with the six names, never turned into typescript.
func TestLoginRefusesAnUnknownFrameworkEditedIntoTheConfig(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	if err := fileStore.WriteFile("config.json", []byte(`{"schema_version":1,"framework":"cobol"}`)); err != nil {
		t.Fatal(err)
	}
	service := newLoginServiceWithConfig(fileStore)

	_, err := service.Login(context.Background(), loginRequestFor("", ""))

	if err == nil || frameworkErrorCode(err) != "unknown_framework" {
		t.Fatalf("err = %v, want unknown_framework", err)
	}
	for _, name := range intakemodels.FrameworkOptions() {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not list %q", err.Error(), name)
		}
	}
	if config := readConfigFile(t, fileStore); config.Framework != "cobol" {
		t.Errorf("config framework = %q, want the edit left alone", config.Framework)
	}
}

// T7: a login request with an unknown framework is refused for the first login too, and saves nothing.
func TestFirstLoginRefusesAnUnknownFramework(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newLoginServiceWithConfig(fileStore)

	_, err := service.Login(context.Background(), loginRequestFor("cobol", ""))

	if err == nil {
		t.Fatal("want an error for cobol")
	}
	if _, fixed := service.FixedFramework(); fixed {
		t.Error("an unknown framework was saved")
	}
}
