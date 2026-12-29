package shared_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// newTestLoginService builds a login service on the given store and key checker.
func newTestLoginService(fileStore types.SecretFileStore, keyChecker *testutil.FakeKeyChecker) types.LoginService {
	return newLoginServiceOnStore(fileStore, keyChecker)
}

// newLoginServiceOnStore builds the login service on one store: config.json and credentials.json live there. The
// finder is the small test one (the real one, with contracts, is tested in the intake and app tests).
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
	frameworkFinder := testutil.ConfigAndCredentialsFinder{Config: configService, Credentials: credentialsRepository}
	return shared.NewLoginService(credentialsRepository, keyChecker, configService, frameworkFinder, nil, testutil.DiscardLogger())
}

func TestLoginWithAnAcceptedKeySavesItAndReturnsTheCredentials(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	keyChecker := testutil.AcceptingKeyChecker()
	service := newTestLoginService(fileStore, keyChecker)

	credentials, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey})

	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if credentials != testutil.LoggedInCredentials() {
		t.Errorf("expected %+v, got %+v", testutil.LoggedInCredentials(), credentials)
	}
	if len(keyChecker.CheckedKeys) != 1 || keyChecker.CheckedKeys[0] != testutil.TestOpenRouterAPIKey {
		t.Errorf("expected one check of the key, got %v", keyChecker.CheckedKeys)
	}
	savedKey, err := service.SavedOpenRouterAPIKey()
	if err != nil || savedKey != testutil.TestOpenRouterAPIKey {
		t.Errorf("expected the saved key back, got %q (%v)", savedKey, err)
	}
}

func TestLoginWithABadShapeNeverCallsOpenRouter(t *testing.T) {
	keyChecker := testutil.AcceptingKeyChecker()
	service := newTestLoginService(storage.NewMemoryFileStore(), keyChecker)

	_, err := service.Login(context.Background(), requests.LoginRequest{APIKey: "  "})

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if len(keyChecker.CheckedKeys) != 0 {
		t.Errorf("expected no OpenRouter call, got %v", keyChecker.CheckedKeys)
	}
}

func TestLoginThatOpenRouterRefusesSavesNothing(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestLoginService(fileStore, testutil.RejectingKeyChecker())

	_, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey})

	var rejectedError *sharederrors.ErrOpenRouterKeyRejected
	if !errors.As(err, &rejectedError) || rejectedError.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected ErrOpenRouterKeyRejected 401, got %v", err)
	}
	assertNothingSaved(t, fileStore)
}

func TestLoginWhenOpenRouterCannotBeReachedSavesNothing(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	networkError := errors.New("connection refused")
	service := newTestLoginService(fileStore, &testutil.FakeKeyChecker{Err: networkError})

	_, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey})

	var unreachableError *sharederrors.ErrOpenRouterUnreachable
	if !errors.As(err, &unreachableError) || !errors.Is(err, networkError) {
		t.Fatalf("expected ErrOpenRouterUnreachable wrapping the network error, got %v", err)
	}
	assertNothingSaved(t, fileStore)
}

func TestLoginWhenTheKeyCannotBeSavedReturnsErrSavingCredentials(t *testing.T) {
	service := newTestLoginService(testutil.FailingSecretFileStore{}, testutil.AcceptingKeyChecker())

	_, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey})

	var savingError *sharederrors.ErrSavingCredentials
	if !errors.As(err, &savingError) || !errors.Is(err, testutil.ErrDiskFull) {
		t.Errorf("expected ErrSavingCredentials wrapping ErrDiskFull, got %v", err)
	}
}

func TestLoginAgainReplacesTheSavedKey(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestLoginService(fileStore, testutil.AcceptingKeyChecker())
	if _, err := service.Login(context.Background(), requests.LoginRequest{APIKey: "sk-or-v1-old"}); err != nil {
		t.Fatalf("arrange: %v", err)
	}

	_, err := service.Login(context.Background(), requests.LoginRequest{APIKey: "sk-or-v1-new"})

	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	savedKey, err := service.SavedOpenRouterAPIKey()
	if err != nil || savedKey != "sk-or-v1-new" {
		t.Errorf("expected the new key, got %q (%v)", savedKey, err)
	}
}

