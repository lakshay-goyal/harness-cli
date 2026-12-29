package types

import (
	"context"
	"log/slog"
	"time"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
)

// Prompter asks the user one typed question and returns a checked answer.
// Implementations: cli.TerminalPrompter (a person) and adapters.AnswerFilePrompter (headless).
// A Prompter is used by one goroutine at a time.
type Prompter interface {
	Ask(question sharedmodels.Question) (sharedmodels.Answer, error)
}

// PersonPrompter is a Prompter that says whether a person reads its questions. A prompter without this method (an
// answers file, defaults only, a simulated persona) never counts as a person, so it cannot sign a contract again.
type PersonPrompter interface {
	Prompter
	AsksPerson() bool
}

// AnswerFileReader is a Prompter that says which answer file it answers from, "" for none, and shows the file's answer
// for an intake slot that no question asks. A prompter that wraps another one passes both on.
type AnswerFileReader interface {
	Prompter
	AnswerFilePath() string
	AnswerForSlot(slotID string) ([]string, bool)
}

// ObservedEventLogService is the event log plus one listener that sees every event as it is written. The forge
// agent's terminal UI listens, so the user sees the tool calls the phase services' own agents make (ADR 0009).
type ObservedEventLogService interface {
	EventLogService
	// SetListener replaces the listener; nil stops listening. The listener must be safe to call from any
	// goroutine, because research facets emit from RunBounded's goroutines.
	SetListener(listener func(event Event))
	// AddListener adds a listener next to the others and returns a function that removes it again. The listener
	// must be safe to call from any goroutine.
	AddListener(listener func(event Event)) func()
}

// PhaseService moves the project through its phases. It is used by one goroutine at a time (D23):
// each method loads, changes and saves state.json, so callers never call it from RunBounded workers. The event log
// calls it under its own lock, while the goroutine that started the workers waits for them.
type PhaseService interface {
	// CurrentState returns the saved project state, upgraded to the current version.
	CurrentState() (*sharedmodels.ProjectState, error)
	// StartPhase starts a phase, or resumes it when it is already running.
	StartPhase(phase sharedmodels.ProjectPhase) error
	// ContinuePhase tells that a running phase goes on, for example in a later Forge process. The saved state stays as
	// it is; the events get a phase_started when the last command ended the phase with a cancel or a failure.
	ContinuePhase(phase sharedmodels.ProjectPhase) error
	// RecordGate saves one gate decision for a running phase.
	RecordGate(gate sharedmodels.GateRecord) error
	// CompletePhase marks a running phase passed once its gate is approved for this run.
	CompletePhase(phase sharedmodels.ProjectPhase) error
	// BlockPhase stops a running phase with a reason.
	BlockPhase(phase sharedmodels.ProjectPhase, reason string) error
	// CancelPhase stops a running phase like BlockPhase, because the user cancelled it. The events then say cancelled
	// instead of failed, without reading the reason.
	CancelPhase(phase sharedmodels.ProjectPhase, reason string) error
	// AddBuildCost adds an amount in US dollars to the project's build cost. isEstimate marks a list price.
	AddBuildCost(costUSD float64, isEstimate bool) error
	// AddUnknownCostTokens adds the tokens (0 or more) of a run whose cost is unknown, so status shows them instead of $0.
	AddUnknownCostTokens(tokens int) error
	// AddCodexUsage counts one Codex call and its tokens (0 or more). Codex has no price, so no cost changes.
	AddCodexUsage(tokens int) error
	// AppendAudit adds one entry to .forge/audit.jsonl.
	AppendAudit(entry sharedmodels.AuditEntry) error
	// ListAudit returns every audit entry, oldest first.
	ListAudit() ([]sharedmodels.AuditEntry, error)
	// SetDifficulty saves the request's difficulty score in state.json.
	SetDifficulty(score sharedmodels.ComplexityScore) error
	// SetUserDifficulty saves the user's difficulty number, keeping the existing reasons, in one locked change.
	SetUserDifficulty(number int) (sharedmodels.ComplexityScore, error)
	// SetThinkingFallback remembers the lowest thinking level one model accepted instead of off.
	SetThinkingFallback(model string, level string) error
	// RecordThinkingFallback saves the fallback and reports whether the saved value changed, in one locked change.
	RecordThinkingFallback(model string, level string) (bool, error)
}

