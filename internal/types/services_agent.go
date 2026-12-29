package types

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"harness_cli/internal/models/agentmodels"
	"harness_cli/internal/requests"
)

// ToolboxDependencies are the phase services the agent's tools call. They are the same services the old
// one-command-per-phase CLI called, so the agent and the hidden commands share one implementation.
type ToolboxDependencies struct {
	ProjectService ProjectService
	PhaseService   PhaseService
	PhaseRuns      PhaseRunReporter // told how every tool call ended; nil tells nobody
	IntentService  IntentService
	IntakeService  IntakeService
	// FrameworkChangeService asks before a stage when the framework in config.json was edited; required: nil makes every use an error.
	FrameworkChangeService   FrameworkChangeService
	ResearchFacetService     ResearchFacetService
	FocusedResearcherService FocusedResearcherService // S10 sequential researcher; nil keeps facet-only tests
	ResearchRepository       ResearchRepository
	QuoteVerifierService     QuoteVerifierService
	GapService               GapService
	DesignService            DesignService
	SpecService              SpecService
	SpecLintService          SpecLintService
	SpecDiagramService       SpecDiagramService
	BuildService             BuildService
	// ProductPythonGuard checks the picked framework's Python before research forgets anything; nil skips the check.
	ProductPythonGuard ProductPythonGuard
	// ProductEnvironmentService asks before the build whether the product's Python packages may be installed; nil skips.
	ProductEnvironmentService ProductEnvironmentService
	SecretEnvFileService      SecretEnvFileService
	FixLoopService            FixLoopService
	SimulationService         SimulationService
	N8nImageService           N8nImageService // offers to download the pinned n8n image; nil skips the offer
	AcceptanceService         AcceptanceService
	ReportRenderService       ReportRenderService
	RunQueryService           RunQueryService      // project_status shows a scheduled run that was stopped; nil shows none
	SavedAnswerService        SavedAnswerService   // .forge/answers.json: ask_user reuses and saves answers
	ConfigService             ProjectConfigService // .forge/config.json: answers and decisions checked and recorded
	MemoryService             MemoryService        // remember and forget_memory; nil means memory is off
	Logger                    *slog.Logger
}

// MemoryService keeps the agent's long-term memory: facts and procedures in a global and a project scope, and an
// episode log of the project. It builds the memory block every session starts with.
type MemoryService interface {
	// Remember saves one entry, replacing the entry with the same name. It reports whether one was replaced.
	Remember(request requests.RememberMemoryRequest) (bool, error)
	// Forget deletes one entry.
	Forget(request requests.ForgetMemoryRequest) error
	// SessionContext is the memory block appended to the system prompt. It never fails: a memory that cannot be
	// read is logged and left out, because a broken memory file must not stop the session.
	SessionContext() string
	// RecordEpisode appends one episode to the project's log. A failed write is only logged.
	RecordEpisode(episode agentmodels.Episode)
	// CheckRemember runs every check Remember runs before it saves (the input, the scope, no secret), without
	// saving. The reflection uses it so the person is never asked to approve a change that would be refused.
	CheckRemember(request requests.RememberMemoryRequest) error
	// MemoryOverview lists every saved entry and the newest episodes, for the /memory screen and the reflection.
	// Like SessionContext it never fails: an unreadable file is marked Unreadable.
	MemoryOverview() MemoryOverview
}

// ReflectionOutcome is what one end-of-session reflection changed.
type ReflectionOutcome struct {
	Skipped   bool // there was no new turn since the last reflection, so no model call was made
	Saved     int
	Updated   int
	Forgotten int
	Declined  int      // proposed changes the person said no to
	Refused   []string // one line per operation memory refused, with the reason
	Summary   string
}

// AgentService runs the interactive forge agent: it sends the conversation to the model, runs the tools the model
// picks and repeats until the model answers without calling a tool.
type AgentService interface {
	// NewSession starts an empty conversation with the system prompt and the given model.
	NewSession(model string) *Session
	// RunTurn adds the user's prompt to the session and runs the agent until it answers. Questions the phase
	// services ask go to prompter; reasoning, text and tool calls go to observer as they happen.
	RunTurn(ctx context.Context, session *Session, userPrompt string, prompter Prompter, observer Observer) error
	// ToolNames lists the tools the agent can call, in the order the model sees them.
	ToolNames() []string
	// ReflectOnSession is the end-of-session reflection: one model call that reads the session and proposes memory
	// changes, which the person approves through the prompter before they are saved. It is skipped when there was
	// no new turn since the last reflection.
	ReflectOnSession(ctx context.Context, session *Session, prompter Prompter) (ReflectionOutcome, error)
	// CompactSession compacts the conversation now (/compact): lossless steps first, then, unless the request
	// asks for lossless steps only, a summary of the older messages.
	CompactSession(ctx context.Context, session *Session, request requests.CompactConversationRequest) (CompactionOutcome, error)
}