func TestSavedOpenRouterAPIKeyFailures(t *testing.T) {
	testCases := []struct {
		name          string
		fileContent   string
		expectNotIn   bool
		expectLoading bool
	}{
		{name: "never logged in", fileContent: "", expectNotIn: true},
		{name: "blank key in the file", fileContent: `{"schema_version":1,"openrouter_api_key":"  "}`, expectNotIn: true},
		{name: "corrupt file", fileContent: "not json", expectLoading: true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if testCase.fileContent != "" {
				if err := fileStore.WriteFile(sharedrepositories.CredentialsFileName, []byte(testCase.fileContent)); err != nil {
					t.Fatalf("arrange: %v", err)
				}
			}
			service := newTestLoginService(fileStore, testutil.AcceptingKeyChecker())

			_, err := service.SavedOpenRouterAPIKey()

			var notLoggedInError *sharederrors.ErrNotLoggedIn
			var loadingError *sharederrors.ErrLoadingCredentials
			if testCase.expectNotIn && !errors.As(err, &notLoggedInError) {
				t.Errorf("expected ErrNotLoggedIn, got %v", err)
			}
			if testCase.expectLoading && !errors.As(err, &loadingError) {
				t.Errorf("expected ErrLoadingCredentials, got %v", err)
			}
		})
	}
}

func TestSavedOpenRouterAPIKeyOnAnUnreadableStoreReturnsErrLoadingCredentials(t *testing.T) {
	service := newTestLoginService(testutil.FailingSecretFileStore{}, testutil.AcceptingKeyChecker())

	_, err := service.SavedOpenRouterAPIKey()

	var loadingError *sharederrors.ErrLoadingCredentials
	if !errors.As(err, &loadingError) {
		t.Errorf("expected ErrLoadingCredentials, got %v", err)
	}
}

// assertNothingSaved checks that no credentials file and no .gitignore were written.
func assertNothingSaved(t *testing.T, fileStore *storage.MemoryFileStore) {
	t.Helper()
	for _, fileName := range []string{sharedrepositories.CredentialsFileName, ".gitignore"} {
		if exists, _ := fileStore.FileExists(fileName); exists {
			t.Errorf("expected no %s to be written", fileName)
		}
	}
}

func TestLoginSavesTheChosenModelNextToTheKey(t *testing.T) {
	service := newTestLoginService(storage.NewMemoryFileStore(), testutil.AcceptingKeyChecker())

	credentials, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey, Model: "deepseek/deepseek-r1"})

	if err != nil || credentials.Model != "deepseek/deepseek-r1" || service.SavedAgentModel() != "deepseek/deepseek-r1" {
		t.Fatalf("err = %v, returned model = %q, saved model = %q", err, credentials.Model, service.SavedAgentModel())
	}
}

func TestLoginWithoutAModelSavesTheDefaultModel(t *testing.T) {
	service := newTestLoginService(storage.NewMemoryFileStore(), testutil.AcceptingKeyChecker())

	credentials, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey, Model: ""})

	if err != nil || credentials.Model != sharedmodels.DefaultAgentModel || service.SavedAgentModel() != sharedmodels.DefaultAgentModel {
		t.Fatalf("err = %v, model = %q, want %q", err, credentials.Model, sharedmodels.DefaultAgentModel)
	}
}

func TestLoginWithABadModelNeverCallsOpenRouter(t *testing.T) {
	keyChecker := testutil.AcceptingKeyChecker()
	service := newTestLoginService(storage.NewMemoryFileStore(), keyChecker)

	_, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey, Model: "deep seek; rm"})

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) || len(keyChecker.CheckedKeys) != 0 {
		t.Fatalf("err = %v, checks = %v; want ErrInvalidInput and no OpenRouter call", err, keyChecker.CheckedKeys)
	}
}

func TestSavedAgentModelFallsBackToTheDefault(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	service := newTestLoginService(fileStore, testutil.AcceptingKeyChecker())
	notLoggedIn := service.SavedAgentModel()
	oldFile := sharedmodels.Credentials{SchemaVersion: sharedmodels.CredentialsSchemaVersion, OpenRouterAPIKey: testutil.TestOpenRouterAPIKey}
	if err := sharedrepositories.NewCredentialsRepository(fileStore).SaveCredentials(oldFile); err != nil {
		t.Fatal(err)
	}

	savedBeforeModels := service.SavedAgentModel()

	if notLoggedIn != sharedmodels.DefaultAgentModel || savedBeforeModels != sharedmodels.DefaultAgentModel {
		t.Fatalf("not logged in = %q, old file = %q; want the default", notLoggedIn, savedBeforeModels)
	}
}

