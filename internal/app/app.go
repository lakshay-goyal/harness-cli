// Package app wires the whole application together in one place.
//
// This is the "factory" of the project: it builds every repository and
// service exactly once and hands them to the commands. When you add a new
// domain, you add its repository and service here — and nowhere else.
package app

import (
	"context"
	"crypto/rand"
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
	err = addCostService(application)
	if err != nil {
		return nil, err
	}
	addLintService(application, builtRepositories)
	addRecipeService(application, builtRepositories)
	addAgentAdapters(application)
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
	err = addWaveSixServices(application, builtRepositories, forgeFileStore)
	if err != nil {
		return nil, err
	}
	err = addWaveSevenServices(application, builtRepositories)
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
		newLintRules(application.CostService, application.SecretScanner), time.Now, application.Logger)
}

// addCostService builds the cost service from the embedded price table (S22).
func addCostService(application *App) error {
	costService, err := services.NewCostService(assets.ModelPricesJSON, time.Now)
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
		application.EventLogService, usePolicySettings, application.Logger, time.Now)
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
	}, services.IntakeSettings{WorkingDirectory: projectDirectory}, application.Logger, time.Now)
}

// addResearchHelpers builds the facet researcher (S30) and the quote verifier (S31). No command uses them yet.
func addResearchHelpers(application *App, builtRepositories repositorySet, projectDirectory string) {
	application.ResearchFacetService = services.NewResearchFacetService(services.ResearchFacetDependencies{
		PhaseService: application.PhaseService, IntentService: application.IntentService,
		ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, ResearchRepository: builtRepositories.researchRepository,
		FacetProgressRepository: builtRepositories.facetProgressRepository,
	}, services.ResearchFacetSettings{WorkingDirectory: projectDirectory}, application.Logger, time.Now)
	webFetcher := adapters.NewWebFetcher(adapters.DefaultWebFetcherSettings(version.Version))
	textExtractor := adapters.NewTextExtractor(nil) // D05: Go extractor until S69 wires the Python sidecar
	application.QuoteVerifierService = services.NewQuoteVerifierService(builtRepositories.researchRepository,
		builtRepositories.pageCacheRepository, webFetcher, textExtractor, application.JudgeAdapter,
		services.QuoteVerifierSettings{HelperModel: helperModelName()}, application.Logger, time.Now)
}

// addDesignHelpers builds the spec reviewer (S32) and the design scorer (S33).
func addDesignHelpers(application *App) error {
	application.SpecReviewService = services.NewSpecReviewService(application.SpecService,
		application.ProfileService, application.JudgeAdapter, application.Logger, time.Now)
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
	application.NodeRunner = adapters.NewNodeRunner(nodeConfig.Command, application.ProcessRunner, time.Now)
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
	addGapAndDesignServices(application, builtRepositories, projectDirectory)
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
func addGapAndDesignServices(application *App, builtRepositories repositorySet, projectDirectory string) {
	application.GapService = services.NewGapService(services.GapDependencies{
		PhaseService: application.PhaseService, IntentService: application.IntentService,
		ResearchRepository: builtRepositories.researchRepository, ProfileService: application.ProfileService,
		CoreAdapter: application.CoreAdapter, EventSink: application.EventLogService,
	}, services.GapSettings{WorkingDirectory: projectDirectory}, application.Logger, time.Now)
	application.DesignService = services.NewDesignService(services.DesignServiceDependencies{
		PhaseService: application.PhaseService, IntentService: application.IntentService,
		ResearchRepository: builtRepositories.researchRepository, SpecService: application.SpecService,
		SpecRepository: builtRepositories.specRepository, VariantRepository: builtRepositories.variantRepository,
		ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, SpecLintService: application.SpecLintService,
		LintRules:         newLintRules(application.CostService, application.SecretScanner), // same rules, same order
		SpecReviewService: application.SpecReviewService, CostService: application.CostService,
		DesignScoringService: application.DesignScoringService, WorkingDirectory: projectDirectory,
		Logger: application.Logger, Clock: time.Now, RandomSource: rand.Reader,
	})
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
			GoldenCaseModel: builderModelName()}, application.Logger, time.Now)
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
		RandomSource: rand.Reader, NodeCommand: application.NodeConfig.Command}, application.Logger, time.Now)
}

// addWaveSixServices builds the wave 6 services (S46-S52). Build needs S45's test services.
func addWaveSixServices(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) error {
	projectDirectory := application.AbsoluteProjectDirectory // S28 D11: already absolute
	addBuildService(application, projectDirectory)
	addVerificationHelpers(application, builtRepositories)
	addAcceptanceAndReport(application, builtRepositories, forgeFileStore)
	return addDeployServices(application, builtRepositories, forgeFileStore, projectDirectory)
}

// addBuildService builds the node-by-node build orchestrator (S46).
func addBuildService(application *App, projectDirectory string) {
	application.BuildService = services.NewBuildService(services.BuildDependencies{
		PhaseService: application.PhaseService, SpecService: application.SpecService,
		IntentService: application.IntentService, ProfileService: application.ProfileService,
		CompileService: application.CompileService, TestGenerationService: application.TestGenerationService,
		L1RunnerService: application.L1RunnerService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, ProjectFileStore: application.ProjectFileStore,
	}, services.BuildSettings{ProjectDirectory: projectDirectory, RandomSource: rand.Reader},
		application.Logger, time.Now)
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
		application.JudgeAdapter, application.Logger, time.Now)
	application.SpecDiffService = services.NewSpecDiffService()
}

// addAcceptanceAndReport builds acceptance sampling (S49) and the HTML report (S50).
func addAcceptanceAndReport(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore) {
	application.AcceptanceService = services.NewAcceptanceService(application.PhaseService,
		builtRepositories.forgeReportRepository, builtRepositories.simulationRepository,
		builtRepositories.acceptanceRepository,
		application.SecretScanner, application.Logger, time.Now)
	application.ReportRenderService = services.NewReportRenderService(builtRepositories.forgeReportRepository,
		builtRepositories.projectReportRepository, forgeFileStore, application.ProjectFileStore,
		application.SecretScanner, application.Logger)
}

// addDeployServices builds approvals, run queries and the deploy service (S51).
func addDeployServices(application *App, builtRepositories repositorySet, forgeFileStore storage.FileStore,
	projectDirectory string) error {
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	application.ApprovalService = services.NewApprovalService(builtRepositories.approvalRepository,
		application.SecretScanner, application.Logger, time.Now)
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
		Logger: application.Logger, CurrentTime: time.Now, RandomSource: rand.Reader,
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
		application.Logger, time.Now)
	application.RecipePromotionService = services.NewRecipePromotionService(services.RecipePromotionDependencies{
		RecipeService: application.RecipeService, ProposalRepository: builtRepositories.proposalRepository,
		ProjectEvidenceRepository: builtRepositories.projectEvidenceRepository,
		CurrentTime:               time.Now, Logger: application.Logger,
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
	verifyService, err := services.NewVerifyService(services.VerifyDependencies{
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
		Clock:            time.Now, Logger: application.Logger,
	})
	if err != nil {
		return apperrors.NewErrBuildingApplication(verifyLadderPart, err)
	}
	application.VerifyService = verifyService
	return nil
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
		Clock: time.Now, Logger: application.Logger,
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
