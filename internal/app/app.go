// Package app wires the whole application together in one place.
//
// This is the "factory" of the project: it builds every repository and
// service exactly once and hands them to the commands. When you add a new
// domain, you add its repository and service here — and nowhere else.
package app

import (
	"log/slog"
	"time"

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
}

// NewApp builds the real application that stores files on disk.
func NewApp(appConfig config.Config) *App {
	forgeFileStore := storage.NewLocalFileStore(appConfig.ForgeDirectory)
	projectFileStore := storage.NewLocalFileStore(appConfig.ProjectDirectory)
	appLogger := logger.New(appConfig.LogLevel)
	return NewAppWithDependencies(appConfig, forgeFileStore, projectFileStore, appLogger)
}

// NewAppWithDependencies builds the application from the given parts.
// forgeFileStore holds Forge's own files (.forge); projectFileStore holds compiled output.
// Tests use it to pass in-memory FileStores and a silent logger.
func NewAppWithDependencies(appConfig config.Config, forgeFileStore storage.FileStore, projectFileStore storage.FileStore, appLogger *slog.Logger) *App {
	// Repositories
	projectRepository := repositories.NewProjectRepository(forgeFileStore)

	// Services
	projectService := services.NewProjectService(projectRepository, appLogger, time.Now)

	return &App{
		Config:           appConfig,
		Logger:           appLogger,
		ProjectFileStore: projectFileStore,
		ProjectService:   projectService,
	}
}
