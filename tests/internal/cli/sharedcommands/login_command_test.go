package sharedcommands_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	sharedcommands "harness_cli/internal/cli/sharedcommands"
	"harness_cli/internal/types"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// runLogin runs a fresh `forge login` on the store with the given key checker and standard input.
func runLogin(t *testing.T, fileStore types.SecretFileStore, keyChecker *testutil.FakeKeyChecker, standardInput string) commandTestResult {
	t.Helper()

	return runCommandForTest(t, sharedcommands.NewLoginCommand(newLoginServiceOnStore(fileStore, keyChecker)), standardInput)
}

// newLoginServiceOnStore builds the login service the way production does, on one store.
func newLoginServiceOnStore(fileStore types.SecretFileStore, keyChecker types.KeyChecker) types.LoginService {
	if failingStore, isFailing := fileStore.(testutil.FailingSecretFileStore); isFailing {
		// Saving the key must fail, while config.json and the contract can still be read.
		return newLoginServiceWithCredentialsStore(storage.NewMemoryFileStore(), failingStore, keyChecker)
	}
	return newLoginServiceWithCredentialsStore(fileStore, fileStore, keyChecker)
}

// newLoginServiceWithCredentialsStore keeps credentials.json on its own store, so a test can make saving the key fail.
func newLoginServiceWithCredentialsStore(configStore types.FileStore, credentialsStore types.SecretFileStore, keyChecker types.KeyChecker) types.LoginService {
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(configStore), testutil.DiscardLogger(), testutil.FixedClock())
	credentialsRepository := sharedrepositories.NewCredentialsRepository(credentialsStore)
	intentService := intake.NewIntentService(intakerepositories.NewIntentRepository(configStore), testutil.DiscardLogger())
	frameworkFinder := intake.NewFrameworkFinder(configService, intentService, credentialsRepository)
	return shared.NewLoginService(credentialsRepository, keyChecker, configService, frameworkFinder, nil, testutil.DiscardLogger())
}

func TestLoginCommandSavesAnAcceptedKeyAndPrintsItMasked(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	keyChecker := testutil.AcceptingKeyChecker()

	result := runLogin(t, fileStore, keyChecker, "  "+testutil.TestOpenRouterAPIKey+"  \r\n")

	if result.ExitCode != 0 {
		t.Fatalf("expected exit 0, got %d: %s", result.ExitCode, result.Stderr)
	}
	modelPrompt := fmt.Sprintf(sharedcommands.ModelPromptFormat, sharedmodels.DefaultAgentModel)
	frameworkPrompt := fmt.Sprintf(sharedcommands.FrameworkPromptFormat, "typescript, python, n8n, crewai, langgraph, agent-sdk", "typescript")
	expectedOutput := sharedcommands.LoginPrompt + modelPrompt + "This is fixed for this project after you press Enter.\n" + frameworkPrompt + "\nLogged in to OpenRouter with key sk-or-v1-…cdef. The forge agent uses " +
		sharedmodels.DefaultAgentModel + ". New workflows are built with typescript.\n"
	if result.Stdout != expectedOutput {
		t.Errorf("expected output %q, got %q", expectedOutput, result.Stdout)
	}
	if strings.Contains(result.Stdout+result.Stderr, testutil.TestOpenRouterAPIKey) {
		t.Error("the whole key was printed")
	}
	if len(keyChecker.CheckedKeys) != 1 || keyChecker.CheckedKeys[0] != testutil.TestOpenRouterAPIKey {
		t.Errorf("expected the trimmed key to be checked, got %v", keyChecker.CheckedKeys)
	}
	if exists, _ := fileStore.FileExists(sharedrepositories.CredentialsFileName); !exists {
		t.Error("expected the key to be saved")
	}
}

func TestLoginCommandSavesTheModelGivenOnTheSecondLine(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()

	result := runLogin(t, fileStore, testutil.AcceptingKeyChecker(), testutil.TestOpenRouterAPIKey+"\n  deepseek/deepseek-r1 \n")

	credentials, err := sharedrepositories.NewCredentialsRepository(fileStore).FindCredentials()
	if result.ExitCode != 0 || err != nil || credentials.Model != "deepseek/deepseek-r1" {
		t.Fatalf("exit = %d (%s), saved = %+v, err = %v", result.ExitCode, result.Stderr, credentials.Model, err)
	}
	if !strings.Contains(result.Stdout, "The forge agent uses deepseek/deepseek-r1.") {
		t.Errorf("stdout = %q, want the model confirmed", result.Stdout)
	}
}

func TestLoginCommandSavesTheFrameworkGivenOnTheThirdLine(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()

	result := runLogin(t, fileStore, testutil.AcceptingKeyChecker(), testutil.TestOpenRouterAPIKey+"\n\n  CrewAI \n")

	// The framework lives in config.json only; credentials.json never gets a copy (D75).
	credentials, err := sharedrepositories.NewCredentialsRepository(fileStore).FindCredentials()
	if result.ExitCode != 0 || err != nil || credentials.Framework != "" || savedConfigOf(t, fileStore).Framework != "crewai" {
		t.Fatalf("exit = %d (%s), credentials framework = %q, err = %v", result.ExitCode, result.Stderr, credentials.Framework, err)
	}
	if credentials.Model != sharedmodels.DefaultAgentModel {
		t.Errorf("saved model = %q, want the default kept by the empty second line", credentials.Model)
	}
	if !strings.Contains(result.Stdout, "New workflows are built with crewai.") {
		t.Errorf("stdout = %q, want the framework confirmed", result.Stdout)
	}
}

