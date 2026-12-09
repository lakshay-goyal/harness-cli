// Package app wires the whole application together in one place.
//
// This is the "factory" of the project: it builds every repository and
// service exactly once and hands them to the commands. When you add a new
// domain, you add its repository and service here — and nowhere else.
package app

import (
	"context"
	"log/slog"
	"path/filepath"
	"time"

	"harness_cli/internal/adapters"
	"harness_cli/internal/apperrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/config"
	"harness_cli/internal/logger"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories"
	"harness_cli/internal/services"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/storage"
)

// App holds everything a command may need.
type App struct {
	Config config.Config
	Logger *slog.Logger
	// ProjectFileStore is rooted at Config.ProjectDirectory, the folder for compiled output.
	// It is separate from the .forge store that holds Forge's own files.
	ProjectFileStore storage.FileStore
	ProjectService   services.ProjectService
	PhaseService     services.PhaseService
	IntentService    services.IntentService
	SpecService      services.SpecService
	EventLogService  services.EventLogService
	ProfileService   services.ProfileService
	ToolGateService  services.ToolGateService
	SecretScanner    services.SecretScanner       // S13
	SpecLintService  services.SpecLintService     // S12
	RecipeService    services.RecipeService       // S14
	ProcessRunner    adapters.ProcessRunner       // S18
	CoreAdapter      adapters.ClosableCoreAdapter // S17; never nil
	JudgeAdapter     adapters.JudgeAdapter        // S18; never nil
}

// NewApp builds the real application that stores files on disk.
func NewApp(appConfig config.Config) (*App, error) {
	forgeFileStore := storage.NewLocalFileStore(appConfig.ForgeDirectory)
	projectFileStore := storage.NewLocalFileStore(appConfig.ProjectDirectory)
	appLogger := logger.NewRedacting(appConfig.LogLevel, services.NewSecretScanner())
	return NewAppWithDependencies(appConfig, forgeFileStore, projectFileStore, appLogger)
}

// NewAppWithDependencies builds the application from the given parts, in dependency order.
// forgeFileStore holds Forge's own files (.forge); projectFileStore holds compiled output.
// Tests use it to pass in-memory FileStores and a silent logger.
func NewAppWithDependencies(appConfig config.Config, forgeFileStore storage.FileStore, projectFileStore storage.FileStore, appLogger *slog.Logger) (*App, error) {
	application := &App{Config: appConfig, Logger: appLogger, ProjectFileStore: projectFileStore,
		SecretScanner: services.NewSecretScanner()}
	builtRepositories := newRepositorySet(forgeFileStore, projectFileStore)
	addProjectServices(application, builtRepositories)
	addContractServices(application, builtRepositories)
	addEventLogService(application, builtRepositories)
	err := addAgentServices(application, builtRepositories)
	if err != nil {
		return nil, err
	}
	addLintService(application, builtRepositories)
	addRecipeService(application, builtRepositories)
	addAgentAdapters(application)
	return application, nil
}

// repositorySet holds every repository, built once and shared by every service that needs it.
// Later wire specs add one field per new repository.
type repositorySet struct {
	projectRepository repositories.ProjectRepository
	auditRepository   repositories.AuditRepository
	intentRepository  repositories.IntentRepository
	specRepository    repositories.SpecRepository
	eventRepository   repositories.EventRepository
	sessionRepository repositories.SessionRepository
	profileRepository repositories.ProfileRepository
	// Wave 2: research uses the .forge store, recipes are embedded, locks use the project store.
	researchRepository repositories.ResearchRepository
	recipeRepository   repositories.RecipeRepository
	lockRepository     repositories.LockRepository
}

// newRepositorySet builds every repository. Most use the .forge store; the lock repository uses the project store.
func newRepositorySet(forgeFileStore storage.FileStore, projectFileStore storage.FileStore) repositorySet {
	return repositorySet{
		projectRepository: repositories.NewProjectRepository(forgeFileStore),
		auditRepository:   repositories.NewAuditRepository(forgeFileStore),
		intentRepository:  repositories.NewIntentRepository(forgeFileStore),
		specRepository:    repositories.NewSpecRepository(forgeFileStore),
		eventRepository:   repositories.NewEventRepository(forgeFileStore),
		sessionRepository: repositories.NewSessionRepository(forgeFileStore),
		profileRepository: repositories.NewProfileRepository(forgeFileStore, assets.ProfileFiles),

		researchRepository: repositories.NewResearchRepository(forgeFileStore),
		recipeRepository:   repositories.NewRecipeRepository(assets.RecipeFiles, assets.RecipeLibraryDirectory),
		lockRepository:     repositories.NewLockRepository(projectFileStore),
	}
}

// addProjectServices builds the project and phase services on the one shared project repository.
func addProjectServices(application *App, builtRepositories repositorySet) {
	application.ProjectService = services.NewProjectService(builtRepositories.projectRepository, application.Logger, time.Now)
	application.PhaseService = services.NewPhaseService(builtRepositories.projectRepository,
		builtRepositories.auditRepository, application.Logger, time.Now)
}

// addContractServices builds the intent and spec services.
func addContractServices(application *App, builtRepositories repositorySet) {
	application.IntentService = services.NewIntentService(builtRepositories.intentRepository, application.Logger)
	application.SpecService = services.NewSpecService(builtRepositories.specRepository, application.Logger)
}

