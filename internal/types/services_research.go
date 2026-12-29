package types

import (
	"context"
	"time"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/researchmodels"
	"harness_cli/internal/models/sharedmodels"
)

// GapService turns verified claims into a reference workflow and gaps, and records the user's gap decisions.
type GapService interface {
	// AnalyzeGaps runs the researcher once and saves reference.json, brief.md and gaps.json (all gaps pending).
	AnalyzeGaps(ctx context.Context) (*researchmodels.GapList, error)
	// LoadOrAnalyzeGaps returns the saved analysis, or runs AnalyzeGaps when none is saved or refresh is true.
	LoadOrAnalyzeGaps(ctx context.Context, refresh bool) (GapAnalysis, error)
	// DecideGaps asks the user about every open gap and records the gaps_acknowledged gate.
	DecideGaps(prompter Prompter) error
	// LoadSavedGaps returns the saved gaps.json only: no analysis, no state change (ErrResearchArtifactNotFound when missing).
	LoadSavedGaps() (*researchmodels.GapList, error)
}

// ResearcherRunSettings is the researcher profile as one facet run uses it.
type ResearcherRunSettings struct {
	Profile      *sharedmodels.AgentProfile
	SystemPrompt string
	TokenBudget  int // settings.FacetTokenBudget, or the profile's when that is 0
}

// GapAnalysis is what LoadOrAnalyzeGaps returns.
type GapAnalysis struct {
	Reference      *researchmodels.ReferenceWorkflow
	Gaps           *researchmodels.GapList
	Claims         []researchmodels.Claim // the claims the reference and gaps cite, in claim-number order
	Analyzed       bool                   // true when this call ran the researcher
	ResearchPassed bool                   // true when the research phase has passed (the command then says so)
}

// FacetClaimOutput is one claim as the model wrote it. Forge sets every other claim field itself.
type FacetClaimOutput struct {
	Fact      string              `json:"fact"`
	Meaning   string              `json:"meaning"`
	Level     string              `json:"level"`
	Sources   []FacetSourceOutput `json:"sources"`
	AppliesTo []string            `json:"applies_to"`
}

// QuoteVerifierService checks that each claim's quotes are on the cited pages and support the claim.
type QuoteVerifierService interface {
	// VerifyClaims checks every claim and saves each one to research/claims.jsonl as soon as it is checked, then
	// returns the checked claims in input order. A judge failure only marks its claim; only bad input, a cancel,
	// the network stop, a run-id failure or a storage error return an error, and claims checked before them stay saved.
	VerifyClaims(ctx context.Context, claims []researchmodels.Claim) ([]researchmodels.Claim, error)
	// CheckClaim checks one claim and returns the detail. It does not save claims.
	CheckClaim(ctx context.Context, claim researchmodels.Claim) (ClaimCheck, error)
}

// FacetSourceOutput is one source of a claim as the model wrote it.
type FacetSourceOutput struct {
	URL       string `json:"url"`
	Quote     string `json:"quote"`
	Published string `json:"published"`
	Primary   bool   `json:"primary"`
}

// GapDependencies groups the services and ports GapService uses (all required, none nil).
type GapDependencies struct {
	PhaseService       PhaseService       // S03
	IntentService      IntentService      // S04
	ResearchRepository ResearchRepository // S06
	ProfileService     ProfileService     // S08
	CoreAdapter        CoreAdapter        // S07
	EventSink          EventSink          // S07 (EventLogService in production)
	// FrameworkChangeService refuses a gap step when config.json names another framework than the signed contract;
	// required: nil makes every use an error.
	FrameworkChangeService FrameworkChangeService
	// AnswerRepository and FacetProgressRepository are optional: with both, the "no verified claims" error says
	// how many research questions stayed unanswered and how many web actions were made.
	AnswerRepository        ResearchAnswerRepository
	FacetProgressRepository FacetProgressRepository
}

// GapSettings are plain values from wiring.
type GapSettings struct {
	WorkingDirectory string        // project directory, sent as AgentRunRequest.WorkingDirectory
	CallTimeout      time.Duration // 0 means defaultGapCallTimeout
}

// QuoteVerifierSettings holds the judge model and the limits of the quote check.
type QuoteVerifierSettings struct {
	HelperModel        func() string // the small model, read at each call so a login during a session counts
	CheckTimeout       time.Duration // wall-clock limit of the whole check step; 0 means 3 minutes
	JudgePulseInterval time.Duration // interval of progress pulses while a judge call waits; 0 means 10 seconds
	Redactor           EventRedactor // removes secrets from page text before it is cached; nil keeps text as is
}

// ClaimCheck is the detail of one checked claim (not stored).
type ClaimCheck struct {
	Claim          researchmodels.Claim // Status, Confidence, Corroboration, Stale, CheckedAt updated
	Sources        []SourceCheck
	LoadBearing    bool
	RecencyApplies bool
}

// SourceCheck is what happened to one source of a claim.
type SourceCheck struct {
	URL           string
	Domain        string  // registrable domain (§4.8)
	Outcome       string  // SourceOutcome* above
	Detail        string  // e.g. fetch refusal reason or HTTP code; never page text
	MatchScore    float64 // 1 for exact, the similarity for fuzzy, 0 when not found
	Extractor     string
	JudgeFellBack bool
}

