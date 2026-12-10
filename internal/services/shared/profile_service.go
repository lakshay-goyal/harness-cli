package shared

import (
	"errors"
	"log/slog"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
)

// overrideFolderText names the override folder in messages about the folder as a whole.
const overrideFolderText = ".forge/profiles"

// overrideFilesText names every override file at once; ErrLoadingProfile shows it in place of one profile name
// when the folder itself cannot be listed.
const overrideFilesText = overrideFolderText + "/*.yaml"

// errBlankSystemPrompt is the cause kept in ErrLoadingSystemPrompt when a prompt file holds only whitespace.
var errBlankSystemPrompt = errors.New("the prompt file is blank")

// errUnsafePromptFileName is the cause kept in ErrLoadingSystemPrompt when the prompt file name is not a plain *.md name.
var errUnsafePromptFileName = errors.New("the prompt file name must be a plain file name ending in .md")

// ProfileService gives validated agent profiles, their system prompts and the tool catalog.
type ProfileService interface {
	// GetProfile returns one valid profile: ErrProfileNotFound (3), ErrInvalidProfile (2) or ErrLoadingProfile (1) otherwise.
	GetProfile(name string) (*sharedmodels.AgentProfile, error)
	// ListProfiles returns the seven valid profiles in name order; an override file with an unknown name is ErrInvalidProfile.
	ListProfiles() ([]sharedmodels.AgentProfile, error)
	// GetSystemPrompt returns the non-blank prompt text of a profile, or ErrLoadingSystemPrompt (1).
	GetSystemPrompt(profile sharedmodels.AgentProfile) (string, error)
	// GetToolCatalog returns the valid tool catalog, or ErrLoadingToolCatalog (1).
	GetToolCatalog() (*sharedmodels.ToolCatalog, error)
}

type profileService struct {
	profileRepository sharedrepositories.ProfileRepository
	logger            *slog.Logger
}

// NewProfileService is the factory for ProfileService.
func NewProfileService(profileRepository sharedrepositories.ProfileRepository, logger *slog.Logger) ProfileService {
	return &profileService{profileRepository: profileRepository, logger: logger}
}

// GetProfile loads one profile (the project's override, else the default) and checks every profile rule.
func (service *profileService) GetProfile(name string) (*sharedmodels.AgentProfile, error) {
	// 1. Only the seven known names exist.
	if err := guardKnownProfileName(name); err != nil {
		service.logger.Error("unknown agent profile", "profile", name, "error", err)
		return nil, err
	}

	// 2. Load the tool catalog the profile's tools are checked against.
	catalog, err := service.GetToolCatalog()
	if err != nil {
		return nil, err
	}

	// 3. Load the profile (the project's override, else the embedded default) and check every rule.
	return service.loadValidProfile(name, *catalog)
}

// ListProfiles checks the override folder for unknown names, then loads the seven profiles in name order.
func (service *profileService) ListProfiles() ([]sharedmodels.AgentProfile, error) {
	// 1. Every override file must be named for one of the seven profiles.
	overrideFileNames, err := service.profileRepository.ListOverrideFileNames()
	if err != nil {
		service.logger.Error("listing agent profile overrides failed", "folder", overrideFolderText, "error", err)
		return nil, sharederrors.NewErrLoadingProfile(overrideFilesText, err)
	}
	if err := guardOverrideFileNamesAreKnown(overrideFileNames); err != nil {
		service.logger.Error("agent profile override has an unknown name", "error", err)
		return nil, err
	}

	// 2. Load the tool catalog once; every profile's tools are checked against it.
	catalog, err := service.GetToolCatalog()
	if err != nil {
		return nil, err
	}

	// 3. Load and check each of the seven profiles.
	profiles := []sharedmodels.AgentProfile{}
	for _, name := range sharedmodels.AgentProfileNames() {
		profile, err := service.loadValidProfile(name, *catalog)
		if err != nil {
			return nil, err
		}
		profiles = append(profiles, *profile)
	}
	return profiles, nil
}

// loadValidProfile loads one known profile (the project's override, else the embedded default) and
// reports every rule it breaks against the already loaded catalog.
func (service *profileService) loadValidProfile(name string, catalog sharedmodels.ToolCatalog) (*sharedmodels.AgentProfile, error) {
	profile, err := service.profileRepository.FindProfile(name)
	if err != nil {
		return nil, service.profileLoadingError(name, err)
	}

	problems := collectProfileProblems(*profile, name, catalog)
	if len(problems) > 0 {
		err := sharederrors.NewErrInvalidProfile(name, sharedrepositories.ProfileSourceText(profile.Source, name), problems)
		service.logger.Error("agent profile is invalid", "profile", name, "error", err)
		return nil, err
	}
	return profile, nil
}

// GetSystemPrompt reads a profile's prompt text; a missing or blank prompt is an error.
func (service *profileService) GetSystemPrompt(profile sharedmodels.AgentProfile) (string, error) {
	// 1. The prompt file must be a plain *.md name, so it can never point outside the profiles folder.
	if !isPlainMarkdownFileName(profile.SystemPromptFile) {
		return "", service.systemPromptError(profile, errUnsafePromptFileName)
	}

	// 2. Read it: from .forge/profiles/ first for an override profile, else from the embedded files.
	prompt, err := service.profileRepository.FindSystemPrompt(profile)
	if err != nil {
		return "", service.systemPromptError(profile, err)
	}

	// 3. An empty prompt would start an agent with no instructions at all.
	if strings.TrimSpace(prompt) == "" {
		return "", service.systemPromptError(profile, errBlankSystemPrompt)
	}
	return prompt, nil
}

// GetToolCatalog loads the embedded tool catalog and checks every catalog rule.
func (service *profileService) GetToolCatalog() (*sharedmodels.ToolCatalog, error) {
	// 1. Load the catalog.
	catalog, err := service.profileRepository.FindToolCatalog()
	if err != nil {
		service.logger.Error("loading the tool catalog failed", "error", err)
		return nil, sharederrors.NewErrLoadingToolCatalog(err)
	}

	// 2. Check every rule and report every problem at once.
	problems := collectToolCatalogProblems(*catalog)
	if len(problems) > 0 {
		err := sharederrors.NewErrLoadingToolCatalog(errors.New(strings.Join(problems, "; ")))
		service.logger.Error("the tool catalog is invalid", "error", err)
		return nil, err
	}
	return catalog, nil
}

// profileLoadingError turns a repository failure into a typed error and logs it:
// a file that exists but does not decode is an invalid profile (exit 2), anything else a loading failure (exit 1).
func (service *profileService) profileLoadingError(name string, err error) error {
	var decodeError *sharedrepositories.ProfileDecodeError
	if errors.As(err, &decodeError) {
		invalidError := sharederrors.NewErrInvalidProfile(name, decodeError.Source, []string{decodeError.Cause.Error()})
		service.logger.Error("agent profile could not be decoded", "profile", name, "error", invalidError)
		return invalidError
	}

	service.logger.Error("loading agent profile failed", "profile", name, "error", err)
	return sharederrors.NewErrLoadingProfile(name, err)
}

// systemPromptError logs and returns ErrLoadingSystemPrompt for a profile.
func (service *profileService) systemPromptError(profile sharedmodels.AgentProfile, cause error) error {
	service.logger.Error("loading system prompt failed", "profile", profile.Name, "file", profile.SystemPromptFile, "error", cause)
	return sharederrors.NewErrLoadingSystemPrompt(profile.Name, profile.SystemPromptFile, cause)
}
