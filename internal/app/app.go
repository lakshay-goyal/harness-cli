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
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	compiletarget "harness_cli/compile-target"
	agentsdk "harness_cli/compile-target/agent-sdk"
	"harness_cli/compile-target/n8n"
	"harness_cli/compile-target/python"
	"harness_cli/compile-target/typescript"
	"harness_cli/internal/adapters"
	"harness_cli/internal/adapters/deployadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/judgeadapters"
	"harness_cli/internal/adapters/openrouteradapters"
	"harness_cli/internal/adapters/processadapters"
	"harness_cli/internal/adapters/webadapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/config"
	"harness_cli/internal/logger"
	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/models/deploymodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/monitormodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/program"
	"harness_cli/internal/repositories/agentrepositories"
	"harness_cli/internal/repositories/benchrepositories"
	"harness_cli/internal/repositories/buildrepositories"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/designrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/monitorrepositories"
	"harness_cli/internal/repositories/researchrepositories"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/repositories/simulaterepositories"
	"harness_cli/internal/repositories/verifyrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/adopt"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/services/bench"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/deploy"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/execution"
	"harness_cli/internal/services/intake"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/services/monitor"
	"harness_cli/internal/services/pipeline"
	"harness_cli/internal/services/research"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/services/simulate"
	"harness_cli/internal/services/verify"
	"harness_cli/internal/storage"
	"harness_cli/internal/types"
	"harness_cli/internal/version"
)

// App holds everything a command may need.
type App struct {
	Config types.Config
	Logger *slog.Logger
	// ProjectFileStore is rooted at Config.ProjectDirectory, the folder for compiled output.
	// It is separate from the .forge store that holds Forge's own files.
	ProjectFileStore types.FileStore
	ProjectService   types.ProjectService
	// ForgeIndexService is the project's FORGE.md service, built once in addProjectServices; the live PhaseService
	// and ProfileService are wrapped with it (D98, D80). In a candidate App this is the live project's service: read
	// only. Never wrap a candidate's PhaseService with it (D91, D94).
	ForgeIndexService types.ForgeIndexService
	ConfigService     types.ProjectConfigService // .forge/config.json: inputs, answers and stage decisions
	LoginService      types.LoginService         // ADR 0008: the user's own OpenRouter key
	SetupCheckService types.SetupCheckService    // feature 012, S11: ready before the first request
	ModelPriceCatalog types.ModelPriceCatalog    // feature 012: the one price list of every cost
	// CredentialsDirectory is the absolute folder that holds credentials.json: the live forge folder, also for an
	// update candidate (ADR 0008).
	CredentialsDirectory string
	PhaseService         types.PhaseService
	IntentService        types.IntentService
	SpecService          types.SpecService
	EventLogService      types.EventLogService
	PhaseRuns            types.PhaseRunReporter        // D97: ends the phases a command or a tool call left open, in the events
	buildCostRecorder    types.BuildCostRecorder       // counts the model calls; a candidate App also counts for the live project
	installNoticeSink    types.EventSink               // the live project's, in a candidate App; nil means EventLogService
	EventObserver        types.ObservedEventLogService // ADR 0009: the agent's TUI watches every event
	EventRunID           string                        // feature 012: run id of the events no agent run owns, such as phase_started
	RunSummaryService    types.RunSummaryService       // runs/<run-id>/summary.json, one page per run
	RunCleanupService    types.RunCleanupService       // keeps the last 10 runs and clears cache/
	projectStateExists   func() (bool, error)          // only a project run writes a run summary
	AgentService         types.AgentService            // ADR 0009: the interactive agent `forge` runs
	AgentToolbox         types.AgentToolbox            // ADR 0009: the tools the agent calls (tests call them too)
	AgentModel           string                        // ADR 0009: the model the agent starts with
	AgentChatService     types.ChatService             // the saved chats of --continue and /resume
	AgentMemoryService   types.MemoryService           // feature 010: the agent's global and project memory
	AgentReflectOnExit   bool                          // feature 010: reflect on the session when it ends
	LoginModel           string                        // the model `forge login` saved, or "" (read once, at start)
	readHelperModel      func() string                 // the model of the small helper calls, read from the saved login at each call
	ProfileService       types.ProfileService
	ToolGateService      types.ToolGateService
	// FrameworkChangeService notices a framework edited in config.json after signing (feature 012, S01).
	FrameworkChangeService types.FrameworkChangeService
	// uncheckedPhaseService and updateDeployService never check the framework: `forge update` checks it once before it
	// touches live, and the version that ran before must always come back (D38).
	uncheckedPhaseService types.PhaseService
	updateDeployService   types.RestoringDeployService
	SecretScanner         types.SecretScanner       // S13
	SpecLintService       types.SpecLintService     // S12
	RecipeService         types.RecipeService       // S14
	ProcessRunner         types.ProcessRunner       // S18
	CoreAdapter           types.ClosableCoreAdapter // S17; never nil
	JudgeAdapter          types.JudgeAdapter        // S18; never nil
	// Wave 3.
	CostService              types.CostService      // S22
	SlotEngine               types.SlotEngine       // S25
	UsePolicyService         types.UsePolicyService // S24
	AbsoluteProjectDirectory string                 // Config.ProjectDirectory made absolute (D11)
	// Wave 4.
	IntakeService            types.IntakeService            // S29
	SavedAnswerService       types.SavedAnswerService       // .forge/answers.json, used by the intake and the agent
	ResearchFacetService     types.ResearchFacetService     // S30, for S69 `forge research`
	FocusedResearcherService types.FocusedResearcherService // S10 one researcher over the search plan
	QuoteVerifierService     types.QuoteVerifierService     // S31, for S69
	SpecReviewService        types.SpecReviewService        // S32, for S38 via S45
	DesignScoringService     types.DesignScoringService     // S33, for S38 via S45
	CompileService           types.CompileService           // S34
	SpecBuildChecker         types.SpecBuildChecker         // the same compile service, for lint rule L0-17
	NodeConfig               types.NodeConfig               // S34; shared with later waves
	PythonConfig             types.PythonConfig             // framework exports (D1671): python, crewai, langgraph
	PythonFinder             types.PythonFinder             // S01: the one finder of a fitting Python
	// ProductEnvironmentService installs a Python product's packages into exports/<framework>/.venv after one yes.
	ProductEnvironmentService types.ProductEnvironmentService
	NodeRunner                types.NodeRunner // S34; simulations, live runs and model evals, with Forge's whole environment
	CheckNodeRunner           types.NodeRunner // runs that test generated code, with NodeConfig.CheckEnvironment only
	// Wave 5.
	GapService            types.GapService            // S37
	DesignService         types.DesignService         // S38
	TestGenerationService types.TestGenerationService // S39, for S46
	LLMEvalService        types.LLMEvalService        // S40, for S46, S54
	TrajectoryEvalService types.TrajectoryEvalService // S41, for S54
	L1RunnerService       types.L1RunnerService       // S42, for S46, S54
	EdgeTestService       types.EdgeTestService       // S43, for S54
	SimulationService     types.SimulationService     // S44
	N8nImageService       types.N8nImageService       // offers to download the pinned n8n image before verify/simulate
	SecretEnvFileService  types.SecretEnvFileService  // feature 006: .env and .env.example instead of asking for secrets
	// Wave 6.
	BuildService         types.BuildService         // S46
	TraceabilityService  types.TraceabilityService  // S47, for S54 via S61
	HolisticJudgeService types.HolisticJudgeService // S48, for S54 via S61
	AcceptanceService    types.AcceptanceService    // S49
	ReportRenderService  types.ReportRenderService  // S50, S54 may call RenderHTML
	// ReportCommandRenderService is the guarded report stage for `forge report`.
	ReportCommandRenderService types.ReportRenderService
	ApprovalService            types.ApprovalService // S51
	RunQueryService            types.RunQueryService // S51
	DeployService              types.DeployService   // S51
	SpecDiffService            types.SpecDiffService // S52, for S54, S56, S63
	// Wave 7.
	VerifyService          types.VerifyService          // S54, for S62, S63, S64
	MonitorService         types.MonitorService         // S55, for S63
	VersionService         types.VersionService         // S56, for S63
	RecipePromotionService types.RecipePromotionService // S60
	// Wave 8.
	FixLoopService           types.FixLoopService           // S62 (or the stand-in, R03)
	ClaimRecheckService      types.ClaimRecheckService      // S65
	AdoptService             types.AdoptService             // S64
	BenchRunnerService       types.BenchRunnerService       // S67, for S70 via S71
	BenchScorecardService    types.BenchScorecardService    // S66, for S70 via S71
	CandidateServicesFactory types.CandidateServicesFactory // S63 port, built here
	UpdateService            types.UpdateService            // S63
	CurrentTime              func() time.Time               // clock of every service: time.Now, or S63's for a candidate
	// DeployService (S53) holds the claim-checked wrapper after wave 8 (R12).
	// Wave 9.
	PipelineService types.PipelineService // S69, for S72 via S73
	BenchABService  types.BenchABService  // S70
	ExecService     types.ExecService     // S72
	// Wave 12.
	NorthStarService                types.NorthStarService                // S74
	NoResearchSpecLintService       types.SpecLintService                 // S75, the live lint rules with L0-06 swapped
	AblatedBenchRunnerService       types.AblatedBenchRunnerService       // S75
	AblatedPipelineServices         map[string]types.PipelineService      // S75, one per name in models.Ablations
	BenchContributionService        types.BenchContributionService        // S76
	LiveProbeService                types.LiveProbeService                // S77
	ProbeDeployService              types.ProbeDeployService              // S77, the outermost deploy decorator
	SpecDiagramService              types.SpecDiagramService              // S78
	LabelEvalCaseService            types.LabelEvalCaseService            // S79
	DisclosingDesignService         types.DisclosingDesignService         // S80
	FailureNotificationQueryService types.FailureNotificationQueryService // S81
	FailureNotificationService      types.FailureNotificationService      // S81
	dataHandlingSummaryService      types.DataHandlingSummaryService      // S80, shared by the live and the no-research design decorators (D10)
	NoResearchServices              types.NoResearchServices              // S75 steps 4-6, read by addWaveNineServices
}

// Names of the wave 12 parts that can fail to build, used in ErrBuildingApplication.
const (
	liveProbePart       = "live probe"
	postRunMonitorsPart = "post-run monitors"
	ablationsPart       = "ablations"
)

// NewApp builds the real application that stores files on disk.
func NewApp(appConfig types.Config) (*App, error) {
	forgeFileStore := storage.NewLocalFileStore(appConfig.ForgeDirectory)
	projectFileStore := storage.NewLocalFileStore(appConfig.ProjectDirectory)
	appLogger := logger.NewRedacting(appConfig.LogLevel, shared.NewSecretScanner())
	return NewAppWithDependencies(appConfig, forgeFileStore, projectFileStore, appLogger)
}

// NewAppWithLogWriter builds the real application with its logs written to logWriter instead of stderr. The
// interactive agent screen uses it (ADR 0009).
func NewAppWithLogWriter(appConfig types.Config, logWriter io.Writer) (*App, error) {
	forgeFileStore := storage.NewLocalFileStore(appConfig.ForgeDirectory)
	projectFileStore := storage.NewLocalFileStore(appConfig.ProjectDirectory)
	appLogger := logger.NewRedactingWithWriter(logWriter, appConfig.LogLevel, shared.NewSecretScanner())
	return NewAppWithDependencies(appConfig, forgeFileStore, projectFileStore, appLogger)
}

// NewAppWithDependencies builds the application from the given parts, in dependency order.
// forgeFileStore holds Forge's own files (.forge); projectFileStore holds compiled output.
// Tests use it to pass in-memory FileStores and a silent logger.
func NewAppWithDependencies(appConfig types.Config, forgeFileStore types.FileStore, projectFileStore types.FileStore, appLogger *slog.Logger) (*App, error) {
	return NewApplication(appConfig, forgeFileStore, projectFileStore, appLogger, nil, time.Now)
}

// NewApplication builds every service in dependency order. sharedAdapters is nil for the live App and holds the
// live adapters for a candidate App (S63 update workspaces).
func NewApplication(appConfig types.Config, forgeFileStore types.FileStore, projectFileStore types.FileStore,
	appLogger *slog.Logger, sharedAdapters *types.AgentAdapters, currentTime func() time.Time) (*App, error) {
	eventRunID, err := shared.NewPolicyRunID(currentTime())
	if err != nil {
		return nil, sharederrors.NewErrBuildingApplication(eventRunIDPart, err)
	}
	projectDirectory, err := absoluteProjectDirectory(appConfig)
	if err != nil {
		return nil, err
	}
	// All projects write to one session log, so every line names its run and its project folder. The name is forge_run,
	// because many services log a run_id of their own. The logger a candidate App gets from the live App has both already.
	if sharedAdapters == nil {
		appLogger = appLogger.With("forge_run", eventRunID, "project", projectDirectory)
	}
	application := &App{Config: appConfig, Logger: appLogger, ProjectFileStore: projectFileStore,
		SecretScanner: shared.NewSecretScanner(), CurrentTime: currentTime, EventRunID: eventRunID}
	builtRepositories := NewRepositorySet(forgeFileStore, projectFileStore, eventRunID)
	builtRepositories.runProofRepository = verifyrepositories.NewRunProofRepository(forgeFileStore, scannerEventRedactor{scanner: application.SecretScanner})
	if err := addAllApplicationServices(application, builtRepositories, sharedAdapters, forgeFileStore); err != nil {
		return nil, err
	}
	application.RunSummaryService = shared.NewRunSummaryService(types.RunSummaryDependencies{
		SummaryRepository:  builtRepositories.runSummaryRepository,
		EventRepository:    builtRepositories.eventRepository,
		ProjectRepository:  builtRepositories.projectRepository,
		IntentRepository:   builtRepositories.intentRepository,
		ResearchRepository: builtRepositories.researchRepository,
		SpecRepository:     builtRepositories.specRepository,
		ProofRepository:    builtRepositories.runProofRepository,
		Redactor:           scannerEventRedactor{scanner: application.SecretScanner},
		Logger:             application.Logger,
	})
	application.RunCleanupService = shared.NewRunCleanupService(forgeFileStore)
	projectRepository := builtRepositories.projectRepository
	application.projectStateExists = projectRepository.ProjectStateExists
	return application, nil
}

// addAllApplicationServices builds every service of the application, after the repositories exist.
func addAllApplicationServices(application *App, builtRepositories RepositorySet, sharedAdapters *types.AgentAdapters, forgeFileStore types.FileStore) error {
	if err := addCoreApplicationServices(application, builtRepositories, sharedAdapters); err != nil {
		return err
	}
	addRecipeService(application, builtRepositories)
	addAgentAdapters(application, builtRepositories, sharedAdapters)
	if err := addSlotEngine(application); err != nil {
		return err
	}
	if err := addUsePolicyService(application); err != nil {
		return err
	}
	if err := addWaveFourServices(application, builtRepositories); err != nil {
		return err
	}
	addSetupCheckService(application)
	addLintService(application, builtRepositories) // after the compile service, which answers rule L0-17
	if err := addWaveFiveServices(application, builtRepositories); err != nil {
		return err
	}
	addDisclosingDesignService(application, builtRepositories)
	addSpecDiagramService(application, builtRepositories)
	if err := addLaterWaveServices(application, builtRepositories, forgeFileStore); err != nil {
		return err
	}
	addForgeAgentService(application, builtRepositories, forgeFileStore)
	return nil
}

func addCoreApplicationServices(application *App, builtRepositories RepositorySet, sharedAdapters *types.AgentAdapters) error {
	if err := addProjectServices(application, builtRepositories); err != nil {
		return err
	}
	if err := useLiveLogin(application, sharedAdapters); err != nil {
		return err
	}
	useLiveProjectOutputs(application, sharedAdapters)
	wrapPhaseServiceToGrowForgeIndex(application, sharedAdapters)
	addBuildCostRecorder(application, sharedAdapters)
	addContractServices(application, builtRepositories)
	if err := addAgentServices(application, builtRepositories); err != nil {
		return err
	}
	return addCostService(application)
}

