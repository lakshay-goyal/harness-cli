// Package app wires the whole application together in one place.
//
// This is the "factory" of the project: it builds every repository and
// service exactly once and hands them to the commands. When you add a new
// domain, you add its repository and service here — and nowhere else.
package app

import (
	"log/slog"
	"path/filepath"
	"time"

	"harness_cli/internal/apperrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/config"
	"harness_cli/internal/logger"
	"harness_cli/internal/repositories"
	"harness_cli/internal/services"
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
}

// NewApp builds the real application that stores files on disk.
func NewApp(appConfig config.Config) (*App, error) {
	forgeFileStore := storage.NewLocalFileStore(appConfig.ForgeDirectory)
	projectFileStore := storage.NewLocalFileStore(appConfig.ProjectDirectory)
	appLogger := logger.New(appConfig.LogLevel)
	return NewAppWithDependencies(appConfig, forgeFileStore, projectFileStore, appLogger)
}

// NewAppWithDependencies builds the application from the given parts, in dependency order.
// forgeFileStore holds Forge's own files (.forge); projectFileStore holds compiled output.
// Tests use it to pass in-memory FileStores and a silent logger.
func NewAppWithDependencies(appConfig config.Config, forgeFileStore storage.FileStore, projectFileStore storage.FileStore, appLogger *slog.Logger) (*App, error) {
	application := &App{Config: appConfig, Logger: appLogger, ProjectFileStore: projectFileStore}
	builtRepositories := newRepositorySet(forgeFileStore)
	addProjectServices(application, builtRepositories)
	addContractServices(application, builtRepositories)
	addEventLogService(application, builtRepositories)
	err := addAgentServices(application, builtRepositories)
	if err != nil {
		return nil, err
	}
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
}

// newRepositorySet builds every repository. All wave 1 repositories use the .forge store.
func newRepositorySet(forgeFileStore storage.FileStore) repositorySet {
	return repositorySet{
		projectRepository: repositories.NewProjectRepository(forgeFileStore),
		auditRepository:   repositories.NewAuditRepository(forgeFileStore),
		intentRepository:  repositories.NewIntentRepository(forgeFileStore),
		specRepository:    repositories.NewSpecRepository(forgeFileStore),
		eventRepository:   repositories.NewEventRepository(forgeFileStore),
		sessionRepository: repositories.NewSessionRepository(forgeFileStore),
		profileRepository: repositories.NewProfileRepository(forgeFileStore, assets.ProfileFiles),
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
		builtRepositories.sessionRepository, application.PhaseService, services.NewPassThroughEventRedactor(),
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