// PhaseRunReporter makes sure that every phase_started event gets its phase_finished event, also when a command or a tool
// call stops in the middle of a phase. It changes no saved phase: state.json keeps "running", so the phase can go on.
type PhaseRunReporter interface {
	// EndRun tells how a command or a tool call ended. A phase it started and left open is reported as cancelled or
	// failed. A phase that waits for the user stays open. It also frees the project for other Forge windows.
	EndRun(ctx context.Context, runError error)
	// KeepPhaseOpen is called before a phase is tried several times. Until EndKeptPhase, a failed try saves the state as
	// always, but the phase does not end in the events.
	KeepPhaseOpen(phase sharedmodels.ProjectPhase)
	// EndKeptPhase is called after the last try and sends its failed end. After a pass there is nothing left to send,
	// and after a cancel EndRun ends the phase.
	EndKeptPhase(ctx context.Context)
	// AddCandidate makes the next EndRun also end the phases of a candidate project, which keeps its own event log.
	// The candidate then works without a phase lock of its own.
	AddCandidate(candidate PhaseRunReporter)
}

// HeartbeatBeat is one heartbeat: the current label and how many silent seconds passed.
type HeartbeatBeat struct {
	Label          string
	ElapsedSeconds int64
}

// Heartbeat tells when Forge should say what it is working on after a silence. It starts no goroutine: the caller
// asks Due on its own tick. While a question waits for the user no heartbeat is due.
type Heartbeat interface {
	// Start begins a new piece of work with its first label.
	Start(label string)
	// NoteEvent notes one event: it resets the silent time and takes the label of a progress event. A wait for the
	// user pauses the heartbeat until it ends.
	NoteEvent(event Event)
	// NoteActivity resets the silent time for work that sends no event, such as streamed text. It keeps the label and
	// does not end a wait for the user.
	NoteActivity()
	// Stop ends the heartbeat; Start begins again later.
	Stop()
	// SetWaiting pauses the heartbeat while Forge waits for the user, and resumes the silent time afterwards.
	SetWaiting(waiting bool)
	// Due returns a beat when 15 silent seconds passed, and false otherwise.
	Due() (HeartbeatBeat, bool)
}

// EventEmittingPhaseService is a PhaseService that reports its phases as events.
type EventEmittingPhaseService interface {
	PhaseService
	PhaseRunReporter
}

// LoginService keeps the user's own OpenRouter API key. Forge has no shared key: every model call uses the key
// saved here by `forge login` (ADR 0008).
type LoginService interface {
	// Login checks the key with OpenRouter and saves it only when OpenRouter accepts it.
	Login(ctx context.Context, request requests.LoginRequest) (sharedmodels.Credentials, error)
	// SavedOpenRouterAPIKey returns the saved key, or ErrNotLoggedIn when `forge login` was never run.
	SavedOpenRouterAPIKey() (string, error)
	// SavedAgentModel returns the model `forge login` saved, or sharedmodels.DefaultAgentModel when none is saved.
	SavedAgentModel() string
	// ModelNotice returns one sentence about a model that OpenRouter's saved list does not name, or that cannot use tools.
	// It is blank when all is well or no list is saved. It is a notice, never a refusal.
	ModelNotice(model string) string
	// SavedFramework returns the framework the first login fixed, or typescript when none is saved yet.
	SavedFramework() string
	// FixedFramework returns the framework the first login fixed, and false when none is saved yet.
	FixedFramework() (string, bool)
	// FrameworkSettledAtSigning is true when a contract file exists but names no framework the project can use yet
	// (unsigned, edited or unreadable) and config.json has none: login then asks no framework question and saves only
	// the key and the model. The framework is settled when the contract is signed (D89).
	FrameworkSettledAtSigning() bool
}

// SetupCheckItem is one thing that must be ready before Forge accepts a request.
type SetupCheckItem struct {
	Name   string `json:"name"`   // openrouter_key | helper_folder | node | helper_sdk | product_runtime
	Status string `json:"status"` // ok | missing | wrong_version | not_needed | unknown
	Found  string `json:"found"`
	Needed string `json:"needed"`
	Fix    string `json:"fix"` // one command, or one sentence
}

