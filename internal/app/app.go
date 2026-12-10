// Package app wires the whole application together in one place.
//
// This is the "factory" of the project: it builds every repository and
// service exactly once and hands them to the commands. When you add a new
// domain, you add its repository and service here — and nowhere else.
package app

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"harness_cli/internal/adapters"
	"harness_cli/internal/apperrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/config"
	"harness_cli/internal/logger"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/storage"
	"harness_cli/internal/version"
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
	// Wave 3.
	CostService              services.CostService      // S22
	SlotEngine               services.SlotEngine       // S25
	UsePolicyService         services.UsePolicyService // S24
	AbsoluteProjectDirectory string                    // Config.ProjectDirectory made absolute (D11)
	// Wave 4.
	IntakeService        services.IntakeService        // S29
	ResearchFacetService services.ResearchFacetService // S30, for S69 `forge research`
	QuoteVerifierService services.QuoteVerifierService // S31, for S69
	SpecReviewService    services.SpecReviewService    // S32, for S38 via S45
	DesignScoringService services.DesignScoringService // S33, for S38 via S45
	CompileService       services.CompileService       // S34
	NodeConfig           config.NodeConfig             // S34; shared with later waves
	NodeRunner           adapters.NodeRunner           // S34; the one Node runner of the App
	// Wave 5.
	GapService            services.GapService            // S37
	DesignService         services.DesignService         // S38
	TestGenerationService services.TestGenerationService // S39, for S46
	LLMEvalService        services.LLMEvalService        // S40, for S46, S54
	TrajectoryEvalService services.TrajectoryEvalService // S41, for S54
	L1RunnerService       services.L1RunnerService       // S42, for S46, S54
	EdgeTestService       services.EdgeTestService       // S43, for S54
	SimulationService     services.SimulationService     // S44
	// Wave 6.
	BuildService         services.BuildService         // S46
	TraceabilityService  services.TraceabilityService  // S47, for S54 via S61
	HolisticJudgeService services.HolisticJudgeService // S48, for S54 via S61
	AcceptanceService    services.AcceptanceService    // S49
	ReportRenderService  services.ReportRenderService  // S50, S54 may call RenderHTML
	ApprovalService      services.ApprovalService      // S51
	RunQueryService      services.RunQueryService      // S51
	DeployService        services.DeployService        // S51
	SpecDiffService      services.SpecDiffService      // S52, for S54, S56, S63
	// Wave 7.
	VerifyService          services.VerifyService          // S54, for S62, S63, S64
	MonitorService         services.MonitorService         // S55, for S63
	VersionService         services.VersionService         // S56, for S63
	RecipePromotionService services.RecipePromotionService // S60
	// Wave 8.
	FixLoopService           services.FixLoopService           // S62 (or the stand-in, R03)
	ClaimRecheckService      services.ClaimRecheckService      // S65
	AdoptService             services.AdoptService             // S64
	BenchRunnerService       services.BenchRunnerService       // S67, for S70 via S71
	BenchScorecardService    services.BenchScorecardService    // S66, for S70 via S71
	CandidateServicesFactory services.CandidateServicesFactory // S63 port, built here
	UpdateService            services.UpdateService            // S63
	CurrentTime              func() time.Time                  // clock of every service: time.Now, or S63's for a candidate
	// DeployService (S53) holds the claim-checked wrapper after wave 8 (R12).
	// Wave 9.
	PipelineService services.PipelineService // S69, for S72 via S73
	BenchABService  services.BenchABService  // S70
	ExecService     services.ExecService     // S72
	// Wave 12.
	NorthStarService                services.NorthStarService                // S74
	NoResearchSpecLintService       services.SpecLintService                 // S75, the live lint rules with L0-06 swapped
	AblatedBenchRunnerService       services.AblatedBenchRunnerService       // S75
	AblatedPipelineServices         map[string]services.PipelineService      // S75, one per name in models.Ablations
	BenchContributionService        services.BenchContributionService        // S76
	LiveProbeService                services.LiveProbeService                // S77
	ProbeDeployService              services.ProbeDeployService              // S77, the outermost deploy decorator
	SpecDiagramService              services.SpecDiagramService              // S78
	LabelEvalCaseService            services.LabelEvalCaseService            // S79
	DisclosingDesignService         services.DisclosingDesignService         // S80
	FailureNotificationQueryService services.FailureNotificationQueryService // S81
	FailureNotificationService      services.FailureNotificationService      // S81
	dataHandlingSummaryService      services.DataHandlingSummaryService      // S80, shared by the live and the no-research design decorators (D10)
	noResearchServices              services.NoResearchServices              // S75 steps 4-6, read by addWaveNineServices
}

// Names of the wave 12 parts that can fail to build, used in ErrBuildingApplication.
const (
	liveProbePart       = "live probe"
	postRunMonitorsPart = "post-run monitors"
	ablationsPart       = "ablations"
)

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
	return newApplication(appConfig, forgeFileStore, projectFileStore, appLogger, nil, time.Now)
}

// agentAdapters are the adapters a candidate App shares with the live App, so one sidecar serves the whole command.
type agentAdapters struct {
	ProcessRunner adapters.ProcessRunner
	CoreAdapter   adapters.ClosableCoreAdapter
	JudgeAdapter  adapters.JudgeAdapter
}

// newApplication builds every service in dependency order. shared is nil for the live App and holds the
// live adapters for a candidate App (S63 update workspaces).
func newApplication(appConfig config.Config, forgeFileStore storage.FileStore, projectFileStore storage.FileStore,
	appLogger *slog.Logger, shared *agentAdapters, currentTime func() time.Time) (*App, error) {
	application := &App{Config: appConfig, Logger: appLogger, ProjectFileStore: projectFileStore,
		SecretScanner: services.NewSecretScanner(), CurrentTime: currentTime}
	builtRepositories := newRepositorySet(forgeFileStore, projectFileStore)
	addProjectServices(application, builtRepositories)
	addContractServices(application, builtRepositories)
	addEventLogService(application, builtRepositories)
	err := addAgentServices(application, builtRepositories)
	if err != nil {
		return nil, err
	}
	err = addCostService(application)
	if err != nil {
		return nil, err
	}
	addLintService(application, builtRepositories)
	addRecipeService(application, builtRepositories)
	addAgentAdapters(application, shared)
	err = addSlotEngine(application)
	if err != nil {
		return nil, err
	}
	err = addUsePolicyService(application)
	if err != nil {
		return nil, err
	}
	err = addWaveFourServices(application, builtRepositories)
	if err != nil {
		return nil, err
	}
	err = addWaveFiveServices(application, builtRepositories)
	if err != nil {
		return nil, err
	}
	addDisclosingDesignService(application, builtRepositories)
	addSpecDiagramService(application, builtRepositories)
	err = addWaveSixServices(application, builtRepositories, forgeFileStore)
	if err != nil {
		return nil, err
	}
	err = addWaveSevenServices(application, builtRepositories)
	if err != nil {
		return nil, err
	}
	err = addLiveProbeService(application, builtRepositories, forgeFileStore)
	if err != nil {
		return nil, err
	}
	err = addWaveEightServices(application, builtRepositories, forgeFileStore)
	if err != nil {
		return nil, err
	}
	err = addAblationServices(application, builtRepositories, forgeFileStore)
	if err != nil {
		return nil, err
	}
	err = addWaveNineServices(application, builtRepositories)
	if err != nil {
		return nil, err
	}
	addWaveTenServices(application)
	err = addWaveTwelveServices(application, builtRepositories, forgeFileStore)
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
	// Wave 2: research uses the .forge store, recipes are embedded, locks use the project store.
	researchRepository repositories.ResearchRepository
	recipeRepository   repositories.RecipeRepository
	lockRepository     repositories.LockRepository
	// Wave 4: research progress and the page cache use the .forge store.
	facetProgressRepository repositories.FacetProgressRepository
	pageCacheRepository     repositories.PageCacheRepository
	// Wave 5: design variants, eval sets and simulation output.
	variantRepository    repositories.VariantRepository
	evalRepository       repositories.EvalRepository
	simulationRepository repositories.SimulationRepository
	// Wave 6: traceability, holistic judge, acceptance, reports, deployments, runs and approvals.
	traceabilityRepository  repositories.TraceabilityRepository
	holisticJudgeRepository repositories.HolisticJudgeRepository
	acceptanceRepository    repositories.AcceptanceRepository
	forgeReportRepository   repositories.ReportRepository // reports under .forge
	projectReportRepository repositories.ReportRepository // reports written into the project
	deploymentRepository    repositories.DeploymentRepository
	runRepository           repositories.RunRepository
	approvalRepository      repositories.ApprovalRepository
	// Wave 7: monitors, regression fixtures, versions and recipe promotion.
	alertRepository             repositories.AlertRepository
	regressionFixtureRepository repositories.RegressionFixtureRepository
	versionRepository           repositories.VersionRepository
	proposalRepository          repositories.ProposalRepository
	projectEvidenceRepository   repositories.ProjectEvidenceRepository
	// Wave 8: blocked reports of the fix loop and ForgeBench run folders.
	blockedReportRepository repositories.BlockedReportRepository
	benchRunRepository      repositories.BenchRunRepository
	// Wave 9: A/B comparison results of ForgeBench.
	abResultRepository repositories.ABResultRepository
	// Wave 12: failure notifications, live probe records, data handling records and bench contributions.
	notificationRepository      repositories.NotificationRepository
	liveProbeRepository         repositories.LiveProbeRepository
	dataHandlingRepository      repositories.DataHandlingRepository
	benchContributionRepository repositories.BenchContributionRepository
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

		facetProgressRepository: repositories.NewFacetProgressRepository(forgeFileStore),
		pageCacheRepository:     repositories.NewPageCacheRepository(forgeFileStore),

		variantRepository:    repositories.NewVariantRepository(forgeFileStore),
		evalRepository:       repositories.NewEvalRepository(projectFileStore, forgeFileStore),
		simulationRepository: repositories.NewSimulationRepository(forgeFileStore, projectFileStore),

		traceabilityRepository:  repositories.NewTraceabilityRepository(forgeFileStore),
		holisticJudgeRepository: repositories.NewHolisticJudgeRepository(forgeFileStore),
		acceptanceRepository:    repositories.NewAcceptanceRepository(forgeFileStore),
		forgeReportRepository:   repositories.NewReportRepository(forgeFileStore),
		projectReportRepository: repositories.NewReportRepository(projectFileStore),
		deploymentRepository:    repositories.NewDeploymentRepository(forgeFileStore),
		runRepository:           repositories.NewRunRepository(forgeFileStore),
		approvalRepository:      repositories.NewApprovalRepository(forgeFileStore),

		alertRepository:             repositories.NewAlertRepository(forgeFileStore),
		regressionFixtureRepository: repositories.NewRegressionFixtureRepository(forgeFileStore),
		versionRepository:           repositories.NewVersionRepository(forgeFileStore, projectFileStore),
		proposalRepository:          repositories.NewProposalRepository(forgeFileStore),
		projectEvidenceRepository:   repositories.NewProjectEvidenceRepository(repositories.OpenLocalFileStore),

		blockedReportRepository: repositories.NewBlockedReportRepository(forgeFileStore),
		benchRunRepository:      repositories.NewBenchRunRepository(projectFileStore),
		abResultRepository:      repositories.NewABResultRepository(projectFileStore),

		notificationRepository:      repositories.NewNotificationRepository(forgeFileStore),
		liveProbeRepository:         repositories.NewLiveProbeRepository(forgeFileStore),
		dataHandlingRepository:      repositories.NewDataHandlingRepository(forgeFileStore),
		benchContributionRepository: repositories.NewBenchContributionRepository(forgeFileStore),
	}
}

