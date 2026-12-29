package types

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"time"

	"harness_cli/internal/models/buildmodels"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
)

// EdgeTestService runs the L2 edge tests of the workflow (PRD §10.3).
type EdgeTestService interface {
	// RunEdgeTests checks every edge of the spec and returns the L2 layer.
	// Errors: SpecService.GetSpec errors unchanged; ctx.Err() unchanged.
	RunEdgeTests(ctx context.Context) (verifymodels.LayerResult, error)
}

// EdgeBinding is one consumer input bound to a producer's output.
type EdgeBinding struct {
	Input    string   `json:"input"`    // consumer input name
	Producer string   `json:"producer"` // producer node id
	Path     []string `json:"path"`     // fields after ".out"; empty = the whole output
}

// SecretEnvFileService handles the secrets a workflow needs without ever asking for them during the build
// (feature 006). The build writes .env.example and an .env with empty values; the user fills in .env; the pipeline
// waits until every value is there; verify and simulate then run with those values.
type SecretEnvFileService interface {
	// WriteSecretEnvFiles writes .env.example, adds every missing name to .env and keeps .env out of git. A spec
	// without secrets writes nothing. A secrets entry that is not an environment name is refused.
	WriteSecretEnvFiles(spec *designmodels.WorkflowSpec) (buildmodels.SecretEnvFiles, error)
	// PrepareSecretEnvFiles loads the project's spec and writes its secret files like WriteSecretEnvFiles, so a
	// project built before .env existed, or whose spec gained a secret, still gets the names to fill in. Its
	// MissingNames are the secrets that have no value in .env or the shell.
	PrepareSecretEnvFiles() (buildmodels.SecretEnvFiles, error)
	// SecretEnvironment is the shell's environment plus every filled .env value whose name the shell does not set,
	// with the added values listed so output can be redacted. A value set in the shell wins over .env.
	SecretEnvironment() (buildmodels.SecretEnvironment, error)
}

// NodePromptInput is everything one builder prompt quotes as data.
type NodePromptInput struct {
	Node            designmodels.SpecNode
	Spec            *designmodels.WorkflowSpec
	Intent          *intakemodels.IntentContract
	CurrentBody     string
	CurrentPrompt   string                      // llm only
	EarlierFailures []sharedmodels.CheckFailure // rebuild only; "<assertion>: <message>" per line
	AnswerProblem   string                      // retry only
	Repair          bool                        // repair of an existing body: Read tool only
}

// EdgeCompatibility is the static result for one edge.
type EdgeCompatibility struct {
	From     string
	To       string
	DataEdge bool          // at least one binding of To names From
	Bindings []EdgeBinding // To's bindings that name From, in input-name order
	Status   sharedmodels.CheckStatus
	Failures []sharedmodels.CheckFailure
}

// EdgeTestFileRunner runs one TypeScript test file. S42's *NodeTestFileRunner satisfies it.
type EdgeTestFileRunner interface {
	CheckVersion(ctx context.Context) (string, error)
	RunTestFile(ctx context.Context, testFilePath string) (verifymodels.NodeResult, error)
}

// L1RunnerService runs the L1 test file of each workflow node and reports the L1 layer.
type L1RunnerService interface {
	// RunNodeTests runs the chosen nodes' test files (every node when nodeIDs is empty).
	// Errors: apperrors.ErrInvalidInput (field "node"), SpecService.GetSpec errors unchanged, ctx.Err() unchanged.
	RunNodeTests(ctx context.Context, nodeIDs []string) (verifymodels.LayerResult, error)
}

// NodeTestCase is one <testcase> of a JUnit report.
type NodeTestCase struct {
	Name           string // suite names and test name joined with " > "
	AtRoot         bool   // directly under <testsuites>
	Skipped        bool
	SkipReason     string // why the test skipped itself; "" when it does not say
	Failed         bool
	FailureType    string // <failure type>, for example testCodeFailure or testTimeoutFailure
	FailureMessage string // <failure message>
}

// BuildRun is what one build strategy needs after the spec, intent and builder profile have been loaded.
type BuildRun struct {
	Spec         *designmodels.WorkflowSpec
	Intent       *intakemodels.IntentContract
	Profile      *sharedmodels.AgentProfile
	SystemPrompt string
	Framework    string
	Repairs      *BuildRepairs // the repairs this build already used; nil = none yet
}