// Names and statuses of the setup check items.
const (
	SetupItemOpenRouterKey  = "openrouter_key"
	SetupItemHelperFolder   = "helper_folder"
	SetupItemNode           = "node"
	SetupItemHelperSDK      = "helper_sdk"
	SetupItemProductRuntime = "product_runtime"

	SetupStatusOK           = "ok"
	SetupStatusMissing      = "missing"
	SetupStatusWrongVersion = "wrong_version"
	SetupStatusNotNeeded    = "not_needed"
	SetupStatusUnknown      = "unknown"
)

// NodeVersionChecker checks that node is installed and at least the version Forge builds for.
type NodeVersionChecker interface {
	// CheckNodeVersion returns the version text on success, or ErrNodeNotInstalled, ErrNodeTooOld or
	// ErrNodeVersionUnreadable from compile-target.
	CheckNodeVersion(ctx context.Context) (string, error)
}

// HelperEnvironment describes the configured AI helper for the setup check. It starts the helper without an
// OpenRouter key, so the check calls no model.
type HelperEnvironment interface {
	// Core returns sidecar-ts, sidecar-py, scripted, or "" when the setting is unusable.
	Core() string
	// Language returns typescript or python.
	Language() string
	// EntryPath returns the file that must exist before the helper can start.
	EntryPath() (string, error)
	// EntryExists reports whether the helper entry file exists.
	EntryExists() (bool, error)
	// Folder returns the helper folder that holds package.json / pyproject.toml.
	Folder() (string, error)
	// PinnedSDKVersion returns the SDK version this Forge pins for the helper.
	PinnedSDKVersion() string
	// VenvReady reports whether the Python helper has its own .venv; true for the TypeScript helper.
	VenvReady() bool
	// RepairCommand returns the full command that installs the helper's SDK.
	RepairCommand() (string, error)
	// ReadHello starts the helper without an OpenRouter key, reads its hello answer within timeout and stops it.
	ReadHello(ctx context.Context, timeout time.Duration) (HelloResult, error)
}

// SetupCheckDependencies are what SetupCheckService calls.
type SetupCheckDependencies struct {
	LoginService   LoginService
	PythonFinder   PythonFinder
	NodeChecker    NodeVersionChecker
	Helper         HelperEnvironment
	ProcessRunner  ProcessRunner
	ProgramCommand string // full path of the running program used in fix commands
	// HelperTimeout is how long the helper hello check may take; 0 means SetupHelperTimeout (10s).
	HelperTimeout time.Duration
	Logger        *slog.Logger
}

// SetupCheckService checks that this computer is ready before Forge accepts a request.
type SetupCheckService interface {
	// Check returns every item in order and never stops at the first problem.
	Check(ctx context.Context) []SetupCheckItem
	// CanRepairHelper reports whether npm ci can run in the helper folder now.
	CanRepairHelper() bool
	// RepairHelper runs npm ci in the helper folder. The caller has already asked the user.
	RepairHelper(ctx context.Context) error
}

// Where a found framework came from (FrameworkFinding.Source).
const (
	FrameworkSourceConfig   = "config.json"
	FrameworkSourceContract = "the signed contract"
	FrameworkSourceOldCopy  = "an old copy"
)

// FrameworkFinding is the answer to "which framework does this project use, and where does that come from" (D75).
type FrameworkFinding struct {
	// Framework is the answer, lower-cased but not checked against the known names; "" when nothing is known.
	Framework string
	// Source says where Framework came from: one of the FrameworkSource constants, or "" when it is blank.
	Source string
	// Config is what config.json says ("" = none). Signed is the framework of a signed contract ("" = no signed contract).
	Config string
	Signed string
	// SignatureFits is true when the signed contract was not edited after signing.
	SignatureFits bool
	// ContractExists is true when intent.yaml exists, signed or not. Then no old copy is ever used.
	ContractExists bool
	// ContractError is set when intent.yaml exists but cannot be read; then only config.json counts.
	ContractError error
}

// FrameworkFinder finds the project's framework with one rule: config.json, then the signed contract when its
// signature fits, then an old copy (preferences, answers, credentials.json) only when no contract exists. It only
// reads. An error means config.json cannot be read.
type FrameworkFinder interface {
	FindFramework() (FrameworkFinding, error)
}