// addProjectServices builds the project and phase services on the one shared project repository.
func addProjectServices(application *App, builtRepositories repositorySet) {
	application.ProjectService = services.NewProjectService(builtRepositories.projectRepository, application.Logger, application.CurrentTime)
	application.PhaseService = services.NewPhaseService(builtRepositories.projectRepository,
		builtRepositories.auditRepository, application.Logger, application.CurrentTime)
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
		application.Logger, application.CurrentTime)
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

// addLintService builds the L0 lint service with the post-build test index (S84). Before the build it lints like S12.
func addLintService(application *App, builtRepositories repositorySet) {
	application.SpecLintService = newTestIndexedLintService(application, builtRepositories,
		newLintRules(application.CostService, application.SecretScanner))
}

// newTestIndexedLintService is the one place that calls S84's constructor, for the live and the no-research rule lists.
func newTestIndexedLintService(application *App, builtRepositories repositorySet, lintRules []lintrules.Rule) services.SpecLintService {
	trajectorySource := services.NewEventLogTrajectorySource(builtRepositories.eventRepository, application.SpecService)
	return services.NewTestIndexedSpecLintService(builtRepositories.specRepository, builtRepositories.intentRepository,
		builtRepositories.researchRepository, lintRules, application.CurrentTime, application.Logger,
		lintBuildStateReader{phaseService: application.PhaseService}, application.ProjectFileStore,
		builtRepositories.evalRepository, trajectorySource)
}

// lintBuildStateReader gives S84's lint the project state, and treats "no project yet" as "not built yet".
// Before wave 12, `forge lint` worked in a folder with a spec and no project; this keeps that (E10).
// Any other failure to read the state is still an error.
type lintBuildStateReader struct {
	phaseService services.PhaseService
}

// CurrentState returns the project state, or an empty state when there is no project.
func (reader lintBuildStateReader) CurrentState() (*models.ProjectState, error) {
	state, err := reader.phaseService.CurrentState()
	var projectNotFoundError *apperrors.ErrProjectNotFound
	if errors.As(err, &projectNotFoundError) {
		return &models.ProjectState{}, nil
	}
	return state, err
}

// addCostService builds the cost service from the embedded price table (S22).
func addCostService(application *App) error {
	costService, err := services.NewCostService(assets.ModelPricesJSON, application.CurrentTime)
	if err != nil {
		return apperrors.NewErrBuildingApplication(modelPricesPart, err)
	}
	application.CostService = costService
	return nil
}

// newLintRules lists every L0 rule in rule-id order (D01). Each wire spec appends its wave's rules here.
func newLintRules(costService services.CostService, secretScanner services.SecretScanner) []lintrules.Rule {
	return []lintrules.Rule{
		lintrules.NewDAGRule(),                         // L0-01 (S12)
		lintrules.NewBindingsRule(),                    // L0-02 (S12)
		lintrules.NewExternalWriteRule(),               // L0-03 (S23)
		lintrules.NewAutonomyGateRule(),                // L0-04 (S23)
		lintrules.NewLiteralSecretsRule(secretScanner), // L0-05 (S23)
		lintrules.NewRateLimitClaimRule(),              // L0-06 (S23)
		lintrules.NewTraceabilityRule(),                // L0-07 (S23)
		lintrules.NewCostBudgetRule(costService),       // L0-08 (S22)
		lintrules.NewDataEgressRule(),                  // L0-09 (S23)
	}
}

// addRecipeService builds the recipe library service.
func addRecipeService(application *App, builtRepositories repositorySet) {
	application.RecipeService = services.NewRecipeService(builtRepositories.recipeRepository,
		builtRepositories.lockRepository, application.Logger)
}

