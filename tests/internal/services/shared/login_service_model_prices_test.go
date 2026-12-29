package shared_test

import (
	"context"
	"errors"
	"testing"

	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// fakeModelPriceService counts refreshes and fails them when err is set.
type fakeModelPriceService struct {
	err       error
	refreshes int
	notice    string
}

// ModelNotice returns the fixed notice with the model it was asked about.
func (service *fakeModelPriceService) ModelNotice(model string) string {
	return service.notice + model
}

func (service *fakeModelPriceService) FindModelPrice(string) (types.ModelListPrice, bool) {
	return types.ModelListPrice{}, false
}

func (service *fakeModelPriceService) RefreshModelPrices(context.Context) error {
	service.refreshes++
	return service.err
}

func (service *fakeModelPriceService) RefreshModelPricesIfStale(context.Context) error { return nil }

func newTestLoginServiceWithPrices(fileStore types.SecretFileStore, keyChecker *testutil.FakeKeyChecker, prices types.ModelPriceService) types.LoginService {
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fileStore), testutil.DiscardLogger(), testutil.FixedClock())
	credentialsRepository := sharedrepositories.NewCredentialsRepository(fileStore)
	frameworkFinder := testutil.ConfigAndCredentialsFinder{Config: configService, Credentials: credentialsRepository}
	return shared.NewLoginService(credentialsRepository, keyChecker, configService, frameworkFinder, prices, testutil.DiscardLogger())
}

// T5: login fetches the price list once after the key is accepted.
func TestLoginRefreshesTheModelPricesAfterAnAcceptedKey(t *testing.T) {
	prices := &fakeModelPriceService{}
	service := newTestLoginServiceWithPrices(storage.NewMemoryFileStore(), testutil.AcceptingKeyChecker(), prices)

	_, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey})

	if err != nil || prices.refreshes != 1 {
		t.Errorf("expected success and one refresh, got %v and %d", err, prices.refreshes)
	}
}

// T5: a failed price fetch never fails login, and the key is still saved.
func TestLoginSucceedsWhenThePriceFetchFails(t *testing.T) {
	prices := &fakeModelPriceService{err: errors.New("openrouter is down")}
	service := newTestLoginServiceWithPrices(storage.NewMemoryFileStore(), testutil.AcceptingKeyChecker(), prices)

	_, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey})

	if err != nil {
		t.Fatalf("expected login to succeed, got %v", err)
	}
	savedKey, keyError := service.SavedOpenRouterAPIKey()
	if keyError != nil || savedKey != testutil.TestOpenRouterAPIKey {
		t.Errorf("expected the key saved, got %q (%v)", savedKey, keyError)
	}
	if prices.refreshes != 1 {
		t.Errorf("expected one refresh attempt, got %d", prices.refreshes)
	}
}

// T5: a refused key fetches nothing.
func TestLoginWithARefusedKeyDoesNotFetchPrices(t *testing.T) {
	prices := &fakeModelPriceService{}
	service := newTestLoginServiceWithPrices(storage.NewMemoryFileStore(), testutil.RejectingKeyChecker(), prices)

	_, err := service.Login(context.Background(), requests.LoginRequest{APIKey: testutil.TestOpenRouterAPIKey})

	if err == nil || prices.refreshes != 0 {
		t.Errorf("expected an error and no refresh, got %v and %d", err, prices.refreshes)
	}
}