// ProjectConfigService reads and updates .forge/config.json. It is the first place Forge looks before asking the
// user a question: login choices, intake answers and records of the agent's questions and major decisions live there.
type ProjectConfigService interface {
	// LoadConfig returns the config; a missing file is an empty config, never an error.
	LoadConfig() (*sharedmodels.ProjectConfig, error)
	// SaveConfig writes the config with the current schema version.
	SaveConfig(config *sharedmodels.ProjectConfig) error
	// EnsureConfig creates an empty config file when none exists yet.
	EnsureConfig() error
	// SetPreferences saves login and other persistent inputs (framework, model, ...), creating the file if needed.
	// Another framework than the saved one is refused with ErrFrameworkIsFixed. RememberAnswer and ForgetAnswers
	// refuse the framework slot in the same way.
	SetPreferences(preferences map[string]string) error
	// RememberAnswer saves one answer, replacing an earlier answer for the same slot or question text.
	RememberAnswer(answer sharedmodels.ConfigAnswer) error
	// ForgetAnswers removes saved answers for these slots.
	ForgetAnswers(slotIDs []string) error
	// FindAnswerForSlot finds a saved answer or preference for one intake slot.
	FindAnswerForSlot(slotID string) (sharedmodels.ConfigAnswer, bool, error)
	// FindAnswerToQuestion finds an earlier answer to the same question text (case and spacing ignored).
	FindAnswerToQuestion(questionText string) (sharedmodels.ConfigAnswer, bool, error)
	// MoveAnswersToGoal updates the goal of every saved slot answer.
	MoveAnswersToGoal(goal string) error
	// RecordDecision appends a stage question and answer to the decisions, replacing the same question id and text.
	RecordDecision(decision sharedmodels.ConfigDecision) error
}

// SecretScanner finds literal secrets in text.
type SecretScanner interface {
	FindLiteralSecrets(text string) []sharedmodels.SecretMatch // sorted by Start, merged; nil or empty both mean none
}

// ToolGateService decides every agent tool call. It never returns an error: any failure is a deny.
type ToolGateService interface {
	// DecideToolCall answers allow, deny or capture for one tool call, and logs the answer.
	DecideToolCall(request sharedmodels.ToolCallRequest) sharedmodels.ToolCallDecision
}

// EventLogService is the EventSink every run writes to. It logs events, keeps session records and adds build cost.
// It is the only writer of events.jsonl: it gives every event its number, phase and elapsed time. Workers may emit in
// parallel.
type EventLogService interface {
	EventSink
	EventAppender
	OpenPhaseFinder
	// ListEvents returns the events of one run in file order (every event when runID is blank).
	ListEvents(runID string) ([]Event, error)
	// FindSession returns the saved record of one agent session.
	FindSession(sessionID string) (*SessionRecord, error)
}

// OpenPhase is a phase that has a phase_started event without its phase_finished event.
type OpenPhase struct {
	Phase     string
	StartedAt time.Time
}

// OpenPhaseFinder tells which phases are open. The saved event log answers, so a phase that an earlier Forge process
// started is found too.
type OpenPhaseFinder interface {
	// FindOpenPhases returns the open phases in the order they started. A log that cannot be read has none.
	FindOpenPhases() []OpenPhase
}

// EventAppender stores an event of a run that another program recorded. It counts no session and no cost.
type EventAppender interface {
	// AppendEvent gives the event its number and writes it as one line.
	AppendEvent(event Event) error
}

// CostService prices model usage and projects a workflow's monthly run cost. It does no I/O and no logging.
type CostService interface {
	ModelPriceLookup
	// PriceUsage returns the USD cost of the tokens in one usage. Every price of a model's tokens comes from here.
	PriceUsage(usage Usage) (float64, error)
	// ProjectMonthlyCost returns the expected monthly run cost of a spec.
	ProjectMonthlyCost(spec *designmodels.WorkflowSpec, intent *intakemodels.IntentContract) (sharedmodels.CostProjection, error)
}

// ModelPriceLookup finds the list price of a model. It is the one place every cost in US dollars comes from.
type ModelPriceLookup interface {
	// FindModelPrice returns the price of a Forge or OpenRouter model id, or false when no list has a price for it. The
	// answer also holds the model's ContextWindowTokens and ToolSupport, which are 0 and blank when unknown.
	FindModelPrice(model string) (ModelListPrice, bool)
}