// ChatService saves the conversations of a project and goes on with a saved one. One Forge process at a time has a chat
// open. It is not safe for concurrent use: while a turn runs, only the turn calls it.
type ChatService interface {
	// SaveChat saves the conversation without its secrets and keeps it open. A failure is only logged, because it must not
	// stop the turn. A conversation without a prompt is not saved.
	SaveChat(session *Session)
	// ListChats returns the saved chats that can be gone on with, the newest first, at most ten and without the open one.
	ListChats() ([]ChatSummary, error)
	// ContinueChat opens a saved chat and returns its session; a blank chatID means the newest chat. freshSession is a new
	// session: its system prompt holds the memory of today. keepFreshModel keeps its model too, instead of the saved one.
	ContinueChat(chatID string, freshSession *Session, keepFreshModel bool) (*Session, error)
	// CloseChat lets another window open the chat. It reports whether a saved chat was open, which the person can go on with.
	CloseChat() bool
	// SavedChatIDs returns the id of every saved chat, also of one that cannot be read.
	SavedChatIDs() []string
}

// ChatSummary is one saved chat in the list of /resume.
type ChatSummary struct {
	ID           string
	Title        string // the first prompt, on one line
	ChangedAt    time.Time
	MessageCount int
}

// ChatDependencies are the chat files and what the service needs to hide secrets in them.
type ChatDependencies struct {
	ChatRepository       ChatRepository
	SecretEnvFileService SecretEnvFileService   // the values of .env; nil hides none
	SavedAPIKey          OpenRouterAPIKeySource // the saved OpenRouter key; nil hides none
	SecretScanner        SecretScanner
	Logger               *slog.Logger
	CurrentTime          func() time.Time
}

// ToolboxSettings are fixed for the process.
type ToolboxSettings struct {
	ProjectDirectory string // absolute; read_project_file never leaves it
	// MaxGrepFilesSearched bounds how many files one grep_project call reads; 0 means maxGrepFilesSearched. The walk of the
	// file tools stops at ten files or folders for each file a search may open.
	MaxGrepFilesSearched int
}

// ToolHandler runs one tool with its decoded arguments and returns what to show the model.
type ToolHandler func(ctx context.Context, arguments json.RawMessage, prompter Prompter) (any, error)

// MemoryOverview is what memory holds now.
type MemoryOverview struct {
	GlobalFolder   string          // "" when global memory is off
	ProjectFolder  string          // the project's .forge/memory
	Sections       []MemorySection // global facts, global procedures, project facts, project procedures
	EpisodeCount   int
	RecentEpisodes []string // the newest RecentEpisodesInSession episodes, one line each, oldest first
}

// CompactionOutcome is what one compaction changed. Token counts are estimates (characters ÷ 4).
type CompactionOutcome struct {
	Skipped             bool // the conversation had nothing to compact
	TokensBefore        int
	TokensAfterLossless int
	TokensAfter         int
	CharactersTidied    int // lossless: escape codes, trailing spaces and extra blank lines removed
	Deduplicated        int // lossless: older copies of identical tool results replaced by a pointer
	Offloaded           int // lossless: big old tool results moved to .forge/context/
	Cleared             int // lossy: old tool results that could not be moved, replaced by a note
	SummarizedMessages  int // lossy: older messages replaced by the model's summary
}

// MemorySection is one memory file.
type MemorySection struct {
	Scope      agentmodels.MemoryScope
	Kind       agentmodels.MemoryKind
	Title      string
	Notes      []MemoryNote
	Unreadable bool // the file could not be read, or global memory is off
}

// Session is one conversation with the agent. It is not safe for concurrent use: one turn runs at a time.
type Session struct {
	ID              string // the start time; episodes and the chat file of this session carry it
	StartedAt       time.Time
	Title           string // the first prompt of the person
	LastPrompt      string // the newest prompt of the person, without the task card the model gets with it
	Model           string
	ReasoningEffort string
	// ReasoningEffortSetByUser is true after /effort chose the effort; difficulty changes then leave it alone.
	ReasoningEffortSetByUser bool
	// DifficultyNumber is the saved difficulty number the session's effort was last synced to.
	DifficultyNumber int
	Messages         []ChatMessage
	Usage            SessionUsage
	// LastPromptTokens is the prompt size the provider reported for the latest call; 0 after compaction.
	LastPromptTokens int
	// CompactionCount is how many times older messages were summarized to save context.
	CompactionCount int
	// TurnCount is how many prompts the person sent; ReflectedTurnCount is TurnCount at the last reflection.
	TurnCount          int
	ReflectedTurnCount int
}

// MemoryNote is one saved entry.
type MemoryNote struct {
	Name        string
	Description string
}