// ResearchFacetService runs the six research facets and appends their claims to research/claims.jsonl.
type ResearchFacetService interface {
	// RunFacets runs every facet that has not finished for this signed intent and returns this run's claims.
	RunFacets(ctx context.Context, intent *intakemodels.IntentContract) ([]researchmodels.Claim, error)
	// ResetFacets forgets all facet progress and claims, so the next RunFacets starts fresh.
	ResetFacets() error
}

// FocusedResearcherService answers at most five research questions from a Go-filled search plan, one at a time.
type FocusedResearcherService interface {
	// RunQuestions asks the must-have questions first, saves each answer immediately and returns them in the order of
	// the questions. A question whose researcher reached a limit is unknown. A researcher that could not run ends it
	// with that error; the answers saved before stay.
	RunQuestions(ctx context.Context, intent *intakemodels.IntentContract, questions []researchmodels.ResearchQuestion) ([]researchmodels.ResearchAnswer, error)
	// RunResearch builds up to 5 questions from the intent, runs them sequentially and saves answered quotes as claims.
	RunResearch(ctx context.Context, intent *intakemodels.IntentContract) ([]researchmodels.Claim, error)
}

// FocusedResearcherDependencies groups what the focused researcher uses.
type FocusedResearcherDependencies struct {
	PhaseService       PhaseService
	IntentService      IntentService
	ProfileService     ProfileService
	CoreAdapter        CoreAdapter
	EventSink          EventSink
	ResearchRepository ResearchRepository
	AnswerRepository   ResearchAnswerRepository // optional in old tests; production always sets it
	PageReader         PageReader
	WebSearcher        WebSearcher // nil means search_web falls back to WebSearch
	ProductPythonGuard ProductPythonGuard
	LookupBlocks       []researchmodels.LookupBlock
	// Slice 29: template matching, open questions, shared cache and the framework check around research.
	FrameworkChangeService    FrameworkChangeService
	TemplateMatcher           TemplateMatchService
	RecipeRepository          RecipeRepository
	EarlierWorkflowRepository EarlierWorkflowRepository
	SharedCache               SharedResearchCacheRepository
}

// FocusedResearcherSettings are plain values from wiring.
type FocusedResearcherSettings struct {
	WorkingDirectory       string
	CallTimeout            time.Duration // 0 means 2 minutes per question
	TotalTimeout           time.Duration // 0 means 2 minutes for all questions
	QuestionReserve        time.Duration // time one question leaves for each later web question; 0 means 15 seconds
	MinimumQuestionTime    time.Duration // the least time one web question gets while the total lasts; 0 means 30 seconds
	TokenBudget            int           // 0 means the researcher profile's TokenBudget
	CustomToolsUnavailable bool          // true records the WebSearch fallback when the SDK lacks custom tools
	PulseInterval          time.Duration // how often a progress event is sent while a model call waits; 0 means 10 seconds
	HelperModel            func() string // small model of the open-question call, read at each call; nil or blank means claude-haiku-5-5
}

// ResearchFacetDependencies groups what the service uses (all required).
type ResearchFacetDependencies struct {
	PhaseService            PhaseService             // S03: CurrentState (gate check)
	IntentService           IntentService            // S04: IntentHash
	AnswerRepository        ResearchAnswerRepository // optional: ResetFacets clears focused answers too
	ProfileService          ProfileService           // S08
	CoreAdapter             CoreAdapter              // S07
	EventSink               EventSink                // S07 EventLogService in production
	ResearchRepository      ResearchRepository       // S06
	FacetProgressRepository FacetProgressRepository  // this spec
	ProductPythonGuard      ProductPythonGuard       // checks the Python of the picked framework before any call; nil skips
	PageReader              PageReader               // shared safe page reader for read_page; nil in old unit tests
	WebSearcher             WebSearcher              // search provider for search_web; nil falls back to WebSearch
}

// ResearchFacetSettings are plain values from wiring.
type ResearchFacetSettings struct {
	WorkingDirectory       string
	FacetCallTimeout       time.Duration // 0 (or less) = defaultResearchFacetCallTimeout
	FacetTokenBudget       int           // 0 = the researcher profile's TokenBudget
	CustomToolsUnavailable bool          // recorded WebSearch fallback when the SDK lacks custom tools
}

// TemplateMatchService matches a signed intent and target against Forge templates, recipes and earlier workflows (S04 step 1).
type TemplateMatchService interface {
	// MatchTemplates returns every matching source, best score first, each with its score and differing parts.
	MatchTemplates(ctx context.Context, intent *intakemodels.IntentContract, target *sharedmodels.ProductTarget) ([]researchmodels.TemplateMatch, error)
	// MatchTemplate returns the best match, or nil when no source scored above zero.
	MatchTemplate(ctx context.Context, intent *intakemodels.IntentContract, target *sharedmodels.ProductTarget) (*researchmodels.TemplateMatch, error)
}

// NoVerifiedClaimsDetails is what research did, as the gap service read it from the saved research files. The
// "no verified claims" error is built from it.
type NoVerifiedClaimsDetails struct {
	ClaimCount              int // claims research saved, none of them verified
	UnansweredQuestionCount int
	WebActionsKnown         bool // true when research progress shows facets that ran
	WebActionCount          int
	UnansweredQuestions     []string
}