// addAgentAdapters copies the shared adapters when given (candidate App), else builds the process runner, the
// core and the judge. It needs ToolGateService and ProfileService, so it runs after addAgentServices.
// A bad setting becomes a stand-in adapter (D03).
func addAgentAdapters(application *App, shared *agentAdapters) {
	if shared != nil {
		application.ProcessRunner = shared.ProcessRunner
		application.CoreAdapter = shared.CoreAdapter
		application.JudgeAdapter = shared.JudgeAdapter
		return
	}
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

// addSlotEngine loads the embedded intent slot catalog and builds the slot engine (S25).
func addSlotEngine(application *App) error {
	catalog, err := services.LoadIntentSlotCatalog(assets.IntentSlotsYAML)
	if err != nil {
		return apperrors.NewErrBuildingApplication(intentSlotCatalogPart, err)
	}
	application.SlotEngine = services.NewSlotEngine(catalog)
	return nil
}

// addUsePolicyService builds the use-policy classifier. It needs CoreAdapter and EventLogService,
// so it runs after addAgentAdapters. Its run needs an absolute working directory (S24, S17 R04; D11).
func addUsePolicyService(application *App) error {
	workingDirectory, err := filepath.Abs(application.Config.ProjectDirectory)
	if err != nil {
		return apperrors.NewErrBuildingApplication(config.ProjectDirectoryEnvName, err)
	}
	application.AbsoluteProjectDirectory = workingDirectory
	usePolicySettings := services.UsePolicySettings{
		RulesJSON:         assets.UsePolicyRulesJSON,
		VerdictSchemaJSON: assets.UsePolicyVerdictSchemaJSON,
		HelperModel:       helperModelName(),
		WorkingDirectory:  workingDirectory,
	}
	application.UsePolicyService = services.NewUsePolicyService(application.CoreAdapter,
		application.EventLogService, usePolicySettings, application.Logger, application.CurrentTime)
	return nil
}

// helperModelName returns FORGE_HELPER_MODEL. With bad core settings it returns the default model:
// the core stand-in already fails the first call with that setting's error (D05).
func helperModelName() string {
	coreConfig, err := config.LoadCoreConfig()
	if err != nil {
		return config.DefaultHelperModel
	}
	return coreConfig.HelperModel
}

const (
	modelPricesPart       = "model prices"
	intentSlotCatalogPart = "intent slot catalog"

	typeScriptTemplatesPart = "typescript templates"
	compileTargetsPart      = "compile targets"
	designWeightsPart       = "design weights"
	nodeTestTemplatesPart   = "node test templates"
)

// addWaveFourServices builds the wave 4 services (S29-S34) in dependency order.
func addWaveFourServices(application *App, builtRepositories repositorySet) error {
	projectDirectory := application.AbsoluteProjectDirectory // S28 D11: already absolute
	addIntakeInterviewer(application, builtRepositories, projectDirectory)
	addResearchHelpers(application, builtRepositories, projectDirectory)
	err := addDesignHelpers(application)
	if err != nil {
		return err
	}
	return addCompileService(application)
}

// addIntakeInterviewer builds the intake interviewer (S29) on S28's slot engine and use-policy service.
func addIntakeInterviewer(application *App, builtRepositories repositorySet, projectDirectory string) {
	application.IntakeService = services.NewIntakeService(services.IntakeDependencies{
		PhaseService: application.PhaseService, UsePolicyService: application.UsePolicyService,
		RecipeService: application.RecipeService, SlotEngine: application.SlotEngine,
		IntentService: application.IntentService, IntentRepository: builtRepositories.intentRepository,
		ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService,
	}, services.IntakeSettings{WorkingDirectory: projectDirectory}, application.Logger, application.CurrentTime)
}

// addResearchHelpers builds the facet researcher (S30) and the quote verifier (S31). No command uses them yet.
func addResearchHelpers(application *App, builtRepositories repositorySet, projectDirectory string) {
	application.ResearchFacetService = services.NewResearchFacetService(services.ResearchFacetDependencies{
		PhaseService: application.PhaseService, IntentService: application.IntentService,
		ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, ResearchRepository: builtRepositories.researchRepository,
		FacetProgressRepository: builtRepositories.facetProgressRepository,
	}, services.ResearchFacetSettings{WorkingDirectory: projectDirectory}, application.Logger, application.CurrentTime)
	webFetcher := adapters.NewWebFetcher(adapters.DefaultWebFetcherSettings(version.Version))
	textExtractor := adapters.NewTextExtractor(nil) // D05: Go extractor until S69 wires the Python sidecar
	application.QuoteVerifierService = services.NewQuoteVerifierService(builtRepositories.researchRepository,
		builtRepositories.pageCacheRepository, webFetcher, textExtractor, application.JudgeAdapter,
		services.QuoteVerifierSettings{HelperModel: helperModelName()}, application.Logger, application.CurrentTime)
}

// addDesignHelpers builds the spec reviewer (S32) and the design scorer (S33).
func addDesignHelpers(application *App) error {
	application.SpecReviewService = services.NewSpecReviewService(application.SpecService,
		application.ProfileService, application.JudgeAdapter, application.Logger, application.CurrentTime)
	designScoringService, err := services.NewDesignScoringService(services.DefaultDesignWeights())
	if err != nil {
		return apperrors.NewErrBuildingApplication(designWeightsPart, err)
	}
	application.DesignScoringService = designScoringService
	return nil
}

// addCompileService builds the Node runner, the TypeScript target and the compile service (S34).
func addCompileService(application *App) error {
	nodeConfig, err := config.LoadNodeConfig()
	if err != nil {
		return apperrors.NewErrBuildingApplication(config.NodeCommandEnvName, err)
	}
	application.NodeConfig = nodeConfig
	application.NodeRunner = adapters.NewNodeRunner(nodeConfig.Command, application.ProcessRunner, application.CurrentTime)
	compileTargets, err := newCompileTargets(application)
	if err != nil {
		return err
	}
	compileService, err := services.NewCompileService(application.SpecService, application.IntentService,
		compileTargets, application.ProjectFileStore, openLocalFileStore,
		application.NodeRunner, config.NodeCheckTimeout, application.Logger)
	if err != nil {
		return apperrors.NewErrBuildingApplication(compileTargetsPart, err)
	}
	application.CompileService = compileService
	return nil
}

// newCompileTargets builds every compile target: TypeScript (S34), n8n (S57) and the Agent SDK (S58).
func newCompileTargets(application *App) ([]services.CompileTarget, error) {
	typeScriptTarget, err := services.NewTypeScriptTarget(assets.TypeScriptTemplateFiles,
		assets.TypeScriptRuntimeFiles, application.SpecService.SpecHash)
	if err != nil {
		return nil, apperrors.NewErrBuildingApplication(typeScriptTemplatesPart, err)
	}
	n8nTarget, err := services.NewN8nTarget(assets.N8nNodeTypesJSON, application.SpecService.SpecHash)
	if err != nil {
		return nil, apperrors.NewErrBuildingApplication(n8nNodeTypesPart, err)
	}
	agentSDKTarget, err := services.NewAgentSDKTarget(assets.AgentSDKTemplateFiles, application.SpecService.SpecHash)
	if err != nil {
		return nil, apperrors.NewErrBuildingApplication(agentSDKTemplatesPart, err)
	}
	return []services.CompileTarget{typeScriptTarget, n8nTarget, agentSDKTarget}, nil
}

// openLocalFileStore opens a disk store rooted at directory; compile uses it for --out.
func openLocalFileStore(directory string) storage.FileStore {
	return storage.NewLocalFileStore(directory)
}

// addWaveFiveServices builds the wave 5 services (S37-S44). It needs the wave 4 NodeRunner,
// SpecReviewService and DesignScoringService, so it runs after addWaveFourServices.
func addWaveFiveServices(application *App, builtRepositories repositorySet) error {
	projectDirectory := application.AbsoluteProjectDirectory // S28 D11: already absolute
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	addGapAndDesignServices(application, builtRepositories)
	err = addNodeTestServices(application)
	if err != nil {
		return err
	}
	addEvalServices(application, builtRepositories, projectDirectory, forgeDirectory)
	addSimulationService(application, builtRepositories, projectDirectory, forgeDirectory)
	return nil
}

// absoluteForgeDirectory returns FORGE_DIR made absolute (S40 and S44 need absolute folders).
func absoluteForgeDirectory(appConfig config.Config) (string, error) {
	forgeDirectory, err := filepath.Abs(appConfig.ForgeDirectory)
	if err != nil {
		return "", apperrors.NewErrBuildingApplication(config.ForgeDirectoryEnvName, err)
	}
	return forgeDirectory, nil
}

// builderModelName returns FORGE_BUILDER_MODEL, or the default model when the core settings are bad.
func builderModelName() string {
	coreConfig, err := config.LoadCoreConfig()
	if err != nil {
		return config.DefaultBuilderModel
	}
	return coreConfig.BuilderModel
}

// addGapAndDesignServices builds gap analysis (S37) and design variants (S38).
func addGapAndDesignServices(application *App, builtRepositories repositorySet) {
	application.GapService = services.NewGapService(newGapDependencies(application, builtRepositories),
		services.GapSettings{WorkingDirectory: application.AbsoluteProjectDirectory}, application.Logger, application.CurrentTime)
	application.DesignService = services.NewDesignService(newDesignDependencies(application, builtRepositories,
		application.SpecLintService))
}

// newGapDependencies returns the parts of the gap service. The no-research gap service (S75) reuses them.
func newGapDependencies(application *App, builtRepositories repositorySet) services.GapDependencies {
	return services.GapDependencies{
		PhaseService: application.PhaseService, IntentService: application.IntentService,
		ResearchRepository: builtRepositories.researchRepository, ProfileService: application.ProfileService,
		CoreAdapter: application.CoreAdapter, EventSink: application.EventLogService,
	}
}

// newDesignDependencies returns the parts of the design service with the given lint service. The no-research
// design service (S75) differs only in that lint service.
func newDesignDependencies(application *App, builtRepositories repositorySet,
	specLintService services.SpecLintService) services.DesignServiceDependencies {
	return services.DesignServiceDependencies{
		PhaseService: application.PhaseService, IntentService: application.IntentService,
		ResearchRepository: builtRepositories.researchRepository, SpecService: application.SpecService,
		SpecRepository: builtRepositories.specRepository, VariantRepository: builtRepositories.variantRepository,
		ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, SpecLintService: specLintService,
		LintRules:         newLintRules(application.CostService, application.SecretScanner), // same rules, same order
		SpecReviewService: application.SpecReviewService, CostService: application.CostService,
		DesignScoringService: application.DesignScoringService, WorkingDirectory: application.AbsoluteProjectDirectory,
		Logger: application.Logger, Clock: application.CurrentTime, RandomSource: rand.Reader,
	}
}

// addNodeTestServices builds test generation (S39), the one shared test-file runner, L1 (S42) and L2 (S43).
func addNodeTestServices(application *App) error {
	testGenerationService, err := services.NewTestGenerationService(assets.NodeTestTemplateFiles, application.Logger)
	if err != nil {
		return apperrors.NewErrBuildingApplication(nodeTestTemplatesPart, err)
	}
	application.TestGenerationService = testGenerationService
	nodeTestFileRunner := services.NewNodeTestFileRunner(application.NodeRunner, application.ProjectFileStore,
		services.DefaultNodeTestFileRunnerSettings())
	application.L1RunnerService = services.NewL1RunnerService(application.SpecService, nodeTestFileRunner,
		services.DefaultL1RunnerSettings(), application.Logger)
	application.EdgeTestService = services.NewEdgeTestService(application.SpecService, nodeTestFileRunner,
		application.ProjectFileStore, services.DefaultEdgeTestSettings(), application.Logger)
	return nil
}

// addEvalServices builds LLM node evals (S40) and agent trajectory evals (S41).
func addEvalServices(application *App, builtRepositories repositorySet, projectDirectory string, forgeDirectory string) {
	evalSetGenerator := services.NewEvalSetGenerator(application.CoreAdapter, application.Logger)
	application.LLMEvalService = services.NewLLMEvalService(application.SpecService,
		builtRepositories.intentRepository, builtRepositories.researchRepository, builtRepositories.evalRepository,
		evalSetGenerator, application.NodeRunner, application.JudgeAdapter,
		services.LLMEvalSettings{ProjectDirectory: projectDirectory, ForgeDirectory: forgeDirectory,
			GoldenCaseModel: builderModelName()}, application.Logger, application.CurrentTime)
	application.TrajectoryEvalService = services.NewTrajectoryEvalService(application.SpecService,
		builtRepositories.intentRepository, services.NewEventLogTrajectorySource(builtRepositories.eventRepository, application.SpecService),
		application.JudgeAdapter, application.Logger)
}

// addSimulationService builds the L3 simulation service (S44).
func addSimulationService(application *App, builtRepositories repositorySet, projectDirectory string, forgeDirectory string) {
	application.SimulationService = services.NewSimulationService(services.SimulationDependencies{
		PhaseService: application.PhaseService, SpecService: application.SpecService,
		IntentService: application.IntentService, SimulationRepository: builtRepositories.simulationRepository,
		NodeRunner: application.NodeRunner,
	}, services.SimulationSettings{ProjectDirectory: projectDirectory, StateDirectory: forgeDirectory,
		RandomSource: rand.Reader, NodeCommand: application.NodeConfig.Command}, application.Logger, application.CurrentTime)
}

// addWaveSixServices builds the wave 6 services (S46-S52). Build needs S45's test services.
func addWaveSixServices(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) error {
	projectDirectory := application.AbsoluteProjectDirectory // S28 D11: already absolute
	addBuildService(application, builtRepositories, projectDirectory)
	addVerificationHelpers(application, builtRepositories)
	addAcceptanceAndReport(application, builtRepositories, forgeFileStore)
	return addDeployServices(application, builtRepositories, forgeFileStore, projectDirectory)
}

// addBuildService builds the node-by-node build orchestrator (S46).
func addBuildService(application *App, builtRepositories repositorySet, projectDirectory string) {
	application.BuildService = services.NewBuildService(services.BuildDependencies{
		PhaseService: application.PhaseService, SpecService: application.SpecService,
		IntentService: application.IntentService, ProfileService: application.ProfileService,
		CompileService: application.CompileService, TestGenerationService: application.TestGenerationService,
		L1RunnerService: application.L1RunnerService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, ProjectFileStore: application.ProjectFileStore,
		DeploymentRepository: builtRepositories.deploymentRepository,
	}, services.BuildSettings{ProjectDirectory: projectDirectory, RandomSource: rand.Reader},
		application.Logger, application.CurrentTime)
}

// addVerificationHelpers builds traceability (S47), the holistic judge (S48) and spec diff (S52).
func addVerificationHelpers(application *App, builtRepositories repositorySet) {
	application.TraceabilityService = services.NewTraceabilityService(application.IntentService,
		application.SpecService, builtRepositories.researchRepository, builtRepositories.traceabilityRepository,
		application.Logger)
	humanLabelSource := services.NewAcceptanceHumanLabelSource(builtRepositories.acceptanceRepository)
	application.HolisticJudgeService = services.NewHolisticJudgeService(application.IntentService,
		builtRepositories.researchRepository, builtRepositories.simulationRepository,
		builtRepositories.holisticJudgeRepository, humanLabelSource,
		application.JudgeAdapter, application.Logger, application.CurrentTime)
	application.SpecDiffService = services.NewSpecDiffService()
}

// addAcceptanceAndReport builds acceptance sampling (S49) and the HTML report (S50).
func addAcceptanceAndReport(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) {
	application.AcceptanceService = services.NewAcceptanceService(application.PhaseService,
		builtRepositories.forgeReportRepository, builtRepositories.simulationRepository,
		builtRepositories.acceptanceRepository,
		application.SecretScanner, application.Logger, application.CurrentTime)
	application.ReportRenderService = services.NewReportRenderServiceWithDiagram(builtRepositories.forgeReportRepository,
		builtRepositories.projectReportRepository, forgeFileStore, application.ProjectFileStore,
		application.SecretScanner, application.Logger, application.SpecService, application.SpecDiagramService)
}

// addDeployServices builds approvals, run queries and the deploy service (S51).
func addDeployServices(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore,
	projectDirectory string) error {
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	application.ApprovalService = services.NewApprovalService(builtRepositories.approvalRepository,
		application.SecretScanner, application.Logger, application.CurrentTime)
	application.RunQueryService = services.NewRunQueryService(builtRepositories.runRepository,
		application.SecretScanner, application.Logger)
	deployConfig, err := config.LoadDeployConfig()
	if err != nil {
		application.DeployService = unavailableDeployService{reason: err} // fail on first use, not at start-up
		return nil
	}
	application.DeployService = services.NewDeployService(services.DeployDependencies{
		PhaseService: application.PhaseService, IntentService: application.IntentService,
		SpecService: application.SpecService, ApprovalService: application.ApprovalService,
		DeploymentRepository: builtRepositories.deploymentRepository, RunRepository: builtRepositories.runRepository,
		Deployer:   newDeployer(deployConfig, application.ProcessRunner, forgeFileStore, forgeDirectory),
		NodeRunner: application.NodeRunner, ProcessRunner: application.ProcessRunner,
		RunLock:          adapters.NewFileRunLock(filepath.Join(forgeDirectory, "deploy", "run.lock")),
		ProjectFileStore: application.ProjectFileStore, SecretScanner: application.SecretScanner,
		Logger: application.Logger, CurrentTime: application.CurrentTime, RandomSource: rand.Reader,
	}, newDeploySettings(deployConfig, application.NodeConfig, forgeDirectory, projectDirectory))
	return nil
}

// newDeployer picks the scheduler adapter that FORGE_DEPLOYER resolved to (S51 R37).
func newDeployer(deployConfig config.DeployConfig, processRunner adapters.ProcessRunner,
	forgeFileStore storage.FileStore, forgeDirectory string) adapters.Deployer {
	if deployConfig.Deployer == config.DeployerFake {
		return adapters.NewFakeDeployer(forgeFileStore)
	}
	if deployConfig.Deployer == config.DeployerLaunchd {
		return adapters.NewLaunchdDeployer(deployConfig.LaunchctlCommand, processRunner,
			deployConfig.LaunchAgentsDirectory, deployConfig.UserID)
	}
	return adapters.NewCrontabDeployer(deployConfig.CrontabCommand, processRunner,
		filepath.Join(forgeDirectory, "deploy", "crontab.backup"))
}

// newDeploySettings copies the resolved settings into S51's DeploySettings.
func newDeploySettings(deployConfig config.DeployConfig, nodeConfig config.NodeConfig,
	forgeDirectory string, projectDirectory string) services.DeploySettings {
	return services.DeploySettings{ForgeDirectory: forgeDirectory, ProjectDirectory: projectDirectory,
		ForgeExecutable: deployConfig.ForgeExecutable, NodeCommand: nodeConfig.Command,
		RunTimeout: deployConfig.RunTimeout, MachineZone: time.Local, BaseEnvironment: os.Environ()}
}

// unavailableDeployService stands in for a deploy service whose settings are wrong; every call returns that error.
type unavailableDeployService struct {
	reason error
}

// Deploy returns the settings error.
func (service unavailableDeployService) Deploy(ctx context.Context, target string) (*models.Deployment, error) {
	return nil, service.reason
}

// Undeploy returns the settings error.
func (service unavailableDeployService) Undeploy(ctx context.Context) (*models.Deployment, error) {
	return nil, service.reason
}

// StartRun returns the settings error.
func (service unavailableDeployService) StartRun(ctx context.Context, scheduled bool) (models.RunOutcome, error) {
	return models.RunOutcome{}, service.reason
}

// DecideRun returns the settings error.
func (service unavailableDeployService) DecideRun(ctx context.Context,
	decision models.ApprovalDecision) (models.RunOutcome, error) {
	return models.RunOutcome{}, service.reason
}

// Names of the wave 7 build steps, used in ErrBuildingApplication.
const (
	verifyLadderPart         = "verify ladder"
	monitorsPart             = "monitors"
	n8nNodeTypesPart         = "n8n node types"
	agentSDKTemplatesPart    = "agent sdk templates"
	agentEvalRunnerPart      = "agent eval runner"
	defaultMonitorRunTimeout = 30 * time.Minute // S51 FORGE_DEPLOY_RUN_TIMEOUT default
)

// addWaveSevenServices builds the wave 7 services (S54-S60). Verify needs every wave 5 and 6 service.
func addWaveSevenServices(application *App, builtRepositories repositorySet) error {
	projectDirectory := application.AbsoluteProjectDirectory // S28 D11, set in addUsePolicyService
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	err = addVerifyService(application, builtRepositories, projectDirectory, forgeDirectory)
	if err != nil {
		return err
	}
	err = addMonitorService(application, builtRepositories)
	if err != nil {
		return err
	}
	application.VersionService = services.NewVersionService(builtRepositories.versionRepository,
		application.SpecService, builtRepositories.forgeReportRepository, application.SpecDiffService,
		application.Logger, application.CurrentTime)
	application.RecipePromotionService = services.NewRecipePromotionService(services.RecipePromotionDependencies{
		RecipeService: application.RecipeService, ProposalRepository: builtRepositories.proposalRepository,
		ProjectEvidenceRepository: builtRepositories.projectEvidenceRepository,
		CurrentTime:               application.CurrentTime, Logger: application.Logger,
	}, services.RecipePromotionSettings{CurrentProjectDirectory: projectDirectory, CurrentForgeDirectory: forgeDirectory})
	return nil
}

// addVerifyService builds the L0-L4 verify ladder (S54) with S58's agent eval runner.
func addVerifyService(application *App, builtRepositories repositorySet, projectDirectory string,
	forgeDirectory string) error {
	agentEvalRunner, err := newAgentEvalRunner(application, builtRepositories, projectDirectory, forgeDirectory)
	if err != nil {
		return err
	}
	verifyService, err := services.NewVerifyService(newVerifyDependencies(application, builtRepositories, agentEvalRunner))
	if err != nil {
		return apperrors.NewErrBuildingApplication(verifyLadderPart, err)
	}
	application.VerifyService = verifyService
	return nil
}

// newVerifyDependencies returns the parts of the verify ladder. The no-research verify service (S75) swaps
// the lint and traceability services in the copy it gets.
func newVerifyDependencies(application *App, builtRepositories repositorySet,
	agentEvalRunner services.AgentEvalRunner) services.VerifyDependencies {
	return services.VerifyDependencies{
		PhaseService: application.PhaseService, SpecService: application.SpecService,
		IntentRepository: builtRepositories.intentRepository, LintService: application.SpecLintService,
		CostService: application.CostService, NodeTestService: application.L1RunnerService,
		LLMEvalService: application.LLMEvalService, TrajectoryEvalService: application.TrajectoryEvalService,
		EvalRepository: builtRepositories.evalRepository, EventRepository: builtRepositories.eventRepository,
		EdgeTestService: application.EdgeTestService, SimulationService: application.SimulationService,
		HolisticJudgeService: application.HolisticJudgeService, TraceabilityService: application.TraceabilityService,
		ReportRepository: builtRepositories.forgeReportRepository,
		HTMLWriter:       reportPageWriter{renderService: application.ReportRenderService},
		AgentEvalRunner:  agentEvalRunner, // nil when the sidecar settings are bad
		Clock:            application.CurrentTime, Logger: application.Logger,
	}
}

// newAgentEvalRunner builds S58's runner for S54's AgentEvalRunner port, or nil when the sidecar settings are bad.
func newAgentEvalRunner(application *App, builtRepositories repositorySet, projectDirectory string,
	forgeDirectory string) (services.AgentEvalRunner, error) {
	sidecarConfig, err := config.LoadSidecarConfig()
	if err != nil {
		return nil, nil // recorded runs only: agent nodes stay unknown (fail closed)
	}
	agentEvalRunner, err := services.NewAgentSDKEvalRunner(services.AgentSDKEvalRunnerDependencies{
		TemplateFiles: assets.AgentSDKTemplateFiles, HashSpec: application.SpecService.SpecHash,
		NodeRunner: application.NodeRunner, EventRepository: builtRepositories.eventRepository,
		ProjectFileStore:    application.ProjectFileStore,
		SandboxDirectory:    filepath.Join(forgeDirectory, "sandbox", "agent-eval"),
		FixturesDirectory:   filepath.Join(projectDirectory, "tests", "fixtures"),
		SDKModulesDirectory: filepath.Join(sidecarConfig.Home, "typescript", "node_modules"),
	})
	if err != nil {
		return nil, apperrors.NewErrBuildingApplication(agentEvalRunnerPart, err)
	}
	return agentEvalRunner, nil
}

var _ services.AgentEvalRunner = (*services.AgentSDKEvalRunner)(nil) // compile check

// addMonitorService builds the five post-deploy monitors (S55).
func addMonitorService(application *App, builtRepositories repositorySet) error {
	monitorService, err := services.NewMonitorService(services.MonitorDependencies{
		DeploymentRepository: builtRepositories.deploymentRepository, RunRepository: builtRepositories.runRepository,
		IntentRepository: builtRepositories.intentRepository, ReportRepository: builtRepositories.forgeReportRepository,
		AlertRepository:             builtRepositories.alertRepository,
		RegressionFixtureRepository: builtRepositories.regressionFixtureRepository,
		JudgeAdapter:                application.JudgeAdapter, SecretScanner: application.SecretScanner,
		Clock: application.CurrentTime, Logger: application.Logger,
	}, services.MonitorSettings{RunTimeout: monitorRunTimeout(), JudgeModel: ""}, services.DefaultMonitorThresholds())
	if err != nil {
		return apperrors.NewErrBuildingApplication(monitorsPart, err)
	}
	application.MonitorService = monitorService
	return nil
}

// monitorRunTimeout returns FORGE_DEPLOY_RUN_TIMEOUT, or the default when the deploy settings are bad.
func monitorRunTimeout() time.Duration {
	deployConfig, err := config.LoadDeployConfig()
	if err != nil {
		return defaultMonitorRunTimeout
	}
	return deployConfig.RunTimeout
}

// reportPageWriter lets the verify ladder write the HTML page through S50.
type reportPageWriter struct {
	renderService services.ReportRenderService
}

// WriteHTMLReport renders the latest saved report, which the ladder has just saved, and returns the page path.
func (writer reportPageWriter) WriteHTMLReport(report *models.VerifyReport) (string, error) {
	renderedPage, err := writer.renderService.RenderReportFile(services.ReportRenderOptions{})
	if err != nil {
		return "", err
	}
	return renderedPage.OutputPath, nil
}

// Names of the wave 8 parts that can fail to build, used in ErrBuildingApplication.
const (
	fixLoopPart    = "fix loop"
	adoptPart      = "adopt"
	updateFlowPart = "update flow"
)

// addWaveEightServices builds the wave 8 services (S62-S67). Update needs S61's verify, monitor and version
// services; the deploy wrapper comes last so update keeps the unwrapped deploy service (Q02).
func addWaveEightServices(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) error {
	projectDirectory := application.AbsoluteProjectDirectory // S28 D11, set in addUsePolicyService
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	err = addFixLoopService(application, builtRepositories, projectDirectory)
	if err != nil {
		return err
	}
	addClaimRecheckService(application, builtRepositories, projectDirectory)
	err = addAdoptService(application, builtRepositories, forgeFileStore)
	if err != nil {
		return err
	}
	addBenchServices(application, builtRepositories, projectDirectory, forgeDirectory)
	err = addUpdateService(application, builtRepositories, forgeFileStore, forgeDirectory)
	if err != nil {
		return err
	}
	wrapDeployServiceWithClaimCheck(application, builtRepositories)
	return nil
}

// wrapDeployServiceWithClaimCheck makes `forge deploy` re-check claims first (R12), and records and promotes the
// first workflow version (branch review B01). The update service keeps the unwrapped deploy service, since it
// records and promotes its own versions. The stand-in used for a bad FORGE_DEPLOYER is left alone, so that
// setting error (exit 2) is reported before any claim check.
func wrapDeployServiceWithClaimCheck(application *App, builtRepositories repositorySet) {
	_, isStandIn := application.DeployService.(unavailableDeployService)
	if isStandIn {
		return
	}
	versionedDeployService := services.NewVersionedDeployService(application.DeployService, application.VersionService,
		builtRepositories.forgeReportRepository, application.Logger)
	ablationGuardedDeployService := services.NewAblationGuardedDeployService(versionedDeployService, application.PhaseService)
	application.DeployService = services.NewClaimCheckedDeployService(ablationGuardedDeployService,
		application.ClaimRecheckService)
}

// addFixLoopService builds the S62 fix loop, or a stand-in that reports a bad fix budget on first use (D08).
func addFixLoopService(application *App, builtRepositories repositorySet, projectDirectory string) error {
	fixLoopService, err := newFixLoopService(application, builtRepositories, projectDirectory, application.VerifyService)
	if err != nil {
		return err
	}
	application.FixLoopService = fixLoopService
	return nil
}

// newFixLoopService builds a fix loop over the given verify service, or the stand-in for a bad fix budget.
// The no-research fix loop (S75) uses it too, so both fail the same way (D12).
func newFixLoopService(application *App, builtRepositories repositorySet, projectDirectory string,
	verifyService services.VerifyService) (services.FixLoopService, error) {
	fixConfig, err := config.LoadFixConfig()
	if err != nil {
		return unavailableFixLoopService{reason: err}, nil
	}
	fixLoopService, err := services.NewFixLoopService(newFixLoopDependencies(application, builtRepositories, verifyService),
		services.FixLoopSettings{
			Budget:           services.FixBudget{MaxTries: fixConfig.MaxTries, TokenBudget: fixConfig.TokenBudget},
			ProjectDirectory: projectDirectory,
		})
	if err != nil {
		return nil, apperrors.NewErrBuildingApplication(fixLoopPart, err)
	}
	return fixLoopService, nil
}

// newFixLoopDependencies returns the parts of the fix loop around the given verify service.
func newFixLoopDependencies(application *App, builtRepositories repositorySet,
	verifyService services.VerifyService) services.FixLoopDependencies {
	return services.FixLoopDependencies{
		VerifyService: verifyService, PhaseService: application.PhaseService,
		SpecService: application.SpecService, IntentService: application.IntentService,
		ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, ProjectFileStore: application.ProjectFileStore,
		BlockedReportRepository: builtRepositories.blockedReportRepository,
		DeploymentRepository:    builtRepositories.deploymentRepository,
		Clock:                   application.CurrentTime, RandomSource: rand.Reader, Logger: application.Logger,
	}
}

// unavailableFixLoopService stands in when the fix budget settings are bad (R03).
type unavailableFixLoopService struct{ reason error }

// VerifyUntilGreen returns the stored configuration error.
func (service unavailableFixLoopService) VerifyUntilGreen(ctx context.Context,
	request requests.VerifyRequest) (*models.VerifyReport, *models.BlockedReport, error) {
	return nil, nil, service.reason
}

// RunFixLoop returns the stored configuration error.
func (service unavailableFixLoopService) RunFixLoop(ctx context.Context,
	request services.FixLoopRequest) (services.FixLoopOutcome, error) {
	return services.FixLoopOutcome{}, service.reason
}

// addClaimRecheckService builds the S65 claim re-check on the S53 spec diff service.
func addClaimRecheckService(application *App, builtRepositories repositorySet, projectDirectory string) {
	application.ClaimRecheckService = services.NewClaimRecheckService(services.ClaimRecheckDependencies{
		PhaseService: application.PhaseService, ProfileService: application.ProfileService,
		CoreAdapter: application.CoreAdapter, EventSink: application.EventLogService,
		QuoteVerifierService: application.QuoteVerifierService,
		ResearchRepository:   builtRepositories.researchRepository,
		SpecService:          application.SpecService, SpecDiffService: application.SpecDiffService,
	}, services.ClaimRecheckSettings{WorkingDirectory: projectDirectory}, application.Logger, application.CurrentTime)
}

// addAdoptService builds the S64 adopt service over both file stores.
func addAdoptService(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) error {
	adoptService, err := services.NewAdoptService(services.AdoptDependencies{
		PhaseService: application.PhaseService, SpecService: application.SpecService,
		SpecRepository: builtRepositories.specRepository, IntentService: application.IntentService,
		IntentRepository: builtRepositories.intentRepository, VerifyService: application.VerifyService,
		ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, SecretScanner: application.SecretScanner,
		ProjectFileStore: application.ProjectFileStore, ForgeFileStore: forgeFileStore,
		N8nNodeTypesJSON: assets.N8nNodeTypesJSON, Logger: application.Logger,
	})
	if err != nil {
		return apperrors.NewErrBuildingApplication(adoptPart, err)
	}
	application.AdoptService = adoptService
	return nil
}

// addBenchServices builds the S67 bench runner and the S66 scorecard.
func addBenchServices(application *App, builtRepositories repositorySet, projectDirectory string,
	forgeDirectory string) {
	application.BenchRunnerService = services.NewBenchRunnerService(newBenchRunnerDependencies(application, builtRepositories),
		newBenchRunnerSettings(projectDirectory, forgeDirectory))
	application.BenchScorecardService = services.NewBenchScorecardService(services.BenchScorecardDependencies{
		OpenBenchTasks: openBenchTaskRepository, OpenTaskArtifacts: openScorecardTaskArtifacts,
		QuoteVerifierService: application.QuoteVerifierService,
	}, application.Logger, application.CurrentTime)
}

// newBenchRunnerDependencies returns the parts of the bench runner. The ablated runner (S75) uses the same ones.
func newBenchRunnerDependencies(application *App, builtRepositories repositorySet) services.BenchRunnerDependencies {
	return services.BenchRunnerDependencies{
		ProcessRunner:          application.ProcessRunner,
		BenchRunRepository:     builtRepositories.benchRunRepository,
		EmbeddedTaskRepository: openBenchTaskRepository(""),
		OpenTaskDirectory:      openBenchTaskRepository,
		Logger:                 application.Logger, Clock: application.CurrentTime, RandomSource: rand.Reader,
	}
}

// newBenchRunnerSettings returns the fixed settings of the bench runner.
func newBenchRunnerSettings(projectDirectory string, forgeDirectory string) services.BenchRunnerSettings {
	return services.BenchRunnerSettings{
		ProjectDirectory: projectDirectory, ForgeDirectory: forgeDirectory,
		ForgeBinaryPath: forgeExecutablePath(), BaseEnvironment: os.Environ(),
	}
}

// openBenchTaskRepository opens the embedded ForgeBench tasks for "" and a task folder otherwise (S59, S66, S67).
func openBenchTaskRepository(directory string) repositories.BenchTaskRepository {
	if directory == "" {
		return repositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory)
	}
	return repositories.NewBenchTaskRepository(os.DirFS(directory), ".")
}

