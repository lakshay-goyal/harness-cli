package sharedcommands

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// runLogin runs a fresh `forge login` on the store with the given key checker and standard input.
func runLogin(t *testing.T, fileStore storage.SecretFileStore, keyChecker *testutil.FakeKeyChecker, standardInput string) commandTestResult {
	t.Helper()

	loginService := shared.NewLoginService(sharedrepositories.NewCredentialsRepository(fileStore), keyChecker, testutil.DiscardLogger())
	return runCommandForTest(t, NewLoginCommand(loginService), standardInput)
}

func TestLoginCommandSavesAnAcceptedKeyAndPrintsItMasked(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	keyChecker := testutil.AcceptingKeyChecker()

	result := runLogin(t, fileStore, keyChecker, "  "+testutil.TestOpenRouterAPIKey+"  \r\n")

	if result.ExitCode != 0 {
		t.Fatalf("expected exit 0, got %d: %s", result.ExitCode, result.Stderr)
	}
	modelPrompt := fmt.Sprintf(modelPromptFormat, sharedmodels.DefaultAgentModel)
	expectedOutput := loginPrompt + modelPrompt + "\nLogged in to OpenRouter with key sk-or-v1-…cdef. The forge agent uses " + sharedmodels.DefaultAgentModel + ".\n"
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
		fileStore        storage.SecretFileStore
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
