package shared

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"strings"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/types"
)

type loginService struct {
	credentialsRepository types.CredentialsRepository
	keyChecker            types.KeyChecker
	configService         types.ProjectConfigService
	signedFramework       types.SignedFrameworkSource // nil: no contract is read
	logger                *slog.Logger
}

// NewLoginService is the factory for LoginService without a project config. Only then the framework is kept in
// credentials.json, because there is no other file.
func NewLoginService(
	credentialsRepository types.CredentialsRepository,
	keyChecker types.KeyChecker,
	logger *slog.Logger,
) types.LoginService {
	return &loginService{
		credentialsRepository: credentialsRepository,
		keyChecker:            keyChecker,
		logger:                logger,
	}
}

// NewLoginServiceWithConfig is the factory for LoginService when the chosen model and framework are also saved
// in .forge/config.json, so intake reads them first and never asks the framework question again.
func NewLoginServiceWithConfig(
	credentialsRepository types.CredentialsRepository,
	keyChecker types.KeyChecker,
	configService types.ProjectConfigService,
	logger *slog.Logger,
) types.LoginService {
	return &loginService{
		credentialsRepository: credentialsRepository,
		keyChecker:            keyChecker,
		configService:         configService,
		logger:                logger,
	}
}

// NewLoginServiceWithSignedContract is NewLoginServiceWithConfig for a project that may have a signed contract: when
// config.json has no framework, the signed contract's framework is used before any old copy.
func NewLoginServiceWithSignedContract(
	credentialsRepository types.CredentialsRepository,
	keyChecker types.KeyChecker,
	configService types.ProjectConfigService,
	signedFramework types.SignedFrameworkSource,
	logger *slog.Logger,
) types.LoginService {
	return &loginService{
		credentialsRepository: credentialsRepository,
		keyChecker:            keyChecker,
		configService:         configService,
		signedFramework:       signedFramework,
		logger:                logger,
	}
}

// Login is `forge login`: check the key's shape, ask OpenRouter whether it is valid, then save it. The first login
// fixes the project's framework; every later one keeps it, whatever framework the request names.
func (service *loginService) Login(ctx context.Context, request requests.LoginRequest) (sharedmodels.Credentials, error) {
	// 1. Check the key's shape before sending it anywhere.
	if err := request.Validate(); err != nil {
		return sharedmodels.Credentials{}, err
	}

	// 2. Find the framework: the fixed one, or the request's choice on the first login. An unknown name stops here.
	framework, err := service.chooseFramework(request.Framework)
	if err != nil {
		return sharedmodels.Credentials{}, err
	}

	// 3. Ask OpenRouter; a refused key or an unknown answer saves nothing.
	if err := service.guardOpenRouterAcceptsKey(ctx, request.APIKey); err != nil {
		return sharedmodels.Credentials{}, err
	}

	// 4. Save the key and the agent's model in the forge folder, readable by its owner only and ignored by git.
	credentials := sharedmodels.Credentials{
		SchemaVersion:    sharedmodels.CredentialsSchemaVersion,
		OpenRouterAPIKey: request.APIKey,
		Model:            modelOrDefault(request.Model),
	}
	if service.configService == nil {
		credentials.Framework = framework
	}
	if err := service.credentialsRepository.SaveCredentials(credentials); err != nil {
		service.logger.Error("saving the OpenRouter key failed", "error", err)
		return sharedmodels.Credentials{}, sharederrors.NewErrSavingCredentials(err)
	}

	// 5. Save the model and the framework in the project config, which every later stage reads before asking.
	credentials.Framework = framework
	if err := service.saveLoginPreferences(credentials); err != nil {
		return sharedmodels.Credentials{}, err
	}

	service.logger.Info("logged in to OpenRouter", "location", service.credentialsRepository.StorageLocation(), "model", credentials.Model, "framework", credentials.Framework)
	return credentials, nil
}