// FinalizeRun writes this run's summary.json and cleans old run work. It returns the cleanup message for the user.
// A read-only command (for example version or status) emits no events, so it leaves the project folder untouched.
func (application *App) FinalizeRun(runError error) string {
	if !application.runHasEvents() {
		return ""
	}
	application.writeRunSummary(runError)
	return application.cleanOldRuns()
}

func (application *App) writeRunSummary(runError error) {
	if application.RunSummaryService == nil || application.EventRunID == "" || application.projectStateExists == nil {
		return
	}
	exists, existsErr := application.projectStateExists()
	if existsErr != nil {
		application.Logger.Warn("checking the project for the run summary failed", "error", existsErr)
		return
	}
	if !exists {
		return
	}
	if _, err := application.RunSummaryService.WriteRunSummary(application.EventRunID, runError); err != nil {
		application.Logger.Warn("writing the run summary failed", "error", err)
	}
}

func (application *App) cleanOldRuns() string {
	if application.RunCleanupService == nil {
		return ""
	}
	result, err := application.RunCleanupService.Clean()
	if err != nil {
		application.Logger.Warn("cleaning old run folders failed", "error", err)
		return ""
	}
	if result.Message != "" {
		application.Logger.Info(result.Message)
	}
	return result.Message
}

// runHasEvents reports whether this invocation wrote at least one event. Commands that only read the project write
// no events, so they need no run folder and must not clean old runs either.
func (application *App) runHasEvents() bool {
	if application.EventRunID == "" || application.EventLogService == nil {
		return false
	}
	events, err := application.EventLogService.ListEvents(application.EventRunID)
	if err != nil {
		application.Logger.Warn("reading this run's events failed", "error", err)
		return false
	}
	return len(events) > 0
}

// addForgeAgentService builds the interactive agent that `forge` runs (ADR 0009). It runs last, because its tools
// call the outermost decorator of every phase service.
func addForgeAgentService(application *App, builtRepositories RepositorySet, forgeFileStore types.FileStore) {
	agentConfig := config.LoadAgentConfig()
	memoryConfig := config.LoadMemoryConfig()
	memoryService := newAgentMemoryService(application, builtRepositories, forgeFileStore, memoryConfig)
	application.AgentMemoryService = memoryService
	application.AgentReflectOnExit = memoryConfig.ReflectOnSessionEnd
	application.AgentModel = agentConfig.Model
	if application.AgentModel == "" {
		application.AgentModel = application.LoginService.SavedAgentModel()
	}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		ProjectService: application.ProjectService, PhaseService: application.PhaseService, PhaseRuns: application.PhaseRuns,
		IntentService: application.IntentService, IntakeService: application.IntakeService,
		ResearchFacetService: application.ResearchFacetService, FocusedResearcherService: application.FocusedResearcherService,
		ResearchRepository:   builtRepositories.researchRepository,
		QuoteVerifierService: application.QuoteVerifierService, GapService: application.GapService,
		DesignService: application.DesignService, SpecService: application.SpecService,
		SpecLintService: application.SpecLintService, SpecDiagramService: application.SpecDiagramService,
		BuildService: application.BuildService, SecretEnvFileService: application.SecretEnvFileService,
		FixLoopService: application.FixLoopService, SimulationService: application.SimulationService,
		N8nImageService:   application.N8nImageService,
		AcceptanceService: application.AcceptanceService, ReportRenderService: application.ReportRenderService,
		RunQueryService:    application.RunQueryService,
		SavedAnswerService: application.SavedAnswerService, ConfigService: application.ConfigService,
		MemoryService: memoryService, Logger: application.Logger,
		FrameworkChangeService: application.FrameworkChangeService,
		ProductPythonGuard:     application.ProductEnvironmentService, ProductEnvironmentService: application.ProductEnvironmentService,
	}, types.ToolboxSettings{ProjectDirectory: application.AbsoluteProjectDirectory})
	application.AgentToolbox = toolbox
	chatClient := openrouteradapters.NewChatClient(agentConfig.APIBaseURL, application.LoginService.SavedOpenRouterAPIKey)
	// The chat service reads .env at every save and logs a failure itself, once. So its reader of .env logs nothing.
	quietSecretEnvFileService := newSecretEnvFileService(application, slog.New(slog.DiscardHandler))
	application.AgentChatService = agent.NewChatService(types.ChatDependencies{
		ChatRepository:       agentrepositories.NewChatRepository(storage.AsSecretFileStore(forgeFileStore)),
		SecretEnvFileService: quietSecretEnvFileService, SavedAPIKey: application.LoginService.SavedOpenRouterAPIKey,
		SecretScanner: application.SecretScanner, Logger: application.Logger, CurrentTime: application.CurrentTime,
	})
	application.AgentService = agent.NewAgentService(types.AgentDependencies{
		ChatClient: chatClient, Tools: toolbox, Logger: application.Logger, Memory: memoryService,
		ContextWindowTokens: memoryConfig.ContextWindowTokens, CurrentTime: application.CurrentTime,
		SaveReflectionWithoutAsking: memoryConfig.SaveReflectionWithoutAsking,
		ContextRepository:           agentrepositories.NewContextRepository(forgeFileStore),
		SecretScanner:               application.SecretScanner,
		ConfigService:               application.ConfigService,
		ModelPrices:                 application.ModelPriceCatalog,
		EventSink:                   application.EventLogService,
		EventRunID:                  application.eventRunID,
		PhaseService:                application.PhaseService,
		IntentService:               application.IntentService,
		Chats:                       application.AgentChatService,
	})
}

// newAgentMemoryService builds the agent's memory: global memory in FORGE_HOME (or ~/.forge) when the home folder
// is known, project memory and episodes in the project's .forge folder, and FORGE.md as the project index.
func newAgentMemoryService(application *App, builtRepositories RepositorySet, forgeFileStore types.FileStore,
	memoryConfig types.MemoryConfig) types.MemoryService {
	var globalMemoryRepository types.MemoryRepository
	if memoryConfig.GlobalForgeDirectory != "" {
		globalMemoryRepository = agentrepositories.NewMemoryRepository(storage.NewLocalFileStore(memoryConfig.GlobalForgeDirectory))
	}
	return agent.NewMemoryService(types.MemoryDependencies{
		GlobalMemoryRepository:  globalMemoryRepository,
		ProjectMemoryRepository: agentrepositories.NewMemoryRepository(forgeFileStore),
		ForgeIndexRepository:    builtRepositories.forgeIndexRepository,
		SecretScanner:           application.SecretScanner,
		Logger:                  application.Logger,
		CurrentTime:             application.CurrentTime,
	})
}

// addLaterWaveServices builds the services of waves six to twelve, in the order the waves were added.
func addLaterWaveServices(application *App, builtRepositories RepositorySet, forgeFileStore types.FileStore) error {
	err := addWaveSixServices(application, builtRepositories, forgeFileStore)
	if err != nil {
		return err
	}
	err = addWaveSevenServices(application, builtRepositories)
	if err != nil {
		return err
	}
	err = AddLiveProbeService(application, builtRepositories, forgeFileStore)
	if err != nil {
		return err
	}
	err = addWaveEightServices(application, builtRepositories, forgeFileStore)
	if err != nil {
		return err
	}
	err = addAblationServices(application, builtRepositories)
	if err != nil {
		return err
	}
	err = addWaveNineServices(application, builtRepositories)
	if err != nil {
		return err
	}
	addWaveTenServices(application)
	return addWaveTwelveServices(application, builtRepositories, forgeFileStore)
}

// RepositorySet holds every repository, built once and shared by every service that needs it.
// Later wire specs add one field per new repository.
type RepositorySet struct {
	projectRepository types.ProjectRepository
	// lockingForgeFileStore is the .forge store with the lock that protects state.json between Forge processes.
	lockingForgeFileStore types.LockingFileStore
	// forgeIndexRepository reads and writes FORGE.md in the project store.
	forgeIndexRepository types.ForgeIndexRepository
	// credentialsRepository holds the user's OpenRouter key in .forge/credentials.json (ADR 0008).
	credentialsRepository   types.CredentialsRepository
	projectConfigRepository types.ProjectConfigRepository
	auditRepository         types.AuditRepository
	intentRepository        types.IntentRepository
	savedAnswersRepository  types.SavedAnswersRepository
	rubricRepository        types.RubricRepository
	specRepository          types.SpecRepository
	eventRepository         types.EventRepository
	eventTextRepository     types.EventTextRepository
	runSummaryRepository    types.RunSummaryRepository
	runProofRepository      types.RunProofRepository
	sessionRepository       types.SessionRepository
	profileRepository       types.ProfileRepository
	// Wave 2: research uses the .forge store, recipes are embedded, locks use the project store.
	researchRepository types.ResearchRepository
	recipeRepository   types.RecipeRepository
	lockRepository     types.LockRepository
	// Wave 4: research progress and the page cache use the .forge store.
	facetProgressRepository types.FacetProgressRepository
	pageCacheRepository     types.PageCacheRepository
	answerRepository        types.ResearchAnswerRepository
	// Slice 29: the project's own earlier workflows for template matching.
	earlierWorkflowRepository types.EarlierWorkflowRepository
	// Wave 5: design variants, eval sets and simulation output.
	variantRepository    types.VariantRepository
	evalRepository       types.EvalRepository
	simulationRepository types.SimulationRepository
	// Wave 6: traceability, holistic judge, acceptance, reports, deployments, runs and approvals.
	traceabilityRepository  types.TraceabilityRepository
	holisticJudgeRepository types.HolisticJudgeRepository
	acceptanceRepository    types.AcceptanceRepository
	forgeReportRepository   types.ReportRepository // reports under .forge
	projectReportRepository types.ReportRepository // reports written into the project
	deploymentRepository    types.DeploymentRepository
	runRepository           types.RunRepository
	approvalRepository      types.ApprovalRepository
	// Wave 7: monitors, regression fixtures, versions and recipe promotion.
	alertRepository             types.AlertRepository
	regressionFixtureRepository types.RegressionFixtureRepository
	versionRepository           types.VersionRepository
	proposalRepository          types.ProposalRepository
	projectEvidenceRepository   types.ProjectEvidenceRepository
	// Wave 8: blocked reports of the fix loop and ForgeBench run folders.
	blockedReportRepository types.BlockedReportRepository
	benchRunRepository      types.BenchRunRepository
	// Wave 9: A/B comparison results of ForgeBench.
	abResultRepository types.ABResultRepository
	// Wave 12: failure notifications, live probe records, data handling records and bench contributions.
	notificationRepository      types.NotificationRepository
	liveProbeRepository         types.LiveProbeRepository
	dataHandlingRepository      types.DataHandlingRepository
	benchContributionRepository types.BenchContributionRepository
}

// NewRepositorySet builds every repository. Most use the .forge store; the lock repository uses the project store.
func NewRepositorySet(forgeFileStore types.FileStore, projectFileStore types.FileStore, runID ...string) RepositorySet {
	workRunID := sharedrepositories.NormalizeRunID("")
	if len(runID) > 0 {
		workRunID = sharedrepositories.NormalizeRunID(runID[0])
	}
	return RepositorySet{
		projectRepository:       sharedrepositories.NewProjectRepository(forgeFileStore),
		lockingForgeFileStore:   storage.AsLockingFileStore(forgeFileStore),
		forgeIndexRepository:    sharedrepositories.NewForgeIndexRepository(projectFileStore),
		credentialsRepository:   sharedrepositories.NewCredentialsRepository(storage.AsSecretFileStore(forgeFileStore)),
		projectConfigRepository: sharedrepositories.NewProjectConfigRepository(forgeFileStore),
		auditRepository:         sharedrepositories.NewAuditRepository(forgeFileStore),
		intentRepository:        intakerepositories.NewIntentRepository(forgeFileStore),
		savedAnswersRepository:  intakerepositories.NewSavedAnswersRepository(forgeFileStore),
		rubricRepository:        intakerepositories.NewRubricRepository(projectFileStore),
		specRepository:          designrepositories.NewSpecRepository(forgeFileStore, workRunID),
		eventRepository:         sharedrepositories.NewEventRepository(forgeFileStore, workRunID),
		eventTextRepository:     sharedrepositories.NewEventTextRepository(forgeFileStore),
		runSummaryRepository:    sharedrepositories.NewRunSummaryRepository(forgeFileStore),
		runProofRepository:      verifyrepositories.NewRunProofRepository(forgeFileStore),
		sessionRepository:       sharedrepositories.NewSessionRepository(forgeFileStore),
		profileRepository:       sharedrepositories.NewProfileRepository(forgeFileStore, assets.ProfileFiles),

		researchRepository: researchrepositories.NewResearchRepository(forgeFileStore, workRunID),
		recipeRepository:   intakerepositories.NewRecipeRepository(assets.RecipeFiles, assets.RecipeLibraryDirectory),
		lockRepository:     sharedrepositories.NewLockRepository(projectFileStore),

		facetProgressRepository:   researchrepositories.NewFacetProgressRepository(forgeFileStore, workRunID),
		pageCacheRepository:       researchrepositories.NewPageCacheRepository(forgeFileStore),
		answerRepository:          researchrepositories.NewResearchAnswerRepository(forgeFileStore, workRunID),
		earlierWorkflowRepository: researchrepositories.NewEarlierWorkflowRepository(forgeFileStore),

		variantRepository:    designrepositories.NewVariantRepository(forgeFileStore, workRunID),
		evalRepository:       verifyrepositories.NewEvalRepository(projectFileStore, forgeFileStore),
		simulationRepository: simulaterepositories.NewSimulationRepository(forgeFileStore, projectFileStore),

		traceabilityRepository:  designrepositories.NewTraceabilityRepository(forgeFileStore, workRunID),
		holisticJudgeRepository: verifyrepositories.NewHolisticJudgeRepository(forgeFileStore),
		acceptanceRepository:    verifyrepositories.NewAcceptanceRepository(forgeFileStore),
		forgeReportRepository:   verifyrepositories.NewReportRepository(forgeFileStore),
		projectReportRepository: verifyrepositories.NewReportRepository(projectFileStore),
		deploymentRepository:    deployrepositories.NewDeploymentRepository(forgeFileStore),
		runRepository:           deployrepositories.NewRunRepository(forgeFileStore),
		approvalRepository:      deployrepositories.NewApprovalRepository(forgeFileStore),

		alertRepository:             monitorrepositories.NewAlertRepository(forgeFileStore),
		regressionFixtureRepository: monitorrepositories.NewRegressionFixtureRepository(forgeFileStore),
		versionRepository:           deployrepositories.NewVersionRepository(forgeFileStore, projectFileStore),
		proposalRepository:          benchrepositories.NewProposalRepository(forgeFileStore),
		projectEvidenceRepository:   benchrepositories.NewProjectEvidenceRepository(benchrepositories.OpenLocalFileStore),

		blockedReportRepository: verifyrepositories.NewBlockedReportRepository(forgeFileStore),
		benchRunRepository:      benchrepositories.NewBenchRunRepository(projectFileStore),
		abResultRepository:      benchrepositories.NewABResultRepository(projectFileStore),

		notificationRepository:      monitorrepositories.NewNotificationRepository(forgeFileStore),
		liveProbeRepository:         deployrepositories.NewLiveProbeRepository(forgeFileStore),
		dataHandlingRepository:      designrepositories.NewDataHandlingRepository(forgeFileStore, workRunID),
		benchContributionRepository: benchrepositories.NewBenchContributionRepository(forgeFileStore),
	}
}