// ModelPriceService keeps the model list of OpenRouter up to date and looks prices and models up in it.
type ModelPriceService interface {
	ModelPriceLookup
	// ModelNotice returns one sentence when the saved list does not name the model, or names it without tool support.
	// It is blank when all is well or nothing is known, and it never refuses a model.
	ModelNotice(model string) string
	// RefreshModelPrices downloads the list now. A failure keeps the saved list and is returned.
	RefreshModelPrices(ctx context.Context) error
	// RefreshModelPricesIfStale downloads the list only when there is none or it is older than 7 days.
	RefreshModelPricesIfStale(ctx context.Context) error
}

// ModelPriceCatalog is the ModelPriceService plus the highest price it knows, which limits tokens without a price.
type ModelPriceCatalog interface {
	ModelPriceService
	// HighestPricePerMillionUSD returns the highest list price of any known model, per million tokens.
	HighestPricePerMillionUSD() float64
}

// RunCostService works out what one agent run cost from its tokens and the list prices.
type RunCostService interface {
	// PriceRun returns the usage with its run cost, session cost and cost source. savedRecord is the record of
	// the session the run resumed, or nil for a new session.
	PriceRun(usage Usage, savedRecord *SessionRecord) Usage
}

// RunUsagePricer prices the usage a core reported for one run. The sidecar core calls it before it reports the run.
type RunUsagePricer interface {
	// PriceReportedUsage returns the usage with its cost. resumedSessionID is "" for a new session. For a run with
	// helper calls it waits some seconds for their real cost, until ctx ends.
	PriceReportedUsage(ctx context.Context, usage Usage, resumedSessionID string) Usage
	// RecordForkedSession notes that a forked session starts counting its tokens at zero.
	RecordForkedSession(sourceSessionID string, forkedSessionID string)
}

// ProjectService creates a project and reads its status.
type ProjectService interface {
	// InitProject puts the folder under git, writes FORGE.md and saves state.json, in that order (D15).
	// The request must already be validated.
	InitProject(ctx context.Context, request requests.InitProjectRequest) (sharedmodels.ProjectInitOutcome, error)
	// GetProjectStatus returns the saved project.
	GetProjectStatus() (*sharedmodels.ProjectState, error)
}

// ToolGateSettings are the two folders paths are checked against. Both must be absolute.
type ToolGateSettings struct {
	ProjectDirectory string // FORGE_PROJECT_DIR made absolute; the agent's working directory
	ForgeDirectory   string // FORGE_DIR made absolute; what ".forge/" means in patterns
}

// ProfileService gives validated agent profiles, their system prompts and the tool catalog.
type ProfileService interface {
	// GetProfile returns one valid profile: ErrProfileNotFound (3), ErrInvalidProfile (2) or ErrLoadingProfile (1) otherwise.
	GetProfile(name string) (*sharedmodels.AgentProfile, error)
	// ListProfiles returns the seven valid profiles in name order; an override file with an unknown name is ErrInvalidProfile.
	ListProfiles() ([]sharedmodels.AgentProfile, error)
	// GetSystemPrompt returns the non-blank prompt text of a profile, or ErrLoadingSystemPrompt (1).
	GetSystemPrompt(profile sharedmodels.AgentProfile) (string, error)
	// GetToolCatalog returns the valid tool catalog, or ErrLoadingToolCatalog (1).
	GetToolCatalog() (*sharedmodels.ToolCatalog, error)
}

// ForgeIndexService writes, grows and reads the project's FORGE.md.
type ForgeIndexService interface {
	// CreateForgeIndex writes the 15-line FORGE.md of a new project; an existing file is kept untouched (D03).
	CreateForgeIndex(projectName string, goal string) (sharedmodels.ForgeIndexWriteResult, error)
	// AddIndexPointsForPhase adds the phase's index points to the Forge block (R12).
	// No FORGE.md → nothing written (D19); no block → one is appended at the end of the file.
	AddIndexPointsForPhase(phase sharedmodels.ProjectPhase) error
	// ReadForgeIndexText returns FORGE.md's text, or "" when there is no FORGE.md (R09).
	ReadForgeIndexText() (string, error)
}