func TestLoginCommandWithoutAThirdLineSavesTypeScript(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()

	result := runLogin(t, fileStore, testutil.AcceptingKeyChecker(), testutil.TestOpenRouterAPIKey+"\ndeepseek/deepseek-r1\n")

	credentials, err := sharedrepositories.NewCredentialsRepository(fileStore).FindCredentials()
	if result.ExitCode != 0 || err != nil || credentials.Framework != "" || savedConfigOf(t, fileStore).Framework != "typescript" {
		t.Fatalf("exit = %d (%s), credentials framework = %q, err = %v", result.ExitCode, result.Stderr, credentials.Framework, err)
	}
}

func TestLoginCommandRefusesAnUnknownFrameworkBeforeCallingOpenRouter(t *testing.T) {
	keyChecker := testutil.AcceptingKeyChecker()
	fileStore := storage.NewMemoryFileStore()

	result := runLogin(t, fileStore, keyChecker, testutil.TestOpenRouterAPIKey+"\n\ncobol\n")

	if result.ExitCode != 2 || len(keyChecker.CheckedKeys) != 0 {
		t.Fatalf("exit = %d, checks = %v; want exit 2 and no OpenRouter call", result.ExitCode, keyChecker.CheckedKeys)
	}
	if !strings.Contains(result.Stderr, "typescript, python, n8n, crewai, langgraph, agent-sdk") {
		t.Errorf("stderr = %q, want the frameworks listed", result.Stderr)
	}
	if exists, _ := fileStore.FileExists(sharedrepositories.CredentialsFileName); exists {
		t.Error("expected nothing to be saved")
	}
}

func TestLoginCommandRefusesABadModelBeforeCallingOpenRouter(t *testing.T) {
	keyChecker := testutil.AcceptingKeyChecker()

	result := runLogin(t, storage.NewMemoryFileStore(), keyChecker, testutil.TestOpenRouterAPIKey+"\ndeep seek\n")

	if result.ExitCode != 2 || len(keyChecker.CheckedKeys) != 0 {
		t.Fatalf("exit = %d, checks = %v; want exit 2 and no OpenRouter call", result.ExitCode, keyChecker.CheckedKeys)
	}
}

func TestLoginCommandAcceptsPipedInputWithoutALineEnding(t *testing.T) {
	result := runLogin(t, storage.NewMemoryFileStore(), testutil.AcceptingKeyChecker(), testutil.TestOpenRouterAPIKey)

	if result.ExitCode != 0 {
		t.Errorf("expected exit 0, got %d: %s", result.ExitCode, result.Stderr)
	}
}

func TestLoginCommandFailures(t *testing.T) {
	testCases := []struct {
		name             string
		keyChecker       *testutil.FakeKeyChecker
		fileStore        types.SecretFileStore
		standardInput    string
		expectedExitCode int
		expectedInError  string
	}{
		{name: "no input", keyChecker: testutil.AcceptingKeyChecker(), fileStore: storage.NewMemoryFileStore(), standardInput: "", expectedExitCode: 2, expectedInError: "api key"},
		{name: "space inside the key", keyChecker: testutil.AcceptingKeyChecker(), fileStore: storage.NewMemoryFileStore(), standardInput: "sk-or-v1 abc\n", expectedExitCode: 2, expectedInError: "api key"},
		{name: "OpenRouter rejects the key", keyChecker: testutil.RejectingKeyChecker(), fileStore: storage.NewMemoryFileStore(), standardInput: "sk-or-v1-wrong\n", expectedExitCode: 2, expectedInError: "rejected"},
		{name: "OpenRouter cannot be reached", keyChecker: &testutil.FakeKeyChecker{Err: errors.New("no network")}, fileStore: storage.NewMemoryFileStore(), standardInput: "sk-or-v1-key\n", expectedExitCode: 9, expectedInError: "nothing was saved"},
		{name: "the key cannot be saved", keyChecker: testutil.AcceptingKeyChecker(), fileStore: testutil.FailingSecretFileStore{}, standardInput: "sk-or-v1-key\n", expectedExitCode: 1, expectedInError: "could not save"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			result := runLogin(t, testCase.fileStore, testCase.keyChecker, testCase.standardInput)

			if result.ExitCode != testCase.expectedExitCode {
				t.Errorf("expected exit %d, got %d (stderr %q)", testCase.expectedExitCode, result.ExitCode, result.Stderr)
			}
			if !strings.Contains(result.Stderr, testCase.expectedInError) {
				t.Errorf("expected stderr to contain %q, got %q", testCase.expectedInError, result.Stderr)
			}
		})
	}
}

func TestLoginCommandWithARejectedKeyDoesNotPrintTheKey(t *testing.T) {
	result := runLogin(t, storage.NewMemoryFileStore(), testutil.RejectingKeyChecker(), testutil.TestOpenRouterAPIKey+"\n")

	if strings.Contains(result.Stdout+result.Stderr, testutil.TestOpenRouterAPIKey) {
		t.Errorf("the key was printed: %q %q", result.Stdout, result.Stderr)
	}
}