// addProjectServices builds the FORGE.md, project, login and phase services. The project service runs git in the
// absolute project folder; the login service checks keys with OpenRouter.
func addProjectServices(application *App, builtRepositories RepositorySet) error {
	projectDirectory, err := absoluteProjectDirectory(application.Config)
	if err != nil {
		return err
	}
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	application.ForgeIndexService = shared.NewForgeIndexService(builtRepositories.forgeIndexRepository,
		types.ForgeIndexSettings{ForgeFolderPath: shared.ForgeFolderPathFromProjectRoot(projectDirectory, forgeDirectory)},
		application.Logger)
	// The git runner has its own stateless process runner: App.ProcessRunner is built later (D63).
	gitRunner := processadapters.NewGitRunner(processadapters.NewProcessRunner())
	application.ConfigService = shared.NewProjectConfigService(builtRepositories.projectConfigRepository,
		application.Logger, application.CurrentTime)
	application.IntentService = intake.NewIntentService(builtRepositories.intentRepository, application.Logger)
	frameworkFinder := intake.NewFrameworkFinder(application.ConfigService, application.IntentService,
		builtRepositories.credentialsRepository)
	application.ProjectService = shared.NewProjectServiceWithConfig(builtRepositories.projectRepository,
		application.ForgeIndexService, application.ConfigService, gitRunner, projectDirectory, application.Logger, application.CurrentTime)
	err = addModelPriceCatalog(application)
	if err != nil {
		return err
	}
	application.LoginService = shared.NewLoginService(builtRepositories.credentialsRepository,
		openrouteradapters.NewKeyChecker(config.LoadAgentConfig().APIBaseURL), application.ConfigService,
		frameworkFinder, application.ModelPriceCatalog, application.Logger)
	// Other Forge processes may work in the same project, so every change of state.json holds the lock (D102).
	phaseService := shared.NewPhaseService(builtRepositories.projectRepository,
		builtRepositories.auditRepository, application.Logger, application.CurrentTime)
	application.PhaseService = shared.NewLockedPhaseService(phaseService, builtRepositories.lockingForgeFileStore, application.Logger)
	return nil
}

// addModelPriceCatalog builds the price list every cost comes from. It is saved in the person's global Forge folder,
// because prices are the same for every project. Without a home folder it is kept in memory only.
func addModelPriceCatalog(application *App) error {
	var globalFileStore types.FileStore = storage.NewMemoryFileStore()
	globalForgeDirectory := config.LoadMemoryConfig().GlobalForgeDirectory
	if globalForgeDirectory != "" {
		globalFileStore = storage.NewLocalFileStore(globalForgeDirectory)
	}
	var priceFetcher types.ModelPriceFetcher // nil turns downloads off
	priceConfig := config.LoadModelPriceConfig()
	if priceConfig.APIBaseURL != "" {
		priceFetcher = openrouteradapters.NewModelPriceFetcher(priceConfig.APIBaseURL)
	}
	modelPriceCatalog, err := shared.NewModelPriceService(priceFetcher, sharedrepositories.NewModelPriceRepository(globalFileStore),
		assets.ModelPricesJSON, application.CurrentTime, application.Logger)
	if err != nil {
		return sharederrors.NewErrBuildingApplication(modelPricesPart, err)
	}
	application.ModelPriceCatalog = modelPriceCatalog
	return nil
}

// useLiveLogin sets where the user's OpenRouter key is read from. A candidate App (sharedAdapters given) uses the
// live project's login and folder, because `forge login` saves the key in the live forge folder only.
func useLiveLogin(application *App, sharedAdapters *types.AgentAdapters) error {
	if sharedAdapters != nil {
		application.LoginService = sharedAdapters.LoginService
		application.CredentialsDirectory = sharedAdapters.CredentialsDirectory
		return nil
	}
	credentialsDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	application.CredentialsDirectory = credentialsDirectory
	return nil
}

// useLiveProjectOutputs makes a candidate App read and tell the live project what only the live project has: its FORGE.md
// and the place that shows the progress of an install.
func useLiveProjectOutputs(application *App, sharedAdapters *types.AgentAdapters) {
	useLiveForgeIndex(application, sharedAdapters)
	useLiveInstallNotices(application, sharedAdapters)
}

// useLiveForgeIndex makes a candidate App's agents read the live project's FORGE.md (D91). It changes nothing for the
// live App or for shared adapters without a ForgeIndexService (D96).
func useLiveForgeIndex(application *App, sharedAdapters *types.AgentAdapters) {
	if sharedAdapters == nil || sharedAdapters.ForgeIndexService == nil {
		return
	}
	application.ForgeIndexService = sharedAdapters.ForgeIndexService
}

// useLiveInstallNotices makes a candidate App show the progress of an install where the live project shows it.
func useLiveInstallNotices(application *App, sharedAdapters *types.AgentAdapters) {
	if sharedAdapters != nil {
		application.installNoticeSink = sharedAdapters.InstallNoticeSink
	}
}

// wrapPhaseServiceToGrowForgeIndex makes the live App's completed phases grow FORGE.md. A candidate App
// (sharedAdapters given) keeps its PhaseService unwrapped, so it never adds index points to any FORGE.md (D91).
// It runs before addEventLogService, so every later service reads the wrapped PhaseService (D98).
func wrapPhaseServiceToGrowForgeIndex(application *App, sharedAdapters *types.AgentAdapters) {
	if sharedAdapters != nil {
		return
	}
	application.PhaseService = shared.NewForgeIndexingPhaseService(application.PhaseService,
		application.ForgeIndexService, application.Logger)
}

// addBuildCostRecorder sets who counts the model calls: the PhaseService of this App, and for a candidate App
// (sharedAdapters given) also the one of the live project. It needs the PhaseService without events.
func addBuildCostRecorder(application *App, sharedAdapters *types.AgentAdapters) {
	application.buildCostRecorder = application.PhaseService
	if sharedAdapters != nil && sharedAdapters.BuildCostRecorder != nil {
		application.buildCostRecorder = shared.NewCandidateCostRecorder(sharedAdapters.BuildCostRecorder, application.PhaseService)
	}
}

// addContractServices builds the intent and spec services.
func addContractServices(application *App, builtRepositories RepositorySet) {
	application.SpecService = design.NewSpecService(builtRepositories.specRepository, application.Logger)
	application.SecretEnvFileService = newSecretEnvFileService(application, application.Logger)
}

// newSecretEnvFileService builds the service that reads and writes .env. The failure logger gets its failures.
func newSecretEnvFileService(application *App, failureLogger *slog.Logger) types.SecretEnvFileService {
	return build.NewSecretEnvFileService(application.SpecService,
		buildrepositories.NewSecretEnvFileRepository(storage.AsSecretFileStore(application.ProjectFileStore)),
		types.SecretEnvFileSettings{BaseEnvironment: os.Environ()}, failureLogger)
}

// addEventLogService builds the event log, then makes PhaseService report its phases to it. It needs PhaseService, so
// it runs after addProjectServices. The log itself keeps the PhaseService without events: it adds costs while it
// writes an event, and must never start a second event inside the first.
func addEventLogService(application *App, builtRepositories RepositorySet) error {
	if application.EventRunID == "" {
		eventRunID, err := shared.NewPolicyRunID(application.CurrentTime())
		if err != nil {
			return sharederrors.NewErrBuildingApplication(eventRunIDPart, err)
		}
		application.EventRunID = eventRunID
	}
	eventLogService := shared.NewEventLogService(builtRepositories.eventRepository,
		builtRepositories.sessionRepository, application.buildCostRecorder, scannerEventRedactor{scanner: application.SecretScanner},
		builtRepositories.eventTextRepository, application.Logger, application.CurrentTime, application.EventRunID)
	// Every later service writes through the observed log, so the agent's TUI can show their progress (ADR 0009).
	application.EventObserver = shared.NewObservedEventLogService(eventLogService, scannerEventRedactor{scanner: application.SecretScanner})
	application.EventLogService = application.EventObserver
	phaseServiceWithEvents := shared.NewEventEmittingPhaseService(application.PhaseService, application.EventLogService,
		application.EventLogService, application.eventRunID, application.CurrentTime)
	application.PhaseService = phaseServiceWithEvents
	application.PhaseRuns = phaseServiceWithEvents
	return nil
}

// eventRunID returns the run id of the events that no agent run owns.
func (application *App) eventRunID() string {
	return application.EventRunID
}

// promptContext gives judge-using services the signed intent and PhaseService for task cards and thinking levels.
func (application *App) promptContext() types.JudgePromptContext {
	return types.JudgePromptContext{IntentService: application.IntentService, PhaseService: application.PhaseService}
}

// addFrameworkCheck makes every stage compare config.json, the files of the stage and the product itself with the signed
// contract, at its start and its end. It runs before the stage services are built, so they all read the checked
// PhaseService.
func addFrameworkCheck(application *App, builtRepositories RepositorySet) {
	evidenceSource := compiletarget.NewFrameworkEvidenceSource(newFrameworkEvidenceDependencies(application, builtRepositories))
	application.FrameworkChangeService = intake.NewFrameworkChangeServiceWithEvidence(types.IntakeDependencies{
		PhaseService: application.PhaseService, IntentService: application.IntentService,
		IntentRepository: builtRepositories.intentRepository, EventSink: application.EventLogService,
		Config: application.ConfigService, SpecRepository: builtRepositories.specRepository,
		EventRepository: builtRepositories.eventRepository,
	}, application.Logger, application.CurrentTime, evidenceSource)
	application.uncheckedPhaseService = application.PhaseService
	application.PhaseService = intake.NewFrameworkCheckedPhaseService(application.PhaseService, application.FrameworkChangeService)
	intake.SetFrameworkCheckPhaseService(application.FrameworkChangeService, application.PhaseService)
}

// newFrameworkEvidenceDependencies says where the framework check reads its evidence. The compile and spec services are
// built later, so the functions look them up when a stage is checked.
func newFrameworkEvidenceDependencies(application *App, builtRepositories RepositorySet) compiletarget.FrameworkEvidenceDependencies {
	return compiletarget.FrameworkEvidenceDependencies{
		ProjectStore:            application.ProjectFileStore,
		DeploymentRepository:    builtRepositories.deploymentRepository,
		IntentRepository:        builtRepositories.intentRepository,
		SpecRepository:          builtRepositories.specRepository,
		ResearchRepository:      builtRepositories.researchRepository,
		FacetProgressRepository: builtRepositories.facetProgressRepository,
		SignedFramework: func() (string, error) {
			intent, err := builtRepositories.intentRepository.FindIntent()
			if err != nil {
				return "", err
			}
			return intake.FrameworkOf(intent)
		},
		SpecHash: func() (string, error) {
			spec, err := application.SpecService.GetSpec(designmodels.DefaultSpecPath)
			if err != nil {
				return "", err
			}
			return application.SpecService.SpecHash(spec)
		},
		CompileTargetNames: func() []string { return application.CompileService.TargetNames() },
		SpecBuildChecker:   func() types.SpecBuildChecker { return application.SpecBuildChecker },
		BuildHasPassed: func() (bool, error) {
			state, err := application.uncheckedPhaseService.CurrentState()
			if err != nil {
				return false, err
			}
			return state.Phases[sharedmodels.PhaseBuild].Status == sharedmodels.PhaseStatusPassed, nil
		},
	}
}

// addAgentServices builds the event log that every agent writes to, the framework check of every stage, the profile
// service and the tool-call gate. The framework check wraps the PhaseService with events, so a stage that the check
// refuses never reports phase_started.
func addAgentServices(application *App, builtRepositories RepositorySet) error {
	if err := addEventLogService(application, builtRepositories); err != nil {
		return err
	}
	addFrameworkCheck(application, builtRepositories)
	toolGateSettings, err := newToolGateSettings(application.Config)
	if err != nil {
		return err
	}
	// Builder-side prompts carry FORGE.md; the wrap is here, before the tool gate reads ProfileService (D80).
	// Every profile then uses the model `forge login` saved (D1695).
	application.LoginModel = savedLoginModel(builtRepositories.credentialsRepository)
	application.readHelperModel = func() string {
		return HelperModelName(savedLoginModel(builtRepositories.credentialsRepository))
	}
	application.ProfileService = shared.NewLoginModelProfileService(shared.NewForgeIndexProfileService(
		shared.NewProfileService(builtRepositories.profileRepository, application.Logger),
		application.ForgeIndexService, application.Logger), builtRepositories.credentialsRepository, application.ConfigService)
	application.ToolGateService = shared.NewToolGateService(application.ProfileService, toolGateSettings,
		shared.ResolveExistingPath, application.Logger)
	return nil
}

// newToolGateSettings makes both folders absolute, because the gate denies every call otherwise.
func newToolGateSettings(appConfig types.Config) (types.ToolGateSettings, error) {
	absoluteProjectDirectory, err := filepath.Abs(appConfig.ProjectDirectory)
	if err != nil {
		return types.ToolGateSettings{}, sharederrors.NewErrBuildingApplication(config.ProjectDirectoryEnvName, err)
	}
	absoluteForgeDirectory, err := filepath.Abs(appConfig.ForgeDirectory)
	if err != nil {
		return types.ToolGateSettings{}, sharederrors.NewErrBuildingApplication(config.ForgeDirectoryEnvName, err)
	}
	return types.ToolGateSettings{
		ProjectDirectory: absoluteProjectDirectory,
		ForgeDirectory:   absoluteForgeDirectory,
	}, nil
}

// scannerEventRedactor lets the event log redact with the secret scanner (D05).
type scannerEventRedactor struct {
	scanner types.SecretScanner
}

// RedactText replaces every literal secret in text with the redaction marker.
func (redactor scannerEventRedactor) RedactText(text string) string {
	return shared.RedactText(text, redactor.scanner)
}

// addLintService builds the L0 lint service with the post-build test index (S84). Before the build it lints like S12.
func addLintService(application *App, builtRepositories RepositorySet) {
	application.SpecLintService = newTestIndexedLintService(application, builtRepositories,
		NewLintRules(application.CostService, application.SecretScanner, application.SpecBuildChecker))
}

// newTestIndexedLintService is the one place that calls S84's constructor, for the live and the no-research rule lists.
func newTestIndexedLintService(application *App, builtRepositories RepositorySet, lintRules []types.Rule) types.SpecLintService {
	trajectorySource := verify.NewEventLogTrajectorySource(builtRepositories.eventRepository, application.SpecService)
	return verify.NewTestIndexedSpecLintService(builtRepositories.specRepository, builtRepositories.intentRepository,
		builtRepositories.researchRepository, lintRules, application.CurrentTime, application.Logger,
		verify.NewLintBuildStateReader(application.PhaseService), application.ProjectFileStore,
		builtRepositories.evalRepository, trajectorySource)
}

// addCostService builds the cost service on the model price catalog and the embedded estimates (S22).
func addCostService(application *App) error {
	costService, err := shared.NewCostServiceWithModelPrices(assets.ModelPricesJSON, application.ModelPriceCatalog, application.CurrentTime)
	if err != nil {
		return sharederrors.NewErrBuildingApplication(modelPricesPart, err)
	}
	application.CostService = costService
	return nil
}

// NewLintRules lists every L0 rule in rule-id order (D01). Each wire spec appends its wave's rules here.
func NewLintRules(costService types.CostService, secretScanner types.SecretScanner, buildChecker types.SpecBuildChecker) []types.Rule {
	return []types.Rule{
		lintrules.NewDAGRule(),                         // L0-01 (S12)
		lintrules.NewBindingsRule(),                    // L0-02 (S12)
		lintrules.NewExternalWriteRule(),               // L0-03 (S23)
		lintrules.NewAutonomyGateRule(),                // L0-04 (S23)
		lintrules.NewLiteralSecretsRule(secretScanner), // L0-05 (S23)
		lintrules.NewRateLimitClaimRule(),              // L0-06 (S23)
		lintrules.NewTraceabilityRule(),                // L0-07 (S23)
		lintrules.NewCostBudgetRule(costService),       // L0-08 (S22)
		lintrules.NewDataEgressRule(),                  // L0-09 (S23)
		lintrules.NewConcreteSourceRule(),              // L0-10 (feature 012, slice 25)
		lintrules.NewTargetSupportedRule(),             // L0-11 (feature 012, slice 16)
		lintrules.NewApprovalPayloadRule(),             // L0-12 (feature 012, slice 25)
		lintrules.NewFailureRouteRule(),                // L0-13 (feature 012, slice 25)
		lintrules.NewTestDataRule(),                    // L0-14 (feature 012, slice 25)
		lintrules.NewTriggerOutputRule(),               // L0-15 (feature 012, slice 25)
		lintrules.NewTruthfulEffectsRule(),             // L0-16 (feature 012, slice 25)
		lintrules.NewCanBeBuiltRule(buildChecker),      // L0-17 (feature 012)
		lintrules.NewFieldFormatsRule(),                // L0-18 (S07 step 4)
	}
}

