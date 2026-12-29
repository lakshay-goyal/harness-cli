package testutil

import (
	"context"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
)

// TestOpenRouterAPIKey is a fake OpenRouter key in the real shape: sk-or-v1- and 64 hex characters. It is built by
// concatenation, so no secret-shaped literal sits in the repo (feature 002 decision D13).
const TestOpenRouterAPIKey = "sk-" + "or-v1-" + testKeyHexHalf + testKeyHexHalf

// testKeyHexHalf is half of the fake key's 64 hex characters.
const testKeyHexHalf = "0123456789abcdef" + "0123456789abcdef"

// FailingSecretFileStore is a SecretFileStore whose writes always fail.
type FailingSecretFileStore struct {
	FailingFileStore
}

// WriteSecretFile always fails.
func (FailingSecretFileStore) WriteSecretFile(string, []byte) error { return ErrDiskFull }

// SecretWriteFailingStore is a memory store where only WriteSecretFile fails, so a test can see what was
// written before the secret.
type SecretWriteFailingStore struct {
	*storage.MemoryFileStore
}

// NewSecretWriteFailingStore makes an empty SecretWriteFailingStore.
func NewSecretWriteFailingStore() SecretWriteFailingStore {
	return SecretWriteFailingStore{MemoryFileStore: storage.NewMemoryFileStore()}
}

// WriteSecretFile always fails.
func (SecretWriteFailingStore) WriteSecretFile(string, []byte) error { return ErrDiskFull }

// LoggedInCredentials are the credentials a logged-in test project has.
func LoggedInCredentials() sharedmodels.Credentials {
	return sharedmodels.Credentials{SchemaVersion: sharedmodels.CredentialsSchemaVersion, OpenRouterAPIKey: TestOpenRouterAPIKey, Model: sharedmodels.DefaultAgentModel,
		Framework: intakemodels.FrameworkTypeScript}
}

// FakeKeyChecker answers every key check with Result and Err, and records the keys it was asked about.
type FakeKeyChecker struct {
	Result      types.KeyCheckResult
	Err         error
	CheckedKeys []string
}

// AcceptingKeyChecker returns a FakeKeyChecker that accepts every key.
func AcceptingKeyChecker() *FakeKeyChecker {
	return &FakeKeyChecker{Result: types.KeyCheckResult{Accepted: true, StatusCode: 200}}
}

// RejectingKeyChecker returns a FakeKeyChecker that refuses every key with HTTP 401.
func RejectingKeyChecker() *FakeKeyChecker {
	return &FakeKeyChecker{Result: types.KeyCheckResult{Accepted: false, StatusCode: 401}}
}

// CheckKey records the key and returns the fixed answer.
func (checker *FakeKeyChecker) CheckKey(ctx context.Context, apiKey string) (types.KeyCheckResult, error) {
	checker.CheckedKeys = append(checker.CheckedKeys, apiKey)
	return checker.Result, checker.Err
}

// FakeLoginService answers SavedOpenRouterAPIKey with APIKey and Err. Login returns Err and LoggedInCredentials.
type FakeLoginService struct {
	APIKey string
	Err    error
	Notice string // what ModelNotice answers for every model
}

// LoggedInLoginService is a FakeLoginService with the test key saved.
func LoggedInLoginService() *FakeLoginService {
	return &FakeLoginService{APIKey: TestOpenRouterAPIKey}
}

// Login returns the fixed answer.
func (service *FakeLoginService) Login(ctx context.Context, request requests.LoginRequest) (sharedmodels.Credentials, error) {
	return LoggedInCredentials(), service.Err
}

// SavedAgentModel returns the default model.
func (service *FakeLoginService) SavedAgentModel() string {
	return sharedmodels.DefaultAgentModel
}

// ModelNotice returns the fixed notice.
func (service *FakeLoginService) ModelNotice(string) string { return service.Notice }

// SavedFramework returns typescript, the default framework.
func (service *FakeLoginService) SavedFramework() string {
	return intakemodels.FrameworkTypeScript
}

// FixedFramework says no framework is fixed yet, like a project before its first login.
func (service *FakeLoginService) FixedFramework() (string, bool) {
	return "", false
}

// SavedOpenRouterAPIKey returns the fake's key or its error.
func (service *FakeLoginService) SavedOpenRouterAPIKey() (string, error) {
	return service.APIKey, service.Err
}

// FrameworkSettledAtSigning is false: this fake has no contract.
func (service *FakeLoginService) FrameworkSettledAtSigning() bool { return false }