func TestLoginSavesTheChosenFrameworkNextToTheKey(t *testing.T) {
	service := newTestLoginService(storage.NewMemoryFileStore(), testutil.AcceptingKeyChecker())

	credentials, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey, Framework: "langgraph"})

	if err != nil || credentials.Framework != "langgraph" || service.SavedFramework() != "langgraph" {
		t.Fatalf("err = %v, returned framework = %q, saved framework = %q", err, credentials.Framework, service.SavedFramework())
	}
}

func TestLoginWithoutAFrameworkSavesTypeScript(t *testing.T) {
	service := newTestLoginService(storage.NewMemoryFileStore(), testutil.AcceptingKeyChecker())

	credentials, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey})

	if err != nil || credentials.Framework != "typescript" || service.SavedFramework() != "typescript" {
		t.Fatalf("err = %v, framework = %q, want typescript", err, credentials.Framework)
	}
}

func TestLoginWithAnUnknownFrameworkNeverCallsOpenRouter(t *testing.T) {
	keyChecker := testutil.AcceptingKeyChecker()
	service := newTestLoginService(storage.NewMemoryFileStore(), keyChecker)

	_, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey, Framework: "cobol"})

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) || len(keyChecker.CheckedKeys) != 0 {
		t.Fatalf("err = %v, checks = %v; want ErrInvalidInput and no OpenRouter call", err, keyChecker.CheckedKeys)
	}
}

func TestSavedFrameworkFallsBackToTypeScript(t *testing.T) {
	testCases := []struct {
		name              string
		credentials       *sharedmodels.Credentials
		expectedFramework string
	}{
		{name: "not logged in", credentials: nil, expectedFramework: "typescript"},
		{name: "file saved before the framework was asked", credentials: &sharedmodels.Credentials{SchemaVersion: 1, OpenRouterAPIKey: testutil.TestOpenRouterAPIKey}, expectedFramework: "typescript"},
		// An unknown name is never replaced by a guess (S01): it is shown as it is, and login and every stage refuse it.
		{name: "hand-edited unknown framework", credentials: &sharedmodels.Credentials{SchemaVersion: 1, OpenRouterAPIKey: testutil.TestOpenRouterAPIKey, Framework: "cobol"}, expectedFramework: "cobol"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fileStore := storage.NewMemoryFileStore()
			if testCase.credentials != nil {
				if err := sharedrepositories.NewCredentialsRepository(fileStore).SaveCredentials(*testCase.credentials); err != nil {
					t.Fatal(err)
				}
			}
			service := newTestLoginService(fileStore, testutil.AcceptingKeyChecker())

			framework := service.SavedFramework()

			if framework != testCase.expectedFramework {
				t.Errorf("expected %q, got %q", testCase.expectedFramework, framework)
			}
		})
	}
}

func TestSavedFrameworkIsLowerCasedFromAHandEditedFile(t *testing.T) {
	fileStore := storage.NewMemoryFileStore()
	saved := sharedmodels.Credentials{SchemaVersion: 1, OpenRouterAPIKey: testutil.TestOpenRouterAPIKey, Framework: " CrewAI "}
	if err := sharedrepositories.NewCredentialsRepository(fileStore).SaveCredentials(saved); err != nil {
		t.Fatal(err)
	}
	service := newTestLoginService(fileStore, testutil.AcceptingKeyChecker())

	framework := service.SavedFramework()

	if framework != "crewai" {
		t.Errorf("expected crewai, got %q", framework)
	}
}

// CF-4: the login service passes on what the model list says about a model, and says nothing without a list.
func TestModelNoticeComesFromTheModelList(t *testing.T) {
	withList := newTestLoginServiceWithPrices(storage.NewMemoryFileStore(), testutil.AcceptingKeyChecker(), &fakeModelPriceService{notice: "unknown: "})
	withoutList := newTestLoginServiceWithPrices(storage.NewMemoryFileStore(), testutil.AcceptingKeyChecker(), nil)

	if notice := withList.ModelNotice("no/such-model"); notice != "unknown: no/such-model" {
		t.Errorf("expected the notice of the model list, got %q", notice)
	}
	if notice := withoutList.ModelNotice("no/such-model"); notice != "" {
		t.Errorf("expected no notice without a model list, got %q", notice)
	}
}