// chooseFramework returns the framework this login works with: the project's fixed framework, or on the first login
// the requested one (typescript when it is blank). It refuses a name Forge cannot build and lists the known ones.
func (service *loginService) chooseFramework(requestedFramework string) (string, error) {
	fixedFramework, err := service.findFixedFramework()
	if err != nil {
		return "", err
	}
	if fixedFramework != "" {
		return fixedFramework, guardFrameworkIsKnown(fixedFramework)
	}
	framework := strings.ToLower(strings.TrimSpace(requestedFramework))
	if framework == "" {
		return intakemodels.FrameworkTypeScript, nil
	}
	return framework, guardFrameworkIsKnown(framework)
}

// saveLoginPreferences saves the model and the framework in the project config, when the service has one.
func (service *loginService) saveLoginPreferences(credentials sharedmodels.Credentials) error {
	if service.configService == nil {
		return nil
	}
	preferences := map[string]string{
		intakemodels.FrameworkSlot: credentials.Framework,
		modelPreference:            credentials.Model,
	}
	if err := service.configService.SetPreferences(preferences); err != nil {
		service.logger.Error("saving the login preferences in the project config failed", "error", err)
		return err
	}
	return nil
}

// SavedOpenRouterAPIKey loads the key `forge login` saved.
func (service *loginService) SavedOpenRouterAPIKey() (string, error) {
	credentials, err := service.credentialsRepository.FindCredentials()
	if errors.Is(err, fs.ErrNotExist) {
		return "", sharederrors.NewErrNotLoggedIn(service.credentialsRepository.StorageLocation())
	}
	if err != nil {
		service.logger.Error("reading the saved OpenRouter key failed", "error", err)
		return "", sharederrors.NewErrLoadingCredentials(err)
	}
	if err := service.guardSavedKeyIsNotBlank(credentials); err != nil {
		return "", err
	}
	return credentials.OpenRouterAPIKey, nil
}

// SavedAgentModel returns the saved model. Without saved credentials, or with a file saved before the model was
// asked for, it returns the default: the model is not a secret, so a missing one is never an error.
func (service *loginService) SavedAgentModel() string {
	if service.configService != nil {
		config, err := service.configService.LoadConfig()
		if err == nil && strings.TrimSpace(config.Model) != "" {
			return modelOrDefault(config.Model)
		}
	}
	credentials, err := service.credentialsRepository.FindCredentials()
	if err != nil {
		return sharedmodels.DefaultAgentModel
	}
	return modelOrDefault(credentials.Model)
}

// SavedFramework returns the fixed framework, or typescript when the project has none yet. A hand-edited unknown
// name comes back as it is: the stages refuse it, they never build something else in its place.
func (service *loginService) SavedFramework() string {
	framework, isFixed := service.FixedFramework()
	if !isFixed {
		return intakemodels.FrameworkTypeScript
	}
	return framework
}

// FixedFramework returns the framework the first login saved, and false when none is saved yet. A config that
// cannot be read counts as none here; the next Login reports that error.
func (service *loginService) FixedFramework() (string, bool) {
	framework, err := service.findFixedFramework()
	if err != nil {
		service.logger.Warn("the saved framework could not be read", "error", err)
		return "", false
	}
	return framework, framework != ""
}

// findFixedFramework only reads. The project config comes first. With a blank framework there, the signed contract
// is next (what the stages will compare with), and an old copy in credentials.json only when nothing is signed. The
// config is never written here: the next stage check or the next login saves the framework.
func (service *loginService) findFixedFramework() (string, error) {
	if service.configService == nil {
		return service.oldCredentialsFramework(), nil
	}
	config, err := service.configService.LoadConfig()
	if err != nil {
		return "", err
	}
	if config.Framework != "" {
		return config.Framework, nil
	}
	if service.signedFramework != nil {
		if framework, isSigned := service.signedFramework.SignedFramework(); isSigned {
			return framework, nil
		}
	}
	return service.oldCredentialsFramework(), nil
}

// oldCredentialsFramework returns the framework copy of an old credentials.json, or "" when there is none.
func (service *loginService) oldCredentialsFramework() string {
	credentials, err := service.credentialsRepository.FindCredentials()
	if err != nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(credentials.Framework))
}

// modelOrDefault returns the model, or the default when it is blank.
func modelOrDefault(model string) string {
	trimmedModel := strings.TrimSpace(model)
	if trimmedModel == "" {
		return sharedmodels.DefaultAgentModel
	}
	return trimmedModel
}