// openScorecardTaskArtifacts opens the seven repositories S66 reads in one task's Forge folder.
func openScorecardTaskArtifacts(forgeDirectory string) services.ScorecardTaskArtifacts {
	taskStore := storage.NewLocalFileStore(forgeDirectory)
	return services.ScorecardTaskArtifacts{
		ProjectRepository:    repositories.NewProjectRepository(taskStore),
		IntentRepository:     repositories.NewIntentRepository(taskStore),
		ResearchRepository:   repositories.NewResearchRepository(taskStore),
		EventRepository:      repositories.NewEventRepository(taskStore),
		VariantRepository:    repositories.NewVariantRepository(taskStore),
		ReportRepository:     repositories.NewReportRepository(taskStore),
		SimulationRepository: repositories.NewSimulationRepository(taskStore, taskStore),
	}
}

// forgeExecutablePath returns this binary's path, or "" so `forge bench run` reports it (S67 R03).
func forgeExecutablePath() string {
	executablePath, err := os.Executable()
	if err != nil {
		return ""
	}
	return executablePath
}

// addUpdateService builds the candidate services factory and the S63 update service. The update service gets the
// deploy service before it is wrapped, so an install never stops half-way on a claim check (Q02).
func addUpdateService(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore,
	forgeDirectory string) error {
	application.CandidateServicesFactory = candidateServicesFactory{
		liveConfig: application.Config, forgeDirectory: forgeDirectory, logger: application.Logger,
		shared: agentAdapters{ProcessRunner: application.ProcessRunner, CoreAdapter: application.CoreAdapter,
			JudgeAdapter: application.JudgeAdapter},
	}
	updateService, err := services.NewUpdateService(newUpdateDependencies(application, builtRepositories, forgeFileStore))
	if err != nil {
		return apperrors.NewErrBuildingApplication(updateFlowPart, err)
	}
	application.UpdateService = updateService
	return nil
}

