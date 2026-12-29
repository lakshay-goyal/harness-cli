package types

import (
	"context"
	"time"

	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/requests"
)

// IntentService reads, describes, checks and hashes the Intent Contract in .forge/intent.yaml.
type IntentService interface {
	// GetIntent loads the saved contract.
	GetIntent() (*intakemodels.IntentContract, error)
	// DescribeIntent loads the contract and adds its location, content hash and whether a signature still matches.
	DescribeIntent() (intakemodels.IntentDescription, error)
	// ValidateIntent loads the contract and checks every rule; with problems the error is ErrIntentInvalid.
	ValidateIntent() ([]sharedmodels.ValidationProblem, error)
	// CheckIntentFile loads the contract once, checks every rule and hashes that same contract (`forge intent validate`).
	CheckIntentFile() (intakemodels.IntentCheck, error)
	// CheckIntent runs every rule on a contract in memory (intake calls it before saving).
	CheckIntent(intent *intakemodels.IntentContract) []sharedmodels.ValidationProblem
	// IntentHash returns the SHA-256 content hash of the contract without its signature.
	IntentHash(intent *intakemodels.IntentContract) (string, error)
}

// RecipeService lists, finds, matches and pins the recipes built into this Forge.
type RecipeService interface {
	// ListRecipes returns one summary per recipe, sorted by id.
	ListRecipes() ([]intakemodels.RecipeSummary, error)
	// GetRecipe returns one full recipe by id such as "social/x-posting".
	GetRecipe(id string) (*intakemodels.Recipe, error)
	// MatchRecipe returns the one recipe that best fits the goal, or nil, nil when there is no single best match.
	MatchRecipe(goal string) (*intakemodels.RecipeSummary, error)
	// GuardRecipeCanBePinned returns the error PinRecipe would return for this recipe, and writes nothing.
	GuardRecipeCanBePinned(id string, version string) error
	// PinRecipe writes the recipe's version and hash into forge.lock.
	PinRecipe(id string, version string) error
}

// SavedAnswerService remembers every answer the user gives in .forge/answers.json, so the interview and the
// agent never ask the same question twice. The intake and the agent's ask_user tool both use it.
type SavedAnswerService interface {
	// LoadSavedAnswers returns every saved answer; no file yet means no answers.
	LoadSavedAnswers() (*intakemodels.SavedAnswers, error)
	// RememberAnswer saves the answer with the current time, replacing an earlier answer to the same slot (or,
	// without a slot, the same question text). An answer that holds a key is never saved: the slot's earlier answer
	// is dropped and the slot is asked again next time.
	RememberAnswer(answer intakemodels.SavedAnswer) error
	// ForgetSlotAnswers removes the answers of these slots, so the interview asks them again.
	ForgetSlotAnswers(slotIDs []string) error
	// FindAnswerToQuestion finds an earlier answer to the same question text (case and spacing ignored).
	FindAnswerToQuestion(questionText string) (intakemodels.SavedAnswer, bool, error)
	// MoveAnswersToGoal records every slot answer as given for this goal: the user reworded the goal of the same
	// automation, so the answers still hold.
	MoveAnswersToGoal(goal string) error
}

// SlotEngine is the deterministic part of intake: which slots are open, how ambiguous the intent is,
// what to ask next, how an answer lands in the intent, and which criteria are untestable.
type SlotEngine interface {
	OpenSlots(intent *intakemodels.IntentContract, recipe *intakemodels.Recipe) []intakemodels.SlotState
	AmbiguityScore(states []intakemodels.SlotState) int
	NextQuestions(states []intakemodels.SlotState, budgetLeft int) []sharedmodels.Question
	ApplyAnswer(intent *intakemodels.IntentContract, slot intakemodels.RecipeSlot, answer sharedmodels.Answer) error
	UntestableCriteria(intent *intakemodels.IntentContract) []string
	// AssumeDefaults answers every unfilled slot that has a default and returns those slot ids.
	AssumeDefaults(intent *intakemodels.IntentContract, states []intakemodels.SlotState) ([]string, error)
	// FindUntestableCriteria lists each success criterion that cannot be tested yet, with the reason.
	FindUntestableCriteria(intent *intakemodels.IntentContract) []intakemodels.UntestableCriterion
}