// BuildCostRecorder adds a run's cost to the project's build cost. S03's PhaseService satisfies it.
type BuildCostRecorder interface {
	AddBuildCost(costUSD float64, isEstimate bool) error
	// AddUnknownCostTokens records the tokens of a run whose price is unknown.
	AddUnknownCostTokens(tokens int) error
	// AddCodexUsage counts one Codex call and its tokens.
	AddCodexUsage(tokens int) error
}

// EventRedactor removes secrets from event text. S13 supplies the real one through wiring.
type EventRedactor interface {
	RedactText(text string) string
}

// ForgeIndexSettings holds what the service cannot find out itself.
type ForgeIndexSettings struct {
	ForgeFolderPath string // the forge folder as seen from the project root; ".forge" when blank (D20)
}

// UsePolicyService decides whether Forge may build a workflow for a goal (PRD §14).
type UsePolicyService interface {
	// ClassifyRequest runs the rules, then the classifier. On a refusal it returns the
	// filled verdict AND *apperrors.ErrRequestRefused. On any other error the verdict is zero.
	ClassifyRequest(ctx context.Context, goal string) (sharedmodels.PolicyVerdict, error)
	// ApplyVerdictToIntent writes a regulated verdict into the intent (autonomy capped at L1).
	ApplyVerdictToIntent(intent *intakemodels.IntentContract, verdict sharedmodels.PolicyVerdict) (sharedmodels.PolicyApplication, error)
	// CheckIntentAutonomy is the guard S29 runs before signing: regulated ⇒ autonomy L0 or L1.
	CheckIntentAutonomy(intent *intakemodels.IntentContract) error
}

// UsePolicySettings groups the embedded files and the model name the service needs.
type UsePolicySettings struct {
	RulesJSON         []byte        // assets.UsePolicyRulesJSON
	VerdictSchemaJSON []byte        // assets.UsePolicyVerdictSchemaJSON
	HelperModel       func() string // the small model, read at each call so a login during a session counts
	WorkingDirectory  string        // absolute project directory, sent as AgentRunRequest.WorkingDirectory (S17 R04)
	Framework         string        // the fixed framework for the task card, from login/config when known
	PhaseService      PhaseService  // saves the per-model thinking fallback; nil keeps none
}

// PolicyRuleMatch is one rule (or regulated domain) whose phrases were found in the goal.
// Phrase is the first matching any_of phrase, as written in the rule file.
type PolicyRuleMatch struct {
	CategoryID string
	RuleID     string
	Phrase     string
}

// RunSummaryService builds and saves runs/<run-id>/summary.json.
type RunSummaryService interface {
	// BuildRunSummary reads the run's events and project state into one summary.
	BuildRunSummary(runID string, runError error) (*sharedmodels.RunSummary, error)
	// WriteRunSummary builds and saves runs/<run-id>/summary.json.
	WriteRunSummary(runID string, runError error) (*sharedmodels.RunSummary, error)
}

// RunSummaryDependencies groups what the summary service reads. Only SummaryRepository is required.
type RunSummaryDependencies struct {
	SummaryRepository  RunSummaryRepository
	EventRepository    EventRepository
	ProjectRepository  ProjectRepository
	IntentRepository   IntentRepository
	ResearchRepository ResearchRepository
	SpecRepository     SpecRepository
	ProofRepository    RunProofRepository
	Redactor           EventRedactor
	Logger             *slog.Logger
}

// RunCleanupResult says what a cleanup removed and kept.
type RunCleanupResult struct {
	RemovedWork  []string // runs/<run-id>/work and outputs paths removed
	RemovedCache []string // cache/ paths removed
	KeptRuns     []string // run ids kept with full logs
	Protected    []string // deployed run ids never touched
	Message      string   // one line for the user; empty when nothing was removed
}

// RunCleanupService keeps the last ten runs and clears the cache.
type RunCleanupService interface {
	// Clean removes, from runs older than the last ten, the saved outputs/ and those work/ files that a newer run also
	// has. It never touches a deployed run, and it reports what it removed.
	Clean() (RunCleanupResult, error)
	// ClearCache removes cache/, which can be deleted at any time, and reports what it removed.
	ClearCache() (RunCleanupResult, error)
}