// newUpdateDependencies returns S68's UpdateDependencies for the S63 update service, plus S77's optional probe (R05, D07).
// addUpdateService builds its struct only through this function, so a test can prove the probe is wired.
func newUpdateDependencies(application *App, builtRepositories repositorySet,
	forgeFileStore storage.FileStore) services.UpdateDependencies {
	return services.UpdateDependencies{
		PhaseService: application.PhaseService, SpecService: application.SpecService,
		DeploymentRepository: builtRepositories.deploymentRepository, DeployService: application.DeployService,
		VersionService: application.VersionService, VersionRepository: builtRepositories.versionRepository,
		SpecDiffService: application.SpecDiffService, MonitorService: application.MonitorService,
		RegressionFixtureRepository: builtRepositories.regressionFixtureRepository,
		LockRepository:              builtRepositories.lockRepository,
		ProfileService:              application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink:           application.EventLogService,
		WorkspaceRepository: repositories.NewUpdateWorkspaceRepository(forgeFileStore, application.ProjectFileStore),
		CandidateFactory:    application.CandidateServicesFactory,
		ShadowRunService:    services.NewShadowRunService(application.Logger),
		Logger:              application.Logger, CurrentTime: application.CurrentTime, RandomSource: rand.Reader,
		LiveProbeService: application.LiveProbeService,
	}
}