// addEventLogService builds the event log. It needs PhaseService, so it runs after addProjectServices.
func addEventLogService(application *App, builtRepositories repositorySet) {
	application.EventLogService = services.NewEventLogService(builtRepositories.eventRepository,
		builtRepositories.sessionRepository, application.PhaseService, scannerEventRedactor{scanner: application.SecretScanner},
		application.Logger, time.Now)
}

// addAgentServices builds the profile service and the tool-call gate.
func addAgentServices(application *App, builtRepositories repositorySet) error {
	toolGateSettings, err := newToolGateSettings(application.Config)
	if err != nil {
		return err
	}
	application.ProfileService = services.NewProfileService(builtRepositories.profileRepository, application.Logger)
	application.ToolGateService = services.NewToolGateService(application.ProfileService, toolGateSettings,
		services.ResolveExistingPath, application.Logger)
	return nil
}

// newToolGateSettings makes both folders absolute, because the gate denies every call otherwise.
func newToolGateSettings(appConfig config.Config) (services.ToolGateSettings, error) {
	absoluteProjectDirectory, err := filepath.Abs(appConfig.ProjectDirectory)
	if err != nil {
		return services.ToolGateSettings{}, apperrors.NewErrBuildingApplication(config.ProjectDirectoryEnvName, err)
	}
	absoluteForgeDirectory, err := filepath.Abs(appConfig.ForgeDirectory)
	if err != nil {
		return services.ToolGateSettings{}, apperrors.NewErrBuildingApplication(config.ForgeDirectoryEnvName, err)
	}
	return services.ToolGateSettings{
		ProjectDirectory: absoluteProjectDirectory,
		ForgeDirectory:   absoluteForgeDirectory,
	}, nil
}

// scannerEventRedactor lets the event log redact with the secret scanner (D05).
type scannerEventRedactor struct {
	scanner services.SecretScanner
}

// RedactText replaces every literal secret in text with the redaction marker.
func (redactor scannerEventRedactor) RedactText(text string) string {
	return services.RedactText(text, redactor.scanner)
}

// addLintService builds the L0 lint service on the same spec repository as SpecService.
func addLintService(application *App, builtRepositories repositorySet) {
	application.SpecLintService = services.NewSpecLintService(builtRepositories.specRepository,
		builtRepositories.intentRepository, builtRepositories.researchRepository,
		newLintRules(), time.Now, application.Logger)
}

// newLintRules lists every L0 rule, in report order. Each wire spec appends its wave's rules here.
func newLintRules() []lintrules.Rule {
	return []lintrules.Rule{
		lintrules.NewDAGRule(),
		lintrules.NewBindingsRule(),
	}
}

// addRecipeService builds the recipe library service.
func addRecipeService(application *App, builtRepositories repositorySet) {
	application.RecipeService = services.NewRecipeService(builtRepositories.recipeRepository,
		builtRepositories.lockRepository, application.Logger)
}

// addAgentAdapters builds the process runner, the core and the judge. It needs ToolGateService and
// ProfileService, so it runs after addAgentServices. A bad setting becomes a stand-in adapter (D03).
func addAgentAdapters(application *App) {
	application.ProcessRunner = adapters.NewProcessRunner()
	coreAdapter, err := newCoreAdapter(application)
	if err != nil {
		coreAdapter = unavailableCoreAdapter{reason: err}
	}
	application.CoreAdapter = coreAdapter
	judgeAdapter, err := newJudgeAdapter(application)
	if err != nil {
		judgeAdapter = unavailableJudgeAdapter{reason: err}
	}
	application.JudgeAdapter = judgeAdapter
}

// newCoreAdapter reads the core settings and builds the core named by FORGE_CORE.
func newCoreAdapter(application *App) (adapters.ClosableCoreAdapter, error) {
	coreConfig, err := config.LoadCoreConfig()
	if err != nil {
		return nil, err
	}
	sidecarConfig, err := config.LoadSidecarConfig()
	if err != nil {
		return nil, err
	}
	return adapters.NewCoreAdapterFromConfig(coreConfig, sidecarConfig, application.ToolGateService, application.Logger)
}

// newJudgeAdapter reads the judge settings and builds the judge named by FORGE_JUDGE.
func newJudgeAdapter(application *App) (adapters.JudgeAdapter, error) {
	judgeConfig, err := config.LoadJudgeConfig()
	if err != nil {
		return nil, err
	}
	judgeProfile, err := application.ProfileService.GetProfile(models.ProfileJudge)
	if err != nil {
		return nil, err
	}
	return adapters.NewJudgeAdapterFromConfig(judgeConfig, application.ProcessRunner, application.CoreAdapter, *judgeProfile)
}

// unavailableCoreAdapter stands in for a core whose settings are wrong; every call returns that error.
type unavailableCoreAdapter struct {
	reason error
}

// Run returns the setting error.
func (adapter unavailableCoreAdapter) Run(ctx context.Context, request adapters.AgentRunRequest,
	sink adapters.EventSink) (adapters.AgentRunResult, error) {
	return adapters.AgentRunResult{}, adapter.reason
}

// Fork returns the setting error.
func (adapter unavailableCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", adapter.reason
}

// Close does nothing, because nothing was started.
func (adapter unavailableCoreAdapter) Close(ctx context.Context) error { return nil }

// unavailableJudgeAdapter stands in for a judge whose settings are wrong; every call returns that error.
type unavailableJudgeAdapter struct {
	reason error
}

// Judge returns the setting error.
func (adapter unavailableJudgeAdapter) Judge(ctx context.Context, request adapters.JudgeRequest) (adapters.JudgeResult, error) {
	return adapters.JudgeResult{}, adapter.reason
}
