package shared

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/mappers/sharedmappers"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
	"harness_cli/internal/types"
)

const (
	// maxGitSkipReasonLength is how many characters of the git skip reason are printed (D31).
	maxGitSkipReasonLength = 200
	// gitSkipControlCharacterReplacement replaces control characters in the reason (R03.2).
	gitSkipControlCharacterReplacement = "?"
	// unknownGitSkipReason is the reason when the error text is blank (D62).
	unknownGitSkipReason = "unknown error"
)

type projectService struct {
	projectRepository types.ProjectRepository
	forgeIndexService types.ForgeIndexService
	configService     types.ProjectConfigService
	gitRunner         types.GitRunner
	projectDirectory  string
	logger            *slog.Logger
	currentTime       func() time.Time
}

// NewProjectService is the factory for ProjectService. projectDirectory is the absolute project folder that git
// is run in. Every dependency is passed in, so tests can give it in-memory stores, a fake git and a fixed clock.
func NewProjectService(
	projectRepository types.ProjectRepository,
	forgeIndexService types.ForgeIndexService,
	gitRunner types.GitRunner,
	projectDirectory string,
	logger *slog.Logger,
	currentTime func() time.Time,
) types.ProjectService {
	return &projectService{
		projectRepository: projectRepository,
		forgeIndexService: forgeIndexService,
		gitRunner:         gitRunner,
		projectDirectory:  projectDirectory,
		logger:            logger,
		currentTime:       currentTime,
	}
}

// NewProjectServiceWithConfig is NewProjectService plus the project config: `forge init` creates .forge/config.json
// when it is missing, so every later stage finds one configuration file.
func NewProjectServiceWithConfig(
	projectRepository types.ProjectRepository,
	forgeIndexService types.ForgeIndexService,
	configService types.ProjectConfigService,
	gitRunner types.GitRunner,
	projectDirectory string,
	logger *slog.Logger,
	currentTime func() time.Time,
) types.ProjectService {
	return &projectService{
		projectRepository: projectRepository,
		forgeIndexService: forgeIndexService,
		configService:     configService,
		gitRunner:         gitRunner,
		projectDirectory:  projectDirectory,
		logger:            logger,
		currentTime:       currentTime,
	}
}

// InitProject creates a new project: git first, then FORGE.md, then state.json, which marks the project initialized.
func (service *projectService) InitProject(ctx context.Context, request requests.InitProjectRequest) (sharedmodels.ProjectInitOutcome, error) {
	// 1. A folder holds one project: stop before git or FORGE.md.
	if err := service.guardProjectDoesNotExist(); err != nil {
		return sharedmodels.ProjectInitOutcome{}, err
	}

	// 2. Make sure the folder is under git. A git problem is a warning, never an error (D01).
	gitResult := service.makeSureFolderIsGitRepository(ctx)
	// Stop when the user cancelled meanwhile, so nothing else is written (D61).
	if err := service.guardInitNotCancelled(ctx); err != nil {
		return sharedmodels.ProjectInitOutcome{}, err
	}

	// 3. Write FORGE.md, or keep the user's own (D03). The FORGE.md service already logged its error.
	forgeIndexResult, err := service.forgeIndexService.CreateForgeIndex(request.Name, request.Goal)
	if err != nil {
		return sharedmodels.ProjectInitOutcome{}, err
	}

	// 4. Create the central config file when it is missing; login preferences written before init are kept.
	if service.configService != nil {
		if err := service.configService.EnsureConfig(); err != nil {
			return sharedmodels.ProjectInitOutcome{}, err
		}
	}

	// 5. Save state.json last: it marks the project initialized.
	newState := sharedmappers.ToNewProjectState(request, service.currentTime())
	if err := service.projectRepository.SaveProjectState(newState); err != nil {
		service.logger.Error("saving project state failed", "project", request.Name, "error", err)
		return sharedmodels.ProjectInitOutcome{}, sharederrors.NewErrSavingProject(err)
	}

	// 6. Say what happened.
	service.logger.Info("project initialized", "project", newState.Name,
		"git", gitResult.Status, "forge_index", forgeIndexResult.Status)
	return sharedmodels.ProjectInitOutcome{State: newState, Git: gitResult, ForgeIndex: forgeIndexResult}, nil
}

// makeSureFolderIsGitRepository runs `git init` in the project folder unless it is already inside a repository.
// Every git error becomes a skipped result with a warning.
func (service *projectService) makeSureFolderIsGitRepository(ctx context.Context) sharedmodels.GitSetupResult {
	insideRepository, err := service.gitRunner.IsInsideRepository(ctx, service.projectDirectory)
	if err != nil {
		return service.skippedGitResult(err)
	}
	if insideRepository {
		return sharedmodels.GitSetupResult{Status: sharedmodels.GitAlreadyRepository, Directory: service.projectDirectory}
	}
	if err := service.gitRunner.InitRepository(ctx, service.projectDirectory); err != nil {
		return service.skippedGitResult(err)
	}
	return sharedmodels.GitSetupResult{Status: sharedmodels.GitInitialized, Directory: service.projectDirectory}
}

// skippedGitResult logs the git error once at warn level and turns it into a skipped result.
func (service *projectService) skippedGitResult(err error) sharedmodels.GitSetupResult {
	service.logger.Warn("git skipped", "directory", service.projectDirectory, "error", err)
	return sharedmodels.GitSetupResult{
		Status:    sharedmodels.GitSkipped,
		Directory: service.projectDirectory,
		Warning:   gitSkipReason(err),
	}
}

// gitSkipReason makes the error text safe to print on one line (R03.2): first line, trimmed, control characters
// as "?", at most 200 characters (never cut inside a character), trimmed again; blank becomes "unknown error".
func gitSkipReason(err error) string {
	firstLine, _, _ := strings.Cut(err.Error(), "\n")
	firstLine, _, _ = strings.Cut(firstLine, "\r")
	reason := replaceControlCharacters(strings.TrimSpace(firstLine))
	if utf8.RuneCountInString(reason) > maxGitSkipReasonLength {
		reason = string([]rune(reason)[:maxGitSkipReasonLength])
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return unknownGitSkipReason
	}
	return reason
}

// replaceControlCharacters returns text with every control character replaced by "?" (S01's rule).
func replaceControlCharacters(text string) string {
	var builder strings.Builder
	for _, character := range text {
		if unicode.IsControl(character) {
			builder.WriteString(gitSkipControlCharacterReplacement)
			continue
		}
		builder.WriteRune(character)
	}
	return builder.String()
}

// GetProjectStatus loads the project state saved by InitProject.
func (service *projectService) GetProjectStatus() (*sharedmodels.ProjectState, error) {
	if err := service.guardProjectExists(); err != nil {
		return nil, err
	}

	state, err := service.projectRepository.FindProjectState()
	if err != nil {
		service.logger.Error("loading project state failed", "error", err)
		return nil, sharederrors.NewErrLoadingProject(err)
	}

	return state, nil
}