// SessionUsage adds up what every model call of the session used.
type SessionUsage struct {
	PromptTokens     int
	CompletionTokens int
	CostUSD          float64 // the sum of the known costs
	// UnknownCostTokens are the tokens of calls whose cost OpenRouter did not send.
	UnknownCostTokens int
	HasUnknownCost    bool // OpenRouter sent no cost for some call, even when it sent no tokens either
	// CodexCalls and CodexTokens count the Codex calls of the phases the session ran. They have no price.
	CodexCalls  int
	CodexTokens int
	// PhaseCosts are the agent runs of the phases the session ran, one entry per phase in the order they first ran. They
	// are in no other field, so the numbers above are the chat alone.
	PhaseCosts []PhaseCost
}

// PhaseCost adds up what the agent runs of one phase used and cost.
type PhaseCost struct {
	Phase             string // "" for runs outside a phase
	InputTokens       int
	OutputTokens      int
	CostUSD           float64 // the sum of the known costs
	UnknownCostTokens int
	HasUnknownCost    bool // some run has an unknown cost, even when none of its tokens were counted
	CostIsEstimate    bool // some part of CostUSD comes from a price list
}

// ToolCall is one tool call the agent makes, as the observer sees it.
type ToolCall struct {
	ID        string
	Name      string
	Arguments string // the JSON arguments as the model sent them
}

// ToolResult is what one tool call returned.
type ToolResult struct {
	Text    string
	IsError bool
	// ExitCode is the exit code of the error behind the result, and 0 for a success. A verify that ended blocked is
	// a normal result for the model (IsError is false), but it has the exit code of a blocked check.
	ExitCode int
	// ErrorCode is the short machine-readable code of that error, such as "simulation_failed"; "" when it has none.
	ErrorCode string
	// NeedsAnswer is true when the tool stopped at a question that nobody can answer in this run.
	NeedsAnswer bool
}

// MemoryDependencies are the memory folders and the helpers the memory service needs.
type MemoryDependencies struct {
	// GlobalMemoryRepository is ~/.forge/memory; nil when the home folder is unknown.
	GlobalMemoryRepository  MemoryRepository
	ProjectMemoryRepository MemoryRepository
	ForgeIndexRepository    ForgeIndexRepository // FORGE.md, the project index; may be nil
	SecretScanner           SecretScanner
	Logger                  *slog.Logger
	CurrentTime             func() time.Time
}

// Observer receives what the agent does while a turn runs. The TUI and the print mode implement it.
type Observer interface {
	ReasoningDelta(text string)
	TextDelta(text string)
	ModelCallFinished(session *Session)
	ToolStarted(call ToolCall)
	ToolFinished(call ToolCall, result ToolResult)
}

// AgentToolbox is the set of tools the agent service can run.
type AgentToolbox interface {
	Names() []string
	Definitions() []ToolDefinition
	Run(ctx context.Context, call ToolCall, prompter Prompter) ToolResult
}

// AgentDependencies are the model client, the phase tools, the memory and the context window.
type AgentDependencies struct {
	ChatClient ChatClient
	Tools      AgentToolbox
	Logger     *slog.Logger
	// Memory loads the memory block of every new session and saves an episode after every turn; nil means none.
	Memory MemoryService
	// Chats saves the conversation while a turn runs, so a kill loses no prompt; nil saves nothing.
	Chats ChatService
	// ContextWindowTokens is the largest context window the person allows; a model with a smaller window uses its own.
	// 0 means defaultContextWindowTokens.
	ContextWindowTokens int
	// CurrentTime is the clock of session ids; nil means time.Now.
	CurrentTime func() time.Time
	// SaveReflectionWithoutAsking makes the end-of-session reflection save its changes without asking the person
	// first (FORGE_AGENT_REFLECTION=auto). The default, false, asks.
	SaveReflectionWithoutAsking bool
	// ContextRepository saves big old tool results to .forge/context/ (lossless compaction); nil clears them instead.
	ContextRepository ContextRepository
	// SecretScanner keeps a tool result that looks like it holds a secret from being written to disk; nil moves nothing.
	SecretScanner SecretScanner
	// ConfigService records every stage question and answer in .forge/config.json; nil records nothing.
	ConfigService ProjectConfigService
	// ModelPrices refreshes the price list before the first turn when it is old; nil refreshes nothing.
	ModelPrices ModelPriceService
	// EventSink gets one waiting_for_user event when a question is shown and one when it is answered; nil sends none.
	EventSink EventSink
	// EventRunID returns the run id of those events. It is needed with EventSink.
	EventRunID func() string
	// PhaseService reads the saved difficulty number for the chat's default effort; nil uses number 3.
	PhaseService PhaseService
	// IntentService loads the signed intent for helper task cards; nil uses the session text.
	IntentService IntentService
}

// TurnRecord collects what one turn did, for its episode.
type TurnRecord struct {
	ToolsUsed        []string
	FinalAnswer      string
	SummaryAttempted bool // the conversation is summarized at most once per turn
}
