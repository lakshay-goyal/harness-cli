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
	frameworkFinder       types.FrameworkFinder
	modelPrices           types.ModelPriceService // nil: login downloads no price list
	logger                *slog.Logger
}

// NewLoginService is the factory for LoginService. The chosen model and framework are saved in .forge/config.json, so
// intake reads them first and never asks the framework question again; the finder says which framework a project has,
// and a login downloads the price list.
func NewLoginService(
	credentialsRepository types.CredentialsRepository,
	keyChecker types.KeyChecker,
	configService types.ProjectConfigService,
	frameworkFinder types.FrameworkFinder,
	modelPrices types.ModelPriceService,
	logger *slog.Logger,
) types.LoginService {
	return &loginService{
		credentialsRepository: credentialsRepository,
		keyChecker:            keyChecker,
		configService:         configService,
		frameworkFinder:       frameworkFinder,
		modelPrices:           modelPrices,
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
	if err := service.credentialsRepository.SaveCredentials(credentials); err != nil {
		service.logger.Error("saving the OpenRouter key failed", "error", err)
		return sharedmodels.Credentials{}, sharederrors.NewErrSavingCredentials(err)
	}

	// 5. Save the model and the framework in the project config, which every later stage reads before asking.
	credentials.Framework = framework
	if err := service.saveLoginPreferences(credentials); err != nil {
		return sharedmodels.Credentials{}, err
	}

	// 6. Download the price list, so the cost of every run can be worked out. A failure never fails the login.
	service.refreshModelPrices(ctx)

	service.logger.Info("logged in to OpenRouter", "location", service.credentialsRepository.StorageLocation(), "model", credentials.Model, "framework", credentials.Framework)
	return credentials, nil
}

// chooseFramework returns the framework this login works with: the project's fixed framework, or on the first login
// the requested one (typescript when it is blank). It refuses a name Forge cannot build and lists the known ones.
func (service *loginService) chooseFramework(requestedFramework string) (string, error) {
	finding, err := service.frameworkFinder.FindFramework()
	if err != nil {
		return "", err
	}
	if finding.Framework != "" {
		return finding.Framework, guardFrameworkIsKnown(finding.Framework)
	}
	if finding.ContractExists {
		return "", nil // settled when the contract is signed (D89): login saves only the key and the model
	}
	framework := strings.ToLower(strings.TrimSpace(requestedFramework))
	if framework == "" {
		return intakemodels.FrameworkTypeScript, nil
	}
	return framework, guardFrameworkIsKnown(framework)
}

// saveLoginPreferences saves the model and the framework in the project config. This is one of the three places that
// write the framework (login, signing, the check before a stage).
func (service *loginService) saveLoginPreferences(credentials sharedmodels.Credentials) error {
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
	config, err := service.configService.LoadConfig()
	if err == nil && strings.TrimSpace(config.Model) != "" {
		return modelOrDefault(config.Model)
	}
	credentials, err := service.credentialsRepository.FindCredentials()
	if err != nil {
		return sharedmodels.DefaultAgentModel
	}
	return modelOrDefault(credentials.Model)
}

// ModelNotice returns what OpenRouter's model list says about a model that may not work, or "" when there is nothing to say.
func (service *loginService) ModelNotice(model string) string {
	if service.modelPrices == nil {
		return ""
	}
	return service.modelPrices.ModelNotice(model)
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

// FrameworkSettledAtSigning says that no framework is asked at login because a contract exists (D89).
func (service *loginService) FrameworkSettledAtSigning() bool {
	finding, err := service.frameworkFinder.FindFramework()
	return err == nil && finding.Framework == "" && finding.ContractExists
}

// findFixedFramework asks the finder, which only reads (D75).
func (service *loginService) findFixedFramework() (string, error) {
	finding, err := service.frameworkFinder.FindFramework()
	return finding.Framework, err
}

// modelOrDefault returns the model, or the default when it is blank.
func modelOrDefault(model string) string {
	trimmedModel := strings.TrimSpace(model)
	if trimmedModel == "" {
		return sharedmodels.DefaultAgentModel
	}
	return trimmedModel
}
