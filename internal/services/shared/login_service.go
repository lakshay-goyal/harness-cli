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
	modelPrices           types.ModelPriceService
	logger                *slog.Logger
}

// NewLoginService is the factory for LoginService.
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

// NewLoginServiceWithModelPrices is the factory for LoginService when a login also downloads the model price list.
func NewLoginServiceWithModelPrices(
	credentialsRepository types.CredentialsRepository,
	keyChecker types.KeyChecker,
	modelPrices types.ModelPriceService,
	logger *slog.Logger,
) types.LoginService {
	return NewLoginServiceWithConfigAndModelPrices(credentialsRepository, keyChecker, nil, modelPrices, logger)
}

// NewLoginServiceWithConfigAndModelPrices is the factory for LoginService with the project config and the price list,
// as the app uses it.
func NewLoginServiceWithConfigAndModelPrices(
	credentialsRepository types.CredentialsRepository,
	keyChecker types.KeyChecker,
	configService types.ProjectConfigService,
	modelPrices types.ModelPriceService,
	logger *slog.Logger,
) types.LoginService {
	return &loginService{
		credentialsRepository: credentialsRepository,
		keyChecker:            keyChecker,
		configService:         configService,
		modelPrices:           modelPrices,
		logger:                logger,
	}
}

// Login is `forge login`: check the key's shape, ask OpenRouter whether it is valid, then save it.
func (service *loginService) Login(ctx context.Context, request requests.LoginRequest) (sharedmodels.Credentials, error) {
	// 1. Check the key's shape before sending it anywhere.
	if err := request.Validate(); err != nil {
		return sharedmodels.Credentials{}, err
	}

	// 2. Ask OpenRouter; a refused key or an unknown answer saves nothing.
	if err := service.guardOpenRouterAcceptsKey(ctx, request.APIKey); err != nil {
		return sharedmodels.Credentials{}, err
	}

	// 3. Save the key and the agent's model in the forge folder, readable by its owner only and ignored by git.
	credentials := sharedmodels.Credentials{
		SchemaVersion:    sharedmodels.CredentialsSchemaVersion,
		OpenRouterAPIKey: request.APIKey,
		Model:            modelOrDefault(request.Model),
		Framework:        frameworkOrDefault(request.Framework),
	}
	if err := service.credentialsRepository.SaveCredentials(credentials); err != nil {
		service.logger.Error("saving the OpenRouter key failed", "error", err)
		return sharedmodels.Credentials{}, sharederrors.NewErrSavingCredentials(err)
	}
	// 4. Save the non-secret choices in the project config too, so every later stage reads them before asking.
	if service.configService != nil {
		preferences := map[string]string{
			intakemodels.FrameworkSlot: credentials.Framework,
			"model":                    credentials.Model,
		}
		if err := service.configService.SetPreferences(preferences); err != nil {
			service.logger.Error("saving the login preferences in the project config failed", "error", err)
			return sharedmodels.Credentials{}, err
		}
	}

	// 5. Download the price list, so the cost of every run can be worked out. A failure never fails the login.
	service.refreshModelPrices(ctx)

	service.logger.Info("logged in to OpenRouter", "location", service.credentialsRepository.StorageLocation(), "model", credentials.Model, "framework", credentials.Framework)
	return credentials, nil
}

// refreshModelPrices downloads the model price list; a failure is a warning, and the old list stays in use.
func (service *loginService) refreshModelPrices(ctx context.Context) {
	if service.modelPrices == nil {
		return
	}
	if err := service.modelPrices.RefreshModelPrices(ctx); err != nil {
		service.logger.Warn("refreshing the model price list failed; the old list stays in use", "error", err)
	}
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

// SavedFramework returns the saved framework. Like the model it is not a secret, so a missing file, a file saved
// before the framework was asked for, or a hand-edited unknown framework all mean typescript, never an error.
func (service *loginService) SavedFramework() string {
	if service.configService != nil {
		config, err := service.configService.LoadConfig()
		if err == nil && strings.TrimSpace(config.Framework) != "" {
			return frameworkOrDefault(config.Framework)
		}
	}
	credentials, err := service.credentialsRepository.FindCredentials()
	if err != nil {
		return intakemodels.FrameworkTypeScript
	}
	return frameworkOrDefault(credentials.Framework)
}

// frameworkOrDefault returns the framework lower-cased, or typescript when it is blank or not one Forge builds.
func frameworkOrDefault(framework string) string {
	normalizedFramework := strings.ToLower(strings.TrimSpace(framework))
	if !IsOneOf(normalizedFramework, intakemodels.FrameworkOptions()) {
		return intakemodels.FrameworkTypeScript
	}
	return normalizedFramework
}

// modelOrDefault returns the model, or the default when it is blank.
func modelOrDefault(model string) string {
	trimmedModel := strings.TrimSpace(model)
	if trimmedModel == "" {
		return sharedmodels.DefaultAgentModel
	}
	return trimmedModel
}