// BuildRepairs is what one build used of its repair limits. The build that starts again after a design change goes on
// with the same counts, so a design change that does not help cannot repeat without end.
type BuildRepairs struct {
	ByNode             map[string]int  // repairs done for each step
	EnvironmentRetried map[string]bool // steps whose passing environment failure was already retried
	StrongerForNode    map[string]bool // steps that may use the stronger model
}

// BuildStrategy makes the product of one framework.
type BuildStrategy interface {
	// Framework is the exact framework name this strategy builds.
	Framework() string
	// Build runs one build for this strategy's framework and returns its result and error.
	Build(ctx context.Context, run *BuildRun) (buildmodels.BuildResult, error)
}

// BuildService is `forge build`: it compiles the spec, lets the builder write each node's body and tests each node.
type BuildService interface {
	// Build runs one build. After the compile step a result comes back for every outcome, together with any error.
	Build(ctx context.Context) (buildmodels.BuildResult, error)
}

// NodeTestReport is every case of one report, in document order per level.
type NodeTestReport struct {
	Cases []NodeTestCase
}

// L1RunnerSettings are the knobs of the L1 runner. Zero values mean the defaults.
type L1RunnerSettings struct {
	SpecPath    string // "" = models.DefaultSpecPath
	WorkerLimit int    // < 1 = DefaultL1WorkerLimit
}

