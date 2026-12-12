package shared

import (
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
)

// loginModelProfileService wraps a ProfileService so every agent profile uses the model `forge login` saved.
// The saved file is read on each call, so a login made during a session counts from the next agent call on.
// Without saved credentials, or with a file saved before login asked for a model, the profiles keep their own models.
type loginModelProfileService struct {
	inner                 ProfileService
	credentialsRepository sharedrepositories.CredentialsRepository
}

// NewLoginModelProfileService is the factory for the wrap that puts the saved login model in every profile.
func NewLoginModelProfileService(inner ProfileService, credentialsRepository sharedrepositories.CredentialsRepository) ProfileService {
	return &loginModelProfileService{inner: inner, credentialsRepository: credentialsRepository}
}

// GetProfile returns the inner profile with the saved login model, when there is one.
func (service *loginModelProfileService) GetProfile(name string) (*sharedmodels.AgentProfile, error) {
	profile, err := service.inner.GetProfile(name)
	if err != nil {
		return nil, err
	}
	savedModel := service.savedLoginModel()
	if savedModel == "" {
		return profile, nil
	}
	profileWithModel := *profile
	profileWithModel.Model = savedModel
	return &profileWithModel, nil
}

// ListProfiles returns the inner profiles with the saved login model, when there is one.
func (service *loginModelProfileService) ListProfiles() ([]sharedmodels.AgentProfile, error) {
	profiles, err := service.inner.ListProfiles()
	if err != nil {
		return nil, err
	}
	savedModel := service.savedLoginModel()
	if savedModel == "" {
		return profiles, nil
	}
	profilesWithModel := make([]sharedmodels.AgentProfile, 0, len(profiles))
	for _, profile := range profiles {
		profile.Model = savedModel
		profilesWithModel = append(profilesWithModel, profile)
	}
	return profilesWithModel, nil
}

// GetSystemPrompt goes straight to the inner service.
func (service *loginModelProfileService) GetSystemPrompt(profile sharedmodels.AgentProfile) (string, error) {
	return service.inner.GetSystemPrompt(profile)
}

// GetToolCatalog goes straight to the inner service.
func (service *loginModelProfileService) GetToolCatalog() (*sharedmodels.ToolCatalog, error) {
	return service.inner.GetToolCatalog()
}

// savedLoginModel returns the model in the saved credentials, or "" when none is saved. A file that cannot be
// read gives "" too: the agent call that follows needs the key from the same file and reports that failure.
func (service *loginModelProfileService) savedLoginModel() string {
	credentials, err := service.credentialsRepository.FindCredentials()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(credentials.Model)
}
