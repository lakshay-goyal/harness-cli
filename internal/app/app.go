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
	Config         config.Config
	Logger         *slog.Logger
	ProjectService services.ProjectService
}

// NewApp builds the real application that stores files on disk.
func NewApp(appConfig config.Config) *App {
	fileStore := storage.NewLocalFileStore(appConfig.ForgeDirectory)
	appLogger := logger.New(appConfig.LogLevel)
	return NewAppWithDependencies(appConfig, fileStore, appLogger)
}

// NewAppWithDependencies builds the application from the given parts.
// Tests use it to pass an in-memory FileStore and a silent logger.
func NewAppWithDependencies(appConfig config.Config, fileStore storage.FileStore, appLogger *slog.Logger) *App {
	// Repositories
	projectRepository := repositories.NewProjectRepository(fileStore)

	// Services
	projectService := services.NewProjectService(projectRepository, appLogger, time.Now)

	return &App{
		Config:         appConfig,
		Logger:         appLogger,
		ProjectService: projectService,
	}
}