// FrameworkExportService exports the verified build to the framework the user picked in intake (D1671).
type FrameworkExportService interface {
	// ExportFramework compiles exports/<framework>/, ports every verified body for python-family frameworks,
	// and runs the export's load check. TypeScript needs no export and returns Exported false.
	ExportFramework(ctx context.Context, spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (buildmodels.FrameworkExport, error)
	// CheckFrameworkCanExport refuses an unknown framework, or a spec the framework's target cannot compile
	// (agent-sdk takes single-agent specs only), before the build pays for any builder run.
	CheckFrameworkCanExport(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) error
}

// NodeTestFileRunnerSettings are the knobs of one test file run. Zero values mean the defaults.
type NodeTestFileRunnerSettings struct {
	Timeout        time.Duration // <= 0 = DefaultNodeTestFileTimeout
	MaxReportBytes int           // <= 0 = DefaultMaxNodeTestReportBytes
}

// BuildDependencies are the services, adapters and store the build calls.
type BuildDependencies struct {
	PhaseService          PhaseService
	SpecService           SpecService
	IntentService         IntentService
	ProfileService        ProfileService
	CompileService        CompileService
	TestGenerationService TestGenerationService
	L1RunnerService       L1RunnerService
	CoreAdapter           CoreAdapter
	EventSink             EventSink     // the S07 EventLogService; it adds each run's cost to the project
	EventRunID            func() string // run id of progress events; nil skips them
	ProjectFileStore      FileStore
	DeploymentRepository  DeploymentRepository // S51; a canary or live deployment is never rebuilt in place
	// ProductEnvironmentService installs the product's Python packages when a yes is recorded; nil skips the step.
	ProductEnvironmentService ProductEnvironmentService
	ExportService             FrameworkExportService // D1671; exports the verified build to the picked framework
	SecretEnvFileService      SecretEnvFileService   // feature 006; writes .env and .env.example; nil skips
	// BuildStrategies are the registered build strategies, one per framework. nil means the six built-in strategies;
	// an explicit list without a framework's strategy refuses that framework (framework_has_no_strategy).
	BuildStrategies []BuildStrategy
	// PythonRunner runs the Python product's shared case tests during a direct Python build; nil skips the run.
	PythonRunner NodeRunner
	// NodeRunner runs the TypeScript product's whole-workflow sample runs; nil skips them.
	NodeRunner NodeRunner
	// SpecRepairService fixes a spec cause in the build repair loop; nil stops with the suggestion.
	SpecRepairService SpecRepairService
	// RepairPrompter is the person asked before a spec repair changes a signed promise; nil asks nobody.
	RepairPrompter Prompter
	// ConfigService reads the models block and stronger model decision; nil uses profile models.
	ConfigService ProjectConfigService
	// CauseChooser asks one closed-list small-model call when no cause rule matched; nil stops unknown.
	CauseChooser CauseChooser
}

// CauseChoiceRequest is the closed-list question asked of one small model when no cause rule matched.
type CauseChoiceRequest struct {
	NodeID   string
	Evidence string
	Causes   []string
	// RecordUsage, when set, hands the call's usage to the build so its cost is added to the build result.
	RecordUsage func(Usage)
}

// CauseChooser chooses one cause from the closed list for an unknown failure.
type CauseChooser interface {
	ChooseCause(ctx context.Context, request CauseChoiceRequest) (string, error)
}

// SpecRepairService applies a small checked spec patch after a person's yes (S05 step 6).
type SpecRepairService interface {
	RepairSpec(ctx context.Context, request SpecRepairRequest, prompter Prompter) (designmodels.SpecRepairOutcome, error)
}

// SecretEnvFileSettings are fixed for the process.
type SecretEnvFileSettings struct {
	BaseEnvironment []string // os.Environ() in wiring: a name set here counts as filled in
}

// EdgeTestSettings are the knobs of the edge tests. Zero values mean the defaults.
type EdgeTestSettings struct {
	SpecPath       string // "" = models.DefaultSpecPath
	SamplesPerEdge int    // < 1 = DefaultEdgeSamples
}

// FrameworkExportDependencies are what an export needs.
type FrameworkExportDependencies struct {
	CompileService   CompileService
	ProfileService   ProfileService
	CoreAdapter      CoreAdapter
	EventSink        EventSink
	ProjectFileStore FileStore
	PhaseService     PhaseService // optional: reads the saved difficulty number for thinking levels
}

// BuildSettings are the folder and random source of a build.
type BuildSettings struct {
	ProjectDirectory string    // absolute FORGE_PROJECT_DIR (builder working directory)
	RandomSource     io.Reader // run id suffixes; crypto/rand.Reader in wiring
	// PythonCheckEnvironment is the scrubbed environment of the Python product runs of a build: a few harmless
	// variables and PYTHONDONTWRITEBYTECODE=1, never Forge's secrets or PYTHONPATH.
	PythonCheckEnvironment []string
}

// TestGenerationService writes the L1 node tests of a workflow spec into a compiled project (PRD §10.2).
type TestGenerationService interface {
	// GenerateNodeTests writes tests/nodes/*.test.ts, tests/nodes/support/*.ts and fixture stubs into out
	// (the store rooted at the compiled project folder, the same store S34 compiled into) and returns every path the
	// suite uses, relative to that root with "/" separators, sorted in byte order. Safe to call again (R05, R22).
	// Errors: ErrInvalidInput (2), ErrRenderingTemplate (1), ErrWritingCompiledProject (1); nothing else.
	GenerateNodeTests(spec *designmodels.WorkflowSpec, out FileStore) ([]string, error)
}

// NodeTestGenerator builds the plan of one node kind.
type NodeTestGenerator interface {
	Kind() string
	BuildPlan(node designmodels.SpecNode, spec *designmodels.WorkflowSpec) (NodeTestPlan, []FixtureStub)
}

// CheckExampleRunner runs one already compiled step on an input example and returns its output.
// The build uses the product runtime when it is available, else Go samples the step's schema.
type CheckExampleRunner interface {
	RunExample(ctx context.Context, request ExampleRunRequest) (json.RawMessage, error)
}

// ExampleRunRequest is one step and input example for CheckExampleRunner.
type ExampleRunRequest struct {
	Spec   *designmodels.WorkflowSpec
	Node   designmodels.SpecNode
	Inputs json.RawMessage
}

// CheckExampleSettings configures generated check examples: an optional small model call and runtime.
type CheckExampleSettings struct {
	CoreAdapter      CoreAdapter
	Model            func() string // the small model, read at each call so a login during a session counts
	Runner           CheckExampleRunner
	WorkingDirectory string
}

// FixtureStub is one fixture file written only when it does not exist yet, or when it is a generated check
// example whose input changed.
type FixtureStub struct {
	Path      string
	Content   []byte
	Generated bool // a generated check example; a generated file may be regenerated when its input changed
}

// NodeTestPlan is the JSON every generated test file passes to its describe…Node call (§4.2). Field order is JSON order.
type NodeTestPlan struct {
	SchemaVersion int                        `json:"schema_version"`
	NodeID        string                     `json:"node_id"`
	Kind          string                     `json:"kind"`
	Asserts       []PlanAssert               `json:"asserts"`
	Fixtures      []PlanFixture              `json:"fixtures"`
	Mutants       []PlanFixture              `json:"mutants"`
	InputSchemas  map[string]json.RawMessage `json:"input_schemas"`
	PropertyRuns  int                        `json:"property_runs"`
	Trigger       *PlanTrigger               `json:"trigger"`
}

// PlanAssert is one parsed verify.assert entry; Problem is set when the text is outside the §4.5 grammar.
type PlanAssert struct {
	Text     string          `json:"text"`
	Path     []string        `json:"path"`
	Operator string          `json:"operator"`
	Value    json.RawMessage `json:"value"`
	Problem  string          `json:"problem"`
}

// PlanFixture is one fixture file of a plan; Problem is set when the entry is not a safe name or path.
type PlanFixture struct {
	Name    string `json:"name"`
	Path    string `json:"path"`
	Problem string `json:"problem"`
}

// PlanTrigger is the schedule a trigger test checks, with the fire times Go expects in each window.
type PlanTrigger struct {
	Type       string       `json:"type"`
	Expression string       `json:"expression"`
	TimeZone   string       `json:"time_zone"`
	Windows    []PlanWindow `json:"windows"`
	Problem    string       `json:"problem"`
}

// PlanWindow is one time window (from, until] with the number of fires and the first 50 fire times (RFC 3339 UTC).
type PlanWindow struct {
	Label         string   `json:"label"`
	From          string   `json:"from"`
	Until         string   `json:"until"`
	ExpectedCount int      `json:"expected_count"`
	ExpectedFirst []string `json:"expected_first"`
}

// FoundPython is one Python that fits a framework.
type FoundPython struct {
	Path    string
	Version string // for example "3.12.4"
}

// PythonFinder finds a Python whose version fits a framework.
type PythonFinder interface {
	// FindPythonFor returns the first fitting Python: the forced command, the project's own environment, PATH, then uv.
	// Errors: *sharederrors.ErrFrameworkRuntimeMissing when none fits, with the command that installs one.
	FindPythonFor(ctx context.Context, framework string) (FoundPython, error)
	// CheckForcedPython returns the same error when FORGE_PYTHON_COMMAND is set and does not fit, and nil when it fits
	// or is not set.
	CheckForcedPython(ctx context.Context, framework string) error
}

// PythonFinderDependencies are what PythonFinder calls.
type PythonFinderDependencies struct {
	ProcessRunner ProcessRunner
	ProjectStore  FileStore
	ForcedCommand string   // FORGE_PYTHON_COMMAND; "" when the user did not set it
	Environment   []string // the whole environment of the started programs; never API keys
}

// The three answers of CheckProductEnvironment (D85).
const (
	ProductEnvironmentReady      = "ready"       // the install finished, the Python fits and the packages import
	ProductEnvironmentNotReady   = "not_ready"   // something is missing; the install is allowed, so Forge may repair it
	ProductEnvironmentNotAllowed = "not_allowed" // something is missing, and nobody said yes to installing it yet
)

// ProductEnvironment says whether a Python product can run, and with which Python.
type ProductEnvironment struct {
	Status        string // one of the ProductEnvironment constants
	Reason        string // why it is not ready, in words; "" when ready
	PythonPath    string // the python to start; "" when not ready
	PythonVersion string
	// Warning says what of a deployed product does not work although it can run: the notice of a failed run. "" when
	// everything works.
	Warning string
	Reused  bool // true when the environment was ready before this call
}

// ProductEnvironmentRequest names the product CheckProductEnvironment looks at.
type ProductEnvironmentRequest struct {
	Framework string
	// DeployedPython is the python saved in the deployment, for a live run or a restored version: that python is
	// checked, whatever FORGE_PYTHON_COMMAND says by now. "" checks what a build or a deploy of today would use.
	DeployedPython string
}

// ProductEnvironmentChecker gives the one answer to "can this Python product run?". Build, its load check, deploy,
// update and every live run ask it, so they can never disagree.
type ProductEnvironmentChecker interface {
	// CheckProductEnvironment installs nothing and asks nobody. The packages come from the requirements.txt of the built
	// product. Plain Python without packages is ready with any Python that fits. A package that only the notice of a
	// failed run needs stops a new deploy, but is only a Warning for a product that is deployed.
	// Errors: *sharederrors.ErrFrameworkRuntimeMissing when FORGE_PYTHON_COMMAND does not fit, or when a product
	// without packages has no Python at all.
	CheckProductEnvironment(ctx context.Context, request ProductEnvironmentRequest) (ProductEnvironment, error)
}

// ProductPythonGuard makes sure research is not paid for a product that can never run.
type ProductPythonGuard interface {
	// GuardPythonCanBeUsed is nil when a fitting Python exists, or when uv may download one after a recorded yes. It asks
	// the prompter for that yes; a nil prompter asks nobody.
	// Errors: *sharederrors.ErrFrameworkRuntimeMissing with what the user can do.
	GuardPythonCanBeUsed(ctx context.Context, framework string, prompter Prompter) error
}

// ProductEnvironmentService checks, makes and repairs the Python environment of an exported product.
type ProductEnvironmentService interface {
	ProductEnvironmentChecker
	ProductPythonGuard
	// PrepareProductEnvironment makes exports/<framework>/.venv for a build, with the packages this Forge pins, after one
	// recorded yes. A nil prompter asks nobody: only an earlier recorded yes installs. A no is the status not_allowed,
	// not an error.
	// Errors: the finder's error when no Python fits; *builderrors.ErrPythonEnvironmentFailed when a step fails;
	// *builderrors.ErrPythonEnvironmentIsLink when the install would go through a link;
	// *builderrors.ErrPythonInstallRunning when another Forge installs into this project now.
	PrepareProductEnvironment(ctx context.Context, framework string, prompter Prompter) (ProductEnvironment, error)
	// RepairProductEnvironment makes the environment of the built product again, in place, also while it is deployed.
	// Nothing happens when it is ready.
	// Errors: those of PrepareProductEnvironment, and *builderrors.ErrPythonInstallNotAllowed without a yes.
	RepairProductEnvironment(ctx context.Context, framework string, prompter Prompter) (ProductEnvironment, error)
	// AllowInstall gets the yes for an install that comes later, and installs nothing. A product without packages needs
	// none.
	// Errors: *builderrors.ErrPythonInstallNotAllowed after a no, or when there is nobody to ask;
	// *builderrors.ErrPythonEnvironmentIsLink when the later install would go through a link.
	AllowInstall(ctx context.Context, framework string, prompter Prompter) error
}

// ProductEnvironmentDependencies are what ProductEnvironmentService calls.
type ProductEnvironmentDependencies struct {
	PythonFinder  PythonFinder
	ProcessRunner ProcessRunner
	ProjectStore  FileStore
	Config        ProjectConfigService
	SpecService   SpecService   // says whether plain Python needs the connector package
	IntentService IntentService // a failure notice can need a connector too
	Environment   []string      // the whole environment of the installers; never API keys
	// StartEnvironment is the whole environment of the short start, which needs no network: no proxy, no certificates
	// and no package index. nil means Environment.
	StartEnvironment []string
	EventSink        EventSink // shows the install's progress to the person; nil shows nothing
	CurrentTime      func() time.Time
	// ProgressInterval is how often an install says that it still runs; 0 means every 15 seconds.
	ProgressInterval time.Duration
	// DeploymentRepository stops a change while a deployment runs from the environment; nil skips the check.
	DeploymentRepository DeploymentRepository
	// InstallLock lets one Forge at a time install into this project; nil takes no lock.
	InstallLock RunLock
	// InstallLockFile is where that lock is, for the message about a file that a killed Forge left beside it.
	InstallLockFile string
	// IsProcessRunning tells the lock of a running install from one that a killed Forge left behind.
	IsProcessRunning func(processID int) bool
	Logger           *slog.Logger // nil logs nothing
}
