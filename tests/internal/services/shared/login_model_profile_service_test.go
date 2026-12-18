package shared_test

import (
	"testing"

	shared "harness_cli/internal/services/shared"
	"harness_cli/internal/types"

	"harness_cli/internal/assets"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// newLoginModelTestService builds the wrap around the real embedded profiles, with credentials on their own store.
func newLoginModelTestService(t *testing.T, savedCredentials *sharedmodels.Credentials) types.ProfileService {
	t.Helper()

	credentialsStore := storage.NewMemoryFileStore()
	credentialsRepository := sharedrepositories.NewCredentialsRepository(credentialsStore)
	if savedCredentials != nil {
		if err := credentialsRepository.SaveCredentials(*savedCredentials); err != nil {
			t.Fatal(err)
		}
	}
	profileRepository := sharedrepositories.NewProfileRepository(storage.NewMemoryFileStore(), assets.ProfileFiles)
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(storage.NewMemoryFileStore()), testutil.DiscardLogger(), testutil.FixedClock())
	return shared.NewLoginModelProfileService(shared.NewProfileService(profileRepository, testutil.DiscardLogger()), credentialsRepository, configService)
}

func TestLoginModelProfileServiceGivesEveryProfileTheSavedModel(t *testing.T) {
	saved := sharedmodels.Credentials{SchemaVersion: sharedmodels.CredentialsSchemaVersion,
		OpenRouterAPIKey: testutil.TestOpenRouterAPIKey, Model: "deepseek/deepseek-v4.1-flash"}
	service := newLoginModelTestService(t, &saved)

	builder, getErr := service.GetProfile(sharedmodels.ProfileBuilder)
	profiles, listErr := service.ListProfiles()

	if getErr != nil || listErr != nil {
		t.Fatalf("GetProfile: %v, ListProfiles: %v", getErr, listErr)
	}
	if builder.Model != saved.Model {
		t.Errorf("builder model = %q, want %q", builder.Model, saved.Model)
	}
	for _, profile := range profiles {
		if profile.Model != saved.Model {
			t.Errorf("profile %s model = %q, want %q", profile.Name, profile.Model, saved.Model)
		}
	}
}

func TestLoginModelProfileServiceKeepsProfileModelsWithoutASavedModel(t *testing.T) {
	oldFile := sharedmodels.Credentials{SchemaVersion: sharedmodels.CredentialsSchemaVersion, OpenRouterAPIKey: testutil.TestOpenRouterAPIKey}
	testCases := []struct {
		name             string
		savedCredentials *sharedmodels.Credentials
	}{
		{name: "not logged in", savedCredentials: nil},
		{name: "saved before login asked for a model", savedCredentials: &oldFile},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newLoginModelTestService(t, testCase.savedCredentials)

			builder, err := service.GetProfile(sharedmodels.ProfileBuilder)

			if err != nil || builder.Model != "claude-opus-5-5" {
				t.Fatalf("builder model = %v (%v), want the profile's own claude-opus-5-5", builder, err)
			}
		})
	}
}

func TestLoginModelProfileServiceReturnsTheInnerError(t *testing.T) {
	service := newLoginModelTestService(t, nil)

	_, err := service.GetProfile("no-such-profile")

	if err == nil {
		t.Fatal("expected the inner service's error for an unknown profile")
	}
}
