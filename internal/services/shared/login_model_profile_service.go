package shared

import (
	"strings"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/types"
)

// loginModelProfileService wraps a ProfileService so every agent profile uses the model of its job from
// .forge/config.json's models block, else the default job model, else the model `forge login` saved. The saved
// file is read on each call, so a login made during a session counts from the next agent call on. Without saved
// credentials, or with a file saved before login asked for a model, the profiles keep their own models.
type loginModelProfileService struct {
	inner                 types.ProfileService
	credentialsRepository types.CredentialsRepository
	configService         types.ProjectConfigService
}

// NewLoginModelProfileService is the factory for the wrap that puts the job or saved login model in each profile.
func NewLoginModelProfileService(inner types.ProfileService, credentialsRepository types.CredentialsRepository, configService types.ProjectConfigService) types.ProfileService {
	return &loginModelProfileService{inner: inner, credentialsRepository: credentialsRepository, configService: configService}
}

// GetProfile returns the inner profile with the model of its job, else the saved login model, when there is one.
func (service *loginModelProfileService) GetProfile(name string) (*sharedmodels.AgentProfile, error) {
	profile, err := service.inner.GetProfile(name)
	if err != nil {
		return nil, err
	}
	model := service.modelForProfile(name)
	if model == "" {
		return profile, nil
	}
	profileWithModel := *profile
	profileWithModel.Model = model
	return &profileWithModel, nil
}

// ListProfiles returns the inner profiles with each profile's job or saved login model, when there is one.
func (service *loginModelProfileService) ListProfiles() ([]sharedmodels.AgentProfile, error) {
	profiles, err := service.inner.ListProfiles()
	if err != nil {
		return nil, err
	}
	profilesWithModel := make([]sharedmodels.AgentProfile, 0, len(profiles))
	for _, profile := range profiles {
		if model := service.modelForProfile(profile.Name); model != "" {
			profile.Model = model
		}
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

// modelForProfile looks up the job of the profile in the models block first, then falls back to the login model.
func (service *loginModelProfileService) modelForProfile(profileName string) string {
	if service.configService != nil {
		if config, err := service.configService.LoadConfig(); err == nil {
			if model := ModelForJob(config, JobForProfile(profileName)); model != "" {
				return model
			}
		}
	}
	return service.savedLoginModel()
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