// addRecipeService builds the recipe library service.
func addRecipeService(application *App, builtRepositories RepositorySet) {
	application.RecipeService = intake.NewRecipeService(builtRepositories.recipeRepository,
		builtRepositories.lockRepository, application.Logger)
}

// addAgentAdapters copies the shared adapters when given (candidate App), else builds the process runner, the
// core and the judge. It needs ToolGateService and ProfileService, so it runs after addAgentServices.
// A bad setting becomes a stand-in adapter (D03).
func addAgentAdapters(application *App, builtRepositories RepositorySet, sharedAdapters *types.AgentAdapters) {
	if sharedAdapters != nil {
		application.ProcessRunner = sharedAdapters.ProcessRunner
		application.CoreAdapter = shared.NewToolLimitCoreAdapter(sharedAdapters.CoreAdapter)
		application.JudgeAdapter = sharedAdapters.JudgeAdapter
		return
	}
	application.ProcessRunner = processadapters.NewProcessRunner()
	coreAdapter, err := newCoreAdapter(application, builtRepositories)
	if err != nil {
		coreAdapter = unavailableCoreAdapter{reason: err}
	}
	application.CoreAdapter = coreAdapter
	judgeAdapter, err := newJudgeAdapter(application)
	if err != nil {
		judgeAdapter = judgeadapters.NewEventEmittingJudgeAdapter(unavailableJudgeAdapter{reason: err},
			eventadapters.ModelProviderUnavailable, application.EventLogService, application.CurrentTime)
	}
	application.JudgeAdapter = judgeAdapter
}

// newCoreAdapter reads the core settings and builds the core named by FORGE_CORE. Every run of a sidecar core is priced
// from its tokens and the model price catalog.
func newCoreAdapter(application *App, builtRepositories RepositorySet) (types.ClosableCoreAdapter, error) {
	coreConfig, err := config.LoadCoreConfig()
	if err != nil {
		return nil, err
	}
	sidecarConfig, err := config.LoadSidecarConfig()
	if err != nil {
		return nil, err
	}
	// The cost records are read at the address of the chat calls, so the key goes to no other place.
	generationCostReader := openrouteradapters.NewGenerationCostReader(config.LoadAgentConfig().APIBaseURL,
		application.LoginService.SavedOpenRouterAPIKey, openrouteradapters.GenerationCostRetryInterval, openrouteradapters.GenerationCostRequestLimit)
	runUsagePricer := shared.NewRunUsagePricer(shared.NewRunCostService(application.CostService),
		builtRepositories.sessionRepository, generationCostReader, application.EventLogService, application.Logger, application.CurrentTime)
	coreAdapter, err := adapters.NewPricedCoreAdapterFromConfig(coreConfig, sidecarConfig, application.ToolGateService,
		application.LoginService.SavedOpenRouterAPIKey, runUsagePricer, application.Logger)
	if err != nil {
		return nil, err
	}
	return shared.NewToolLimitCoreAdapter(coreAdapter), nil
}

// newJudgeAdapter reads the judge settings and builds the judge named by FORGE_JUDGE.
func newJudgeAdapter(application *App) (types.JudgeAdapter, error) {
	judgeConfig, err := config.LoadJudgeConfig()
	if err != nil {
		return nil, err
	}
	judgeProfile, err := application.ProfileService.GetProfile(sharedmodels.ProfileJudge)
	if err != nil {
		return nil, err
	}
	reportedCore := func(core types.CoreAdapter, profile sharedmodels.AgentProfile, sink types.EventSink) types.JudgeAdapter {
		inner := judgeadapters.NewCoreJudgeAdapter(core, profile, sink)
		return shared.NewThinkingFallbackJudge(inner, profile.Model, sink, application.CurrentTime, application.PhaseService, application.Logger)
	}
	return adapters.NewJudgeAdapterFromConfigWithCoreJudge(judgeConfig, application.ProcessRunner, application.CoreAdapter,
		*judgeProfile, application.EventLogService, application.CurrentTime, reportedCore)
}

// unavailableCoreAdapter stands in for a core whose settings are wrong; every call returns that error.
type unavailableCoreAdapter struct {
	reason error
}