// candidateServicesFactory builds the services of one update workspace (S63 CandidateServicesFactory).
type candidateServicesFactory struct {
	liveConfig     config.Config
	forgeDirectory string // absolute FORGE_DIR of the live App
	logger         *slog.Logger
	shared         agentAdapters
}

// OpenWorkspace builds a candidate App over the workspace folders and returns the services S63 uses.
func (factory candidateServicesFactory) OpenWorkspace(workspace models.UpdateWorkspace,
	currentTime func() time.Time) (services.CandidateServices, error) {
	err := checkWorkspaceFolders(workspace)
	if err != nil {
		return services.CandidateServices{}, err
	}
	candidateConfig := factory.liveConfig
	candidateConfig.ForgeDirectory = filepath.Join(factory.forgeDirectory, workspace.ForgeDirectory)
	candidateConfig.ProjectDirectory = filepath.Join(factory.forgeDirectory, workspace.ProjectDirectory)
	candidateForgeStore := storage.NewLocalFileStore(candidateConfig.ForgeDirectory)
	candidateProjectStore := storage.NewLocalFileStore(candidateConfig.ProjectDirectory)
	candidateApplication, err := newApplication(candidateConfig, candidateForgeStore, candidateProjectStore,
		factory.logger, &factory.shared, currentTime)
	if err != nil {
		return services.CandidateServices{}, err
	}
	return services.CandidateServices{
		PhaseService:         candidateApplication.PhaseService,
		SpecService:          candidateApplication.SpecService,
		SpecRepository:       repositories.NewSpecRepository(candidateForgeStore),
		BuildService:         candidateApplication.BuildService,
		VerifyService:        candidateApplication.VerifyService,
		SimulationService:    candidateApplication.SimulationService,
		SimulationRepository: repositories.NewSimulationRepository(candidateForgeStore, candidateProjectStore),
		LockRepository:       repositories.NewLockRepository(candidateProjectStore),
	}, nil
}

