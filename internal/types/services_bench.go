package types

import (
	"context"
	"io"
	"log/slog"
	"time"

	"harness_cli/internal/models/benchmodels"
	"harness_cli/internal/requests"
)

// PromoteRecipesRequest holds the command's input. The guard checks it (R23).
type PromoteRecipesRequest struct {
	ExtraProjectDirectories []string // absolute, from --from
	MinimumRuns             int      // --min-runs, default DefaultMinimumRuns
}

// ScoreRunRequest says which run and tasks to score.
type ScoreRunRequest struct {
	RunDirectory      string
	TasksDirectory    string            // "" = the embedded seed tasks
	TaskIDs           []string          // empty = every task of the task set
	SkipCitationCheck bool              // true = do not re-check citations
	InfraBlockedTasks map[string]string // task id → reason from the runner (S70 fills it from S67's records); nil from the command
	Ablation          string            // the ablation the runner applied; "" = read it from events only (forge bench score)
	TaskFolderName    string            // optional folder under RunDirectory; "" = the task id
	Framework         string            // optional combination framework
	Model             string            // optional model id
	Repetition        int               // optional repetition number
}

// RecipePromotionService finds recurring verified claims and runs the human review of recipe proposals.
type RecipePromotionService interface {
	DetectProposals(ctx context.Context, request PromoteRecipesRequest) (benchmodels.RecipePromotionResult, error)
	ReviewProposals(ctx context.Context, prompter Prompter) ([]benchmodels.ProposalDecision, error)
	// PromoteRecipes runs DetectProposals then ReviewProposals and joins the results.
	PromoteRecipes(ctx context.Context, request PromoteRecipesRequest, prompter Prompter) (benchmodels.RecipePromotionResult, error)
}

// BenchRunnerService runs ForgeBench tasks through forge exec, one isolated folder per task.
// It keeps no state of its own between calls, so two RunTasks calls may run at the same time (S70 --workers);
// each call gets its own random run id and writes only its own run folder.
type BenchRunnerService interface {
	// LoadBenchTasks reads, filters and checks tasks (R04–R08).
	LoadBenchTasks(tasksDirectory string, filter string) ([]benchmodels.BenchTask, error)
	// RunBench is LoadBenchTasks followed by RunTasks.
	RunBench(ctx context.Context, options benchmodels.BenchRunOptions) (*benchmodels.BenchRun, error)
	// RunTasks runs the given tasks in the given order (S70 passes its own order).
	RunTasks(ctx context.Context, options benchmodels.BenchRunOptions, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error)
}

// BenchABService runs a paired A/B comparison of two Forge builds on ForgeBench.
type BenchABService interface {
	// RunAB runs every selected task with both binaries and applies the ship rule.
	// The request must already be validated. On must_not_ship, no_headline, cancelled and scoring
	// failures it returns the saved result together with the typed error.
	RunAB(ctx context.Context, request requests.BenchABRequest) (*benchmodels.ABResult, error)
}

// ScorecardTaskArtifacts are the repositories over one task's FORGE_DIR.
type ScorecardTaskArtifacts struct {
	ProjectRepository    ProjectRepository    // state.json
	IntentRepository     IntentRepository     // S04
	ResearchRepository   ResearchRepository   // S06
	EventRepository      EventRepository      // S07
	VariantRepository    VariantRepository    // S38
	ReportRepository     ReportRepository     // S21
	SimulationRepository SimulationRepository // S44
}

// RecipePromotionDependencies holds everything the service needs, built once by the factory.
type RecipePromotionDependencies struct {
	RecipeService             RecipeService
	ProposalRepository        ProposalRepository
	ProjectEvidenceRepository ProjectEvidenceRepository
	CurrentTime               func() time.Time
	Logger                    *slog.Logger
}

// BenchABDependencies are everything NewBenchABService needs.
type BenchABDependencies struct {
	BenchRunner        BenchRunnerService        // S67
	AblatedBenchRunner AblatedBenchRunnerService // S75: runs an ablated candidate arm; nil = ablation not wired
	ScorecardService   BenchScorecardService     // S66
	ProcessRunner      ProcessRunner
	ABResultRepository ABResultRepository
	RandomSource       io.Reader // crypto/rand.Reader in production
	Logger             *slog.Logger
	CurrentTime        func() time.Time
}

// BenchContributionService turns one failed production run into a local, anonymized ForgeBench draft.
type BenchContributionService interface {
	// ContributeProductionFailure needs request.Consent; the request must already be validated.
	ContributeProductionFailure(request requests.BenchContributeRequest) (*benchmodels.BenchContributionResult, error)
}

// BenchWorkspace is where one task runs. Absolute paths go to the child; relative ones to the repository.
type BenchWorkspace struct {
	TaskFolderRelative string // <out>/runs/<run>/<task> (slash path)
	TaskFolder         string // absolute
	WorkspaceFolder    string // absolute: <task>/workspace (child cwd and FORGE_PROJECT_DIR)
	ForgeFolder        string // absolute: <task>/workspace/.forge (child FORGE_DIR)
	TemporaryFolder    string // absolute: <task>/tmp (child TMPDIR)
	ForgeHomeFolder    string // absolute: <task>/forge-home (child FORGE_HOME)
	PersonaPath        string // absolute: <task>/persona.yaml
}