// IntakeService runs the phase-0 interview and signs the Intent Contract.
type IntakeService interface {
	// RunIntake interviews the user about the goal and saves .forge/intent.yaml as an unsigned draft.
	RunIntake(ctx context.Context, request requests.IntakeRequest, prompter Prompter) (*intakemodels.IntentContract, error)
	// SignIntent checks the draft, re-runs the use policy, signs it and passes the intent_signed gate.
	SignIntent(ctx context.Context, request requests.SignIntentRequest) (*intakemodels.IntentContract, error)
	// DifficultySummary returns the saved difficulty with its reasons for the intake command, or "" when none is saved.
	DifficultySummary() (string, error)
}

// FrameworkNoticeSource says whether config.json agrees with the signed framework, for `forge status` and project_status.
type FrameworkNoticeSource interface {
	// FrameworkNotice returns one line when config.json names another framework than the signed contract, or cannot be
	// read; it returns "" when they agree, when config.json names none, or when nothing is signed.
	FrameworkNotice() string
}

// FrameworkStatusLineSource gives the status line "Framework   crewai = crewai, ok": the signed framework and the one
// in config.json. It is "" when nothing is signed. `forge status` prints it.
type FrameworkStatusLineSource interface {
	FrameworkStatusLine() string
}

// FrameworkChangeService notices when the user edited the framework in .forge/config.json after signing.
type FrameworkChangeService interface {
	FrameworkNoticeSource
	// CheckFrameworkBeforeStage compares config.json with the signed contract. When they differ it asks the prompter
	// whether to sign again; a nil prompter means no person, and then it stops with ErrFrameworkMismatch.
	CheckFrameworkBeforeStage(ctx context.Context, prompter Prompter) error
	// CheckFrameworkBeforeRun compares only the frameworks of a deployed workflow: config.json, the signed contract and
	// the one saved in deployment.json ("" = typescript). Nobody is asked: a difference stops the run.
	CheckFrameworkBeforeRun(deployedFramework string) error
	// CheckSpecTarget refuses a spec.yaml whose target is not the target of the signed contract. A missing or broken
	// spec is not its business: the stage that needs the spec says so.
	CheckSpecTarget() error
	// FrameworkToSign returns the framework that signing this draft fixes, and whether config.json names it (it comes
	// from the person's login) or only the contract's own answer does.
	FrameworkToSign(intent *intakemodels.IntentContract) (framework string, isFromLogin bool, err error)
	// AnnounceFramework shows which framework the stage that just started works for.
	AnnounceFramework()
	// GuardFrameworkMatches is the framework check of a stage, at its start or end: the settings, the signed contract,
	// the spec and the product itself must name one framework. Each call saves one framework_check event; a check that
	// cannot be saved is an error. A prompter is only asked about a changed config.json.
	GuardFrameworkMatches(ctx context.Context, prompter Prompter, stage string, moment string) error
	// ContinueFrameworkStage checks a stage that goes on without saving a second start event: a phase that is
	// continued is the same stage start, already recorded. A failed check still stops and is saved.
	ContinueFrameworkStage(ctx context.Context, prompter Prompter, stage string) error
}

// IntakeDependencies groups the services and ports the intake uses (all required, none nil).
type IntakeDependencies struct {
	PhaseService     PhaseService                 // S03
	UsePolicyService UsePolicyService             // S24
	RecipeService    RecipeService                // S14
	SlotEngine       SlotEngine                   // S25
	IntentService    IntentService                // S04: GetIntent, CheckIntent, IntentHash
	IntentRepository IntentRepository             // S04: SaveIntent
	ProfileService   ProfileService               // S08
	CoreAdapter      CoreAdapter                  // S07
	EventSink        EventSink                    // S07 (EventLogService in production)
	SavedAnswers     SavedAnswerService           // .forge/answers.json: answers reused by later interviews
	Config           ProjectConfigService         // .forge/config.json: login choices and answers checked before asking
	SpecRepository   SpecRepository               // S05: only the FrameworkChangeService reads spec.yaml; nil skips that check
	EventRepository  EventRepository              // S07: only the FrameworkChangeService reads the saved checks, for the report
	RubricRepository RubricRepository             // optional: creates a rubric file when a judge criterion is accepted
	PythonFinder     PythonFinder                 // optional: framework fit check for CrewAI/LangGraph during intake
	LookPath         func(string) (string, error) // optional: checks whether n8n is installed during intake
	// DeploymentRepository refuses to reopen a signed contract while a workflow built from it is deployed; nil skips
	// that check (the deploy phase status is still checked).
	DeploymentRepository DeploymentRepository
}

// IntakeSettings are plain values from wiring.
type IntakeSettings struct {
	WorkingDirectory string        // project directory, sent as AgentRunRequest.WorkingDirectory
	CallTimeout      time.Duration // per interviewer call; 0 means defaultIntakeCallTimeout
}