// checkWorkspaceFolders refuses workspace folders that are blank, absolute or leave FORGE_DIR (D06).
func checkWorkspaceFolders(workspace models.UpdateWorkspace) error {
	if !isFolderInsideForgeDirectory(workspace.ForgeDirectory) ||
		!isFolderInsideForgeDirectory(workspace.ProjectDirectory) {
		return apperrors.NewErrInvalidInput(workspaceField, workspaceOutsideForgeMessage)
	}
	return nil
}

// isFolderInsideForgeDirectory is true for a relative folder that stays below FORGE_DIR and is not FORGE_DIR itself.
func isFolderInsideForgeDirectory(folder string) bool {
	return filepath.IsLocal(folder) && filepath.Clean(folder) != "."
}

const (
	workspaceField               = "workspace"
	workspaceOutsideForgeMessage = "update workspace folders must be relative paths inside the Forge folder"
)

// addWaveNineServices builds the pipeline (S69), the ablated pipelines (S75) and the A/B runner (S70).
// Both need wave 8 services.
func addWaveNineServices(application *App, builtRepositories repositorySet) error {
	addPipelineService(application, builtRepositories, application.AbsoluteProjectDirectory) // S28 D11
	err := addAblatedPipelines(application, builtRepositories)
	if err != nil {
		return err
	}
	application.BenchABService = services.NewBenchABService(services.BenchABDependencies{
		BenchRunner: application.BenchRunnerService, ScorecardService: application.BenchScorecardService,
		AblatedBenchRunner: application.AblatedBenchRunnerService,
		ProcessRunner:      application.ProcessRunner, ABResultRepository: builtRepositories.abResultRepository,
		RandomSource: rand.Reader, Logger: application.Logger, CurrentTime: application.CurrentTime, // S68 D04
	})
	return nil
}

// addWaveTenServices builds headless exec (S72). It needs S71's pipeline service.
func addWaveTenServices(application *App) {
	application.ExecService = services.NewExecService(services.ExecDependencies{
		PipelineService:         application.PipelineService,
		AblatedPipelineServices: application.AblatedPipelineServices, // S75
		ProjectDirectory:        application.AbsoluteProjectDirectory,
		PhaseService:            application.PhaseService,
		EventLog:                application.EventLogService,
		InputOpener:             services.NewExecInputOpener(),
		Redactor:                scannerEventRedactor{scanner: application.SecretScanner}, // S20 D05
		RandomSource:            rand.Reader,
		Logger:                  application.Logger,
		CurrentTime:             application.CurrentTime, // S68 D04
	})
}

// addPipelineService builds the orchestrator that runs every phase in order (S69).
func addPipelineService(application *App, builtRepositories repositorySet, projectDirectory string) {
	application.PipelineService = services.NewPipelineService(newPipelineDependencies(application, builtRepositories),
		services.PipelineSettings{ProjectDirectory: projectDirectory})
}

// newPipelineDependencies returns the parts of the live pipeline. The ablated pipelines (S75) are built from the same ones.
func newPipelineDependencies(application *App, builtRepositories repositorySet) services.PipelineDependencies {
	return services.PipelineDependencies{
		ProjectService: application.ProjectService, PhaseService: application.PhaseService,
		IntentService: application.IntentService, IntakeService: application.IntakeService,
		ResearchFacetService: application.ResearchFacetService,
		ResearchRepository:   builtRepositories.researchRepository,
		QuoteVerifierService: application.QuoteVerifierService, GapService: application.GapService,
		DesignService: application.DesignService, BuildService: application.BuildService,
		FixLoopService: application.FixLoopService, SimulationService: application.SimulationService,
		AcceptanceService: application.AcceptanceService, EventLog: application.EventLogService,
		Logger: application.Logger, Clock: application.CurrentTime, RandomSource: rand.Reader,
	}
}

// addDisclosingDesignService wraps the S38 design service with S80's data-handling disclosure (R03).
// It runs right after wave 5, so every later consumer of App.DesignService gets the decorator (D05).
func addDisclosingDesignService(application *App, builtRepositories repositorySet) {
	dataHandlingSummaryService := services.NewDataHandlingSummaryService(services.DataHandlingSummaryServiceDependencies{
		SpecRepository: builtRepositories.specRepository, SpecService: application.SpecService,
		VariantRepository:      builtRepositories.variantRepository,
		DataHandlingRepository: builtRepositories.dataHandlingRepository,
		Logger:                 application.Logger, Clock: application.CurrentTime,
	})
	application.dataHandlingSummaryService = dataHandlingSummaryService // D10: the no-research design reuses it
	application.DisclosingDesignService = services.NewDisclosingDesignService(services.DisclosingDesignServiceDependencies{
		Inner: application.DesignService, DataHandling: dataHandlingSummaryService, Logger: application.Logger,
	})
	application.DesignService = application.DisclosingDesignService
}

// addSpecDiagramService builds the Mermaid diagram service (S78) before the report renderer needs it (R04).
func addSpecDiagramService(application *App, builtRepositories repositorySet) {
	application.SpecDiagramService = services.NewSpecDiagramService(application.SpecService,
		builtRepositories.variantRepository, application.ProjectFileStore, application.SecretScanner, application.Logger)
}

// addLiveProbeService builds the live read probe (S77) before the update service needs it (R05).
func addLiveProbeService(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) error {
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	liveProbeService, err := services.NewLiveProbeService(services.LiveProbeDependencies{
		SpecService: application.SpecService, LiveProbeRepository: builtRepositories.liveProbeRepository,
		NodeRunner: application.NodeRunner, ProjectFileStore: application.ProjectFileStore,
		ForgeFileStore: forgeFileStore, SecretScanner: application.SecretScanner,
		LookupEnvironment: os.LookupEnv, Logger: application.Logger,
		CurrentTime: application.CurrentTime, RandomSource: rand.Reader,
	}, services.LiveProbeSettings{
		ForgeDirectory: forgeDirectory, ProjectDirectory: application.AbsoluteProjectDirectory,
		Timeout: services.LiveProbeTimeout,
	})
	if err != nil {
		return apperrors.NewErrBuildingApplication(liveProbePart, err)
	}
	application.LiveProbeService = liveProbeService
	return nil
}