// AblatedBenchRunnerService runs ForgeBench tasks with one part of Forge switched off in every child (S75 D13).
// It is a second interface over the same runner, so BenchRunnerService stays as S67 wrote it.
type AblatedBenchRunnerService interface {
	// RunAblatedTasks is RunTasks with "--ablation <name>" given to every child forge exec; "" behaves like RunTasks.
	RunAblatedTasks(ctx context.Context, options benchmodels.BenchRunOptions, ablation string, tasks []benchmodels.BenchTask) (*benchmodels.BenchRun, error)
}

// RecipePromotionSettings holds the folders of the current project.
type RecipePromotionSettings struct {
	CurrentProjectDirectory string // absolute
	CurrentForgeDirectory   string // absolute
}

// BenchScorecardDependencies groups what the service uses (all required).
type BenchScorecardDependencies struct {
	OpenBenchTasks       func(tasksDirectory string) BenchTaskRepository // S59 repository; "" → embedded
	OpenTaskArtifacts    func(forgeDirectory string) ScorecardTaskArtifacts
	OpenWorkspaceStore   func(workspaceDirectory string) FileStore                          // nil: product measures are not measured
	QuoteVerifierService QuoteVerifierService                                               // S31
	SaveModelTable       func(runDirectory string, table benchmodels.BenchModelTable) error // nil: not saved
	ReadBenchRun         func(runDirectory string) (*benchmodels.BenchRun, error)           // nil: score task ids directly
}

// BenchContributionDependencies are everything the service may touch (R21). No adapter, model or network.
type BenchContributionDependencies struct {
	RunRepository               RunRepository               // S51
	RegressionFixtureRepository RegressionFixtureRepository // S55
	IntentRepository            IntentRepository            // S04
	SpecService                 SpecService                 // S05: GetSpec, SpecHash, CheckSpec
	SpecRepository              SpecRepository              // S05: SaveSpec for reference_spec.yaml
	BenchContributionRepository BenchContributionRepository // this spec
	OpenContributionTasks       func() BenchTaskRepository  // S59 repository over contributions/bench
	SecretScanner               SecretScanner               // S13
	Logger                      *slog.Logger
	CurrentTime                 func() time.Time
}

// BenchScorecardService turns a ForgeBench run's artifacts into a scorecard.
type BenchScorecardService interface {
	// ScoreRun scores every requested task and builds the headline, or withholds it when any task is infra-blocked.
	ScoreRun(ctx context.Context, request ScoreRunRequest) (*benchmodels.Scorecard, error)
}

// BenchRunnerDependencies are the ports the runner needs.
type BenchRunnerDependencies struct {
	ProcessRunner          ProcessRunner
	BenchRunRepository     BenchRunRepository
	EmbeddedTaskRepository BenchTaskRepository                                // assets.BenchTaskFiles, assets.BenchTaskDirectory
	OpenTaskDirectory      func(absoluteDirectory string) BenchTaskRepository // NewBenchTaskRepository(os.DirFS(dir), ".")
	// LoginService gives the user's saved OpenRouter key; each task gets a copy in its own forge folder (ADR 0008).
	LoginService LoginService
	// OpenTaskCredentials opens the credentials of a task's forge folder (NewCredentialsRepository on a LocalFileStore).
	OpenTaskCredentials func(absoluteForgeDirectory string) CredentialsRepository
	// OpenModelPrices opens the price list of a global Forge folder: the person's own one, or the one of a task.
	OpenModelPrices func(globalForgeDirectory string) ModelPriceRepository
	Logger          *slog.Logger
	Clock           func() time.Time
	RandomSource    io.Reader // crypto/rand.Reader in production
}

// NoResearchServices are the services wiring builds with the no-research lint and traceability services (§8).
type NoResearchServices struct {
	GapService     GapService     // NewAblatedGapService(…, AblationNoResearch, …)
	DesignService  DesignService  // S80 NewDisclosingDesignService around NewDesignService with the no-research lint service
	FixLoopService FixLoopService // NewFixLoopService over a VerifyService built with the no-research lint and traceability services
}

// BenchContributionSettings are plain values from wiring.
type BenchContributionSettings struct {
	HomeDirectory string // os.UserHomeDir(); "" when unknown
}

// BenchRunnerSettings are fixed for the process. All paths are absolute, except where a field says otherwise.
type BenchRunnerSettings struct {
	ProjectDirectory string   // absolute FORGE_PROJECT_DIR
	ForgeDirectory   string   // absolute FORGE_DIR (out must not be inside it)
	ForgeBinaryPath  string   // os.Executable()
	BaseEnvironment  []string // os.Environ()
	// GlobalForgeDirectory is MemoryConfig.GlobalForgeDirectory: "" when the home folder is unknown, and relative when
	// FORGE_HOME is.
	GlobalForgeDirectory string
}