// Run returns the setting error.
func (adapter unavailableCoreAdapter) Run(ctx context.Context, request types.AgentRunRequest,
	sink types.EventSink) (types.AgentRunResult, error) {
	return types.AgentRunResult{}, adapter.reason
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
func (adapter unavailableJudgeAdapter) Judge(ctx context.Context, request types.JudgeRequest) (types.JudgeResult, error) {
	return types.JudgeResult{}, adapter.reason
}

// addSlotEngine loads the embedded intent slot catalog and builds the slot engine (S25). The framework question's
// default is the framework `forge login` saved, so it needs LoginService.
func addSlotEngine(application *App) error {
	catalog, err := intake.LoadIntentSlotCatalog(assets.IntentSlotsYAML)
	if err != nil {
		return sharederrors.NewErrBuildingApplication(intentSlotCatalogPart, err)
	}
	application.SlotEngine = intake.NewSlotEngine(intake.WithFrameworkDefault(catalog, application.LoginService.SavedFramework()))
	return nil
}

// addUsePolicyService builds the use-policy classifier. It needs CoreAdapter and EventLogService,
// so it runs after addAgentAdapters. Its run needs an absolute working directory (S24, S17 R04; D11).
func addUsePolicyService(application *App) error {
	workingDirectory, err := filepath.Abs(application.Config.ProjectDirectory)
	if err != nil {
		return sharederrors.NewErrBuildingApplication(config.ProjectDirectoryEnvName, err)
	}
	application.AbsoluteProjectDirectory = workingDirectory
	usePolicySettings := types.UsePolicySettings{
		RulesJSON:         assets.UsePolicyRulesJSON,
		VerdictSchemaJSON: assets.UsePolicyVerdictSchemaJSON,
		HelperModel:       application.readHelperModel,
		WorkingDirectory:  workingDirectory,
		PhaseService:      application.PhaseService,
	}
	usePolicySettings.Framework = application.LoginService.SavedFramework()
	application.UsePolicyService = shared.NewUsePolicyService(application.CoreAdapter,
		application.EventLogService, usePolicySettings, application.Logger, application.CurrentTime)
	return nil
}

// HelperModelName returns FORGE_HELPER_MODEL when it is set, else the model `forge login` saved, else the default.
// Every helper call reads it again, so a login during a session counts from the next call on.
// With bad core settings it returns the default model: the core stand-in already fails the first call with that
// setting's error (D05).
func HelperModelName(loginModel string) string {
	if os.Getenv(config.HelperModelEnvName) == "" && loginModel != "" {
		return loginModel
	}
	coreConfig, err := config.LoadCoreConfig()
	if err != nil {
		return config.DefaultHelperModel
	}
	return coreConfig.HelperModel
}

const (
	modelPricesPart       = "model prices"
	eventRunIDPart        = "event run id"
	n8nContainerPart      = "n8n container image"
	intentSlotCatalogPart = "intent slot catalog"

	typeScriptTemplatesPart = "typescript templates"
	compileTargetsPart      = "compile targets"
	designWeightsPart       = "design weights"
	nodeTestTemplatesPart   = "node test templates"
)

// addWaveFourServices builds the wave 4 services (S29-S34) in dependency order.
func addWaveFourServices(application *App, builtRepositories RepositorySet) error {
	projectDirectory := application.AbsoluteProjectDirectory // S28 D11: already absolute
	addIntakeInterviewer(application, builtRepositories, projectDirectory)
	if err := addPythonServices(application, builtRepositories); err != nil {
		return err
	}
	addResearchHelpers(application, builtRepositories, projectDirectory)
	err := addDesignHelpers(application)
	if err != nil {
		return err
	}
	return addCompileService(application)
}

// addSetupCheckService builds the setup check of S11. A bad core or sidecar setting does not stop the App: the
// affected item shows the setting problem when someone runs the check.
func addSetupCheckService(application *App) {
	coreConfig, coreError := config.LoadCoreConfig()
	if coreError != nil {
		coreConfig = types.CoreConfig{Core: os.Getenv(config.CoreEnvName)}
	}
	sidecarConfig, sidecarError := config.LoadSidecarConfig()
	if sidecarError != nil {
		sidecarConfig = types.SidecarConfig{}
	}
	typeScriptSDKVersion := ""
	if frameworkVersion, err := shared.FrameworkVersionOf("agent-sdk"); err == nil {
		typeScriptSDKVersion = frameworkVersion.Version
	}
	pythonSDKVersion := ""
	if frameworkVersion, err := shared.FrameworkVersionOf("agent-sdk-python"); err == nil {
		pythonSDKVersion = frameworkVersion.Version
	}
	application.SetupCheckService = shared.NewSetupCheckService(types.SetupCheckDependencies{
		LoginService:   application.LoginService,
		PythonFinder:   application.PythonFinder,
		NodeChecker:    compiletarget.NewNodeVersionChecker(application.CheckNodeRunner), // as the build starts node
		Helper:         adapters.NewSetupHelperEnvironment(coreConfig, sidecarConfig, typeScriptSDKVersion, pythonSDKVersion, application.Logger),
		ProcessRunner:  application.ProcessRunner,
		ProgramCommand: program.Executable(),
		Logger:         application.Logger,
	})
}

// addIntakeInterviewer builds the intake interviewer (S29) on S28's slot engine and use-policy service.
func addIntakeInterviewer(application *App, builtRepositories RepositorySet, projectDirectory string) {
	application.SavedAnswerService = intake.NewSavedAnswerServiceWithConfig(builtRepositories.savedAnswersRepository,
		application.ConfigService, application.Logger, application.CurrentTime)
	application.IntakeService = intake.NewIntakeService(types.IntakeDependencies{
		PhaseService: application.PhaseService, UsePolicyService: application.UsePolicyService,
		RecipeService: application.RecipeService, SlotEngine: application.SlotEngine,
		IntentService: application.IntentService, IntentRepository: builtRepositories.intentRepository,
		ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, SavedAnswers: application.SavedAnswerService,
		Config: application.ConfigService, RubricRepository: builtRepositories.rubricRepository,
		PythonFinder: application.PythonFinder, LookPath: application.ProcessRunner.LookPath,
		DeploymentRepository: builtRepositories.deploymentRepository,
	}, types.IntakeSettings{WorkingDirectory: projectDirectory}, application.Logger, application.CurrentTime)
}

// pythonInstallLockFile is the lock of an install, in the Forge folder. It is not inside .venv, which an install empties.
const pythonInstallLockFile = "python-install.lock"

// addPythonServices loads the Python settings and builds the finder and the installer of a product's Python. It runs
// before research, which refuses to start when the chosen framework has no Python.
func addPythonServices(application *App, builtRepositories RepositorySet) error {
	pythonConfig, err := config.LoadPythonConfig()
	if err != nil {
		return sharederrors.NewErrBuildingApplication(config.PythonCommandEnvName, err)
	}
	application.PythonConfig = pythonConfig
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	projectStore := projectStoreWithFullPaths(application)
	pythonFinder := build.NewPythonFinder(types.PythonFinderDependencies{
		ProcessRunner: application.ProcessRunner, ProjectStore: projectStore,
		ForcedCommand: pythonConfig.ForcedCommand, Environment: pythonConfig.InstallEnvironment,
	})
	application.PythonFinder = pythonFinder
	application.ProductEnvironmentService = build.NewProductEnvironmentService(types.ProductEnvironmentDependencies{
		PythonFinder: pythonFinder, ProcessRunner: application.ProcessRunner, ProjectStore: projectStore,
		Config: application.ConfigService, Environment: pythonConfig.InstallEnvironment,
		StartEnvironment: pythonConfig.StartEnvironment,
		SpecService:      application.SpecService, IntentService: application.IntentService,
		EventSink: installNoticeSink(application), CurrentTime: application.CurrentTime,
		DeploymentRepository: builtRepositories.deploymentRepository, Logger: application.Logger,
		InstallLock:      deployadapters.NewFileRunLock(filepath.Join(forgeDirectory, pythonInstallLockFile)),
		InstallLockFile:  filepath.Join(forgeDirectory, pythonInstallLockFile),
		IsProcessRunning: processadapters.IsProcessRunning,
	})
	return nil
}

// installNoticeSink is where the progress of an install goes: an update candidate tells the person of the live project.
func installNoticeSink(application *App) types.EventSink {
	if application.installNoticeSink != nil {
		return application.installNoticeSink
	}
	return application.EventLogService
}

// projectStoreWithFullPaths is the project store with an absolute root, because an environment's python is started by
// its path. Config.ProjectDirectory is "." by default. A store from a test is returned as it is.
func projectStoreWithFullPaths(application *App) types.FileStore {
	if application.ProjectFileStore.RootDirectory() != application.Config.ProjectDirectory {
		return application.ProjectFileStore
	}
	return openLocalFileStore(application.AbsoluteProjectDirectory)
}

// addResearchHelpers builds the facet researcher (S30), the focused researcher (S10) and the quote verifier (S31).
func addResearchHelpers(application *App, builtRepositories RepositorySet, projectDirectory string) {
	webFetcher := webadapters.NewWebFetcher(webadapters.DefaultWebFetcherSettings(version.Version))
	textExtractor := webadapters.NewTextExtractor(nil) // D05: Go extractor until S69 wires the Python sidecar
	redactor := scannerEventRedactor{scanner: application.SecretScanner}
	pageReader := research.NewPageReader(webFetcher, textExtractor, builtRepositories.pageCacheRepository, redactor)
	application.ResearchFacetService = research.NewResearchFacetService(types.ResearchFacetDependencies{
		PhaseService: application.PhaseService, IntentService: application.IntentService,
		ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, ResearchRepository: builtRepositories.researchRepository,
		AnswerRepository:        builtRepositories.answerRepository,
		FacetProgressRepository: builtRepositories.facetProgressRepository,
		ProductPythonGuard:      application.ProductEnvironmentService,
		PageReader:              pageReader,
	}, types.ResearchFacetSettings{WorkingDirectory: projectDirectory}, application.Logger, application.CurrentTime)
	var sharedResearchCache types.SharedResearchCacheRepository
	if globalForgeDirectory := config.LoadMemoryConfig().GlobalForgeDirectory; globalForgeDirectory != "" {
		sharedResearchCache = researchrepositories.NewSharedResearchCacheRepository(storage.NewLocalFileStore(globalForgeDirectory))
	}
	templateMatcher := research.NewTemplateMatchService(builtRepositories.recipeRepository,
		builtRepositories.earlierWorkflowRepository, application.Logger)
	application.FocusedResearcherService = research.NewFocusedResearcherService(types.FocusedResearcherDependencies{
		PhaseService: application.PhaseService, IntentService: application.IntentService,
		ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, ResearchRepository: builtRepositories.researchRepository,
		AnswerRepository: builtRepositories.answerRepository, PageReader: pageReader,
		ProductPythonGuard: application.ProductEnvironmentService, LookupBlocks: lookupBlocksFromCatalogue(),
		FrameworkChangeService: application.FrameworkChangeService, TemplateMatcher: templateMatcher,
		RecipeRepository: builtRepositories.recipeRepository, EarlierWorkflowRepository: builtRepositories.earlierWorkflowRepository,
		SharedCache: sharedResearchCache,
	}, types.FocusedResearcherSettings{WorkingDirectory: projectDirectory,
		HelperModel: application.readHelperModel}, application.Logger, application.CurrentTime)
	application.QuoteVerifierService = research.NewQuoteVerifierService(builtRepositories.researchRepository,
		builtRepositories.pageCacheRepository, webFetcher, textExtractor, application.JudgeAdapter,
		application.EventLogService, types.QuoteVerifierSettings{HelperModel: application.readHelperModel, Redactor: redactor},
		application.Logger, application.CurrentTime, application.promptContext())
}

// lookupBlocksFromCatalogue turns the embedded tested blocks into Go facts for lookup place 1.
func lookupBlocksFromCatalogue() []researchmodels.LookupBlock {
	return research.LookupBlocksFromCatalogue()
}

// addDesignHelpers builds the spec reviewer (S32) and the design scorer (S33).
func addDesignHelpers(application *App) error {
	application.SpecReviewService = design.NewSpecReviewService(application.SpecService,
		application.ProfileService, application.JudgeAdapter, application.Logger, application.CurrentTime,
		application.promptContext())
	designScoringService, err := design.NewDesignScoringService(design.DefaultDesignWeights())
	if err != nil {
		return sharederrors.NewErrBuildingApplication(designWeightsPart, err)
	}
	application.DesignScoringService = designScoringService
	return nil
}

// addCompileService builds the Node runner, the TypeScript target and the compile service (S34).
func addCompileService(application *App) error {
	nodeConfig, err := config.LoadNodeConfig()
	if err != nil {
		return sharederrors.NewErrBuildingApplication(config.NodeCommandEnvName, err)
	}
	application.NodeConfig = nodeConfig
	application.NodeRunner = processadapters.NewNodeRunner(nodeConfig.Command, application.ProcessRunner, application.CurrentTime)
	application.CheckNodeRunner = processadapters.NewCheckNodeRunner(nodeConfig.Command, application.ProcessRunner,
		application.CurrentTime, nodeConfig.CheckEnvironment)
	pythonConfig := application.PythonConfig // loaded in addPythonServices
	compileTargets, err := newCompileTargets(application)
	if err != nil {
		return err
	}
	compileService, err := compiletarget.NewCompileService(application.SpecService, application.IntentService,
		compileTargets, application.ProjectFileStore, openLocalFileStore,
		application.CheckNodeRunner, types.PythonCheckSettings{ProcessRunner: application.ProcessRunner, Command: pythonConfig.Command,
			Environment: pythonConfig.CheckEnvironment, EnvironmentChecker: application.ProductEnvironmentService},
		config.NodeCheckTimeout, application.Logger)
	if err != nil {
		return sharederrors.NewErrBuildingApplication(compileTargetsPart, err)
	}
	application.CompileService = compileService
	application.SpecBuildChecker = compileService
	return nil
}

// newCompileTargets builds every compile target: TypeScript (S34), n8n (S57), the Agent SDK (S58), and the
// python, crewai and langgraph exports (D1671).
func newCompileTargets(application *App) ([]types.CompileTarget, error) {
	typeScriptTarget, err := typescript.NewTarget(assets.TypeScriptTemplateFiles,
		assets.TypeScriptRuntimeFiles, application.SpecService.SpecHash)
	if err != nil {
		return nil, sharederrors.NewErrBuildingApplication(typeScriptTemplatesPart, err)
	}
	n8nTarget, err := n8n.NewTarget(assets.N8nNodeTypesJSON, application.SpecService.SpecHash)
	if err != nil {
		return nil, sharederrors.NewErrBuildingApplication(n8nNodeTypesPart, err)
	}
	agentSDKTarget, err := agentsdk.NewTarget(assets.AgentSDKTemplateFiles, application.SpecService.SpecHash)
	if err != nil {
		return nil, sharederrors.NewErrBuildingApplication(agentSDKTemplatesPart, err)
	}
	compileTargets := []types.CompileTarget{typeScriptTarget, n8nTarget, agentSDKTarget}
	for _, framework := range []string{intakemodels.FrameworkPython, intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph} {
		pythonTarget, err := python.NewTarget(framework, assets.PythonProjectFiles,
			assets.PythonNodeBodyStubTemplate, application.SpecService.SpecHash)
		if err != nil {
			return nil, sharederrors.NewErrBuildingApplication(pythonProjectPart, err)
		}
		compileTargets = append(compileTargets, pythonTarget)
	}
	return compileTargets, nil
}

// openLocalFileStore opens a disk store rooted at directory; compile uses it for --out.
func openLocalFileStore(directory string) types.FileStore {
	return storage.NewLocalFileStore(directory)
}

// addWaveFiveServices builds the wave 5 services (S37-S44). It needs the wave 4 NodeRunner,
// SpecReviewService and DesignScoringService, so it runs after addWaveFourServices.
func addWaveFiveServices(application *App, builtRepositories RepositorySet) error {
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
	if err := addSimulationService(application, builtRepositories, projectDirectory, forgeDirectory); err != nil {
		return err
	}
	return nil
}

// absoluteForgeDirectory returns FORGE_DIR made absolute (S40 and S44 need absolute folders).
func absoluteForgeDirectory(appConfig types.Config) (string, error) {
	forgeDirectory, err := filepath.Abs(appConfig.ForgeDirectory)
	if err != nil {
		return "", sharederrors.NewErrBuildingApplication(config.ForgeDirectoryEnvName, err)
	}
	return forgeDirectory, nil
}

// absoluteProjectDirectory returns FORGE_PROJECT_DIR made absolute, the folder git runs in. It is a third copy of
// this filepath.Abs call (newToolGateSettings, addUsePolicyService); merging them is a later clean-up (D63).
func absoluteProjectDirectory(appConfig types.Config) (string, error) {
	projectDirectory, err := filepath.Abs(appConfig.ProjectDirectory)
	if err != nil {
		return "", sharederrors.NewErrBuildingApplication(config.ProjectDirectoryEnvName, err)
	}
	return projectDirectory, nil
}

// BuilderModelName returns FORGE_BUILDER_MODEL when it is set, else the model `forge login` saved, else the
// default model (also when the core settings are bad).
func BuilderModelName(loginModel string) string {
	if os.Getenv(config.BuilderModelEnvName) == "" && loginModel != "" {
		return loginModel
	}
	coreConfig, err := config.LoadCoreConfig()
	if err != nil {
		return config.DefaultBuilderModel
	}
	return coreConfig.BuilderModel
}

// addGapAndDesignServices builds gap analysis (S37) and design variants (S38).
func addGapAndDesignServices(application *App, builtRepositories RepositorySet) {
	application.GapService = research.NewGapService(newGapDependencies(application, builtRepositories),
		types.GapSettings{WorkingDirectory: application.AbsoluteProjectDirectory}, application.Logger, application.CurrentTime)
	application.DesignService = design.NewDesignService(newDesignDependencies(application, builtRepositories,
		application.SpecLintService))
}

// newGapDependencies returns the parts of the gap service. The no-research gap service (S75) reuses them.
func newGapDependencies(application *App, builtRepositories RepositorySet) types.GapDependencies {
	return types.GapDependencies{
		PhaseService: application.uncheckedPhaseService, IntentService: application.IntentService,
		ResearchRepository: builtRepositories.researchRepository, ProfileService: application.ProfileService,
		CoreAdapter: application.CoreAdapter, EventSink: application.EventLogService,
		FrameworkChangeService: application.FrameworkChangeService,
		AnswerRepository:       builtRepositories.answerRepository, FacetProgressRepository: builtRepositories.facetProgressRepository,
	}
}

// newDesignDependencies returns the parts of the design service with the given lint service. The no-research
// design service (S75) differs only in that lint service.
func newDesignDependencies(application *App, builtRepositories RepositorySet,
	specLintService types.SpecLintService) types.DesignServiceDependencies {
	return types.DesignServiceDependencies{
		PhaseService: application.uncheckedPhaseService, IntentService: application.IntentService,
		ResearchRepository: builtRepositories.researchRepository, SpecService: application.SpecService,
		SpecRepository: builtRepositories.specRepository, VariantRepository: builtRepositories.variantRepository,
		ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, SpecLintService: specLintService,
		LintRules:         NewLintRules(application.CostService, application.SecretScanner, application.SpecBuildChecker), // same rules, same order
		SpecBuildChecker:  application.SpecBuildChecker,
		SpecReviewService: application.SpecReviewService, CostService: application.CostService,
		DesignScoringService: application.DesignScoringService, WorkingDirectory: application.AbsoluteProjectDirectory,
		Logger: application.Logger, Clock: application.CurrentTime, RandomSource: rand.Reader,
		FrameworkChangeService: application.FrameworkChangeService,
		DeploymentRepository:   builtRepositories.deploymentRepository,
		SpecDiffService:        design.NewSpecDiffService(),
	}
}

// addNodeTestServices builds test generation (S39), L1 (S42) and L2 (S43).
func addNodeTestServices(application *App) error {
	testGenerationService, err := build.NewTestGenerationServiceWithExamples(assets.NodeTestTemplateFiles,
		types.CheckExampleSettings{
			CoreAdapter:      application.CoreAdapter,
			Model:            application.readHelperModel,
			Runner:           build.NewTypeScriptCheckExampleRunner(application.CheckNodeRunner, application.AbsoluteProjectDirectory),
			WorkingDirectory: application.AbsoluteProjectDirectory,
		}, application.Logger)
	if err != nil {
		return sharederrors.NewErrBuildingApplication(nodeTestTemplatesPart, err)
	}
	application.TestGenerationService = testGenerationService
	stepTestFileRunner := build.NewNodeTestFileRunner(application.CheckNodeRunner, application.ProjectFileStore,
		build.DefaultNodeTestFileRunnerSettings())
	pythonStepTestRunner := processadapters.NewCheckNodeRunner(application.PythonConfig.Command, application.ProcessRunner,
		application.CurrentTime, application.PythonConfig.CheckEnvironment)
	application.L1RunnerService = build.NewL1RunnerServiceWithPython(application.SpecService, stepTestFileRunner,
		pythonStepTestRunner, application.ProductEnvironmentService, build.DefaultL1RunnerSettings(), application.Logger)
	// An edge test may call the model like a model eval does, so it keeps Forge's whole environment.
	edgeTestFileRunner := build.NewNodeTestFileRunner(application.NodeRunner, application.ProjectFileStore,
		build.DefaultNodeTestFileRunnerSettings())
	pythonRunner := processadapters.NewNodeRunner(application.PythonConfig.Command, application.ProcessRunner, application.CurrentTime)
	application.EdgeTestService = build.NewEdgeTestServiceWithPython(application.SpecService, edgeTestFileRunner,
		pythonRunner, application.ProductEnvironmentService, application.ProjectFileStore,
		build.DefaultEdgeTestSettings(), application.Logger)
	return nil
}

// addEvalServices builds LLM node evals (S40) and agent trajectory evals (S41).
func addEvalServices(application *App, builtRepositories RepositorySet, projectDirectory string, forgeDirectory string) {
	evalSetGenerator := verify.NewEvalSetGenerator(application.CoreAdapter, application.Logger, application.EventLogService,
		application.CurrentTime, application.PhaseService)
	application.LLMEvalService = verify.NewLLMEvalService(application.SpecService,
		builtRepositories.intentRepository, builtRepositories.researchRepository, builtRepositories.evalRepository,
		evalSetGenerator, application.NodeRunner, application.JudgeAdapter,
		types.LLMEvalSettings{ProjectDirectory: projectDirectory, ForgeDirectory: forgeDirectory,
			CredentialsDirectory: application.CredentialsDirectory, GoldenCaseModel: BuilderModelName(application.LoginModel),
			ProductEnvironmentChecker: application.ProductEnvironmentService},
		application.Logger, application.CurrentTime, application.promptContext())
	application.TrajectoryEvalService = verify.NewTrajectoryEvalService(application.SpecService,
		builtRepositories.intentRepository, verify.NewEventLogTrajectorySource(builtRepositories.eventRepository, application.SpecService),
		application.JudgeAdapter, application.Logger, application.promptContext())
}

// addSimulationService builds the L3 simulation service (S44). The pinned n8n container image version comes from
// versions.json; a missing version is a startup error, never a hardcoded fallback.
func addSimulationService(application *App, builtRepositories RepositorySet, projectDirectory string, forgeDirectory string) error {
	n8nVersion, versionErr := shared.FrameworkVersionOf("n8n")
	if versionErr != nil {
		return sharederrors.NewErrBuildingApplication(n8nContainerPart, versionErr)
	}
	if strings.TrimSpace(n8nVersion.Version) == "" {
		return sharederrors.NewErrBuildingApplication(n8nContainerPart, sharederrors.NewErrFrameworkVersionMissing("n8n", nil))
	}
	n8nImage := processadapters.DescribeN8nImage(n8nVersion.Version)
	n8nContainer := processadapters.NewN8nContainerRunner(application.ProcessRunner, n8nImage)
	application.N8nImageService = simulate.NewN8nImageService(processadapters.NewN8nImageInstaller(application.ProcessRunner, n8nImage),
		application.IntentService, application.Logger)
	proofService := simulate.NewProofService(types.ProofDependencies{
		SpecService: application.SpecService, IntentService: application.IntentService,
		NodeRunner: application.CheckNodeRunner, ProductEnvironmentChecker: application.ProductEnvironmentService,
		ProjectFileStore: application.ProjectFileStore,
		N8nContainer:     n8nContainer,
	}, types.ProofSettings{ProjectDirectory: projectDirectory}, application.Logger, application.CurrentTime)
	application.SimulationService = simulate.NewSimulationService(types.SimulationDependencies{
		PhaseService: application.PhaseService, SpecService: application.SpecService,
		IntentService: application.IntentService, SimulationRepository: builtRepositories.simulationRepository,
		NodeRunner: application.NodeRunner, SecretEnvFileService: application.SecretEnvFileService,
		EventSink: application.EventLogService, EventRunID: application.eventRunID,
		FrameworkChangeService:    application.FrameworkChangeService,
		ProductEnvironmentChecker: application.ProductEnvironmentService,
		ProofService:              proofService,
		ProjectFileStore:          application.ProjectFileStore,
		N8nContainer:              n8nContainer,
		RunProofRepository:        builtRepositories.runProofRepository,
	}, types.SimulationSettings{ProjectDirectory: projectDirectory, StateDirectory: forgeDirectory,
		RandomSource: rand.Reader, NodeCommand: application.NodeConfig.Command,
		FallbackPythonProgram: application.PythonConfig.ForcedCommand}, application.Logger, application.CurrentTime)
	return nil
}

// addWaveSixServices builds the wave 6 services (S46-S52). Build needs S45's test services.
func addWaveSixServices(application *App, builtRepositories RepositorySet, forgeFileStore types.FileStore) error {
	projectDirectory := application.AbsoluteProjectDirectory // S28 D11: already absolute
	addBuildService(application, builtRepositories, projectDirectory)
	addVerificationHelpers(application, builtRepositories)
	addAcceptanceAndReport(application, builtRepositories, forgeFileStore)
	return addDeployServices(application, builtRepositories, forgeFileStore, projectDirectory)
}

// addBuildService builds the node-by-node build orchestrator (S46) and its framework export step (D1671).
func addBuildService(application *App, builtRepositories RepositorySet, projectDirectory string) {
	buildSettings := types.BuildSettings{ProjectDirectory: projectDirectory, RandomSource: rand.Reader,
		PythonCheckEnvironment: application.PythonConfig.CheckEnvironment}
	exportService := build.NewFrameworkExportService(types.FrameworkExportDependencies{
		CompileService: application.CompileService, ProfileService: application.ProfileService,
		CoreAdapter: application.CoreAdapter, EventSink: application.EventLogService,
		ProjectFileStore: application.ProjectFileStore, PhaseService: application.PhaseService,
	}, buildSettings, application.Logger, application.CurrentTime)
	pythonRunner := processadapters.NewNodeRunner(application.PythonConfig.Command, application.ProcessRunner, application.CurrentTime)
	buildDependencies := types.BuildDependencies{
		PhaseService: application.PhaseService, SpecService: application.SpecService,
		IntentService: application.IntentService, ProfileService: application.ProfileService,
		CompileService: application.CompileService, TestGenerationService: application.TestGenerationService,
		L1RunnerService: application.L1RunnerService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, EventRunID: application.eventRunID, ProjectFileStore: application.ProjectFileStore,
		DeploymentRepository: builtRepositories.deploymentRepository, ExportService: exportService,
		SecretEnvFileService:      application.SecretEnvFileService,
		ProductEnvironmentService: application.ProductEnvironmentService,
		PythonRunner:              pythonRunner,
		NodeRunner:                application.CheckNodeRunner,
		SpecRepairService:         application.DesignService,
		RepairPrompter:            shared.NoPersonPrompter{},
		ConfigService:             application.ConfigService,
	}
	buildDependencies.CauseChooser = build.NewSmallModelCauseChooser(application.CoreAdapter, application.ProfileService, projectDirectory, application.Logger,
		build.SmallModelCauseChooserOptions{EventSink: application.EventLogService, PhaseService: application.PhaseService,
			CurrentTime: application.CurrentTime, RandomSource: rand.Reader})
	buildDependencies.BuildStrategies = build.NewBuildStrategies(buildDependencies, buildSettings, application.Logger, application.CurrentTime)
	application.BuildService = build.NewBuildService(buildDependencies, buildSettings, application.Logger, application.CurrentTime)
}

// addVerificationHelpers builds traceability (S47), the holistic judge (S48) and spec diff (S52).
func addVerificationHelpers(application *App, builtRepositories RepositorySet) {
	application.TraceabilityService = design.NewTraceabilityService(application.IntentService,
		application.SpecService, builtRepositories.researchRepository, builtRepositories.traceabilityRepository,
		application.Logger)
	humanLabelSource := verify.NewAcceptanceHumanLabelSource(builtRepositories.acceptanceRepository)
	application.HolisticJudgeService = verify.NewHolisticJudgeService(application.IntentService,
		builtRepositories.researchRepository,
		simulate.NewSecretHidingReader(builtRepositories.simulationRepository, application.SecretEnvFileService),
		builtRepositories.holisticJudgeRepository, humanLabelSource,
		application.JudgeAdapter, application.Logger, application.CurrentTime, application.promptContext())
	application.SpecDiffService = design.NewSpecDiffService()
}

// addAcceptanceAndReport builds acceptance sampling (S49) and the HTML report (S50).
func addAcceptanceAndReport(application *App, builtRepositories RepositorySet, forgeFileStore types.FileStore) {
	application.AcceptanceService = verify.NewAcceptanceService(application.PhaseService,
		builtRepositories.forgeReportRepository,
		simulate.NewSecretHidingReader(builtRepositories.simulationRepository, application.SecretEnvFileService),
		builtRepositories.acceptanceRepository,
		application.SecretScanner, application.FrameworkChangeService, application.Logger, application.CurrentTime)
	application.ReportRenderService = monitor.NewReportRenderServiceWithDiagram(builtRepositories.forgeReportRepository,
		builtRepositories.projectReportRepository, forgeFileStore, application.ProjectFileStore,
		application.SecretScanner, application.Logger, application.SpecService, application.SpecDiagramService)
	application.ReportCommandRenderService = monitor.NewGuardedReportRenderService(application.ReportRenderService, application.FrameworkChangeService)
}

// addDeployServices builds approvals, run queries and the deploy service (S51).
func addDeployServices(application *App, builtRepositories RepositorySet, forgeFileStore types.FileStore,
	projectDirectory string) error {
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	application.ApprovalService = deploy.NewApprovalService(builtRepositories.approvalRepository,
		application.SecretScanner, application.Logger, application.CurrentTime)
	application.RunQueryService = deploy.NewRunQueryService(builtRepositories.runRepository,
		application.SecretScanner, application.CostService, application.Logger)
	deployConfig, err := config.LoadDeployConfig()
	if err != nil {
		unavailableService := UnavailableDeployService{Reason: err} // fail on first use, not at start-up
		application.DeployService, application.updateDeployService = unavailableService, unavailableService
		return nil //nolint:nilerr // a bad deploy setting must not stop start-up: the stand-in reports it on first use
	}
	dependencies := types.DeployDependencies{
		PhaseService: application.uncheckedPhaseService, IntentService: application.IntentService,
		SpecService: application.SpecService, ApprovalService: application.ApprovalService,
		DeploymentRepository: builtRepositories.deploymentRepository, RunRepository: builtRepositories.runRepository,
		Deployer:   NewDeployer(deployConfig, application.ProcessRunner, forgeFileStore, forgeDirectory),
		NodeRunner: application.NodeRunner, ProcessRunner: application.ProcessRunner,
		PythonRunner: processadapters.NewNodeRunner(application.PythonConfig.Command, application.ProcessRunner,
			application.CurrentTime),
		RunLock:          deployadapters.NewFileRunLock(filepath.Join(forgeDirectory, "deploy", "run.lock")),
		ProjectFileStore: application.ProjectFileStore, SecretScanner: application.SecretScanner,
		LoginService: application.LoginService, SecretEnvFileService: application.SecretEnvFileService,
		FrameworkChangeService:    application.FrameworkChangeService,
		ProductEnvironmentChecker: application.ProductEnvironmentService,
		Logger:                    application.Logger, CurrentTime: application.CurrentTime, RandomSource: rand.Reader,
	}
	settings := NewDeploySettings(deployConfig, application.NodeConfig, application.PythonConfig, forgeDirectory, projectDirectory)
	application.DeployService = deploy.NewDeployService(dependencies, settings)
	dependencies.PhaseService = application.uncheckedPhaseService
	dependencies.FrameworkChangeService = intake.NewUncheckedFrameworkService()
	application.updateDeployService = deploy.NewDeployService(dependencies, settings)
	return nil
}

// NewDeployer picks the scheduler adapter that FORGE_DEPLOYER resolved to (S51 R37).
func NewDeployer(deployConfig types.DeployConfig, processRunner types.ProcessRunner,
	forgeFileStore types.FileStore, forgeDirectory string) types.Deployer {
	if deployConfig.Deployer == config.DeployerFake {
		return deployadapters.NewFakeDeployer(forgeFileStore)
	}
	if deployConfig.Deployer == config.DeployerLaunchd {
		return deployadapters.NewLaunchdDeployer(deployConfig.LaunchctlCommand, processRunner,
			deployConfig.LaunchAgentsDirectory, deployConfig.UserID)
	}
	return deployadapters.NewCrontabDeployer(deployConfig.CrontabCommand, processRunner,
		filepath.Join(forgeDirectory, "deploy", "crontab.backup"))
}

// NewDeploySettings copies the resolved settings into S51's DeploySettings.
func NewDeploySettings(deployConfig types.DeployConfig, nodeConfig types.NodeConfig, pythonConfig types.PythonConfig,
	forgeDirectory string, projectDirectory string) types.DeploySettings {
	return types.DeploySettings{ForgeDirectory: forgeDirectory, ProjectDirectory: projectDirectory,
		ForgeExecutable: deployConfig.ForgeExecutable, NodeCommand: nodeConfig.Command,
		PythonCommand: pythonConfig.Command,
		RunTimeout:    deployConfig.RunTimeout, MachineZone: time.Local, BaseEnvironment: os.Environ()}
}

// UnavailableDeployService stands in for a deploy service whose settings are wrong; every call returns that error.
type UnavailableDeployService struct {
	Reason error
}

// Deploy returns the settings error.
func (service UnavailableDeployService) Deploy(ctx context.Context, target string) (*deploymodels.Deployment, error) {
	return nil, service.Reason
}

// RestoreDeployment returns the settings error.
func (service UnavailableDeployService) RestoreDeployment(ctx context.Context,
	request types.RestoreDeploymentRequest) (types.RestoredDeployment, error) {
	return types.RestoredDeployment{}, service.Reason
}

// KeepDeployedPython returns the settings error.
func (service UnavailableDeployService) KeepDeployedPython(ctx context.Context) (string, error) {
	return "", service.Reason
}

// DeployedProductWarning says that the settings are wrong.
func (service UnavailableDeployService) DeployedProductWarning(ctx context.Context) string {
	return service.Reason.Error()
}

// Undeploy returns the settings error.
func (service UnavailableDeployService) Undeploy(ctx context.Context) (*deploymodels.Deployment, error) {
	return nil, service.Reason
}

// StartRun returns the settings error.
func (service UnavailableDeployService) StartRun(ctx context.Context, scheduled bool) (deploymodels.RunOutcome, error) {
	return deploymodels.RunOutcome{}, service.Reason
}

// DecideRun returns the settings error.
func (service UnavailableDeployService) DecideRun(ctx context.Context,
	decision deploymodels.ApprovalDecision) (deploymodels.RunOutcome, error) {
	return deploymodels.RunOutcome{}, service.Reason
}

// Names of the wave 7 build steps, used in ErrBuildingApplication.
const (
	verifyLadderPart         = "verify ladder"
	monitorsPart             = "monitors"
	n8nNodeTypesPart         = "n8n node types"
	agentSDKTemplatesPart    = "agent sdk templates"
	pythonProjectPart        = "python project files"
	agentEvalRunnerPart      = "agent eval runner"
	defaultMonitorRunTimeout = 30 * time.Minute // S51 FORGE_DEPLOY_RUN_TIMEOUT default
)

// addWaveSevenServices builds the wave 7 services (S54-S60). Verify needs every wave 5 and 6 service.
func addWaveSevenServices(application *App, builtRepositories RepositorySet) error {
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
	application.VersionService = deploy.NewVersionService(builtRepositories.versionRepository,
		application.SpecService, builtRepositories.forgeReportRepository, application.SpecDiffService,
		application.Logger, application.CurrentTime)
	application.RecipePromotionService = bench.NewRecipePromotionService(types.RecipePromotionDependencies{
		RecipeService: application.RecipeService, ProposalRepository: builtRepositories.proposalRepository,
		ProjectEvidenceRepository: builtRepositories.projectEvidenceRepository,
		CurrentTime:               application.CurrentTime, Logger: application.Logger,
	}, types.RecipePromotionSettings{CurrentProjectDirectory: projectDirectory, CurrentForgeDirectory: forgeDirectory})
	return nil
}

// addVerifyService builds the L0-L4 verify ladder (S54) with S58's agent eval runner.
func addVerifyService(application *App, builtRepositories RepositorySet, projectDirectory string,
	forgeDirectory string) error {
	agentEvalRunner, err := newAgentEvalRunner(application, projectDirectory, forgeDirectory)
	if err != nil {
		return err
	}
	verifyService, err := verify.NewVerifyService(newVerifyDependencies(application, builtRepositories, agentEvalRunner))
	if err != nil {
		return sharederrors.NewErrBuildingApplication(verifyLadderPart, err)
	}
	application.VerifyService = verifyService
	return nil
}

// newVerifyDependencies returns the parts of the verify ladder. The no-research verify service (S75) swaps
// the lint and traceability services in the copy it gets.
func newVerifyDependencies(application *App, builtRepositories RepositorySet,
	agentEvalRunner types.AgentEvalRunner) types.VerifyDependencies {
	return types.VerifyDependencies{
		PhaseService: application.PhaseService, SpecService: application.SpecService,
		IntentRepository: builtRepositories.intentRepository, LintService: application.SpecLintService,
		CostService: application.CostService, NodeTestService: application.L1RunnerService,
		LLMEvalService: application.LLMEvalService, TrajectoryEvalService: application.TrajectoryEvalService,
		EvalRepository: builtRepositories.evalRepository, EventRepository: builtRepositories.eventRepository,
		EdgeTestService: application.EdgeTestService, SimulationService: application.SimulationService,
		HolisticJudgeService: application.HolisticJudgeService, TraceabilityService: application.TraceabilityService,
		ReportRepository:       builtRepositories.forgeReportRepository,
		HTMLWriter:             ReportPageWriter{RenderService: application.ReportRenderService},
		AgentEvalRunner:        agentEvalRunner, // nil when the sidecar settings are bad
		FrameworkChangeService: application.FrameworkChangeService,
		EventSink:              application.EventLogService, EventRunID: application.eventRunID,
		Clock: application.CurrentTime, Logger: application.Logger,
	}
}

// newAgentEvalRunner builds S58's runner for S54's AgentEvalRunner port, or nil when the sidecar settings are bad.
func newAgentEvalRunner(application *App, projectDirectory string, forgeDirectory string) (types.AgentEvalRunner, error) {
	sidecarConfig, err := config.LoadSidecarConfig()
	if err != nil {
		return nil, nil //nolint:nilerr // recorded runs only: agent nodes stay unknown (fail closed)
	}
	agentEvalRunner, err := verify.NewAgentSDKEvalRunner(types.AgentSDKEvalRunnerDependencies{
		TemplateFiles: assets.AgentSDKTemplateFiles, HashSpec: application.SpecService.SpecHash,
		NodeRunner: application.NodeRunner, EventRepository: application.EventLogService,
		ProjectFileStore:    application.ProjectFileStore,
		SandboxDirectory:    filepath.Join(forgeDirectory, "sandbox", "agent-eval"),
		FixturesDirectory:   filepath.Join(projectDirectory, "tests", "fixtures"),
		SDKModulesDirectory: filepath.Join(sidecarConfig.Home, "typescript", "node_modules"),
		LoginService:        application.LoginService,
		RunCostService:      shared.NewRunCostService(application.CostService),
	})
	if err != nil {
		return nil, sharederrors.NewErrBuildingApplication(agentEvalRunnerPart, err)
	}
	return agentEvalRunner, nil
}

var _ types.AgentEvalRunner = (*verify.AgentSDKEvalRunner)(nil) // compile check

// addMonitorService builds the five post-deploy monitors (S55).
func addMonitorService(application *App, builtRepositories RepositorySet) error {
	monitorService, err := monitor.NewMonitorService(types.MonitorDependencies{
		DeploymentRepository: builtRepositories.deploymentRepository, RunRepository: builtRepositories.runRepository,
		IntentRepository: builtRepositories.intentRepository, ReportRepository: builtRepositories.forgeReportRepository,
		AlertRepository:             builtRepositories.alertRepository,
		RegressionFixtureRepository: builtRepositories.regressionFixtureRepository,
		JudgeAdapter:                application.JudgeAdapter, SecretScanner: application.SecretScanner,
		SpecRepository: builtRepositories.specRepository, CostService: application.CostService,
		PromptContext: application.promptContext(),
		Clock:         application.CurrentTime, Logger: application.Logger,
	}, types.MonitorSettings{RunTimeout: monitorRunTimeout(), JudgeModel: "", LoginModel: application.LoginService.SavedAgentModel(),
		HighestPricePerMillionUSD: application.ModelPriceCatalog.HighestPricePerMillionUSD()}, monitor.DefaultMonitorThresholds())
	if err != nil {
		return sharederrors.NewErrBuildingApplication(monitorsPart, err)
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

// ReportPageWriter lets the verify ladder write the HTML page through S50.
type ReportPageWriter struct {
	RenderService types.ReportRenderService
}

// WriteHTMLReport renders the latest saved report, which the ladder has just saved, and returns the page path.
func (writer ReportPageWriter) WriteHTMLReport(report *verifymodels.VerifyReport) (string, error) {
	renderedPage, err := writer.RenderService.RenderReportFile(types.ReportRenderOptions{})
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
func addWaveEightServices(application *App, builtRepositories RepositorySet, forgeFileStore types.FileStore) error {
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
func wrapDeployServiceWithClaimCheck(application *App, builtRepositories RepositorySet) {
	_, isStandIn := application.DeployService.(UnavailableDeployService)
	if isStandIn {
		return
	}
	versionedDeployService := deploy.NewVersionedDeployService(application.DeployService, application.VersionService,
		builtRepositories.forgeReportRepository, application.Logger)
	ablationGuardedDeployService := deploy.NewAblationGuardedDeployService(versionedDeployService, application.PhaseService)
	application.DeployService = monitor.NewClaimCheckedDeployService(ablationGuardedDeployService,
		application.ClaimRecheckService)
}

// addFixLoopService builds the S62 fix loop, or a stand-in that reports a bad fix budget on first use (D08).
func addFixLoopService(application *App, builtRepositories RepositorySet, projectDirectory string) error {
	fixLoopService, err := newFixLoopService(application, builtRepositories, projectDirectory, application.VerifyService)
	if err != nil {
		return err
	}
	application.FixLoopService = fixLoopService
	return nil
}

// newFixLoopService builds a fix loop over the given verify service, or the stand-in for a bad fix budget.
// The no-research fix loop (S75) uses it too, so both fail the same way (D12).
func newFixLoopService(application *App, builtRepositories RepositorySet, projectDirectory string,
	verifyService types.VerifyService) (types.FixLoopService, error) {
	fixConfig, err := config.LoadFixConfig()
	if err != nil {
		return UnavailableFixLoopService{Reason: err}, nil //nolint:nilerr // a bad fix setting must not stop start-up: the stand-in reports it on first use
	}
	fixLoopService, err := verify.NewFixLoopService(newFixLoopDependencies(application, builtRepositories, verifyService),
		types.FixLoopSettings{
			Budget:           types.FixBudget(fixConfig),
			ProjectDirectory: projectDirectory,
		})
	if err != nil {
		return nil, sharederrors.NewErrBuildingApplication(fixLoopPart, err)
	}
	return fixLoopService, nil
}

// newFixLoopDependencies returns the parts of the fix loop around the given verify service.
func newFixLoopDependencies(application *App, builtRepositories RepositorySet,
	verifyService types.VerifyService) types.FixLoopDependencies {
	return types.FixLoopDependencies{
		VerifyService: verifyService, PhaseService: application.PhaseService, PhaseRuns: application.PhaseRuns,
		SpecService: application.SpecService, IntentService: application.IntentService,
		ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, ProjectFileStore: application.ProjectFileStore,
		BlockedReportRepository: builtRepositories.blockedReportRepository,
		DeploymentRepository:    builtRepositories.deploymentRepository,
		Clock:                   application.CurrentTime, RandomSource: rand.Reader, Logger: application.Logger,
		ConfigService: application.ConfigService,
	}
}

// UnavailableFixLoopService stands in when the fix budget settings are bad (R03).
type UnavailableFixLoopService struct{ Reason error }

// VerifyUntilGreen returns the stored configuration error.
func (service UnavailableFixLoopService) VerifyUntilGreen(ctx context.Context,
	request requests.VerifyRequest) (*verifymodels.VerifyReport, *verifymodels.BlockedReport, error) {
	return nil, nil, service.Reason
}

// RunFixLoop returns the stored configuration error.
func (service UnavailableFixLoopService) RunFixLoop(ctx context.Context,
	request types.FixLoopRequest) (types.FixLoopOutcome, error) {
	return types.FixLoopOutcome{}, service.Reason
}

// addClaimRecheckService builds the S65 claim re-check on the S53 spec diff service.
func addClaimRecheckService(application *App, builtRepositories RepositorySet, projectDirectory string) {
	application.ClaimRecheckService = monitor.NewClaimRecheckService(types.ClaimRecheckDependencies{
		PhaseService: application.PhaseService, IntentService: application.IntentService, ProfileService: application.ProfileService,
		CoreAdapter: application.CoreAdapter, EventSink: application.EventLogService,
		QuoteVerifierService: application.QuoteVerifierService,
		ResearchRepository:   builtRepositories.researchRepository,
		SpecService:          application.SpecService, SpecDiffService: application.SpecDiffService,
	}, types.ClaimRecheckSettings{WorkingDirectory: projectDirectory}, application.Logger, application.CurrentTime)
}

// addAdoptService builds the S64 adopt service over both file stores.
func addAdoptService(application *App, builtRepositories RepositorySet, forgeFileStore types.FileStore) error {
	adoptService, err := adopt.NewAdoptService(types.AdoptDependencies{
		PhaseService: application.PhaseService, SpecService: application.SpecService,
		SpecRepository: builtRepositories.specRepository, IntentService: application.IntentService,
		IntentRepository: builtRepositories.intentRepository, VerifyService: application.VerifyService,
		FrameworkChangeService: application.FrameworkChangeService, ProfileService: application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink: application.EventLogService, SecretScanner: application.SecretScanner,
		ProjectFileStore: application.ProjectFileStore, ForgeFileStore: forgeFileStore,
		N8nNodeTypesJSON: assets.N8nNodeTypesJSON, Logger: application.Logger,
		CurrentTime: application.CurrentTime,
	})
	if err != nil {
		return sharederrors.NewErrBuildingApplication(adoptPart, err)
	}
	application.AdoptService = adoptService
	return nil
}

// addBenchServices builds the S67 bench runner and the S66 scorecard.
func addBenchServices(application *App, builtRepositories RepositorySet, projectDirectory string,
	forgeDirectory string) {
	application.BenchRunnerService = bench.NewBenchRunnerService(newBenchRunnerDependencies(application, builtRepositories),
		newBenchRunnerSettings(projectDirectory, forgeDirectory))
	application.BenchScorecardService = bench.NewBenchScorecardService(types.BenchScorecardDependencies{
		OpenBenchTasks: OpenBenchTaskRepository, OpenTaskArtifacts: OpenScorecardTaskArtifacts,
		OpenWorkspaceStore:   func(workspaceDirectory string) types.FileStore { return storage.NewLocalFileStore(workspaceDirectory) },
		QuoteVerifierService: application.QuoteVerifierService,
		SaveModelTable:       builtRepositories.benchRunRepository.SaveModelTable,
		ReadBenchRun:         builtRepositories.benchRunRepository.FindBenchRunInDirectory,
	}, application.Logger, application.CurrentTime)
}

// newBenchRunnerDependencies returns the parts of the bench runner. The ablated runner (S75) uses the same ones.
func newBenchRunnerDependencies(application *App, builtRepositories RepositorySet) types.BenchRunnerDependencies {
	return types.BenchRunnerDependencies{
		ProcessRunner:          application.ProcessRunner,
		BenchRunRepository:     builtRepositories.benchRunRepository,
		EmbeddedTaskRepository: OpenBenchTaskRepository(""),
		OpenTaskDirectory:      OpenBenchTaskRepository,
		LoginService:           application.LoginService,
		OpenTaskCredentials:    openTaskCredentials,
		OpenModelPrices:        openModelPrices,
		Logger:                 application.Logger, Clock: application.CurrentTime, RandomSource: rand.Reader,
	}
}

// openTaskCredentials opens the credentials file of a bench task's own forge folder on disk.
func openTaskCredentials(absoluteForgeDirectory string) types.CredentialsRepository {
	return sharedrepositories.NewCredentialsRepository(storage.NewLocalFileStore(absoluteForgeDirectory))
}

// openModelPrices opens the price list in a global Forge folder on disk: the person's own one, or the one of a bench task.
func openModelPrices(globalForgeDirectory string) types.ModelPriceRepository {
	return sharedrepositories.NewModelPriceRepository(storage.NewLocalFileStore(globalForgeDirectory))
}

// newBenchRunnerSettings returns the fixed settings of the bench runner.
func newBenchRunnerSettings(projectDirectory string, forgeDirectory string) types.BenchRunnerSettings {
	return types.BenchRunnerSettings{
		ProjectDirectory: projectDirectory, ForgeDirectory: forgeDirectory,
		ForgeBinaryPath: forgeExecutablePath(), BaseEnvironment: os.Environ(),
		GlobalForgeDirectory: config.LoadMemoryConfig().GlobalForgeDirectory,
	}
}

// OpenBenchTaskRepository opens the embedded ForgeBench tasks for "" and a task folder otherwise (S59, S66, S67).
func OpenBenchTaskRepository(directory string) types.BenchTaskRepository {
	if directory == "" {
		return benchrepositories.NewBenchTaskRepository(assets.BenchTaskFiles, assets.BenchTaskDirectory)
	}
	return benchrepositories.NewBenchTaskRepository(os.DirFS(directory), ".")
}

// OpenScorecardTaskArtifacts opens the seven repositories S66 reads in one task's Forge folder.
func OpenScorecardTaskArtifacts(forgeDirectory string) types.ScorecardTaskArtifacts {
	taskStore := storage.NewLocalFileStore(forgeDirectory)
	return types.ScorecardTaskArtifacts{
		ProjectRepository:    sharedrepositories.NewProjectRepository(taskStore),
		IntentRepository:     intakerepositories.NewIntentRepository(taskStore),
		ResearchRepository:   researchrepositories.NewResearchRepository(taskStore),
		EventRepository:      sharedrepositories.NewEventRepository(taskStore),
		VariantRepository:    designrepositories.NewVariantRepository(taskStore),
		ReportRepository:     verifyrepositories.NewReportRepository(taskStore),
		SimulationRepository: simulaterepositories.NewSimulationRepository(taskStore, taskStore),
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
func addUpdateService(application *App, builtRepositories RepositorySet, forgeFileStore types.FileStore,
	forgeDirectory string) error {
	application.CandidateServicesFactory = CandidateServicesFactory{
		LiveConfig: application.Config, forgeDirectory: forgeDirectory, liveProjectDirectory: application.AbsoluteProjectDirectory,
		logger: application.Logger,
		SharedAdapters: types.AgentAdapters{ProcessRunner: application.ProcessRunner, CoreAdapter: application.CoreAdapter,
			JudgeAdapter: application.JudgeAdapter, LoginService: application.LoginService,
			CredentialsDirectory: application.CredentialsDirectory, ForgeIndexService: application.ForgeIndexService,
			BuildCostRecorder: application.PhaseService,
			InstallNoticeSink: application.EventLogService},
		PhaseRuns: application.PhaseRuns,
	}
	updateService, err := monitor.NewUpdateService(NewUpdateDependencies(application, builtRepositories, forgeFileStore))
	if err != nil {
		return sharederrors.NewErrBuildingApplication(updateFlowPart, err)
	}
	application.UpdateService = updateService
	return nil
}

// NewUpdateDependencies returns S68's UpdateDependencies for the S63 update service, plus S77's optional probe (R05, D07).
// addUpdateService builds its struct only through this function, so a test can prove the probe is wired.
func NewUpdateDependencies(application *App, builtRepositories RepositorySet,
	forgeFileStore types.FileStore) types.UpdateDependencies {
	return types.UpdateDependencies{
		PhaseService: application.PhaseService, SpecService: application.SpecService,
		DeploymentRepository: builtRepositories.deploymentRepository, DeployService: application.updateDeployService,
		FrameworkChangeService: application.FrameworkChangeService,
		VersionService:         application.VersionService, VersionRepository: builtRepositories.versionRepository,
		SpecDiffService: application.SpecDiffService, MonitorService: application.MonitorService,
		RegressionFixtureRepository: builtRepositories.regressionFixtureRepository,
		LockRepository:              builtRepositories.lockRepository,
		ProfileService:              application.ProfileService, CoreAdapter: application.CoreAdapter,
		EventSink:           application.EventLogService,
		WorkspaceRepository: monitorrepositories.NewUpdateWorkspaceRepository(forgeFileStore, application.ProjectFileStore),
		StateLock:           builtRepositories.lockingForgeFileStore,
		CandidateFactory:    application.CandidateServicesFactory,
		ShadowRunService:    simulate.NewShadowRunService(application.Logger),
		Logger:              application.Logger, CurrentTime: application.CurrentTime, RandomSource: rand.Reader,
		LiveProbeService: application.LiveProbeService, ProductEnvironmentService: application.ProductEnvironmentService,
	}
}

// CandidateServicesFactory builds the services of one update workspace (S63 CandidateServicesFactory).
type CandidateServicesFactory struct {
	LiveConfig           types.Config
	forgeDirectory       string // absolute FORGE_DIR of the live App
	liveProjectDirectory string // absolute project folder of the live App
	logger               *slog.Logger
	SharedAdapters       types.AgentAdapters
	PhaseRuns            types.PhaseRunReporter // the live App's: a command that ends also ends the candidate's phases
}

// workspaceFolderIn joins a Forge-relative workspace folder to the Forge folder, also when it uses Windows separators.
func workspaceFolderIn(forgeDirectory string, relativeFolder string) string {
	normalized := strings.ReplaceAll(relativeFolder, "\\", "/")
	return filepath.Join(forgeDirectory, filepath.FromSlash(normalized))
}

// candidateWorkspaceFolderOf swaps the baseline segment of a workspace folder for candidate.
func candidateWorkspaceFolderOf(relativeFolder string) string {
	normalized := strings.ReplaceAll(relativeFolder, "\\", "/")
	parts := strings.Split(normalized, "/")
	for index := len(parts) - 1; index >= 0; index-- {
		if parts[index] == "baseline" {
			parts[index] = "candidate"
			break
		}
	}
	return strings.Join(parts, "/")
}

// linkBaselineEnvironments links the live project's Python environments into the baseline workspace. The baseline
// runs the old product code with the environment that already belongs to this computer; environments are never copied.
func (factory CandidateServicesFactory) linkBaselineEnvironments(workspace monitormodels.UpdateWorkspace) error {
	if workspace.Name != "baseline" || factory.liveProjectDirectory == "" {
		return nil
	}
	workspaceProjectDirectory := workspaceFolderIn(factory.forgeDirectory, workspace.ProjectDirectory)
	exportsDirectory := filepath.Join(factory.liveProjectDirectory, "exports")
	entries, err := os.ReadDir(exportsDirectory)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	candidateProjectDirectory := workspaceFolderIn(factory.forgeDirectory, candidateWorkspaceFolderOf(workspace.ProjectDirectory))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		err := factory.linkBaselineEnvironment(workspaceProjectDirectory, exportsDirectory, candidateProjectDirectory, entry.Name())
		if err != nil {
			return err
		}
	}
	return nil
}

func (factory CandidateServicesFactory) linkBaselineEnvironment(workspaceProjectDirectory string, exportsDirectory string, candidateProjectDirectory string, name string) error {
	sourceEnvironment, found := baselineSourceEnvironment(exportsDirectory, candidateProjectDirectory, name)
	if !found {
		return nil
	}
	targetEnvironment := filepath.Join(workspaceProjectDirectory, "exports", name, ".venv")
	exists, statErr := linkTargetExists(targetEnvironment)
	if statErr != nil {
		return statErr
	}
	if exists {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(targetEnvironment), 0o755); err != nil {
		return err
	}
	return os.Symlink(sourceEnvironment, targetEnvironment)
}

func baselineSourceEnvironment(exportsDirectory string, candidateProjectDirectory string, name string) (string, bool) {
	sourceEnvironment := filepath.Join(exportsDirectory, name, ".venv")
	if _, statErr := os.Stat(sourceEnvironment); statErr == nil {
		return sourceEnvironment, true
	}
	sourceEnvironment = filepath.Join(candidateProjectDirectory, "exports", name, ".venv")
	if _, candidateErr := os.Stat(sourceEnvironment); candidateErr == nil {
		return sourceEnvironment, true
	}
	return "", false
}

func linkTargetExists(targetEnvironment string) (bool, error) {
	_, statErr := os.Lstat(targetEnvironment)
	if statErr == nil {
		return true, nil
	}
	if errors.Is(statErr, os.ErrNotExist) {
		return false, nil
	}
	return false, statErr
}

// OpenWorkspace builds a candidate App over the workspace folders and returns the services S63 uses. Folders
// outside FORGE_DIR are refused by the services guard (D06).
func (factory CandidateServicesFactory) OpenWorkspace(workspace monitormodels.UpdateWorkspace,
	currentTime func() time.Time) (types.CandidateServices, error) {
	if err := monitor.GuardWorkspaceInsideForgeDirectory(workspace); err != nil {
		return types.CandidateServices{}, err
	}
	candidateConfig := factory.LiveConfig
	candidateConfig.ForgeDirectory = workspaceFolderIn(factory.forgeDirectory, workspace.ForgeDirectory)
	candidateConfig.ProjectDirectory = workspaceFolderIn(factory.forgeDirectory, workspace.ProjectDirectory)
	candidateForgeStore := storage.NewLocalFileStore(candidateConfig.ForgeDirectory)
	candidateProjectStore := storage.NewLocalFileStore(candidateConfig.ProjectDirectory)
	if err := factory.linkBaselineEnvironments(workspace); err != nil {
		return types.CandidateServices{}, sharederrors.NewErrBuildingApplication("baseline python environment", err)
	}
	candidateApplication, err := NewApplication(candidateConfig, candidateForgeStore, candidateProjectStore,
		factory.logger, &factory.SharedAdapters, currentTime)
	if err != nil {
		return types.CandidateServices{}, err
	}
	factory.PhaseRuns.AddCandidate(candidateApplication.PhaseRuns)
	return types.CandidateServices{
		PhaseService:         candidateApplication.PhaseService,
		SpecService:          candidateApplication.SpecService,
		SpecRepository:       designrepositories.NewSpecRepository(candidateForgeStore),
		SpecLintService:      newProposalLintService(candidateApplication, candidateForgeStore),
		BuildService:         candidateApplication.BuildService,
		VerifyService:        candidateApplication.VerifyService,
		SimulationService:    candidateApplication.SimulationService,
		SimulationRepository: simulaterepositories.NewSimulationRepository(candidateForgeStore, candidateProjectStore),
		LockRepository:       sharedrepositories.NewLockRepository(candidateProjectStore),
	}, nil
}

// newProposalLintService builds the lint of an update's proposal: the live rules without the test index. The copied
// state says "build passed", but the copied tests belong to the old design, so they cannot prove anything about it.
func newProposalLintService(candidateApplication *App, candidateForgeStore types.FileStore) types.SpecLintService {
	lintRules := NewLintRules(candidateApplication.CostService, candidateApplication.SecretScanner, candidateApplication.SpecBuildChecker)
	return design.NewSpecLintService(designrepositories.NewSpecRepository(candidateForgeStore),
		intakerepositories.NewIntentRepository(candidateForgeStore), researchrepositories.NewResearchRepository(candidateForgeStore),
		lintRules, candidateApplication.CurrentTime, candidateApplication.Logger)
}

// addWaveNineServices builds the pipeline (S69), the ablated pipelines (S75) and the A/B runner (S70).
// Both need wave 8 services.
func addWaveNineServices(application *App, builtRepositories RepositorySet) error {
	addPipelineService(application, builtRepositories, application.AbsoluteProjectDirectory) // S28 D11
	err := addAblatedPipelines(application, builtRepositories)
	if err != nil {
		return err
	}
	application.BenchABService = bench.NewBenchABService(types.BenchABDependencies{
		BenchRunner: application.BenchRunnerService, ScorecardService: application.BenchScorecardService,
		AblatedBenchRunner: application.AblatedBenchRunnerService,
		ProcessRunner:      application.ProcessRunner, ABResultRepository: builtRepositories.abResultRepository,
		RandomSource: rand.Reader, Logger: application.Logger, CurrentTime: application.CurrentTime, // S68 D04
	})
	return nil
}

// addWaveTenServices builds headless exec (S72). It needs S71's pipeline service.
func addWaveTenServices(application *App) {
	application.ExecService = execution.NewExecService(types.ExecDependencies{
		PipelineService:         application.PipelineService,
		AblatedPipelineServices: application.AblatedPipelineServices, // S75
		ProjectDirectory:        application.AbsoluteProjectDirectory,
		PhaseService:            application.PhaseService,
		EventLog:                application.EventLogService,
		InputOpener:             execution.NewExecInputOpener(),
		Redactor:                scannerEventRedactor{scanner: application.SecretScanner}, // S20 D05
		RandomSource:            rand.Reader,
		Logger:                  application.Logger,
		CurrentTime:             application.CurrentTime, // S68 D04
	})
}

// addPipelineService builds the orchestrator that runs every phase in order (S69).
func addPipelineService(application *App, builtRepositories RepositorySet, projectDirectory string) {
	application.PipelineService = pipeline.NewPipelineService(newPipelineDependencies(application, builtRepositories),
		types.PipelineSettings{ProjectDirectory: projectDirectory})
}

// newPipelineDependencies returns the parts of the live pipeline. The ablated pipelines (S75) are built from the same ones.
func newPipelineDependencies(application *App, builtRepositories RepositorySet) types.PipelineDependencies {
	return types.PipelineDependencies{
		ProjectService: application.ProjectService, PhaseService: application.PhaseService,
		IntentService: application.IntentService, IntakeService: application.IntakeService,
		ResearchFacetService:     application.ResearchFacetService,
		FocusedResearcherService: application.FocusedResearcherService,
		ResearchRepository:       builtRepositories.researchRepository,
		QuoteVerifierService:     application.QuoteVerifierService, GapService: application.GapService,
		DesignService: application.DesignService, BuildService: application.BuildService,
		FixLoopService: application.FixLoopService, SimulationService: application.SimulationService,
		AcceptanceService: application.AcceptanceService, EventLog: application.EventLogService,
		SecretEnvFileService:   application.SecretEnvFileService,
		FrameworkChangeService: application.FrameworkChangeService,
		ProductPythonGuard:     application.ProductEnvironmentService, ProductEnvironmentService: application.ProductEnvironmentService,
		Logger: application.Logger, Clock: application.CurrentTime, RandomSource: rand.Reader,
	}
}

// addDisclosingDesignService wraps the S38 design service with S80's data-handling disclosure (R03).
// It runs right after wave 5, so every later consumer of App.DesignService gets the decorator (D05).
func addDisclosingDesignService(application *App, builtRepositories RepositorySet) {
	dataHandlingSummaryService := design.NewDataHandlingSummaryService(types.DataHandlingSummaryServiceDependencies{
		SpecRepository: builtRepositories.specRepository, SpecService: application.SpecService,
		VariantRepository:      builtRepositories.variantRepository,
		DataHandlingRepository: builtRepositories.dataHandlingRepository,
		Logger:                 application.Logger, Clock: application.CurrentTime,
	})
	application.dataHandlingSummaryService = dataHandlingSummaryService // D10: the no-research design reuses it
	application.DisclosingDesignService = design.NewDisclosingDesignService(types.DisclosingDesignServiceDependencies{
		Inner: application.DesignService, DataHandling: dataHandlingSummaryService, Logger: application.Logger,
	})
	application.DesignService = application.DisclosingDesignService
}

// addSpecDiagramService builds the Mermaid diagram service (S78) before the report renderer needs it (R04).
func addSpecDiagramService(application *App, builtRepositories RepositorySet) {
	application.SpecDiagramService = design.NewSpecDiagramService(application.SpecService,
		builtRepositories.variantRepository, application.ProjectFileStore, application.SecretScanner, application.Logger)
}

// AddLiveProbeService builds the live read probe (S77) before the update service needs it (R05).
func AddLiveProbeService(application *App, builtRepositories RepositorySet, forgeFileStore types.FileStore) error {
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	liveProbeService, err := deploy.NewLiveProbeService(types.LiveProbeDependencies{
		SpecService: application.SpecService, LiveProbeRepository: builtRepositories.liveProbeRepository,
		NodeRunner: application.NodeRunner, ProjectFileStore: application.ProjectFileStore,
		ForgeFileStore: forgeFileStore, SecretScanner: application.SecretScanner,
		LookupEnvironment: os.LookupEnv, SecretEnvFileService: application.SecretEnvFileService,
		Logger:      application.Logger,
		CurrentTime: application.CurrentTime, RandomSource: rand.Reader,
	}, types.LiveProbeSettings{
		ForgeDirectory: forgeDirectory, ProjectDirectory: application.AbsoluteProjectDirectory,
		Timeout: deploy.LiveProbeTimeout,
	})
	if err != nil {
		return sharederrors.NewErrBuildingApplication(liveProbePart, err)
	}
	application.LiveProbeService = liveProbeService
	return nil
}

// addAblationServices builds the no-research services and the ablated bench runner (S75 steps 1-6 and 8).
// The ablated pipelines need the pipeline dependencies, so addWaveNineServices builds them.
func addAblationServices(application *App, builtRepositories RepositorySet) error {
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	projectDirectory := application.AbsoluteProjectDirectory
	// 1. The no-research lint service: the live rules with L0-06 swapped.
	noResearchLintService := newTestIndexedLintService(application, builtRepositories,
		newNoResearchLintRules(application.CostService, application.SecretScanner, application.SpecBuildChecker))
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
	noResearchGapService, err := research.NewAblatedGapService(newGapDependencies(application, builtRepositories),
		benchmodels.AblationNoResearch, application.Logger, application.CurrentTime)
	if err != nil {
		return sharederrors.NewErrBuildingApplication(ablationsPart, err)
	}
	application.NoResearchServices = types.NoResearchServices{GapService: noResearchGapService,
		DesignService: noResearchDesignService, FixLoopService: noResearchFixLoopService}
	// 7. The ablated bench runner.
	application.AblatedBenchRunnerService = bench.NewAblatedBenchRunnerService(
		newBenchRunnerDependencies(application, builtRepositories), newBenchRunnerSettings(projectDirectory, forgeDirectory))
	return nil
}

// newNoResearchVerifyService builds the verify ladder with the no-research lint and traceability services (steps 2 and 3).
func newNoResearchVerifyService(application *App, builtRepositories RepositorySet, noResearchLintService types.SpecLintService,
	projectDirectory string, forgeDirectory string) (types.VerifyService, error) {
	agentEvalRunner, err := newAgentEvalRunner(application, projectDirectory, forgeDirectory)
	if err != nil {
		return nil, err // already a typed building error
	}
	verifyDependencies := newVerifyDependencies(application, builtRepositories, agentEvalRunner)
	verifyDependencies.LintService = noResearchLintService
	verifyDependencies.TraceabilityService = design.NewAblatedTraceabilityService(application.IntentService,
		application.SpecService, builtRepositories.researchRepository, builtRepositories.traceabilityRepository,
		application.Logger, benchmodels.AblationNoResearch)
	verifyService, err := verify.NewVerifyService(verifyDependencies)
	if err != nil {
		return nil, sharederrors.NewErrBuildingApplication(ablationsPart, err)
	}
	return verifyService, nil
}

// newNoResearchDesignService builds the design service with the no-research lint service and wraps it with S80's guard.
func newNoResearchDesignService(application *App, builtRepositories RepositorySet,
	noResearchLintService types.SpecLintService) types.DesignService {
	plainDesignService := design.NewDesignService(newDesignDependencies(application, builtRepositories, noResearchLintService))
	return design.NewDisclosingDesignService(types.DisclosingDesignServiceDependencies{
		Inner: plainDesignService, DataHandling: application.dataHandlingSummaryService, Logger: application.Logger,
	})
}

// newNoResearchLintRules returns newLintRules(...) with rule L0-06 replaced by its ablated version.
// Every other rule is the same value.
func newNoResearchLintRules(costService types.CostService, secretScanner types.SecretScanner, buildChecker types.SpecBuildChecker) []types.Rule {
	liveRules := NewLintRules(costService, secretScanner, buildChecker)
	noResearchRules := make([]types.Rule, 0, len(liveRules))
	for _, rule := range liveRules {
		if rule.ID() == rateLimitClaimRuleID {
			rule = lintrules.NewAblatedRateLimitClaimRule(benchmodels.AblationNoResearch)
		}
		noResearchRules = append(noResearchRules, rule)
	}
	return noResearchRules
}

// rateLimitClaimRuleID is the rule the no-research ablation swaps.
const rateLimitClaimRuleID = "L0-06"

// addAblatedPipelines builds one pipeline per ablation name from the same dependencies as the live pipeline (S75 step 7).
func addAblatedPipelines(application *App, builtRepositories RepositorySet) error {
	ablatedPipelines, err := bench.NewAblatedPipelineServices(newPipelineDependencies(application, builtRepositories),
		types.PipelineSettings{ProjectDirectory: application.AbsoluteProjectDirectory}, application.NoResearchServices)
	if err != nil {
		return sharederrors.NewErrBuildingApplication(ablationsPart, err)
	}
	application.AblatedPipelineServices = ablatedPipelines
	return nil
}

// addWaveTwelveServices builds the wave 12 services that need nothing after wave 10 (S74, S76, S79, S81, S77 chain).
func addWaveTwelveServices(application *App, builtRepositories RepositorySet, forgeFileStore types.FileStore) error {
	addNorthStarService(application)
	addLabelEvalCaseService(application, builtRepositories, forgeFileStore)
	err := addBenchContributionService(application, builtRepositories)
	if err != nil {
		return err
	}
	err = AddNotificationServices(application, builtRepositories)
	if err != nil {
		return err
	}
	return AddDeployDecorators(application)
}

// addNorthStarService builds the read-only metric service (S74). The opener is the local one.
func addNorthStarService(application *App) {
	application.NorthStarService = monitor.NewNorthStarService(monitor.NewLocalNorthStarProjectOpener(),
		application.Logger, application.CurrentTime)
}

// addLabelEvalCaseService builds the service that turns acceptance labels into eval cases (S79).
func addLabelEvalCaseService(application *App, builtRepositories RepositorySet, forgeFileStore types.FileStore) {
	application.LabelEvalCaseService = verify.NewLabelEvalCaseService(application.SpecService,
		builtRepositories.acceptanceRepository, simulaterepositories.NewSimulationNodeInputReader(forgeFileStore),
		builtRepositories.evalRepository, application.SecretScanner, application.Logger)
}

// ContributionTaskOpener opens the S59 task repository over <FORGE_DIR>/contributions/bench (D14).
type ContributionTaskOpener struct{ ForgeDirectory string }

// Open returns a fresh task repository on the contributions folder.
func (opener ContributionTaskOpener) Open() types.BenchTaskRepository {
	return benchrepositories.NewBenchTaskRepository(os.DirFS(filepath.Join(opener.ForgeDirectory,
		benchrepositories.BenchContributionsDirectory)), ".")
}

// addBenchContributionService builds the service behind `forge bench contribute` (S76).
func addBenchContributionService(application *App, builtRepositories RepositorySet) error {
	forgeDirectory, err := absoluteForgeDirectory(application.Config)
	if err != nil {
		return err
	}
	application.BenchContributionService = bench.NewBenchContributionService(types.BenchContributionDependencies{
		RunRepository:               builtRepositories.runRepository,
		RegressionFixtureRepository: builtRepositories.regressionFixtureRepository,
		IntentRepository:            builtRepositories.intentRepository, SpecService: application.SpecService,
		SpecRepository:              builtRepositories.specRepository,
		BenchContributionRepository: builtRepositories.benchContributionRepository,
		OpenContributionTasks:       ContributionTaskOpener{ForgeDirectory: forgeDirectory}.Open,
		SecretScanner:               application.SecretScanner, Logger: application.Logger,
		CurrentTime: application.CurrentTime,
	}, types.BenchContributionSettings{HomeDirectory: HomeDirectoryOrBlank()})
	return nil
}

// HomeDirectoryOrBlank returns the user's home folder, or "" when it is unknown (E06).
func HomeDirectoryOrBlank() string {
	homeDirectory, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return homeDirectory
}

// AddNotificationServices builds the failure policy and its query side (S81).
func AddNotificationServices(application *App, builtRepositories RepositorySet) error {
	failureNotificationService, err := monitor.NewFailureNotificationService(types.FailureNotificationDependencies{
		IntentRepository: builtRepositories.intentRepository, RunRepository: builtRepositories.runRepository,
		NotificationRepository: builtRepositories.notificationRepository,
		Clock:                  application.CurrentTime, Logger: application.Logger,
	})
	if err != nil {
		return sharederrors.NewErrBuildingApplication(postRunMonitorsPart, err)
	}
	queryService, err := monitor.NewFailureNotificationQueryService(builtRepositories.notificationRepository, application.Logger)
	if err != nil {
		return sharederrors.NewErrBuildingApplication(postRunMonitorsPart, err)
	}
	application.FailureNotificationService = failureNotificationService
	application.FailureNotificationQueryService = queryService
	return nil
}

// AddDeployDecorators chains S81 and S77 around the deploy service that wave 8 already wrapped
// with S75's ablation guard and S65's claim check (D02, D03).
func AddDeployDecorators(application *App) error {
	monitoredDeployService, err := monitor.NewMonitoredDeployService(application.DeployService,
		application.MonitorService, application.FailureNotificationService, application.Logger)
	if err != nil {
		return sharederrors.NewErrBuildingApplication(postRunMonitorsPart, err)
	}
	probeDeployService := deploy.NewProbeCheckedDeployService(monitoredDeployService, application.LiveProbeService)
	application.ProbeDeployService = probeDeployService
	application.DeployService = probeDeployService
	return nil
}

// savedLoginModel returns the model in .forge/credentials.json, or "" when there is no saved model. A missing or
// unreadable file gives "": the first model call needs the key from the same file and reports that failure.
func savedLoginModel(credentialsRepository types.CredentialsRepository) string {
	credentials, err := credentialsRepository.FindCredentials()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(credentials.Model)
}