// addAblationServices builds the no-research services and the ablated bench runner (S75 steps 1-6 and 8).
// The ablated pipelines need the pipeline dependencies, so addWaveNineServices builds them.
func addAblationServices(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) error {
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	projectDirectory := application.AbsoluteProjectDirectory
	// 1. The no-research lint service: the live rules with L0-06 swapped.
	noResearchLintService := newTestIndexedLintService(application, builtRepositories,
		newNoResearchLintRules(application.CostService, application.SecretScanner))
	application.NoResearchSpecLintService = noResearchLintService
	// 2. Traceability, 3. verify and 4. the fix loop use the lint and traceability services of the ablation.
	noResearchVerifyService, err := newNoResearchVerifyService(application, builtRepositories, noResearchLintService,
		projectDirectory, forgeDirectory)
	if err != nil {
		return err
	}
	noResearchFixLoopService, err := newFixLoopService(application, builtRepositories, projectDirectory, noResearchVerifyService)
	if err != nil {
		return err // already a typed building error
	}
	// 5. The design service, still wrapped by the data-handling guard (D10), and 6. the gap service.
	noResearchDesignService := newNoResearchDesignService(application, builtRepositories, noResearchLintService)
	noResearchGapService, err := services.NewAblatedGapService(newGapDependencies(application, builtRepositories),
		models.AblationNoResearch, application.Logger, application.CurrentTime)
	if err != nil {
		return apperrors.NewErrBuildingApplication(ablationsPart, err)
	}
	application.noResearchServices = services.NoResearchServices{GapService: noResearchGapService,
		DesignService: noResearchDesignService, FixLoopService: noResearchFixLoopService}
	// 7. The ablated bench runner.
	application.AblatedBenchRunnerService = services.NewAblatedBenchRunnerService(
		newBenchRunnerDependencies(application, builtRepositories), newBenchRunnerSettings(projectDirectory, forgeDirectory))
	return nil
}

// newNoResearchVerifyService builds the verify ladder with the no-research lint and traceability services (steps 2 and 3).
func newNoResearchVerifyService(application *App, builtRepositories repositorySet, noResearchLintService services.SpecLintService,
	projectDirectory string, forgeDirectory string) (services.VerifyService, error) {
	agentEvalRunner, err := newAgentEvalRunner(application, builtRepositories, projectDirectory, forgeDirectory)
	if err != nil {
		return nil, err // already a typed building error
	}
	verifyDependencies := newVerifyDependencies(application, builtRepositories, agentEvalRunner)
	verifyDependencies.LintService = noResearchLintService
	verifyDependencies.TraceabilityService = services.NewAblatedTraceabilityService(application.IntentService,
		application.SpecService, builtRepositories.researchRepository, builtRepositories.traceabilityRepository,
		application.Logger, models.AblationNoResearch)
	verifyService, err := services.NewVerifyService(verifyDependencies)
	if err != nil {
		return nil, apperrors.NewErrBuildingApplication(ablationsPart, err)
	}
	return verifyService, nil
}

// newNoResearchDesignService builds the design service with the no-research lint service and wraps it with S80's guard.
func newNoResearchDesignService(application *App, builtRepositories repositorySet,
	noResearchLintService services.SpecLintService) services.DesignService {
	plainDesignService := services.NewDesignService(newDesignDependencies(application, builtRepositories, noResearchLintService))
	return services.NewDisclosingDesignService(services.DisclosingDesignServiceDependencies{
		Inner: plainDesignService, DataHandling: application.dataHandlingSummaryService, Logger: application.Logger,
	})
}

// newNoResearchLintRules returns newLintRules(...) with rule L0-06 replaced by its ablated version.
// Every other rule is the same value.
func newNoResearchLintRules(costService services.CostService, secretScanner services.SecretScanner) []lintrules.Rule {
	liveRules := newLintRules(costService, secretScanner)
	noResearchRules := make([]lintrules.Rule, 0, len(liveRules))
	for _, rule := range liveRules {
		if rule.ID() == rateLimitClaimRuleID {
			rule = lintrules.NewAblatedRateLimitClaimRule(models.AblationNoResearch)
		}
		noResearchRules = append(noResearchRules, rule)
	}
	return noResearchRules
}

// rateLimitClaimRuleID is the rule the no-research ablation swaps.
const rateLimitClaimRuleID = "L0-06"

// addAblatedPipelines builds one pipeline per ablation name from the same dependencies as the live pipeline (S75 step 7).
func addAblatedPipelines(application *App, builtRepositories repositorySet) error {
	ablatedPipelines, err := services.NewAblatedPipelineServices(newPipelineDependencies(application, builtRepositories),
		services.PipelineSettings{ProjectDirectory: application.AbsoluteProjectDirectory}, application.noResearchServices)
	if err != nil {
		return apperrors.NewErrBuildingApplication(ablationsPart, err)
	}
	application.AblatedPipelineServices = ablatedPipelines
	return nil
}

// addWaveTwelveServices builds the wave 12 services that need nothing after wave 10 (S74, S76, S79, S81, S77 chain).
func addWaveTwelveServices(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) error {
	addNorthStarService(application)
	addLabelEvalCaseService(application, builtRepositories, forgeFileStore)
	err := addBenchContributionService(application, builtRepositories)
	if err != nil {
		return err
	}
	err = addNotificationServices(application, builtRepositories)
	if err != nil {
		return err
	}
	return addDeployDecorators(application)
}

// addNorthStarService builds the read-only metric service (S74). The opener is the local one.
func addNorthStarService(application *App) {
	application.NorthStarService = services.NewNorthStarService(services.NewLocalNorthStarProjectOpener(),
		application.Logger, application.CurrentTime)
}

// addLabelEvalCaseService builds the service that turns acceptance labels into eval cases (S79).
func addLabelEvalCaseService(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) {
	application.LabelEvalCaseService = services.NewLabelEvalCaseService(application.SpecService,
		builtRepositories.acceptanceRepository, repositories.NewSimulationNodeInputReader(forgeFileStore),
		builtRepositories.evalRepository, application.SecretScanner, application.Logger)
}

// contributionTaskOpener opens the S59 task repository over <FORGE_DIR>/contributions/bench (D14).
type contributionTaskOpener struct{ forgeDirectory string }

// Open returns a fresh task repository on the contributions folder.
func (opener contributionTaskOpener) Open() repositories.BenchTaskRepository {
	return repositories.NewBenchTaskRepository(os.DirFS(filepath.Join(opener.forgeDirectory,
		repositories.BenchContributionsDirectory)), ".")
}

// addBenchContributionService builds the service behind `forge bench contribute` (S76).
func addBenchContributionService(application *App, builtRepositories repositorySet) error {
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	application.BenchContributionService = services.NewBenchContributionService(services.BenchContributionDependencies{
		RunRepository:               builtRepositories.runRepository,
		RegressionFixtureRepository: builtRepositories.regressionFixtureRepository,
		IntentRepository:            builtRepositories.intentRepository, SpecService: application.SpecService,
		SpecRepository:              builtRepositories.specRepository,
		BenchContributionRepository: builtRepositories.benchContributionRepository,
		OpenContributionTasks:       contributionTaskOpener{forgeDirectory: forgeDirectory}.Open,
		SecretScanner:               application.SecretScanner, Logger: application.Logger,
		CurrentTime: application.CurrentTime,
	}, services.BenchContributionSettings{HomeDirectory: homeDirectoryOrBlank()})
	return nil
}

// homeDirectoryOrBlank returns the user's home folder, or "" when it is unknown (E06).
func homeDirectoryOrBlank() string {
	homeDirectory, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return homeDirectory
}

// addNotificationServices builds the failure policy and its query side (S81).
func addNotificationServices(application *App, builtRepositories repositorySet) error {
	failureNotificationService, err := services.NewFailureNotificationService(services.FailureNotificationDependencies{
		IntentRepository: builtRepositories.intentRepository, RunRepository: builtRepositories.runRepository,
		NotificationRepository: builtRepositories.notificationRepository,
		Clock:                  application.CurrentTime, Logger: application.Logger,
	})
	if err != nil {
		return apperrors.NewErrBuildingApplication(postRunMonitorsPart, err)
	}
	queryService, err := services.NewFailureNotificationQueryService(builtRepositories.notificationRepository, application.Logger)
	if err != nil {
		return apperrors.NewErrBuildingApplication(postRunMonitorsPart, err)
	}
	application.FailureNotificationService = failureNotificationService
	application.FailureNotificationQueryService = queryService
	return nil
}

// addDeployDecorators chains S81 and S77 around the deploy service that wave 8 already wrapped
// with S75's ablation guard and S65's claim check (D02, D03).
func addDeployDecorators(application *App) error {
	monitoredDeployService, err := services.NewMonitoredDeployService(application.DeployService,
		application.MonitorService, application.FailureNotificationService, application.Logger)
	if err != nil {
		return apperrors.NewErrBuildingApplication(postRunMonitorsPart, err)
	}
	probeDeployService := services.NewProbeCheckedDeployService(monitoredDeployService, application.LiveProbeService)
	application.ProbeDeployService = probeDeployService
	application.DeployService = probeDeployService
	return nil
}
