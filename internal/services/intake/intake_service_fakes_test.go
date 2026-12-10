package intake

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"harness_cli/internal/adapters"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// Values the intake tests share (spec S29 §7: fakes live in the test files, D18).
const (
	intakeTestGoal             = "Post my content calendar to X every day at 9am"
	intakeTestWorkingDirectory = "/work/demo project"
	intakeTestIntentFileName   = "intent.yaml"
	intakeTestAnswersPath      = "test-answers.json"
	intakeTestSystemPrompt     = "You are the Forge interviewer."
	intakeTestProfileModel     = "claude-opus-5-5"
	intakeTestRecipeID         = "social/x-posting"
	intakeTestRecipeVersion    = "v1.2.0"
	intakeTestGoodCriterion    = "At most 3 posts are published per day"
	intakeTestTaskPropose      = "propose_questions"
	intakeTestTaskDraft        = "draft_criteria"
	intakeTestTaskRewrite      = "rewrite_criteria"
	intakeTestRunIDPattern     = `^run-20261128T090000-[0-9a-f]{6}$`
	intakeTestBlockedReason    = "the use policy refused the request (spam)"
	intakeTestSkippedCallLog   = "interviewer call skipped"
	intakeTestRoundOneLimit    = 8
)

// errIntakeTestNoScriptedReply is what the fake core returns for a task it has no reply for.
var errIntakeTestNoScriptedReply = errors.New("the fake core has no scripted reply for this task")

// intakeCompleteAnswers answers every slot the interview may ask without a default, so a run finishes.
func intakeCompleteAnswers() map[string][]string {
	return map[string][]string{
		"autonomy":             {"L1"},
		"irreversible_actions": {"publish posts"},
		"accounts":             {"my X account"},
		"schedule":             {"daily 09:00"},
		"outputs":              {"x.com/me"},
		"budget":               {"20"},
		"failure_notify":       {"email me"},
		"constraints":          {"never post at night"},
	}
}

// intakeScriptedPrompter answers by slot from a queue of texts (the last text repeats). A slot with no
// texts takes the question's default, like the answer-file prompter, or fails with ErrAnswerMissing.
type intakeScriptedPrompter struct {
	answers         map[string][]string
	asked           []models.Question
	failOnAsk       int // 1-based; 0 means never
	failError       error
	cancelOnFailure context.CancelFunc
}

// newIntakeScriptedPrompter builds a prompter that gives the answers.
func newIntakeScriptedPrompter(answers map[string][]string) *intakeScriptedPrompter {
	return &intakeScriptedPrompter{answers: answers}
}

// Ask records the question and returns the next scripted answer.
func (prompter *intakeScriptedPrompter) Ask(question models.Question) (models.Answer, error) {
	prompter.asked = append(prompter.asked, question)
	if prompter.failOnAsk == len(prompter.asked) {
		if prompter.cancelOnFailure != nil {
			prompter.cancelOnFailure()
		}
		return models.Answer{}, prompter.failError
	}
	texts := prompter.answers[question.Slot]
	if len(texts) == 0 {
		answer, hasDefault := adapters.DefaultAnswer(question)
		if !hasDefault {
			return models.Answer{}, sharederrors.NewErrAnswerMissing(question.ID, question.Slot, intakeTestAnswersPath)
		}
		return answer, nil
	}
	if len(texts) > 1 {
		prompter.answers[question.Slot] = texts[1:]
	}
	return models.Answer{QuestionID: question.ID, Values: []string{texts[0]}}, nil
}

// askedSlots lists the slot of every asked question, in order.
func (prompter *intakeScriptedPrompter) askedSlots() []string {
	slots := []string{}
	for _, question := range prompter.asked {
		slots = append(slots, question.Slot)
	}
	return slots
}

// askedQuestion returns the last question asked for the slot.
func (prompter *intakeScriptedPrompter) askedQuestion(t *testing.T, slot string) models.Question {
	t.Helper()
	for index := len(prompter.asked) - 1; index >= 0; index-- {
		if prompter.asked[index].Slot == slot {
			return prompter.asked[index]
		}
	}
	t.Fatalf("slot %q was never asked; asked %v", slot, prompter.askedSlots())
	return models.Question{}
}

// askCount says how often the slot was asked.
func (prompter *intakeScriptedPrompter) askCount(slot string) int {
	count := 0
	for _, question := range prompter.asked {
		if question.Slot == slot {
			count++
		}
	}
	return count
}

// askIndex is the position of the first question for the slot, or -1.
func (prompter *intakeScriptedPrompter) askIndex(slot string) int {
	for index, question := range prompter.asked {
		if question.Slot == slot {
			return index
		}
	}
	return -1
}

// intakeCoreReply is one scripted answer of the fake core.
type intakeCoreReply struct {
	result adapters.AgentRunResult
	err    error
}

// intakeFakeCore answers interviewer calls from a queue per task (the last reply repeats) and records
// every request. With cancelOnTask set it cancels the caller during that task's call.
type intakeFakeCore struct {
	replies        map[string][]intakeCoreReply
	requests       []adapters.AgentRunRequest
	tasks          []string
	hadDeadline    []bool
	timeLeft       []time.Duration
	cancelOnTask   string
	cancelFunction context.CancelFunc
}

// newIntakeFakeCore builds a core with no scripted replies; defaults are used.
func newIntakeFakeCore() *intakeFakeCore {
	return &intakeFakeCore{replies: map[string][]intakeCoreReply{}}
}

// script sets the replies for one task.
func (core *intakeFakeCore) script(task string, replies ...intakeCoreReply) {
	core.replies[task] = replies
}

// Run records the request and returns the next reply for its task.
func (core *intakeFakeCore) Run(ctx context.Context, request adapters.AgentRunRequest, sink adapters.EventSink) (adapters.AgentRunResult, error) {
	task := intakeTaskOfPrompt(request.Prompt)
	core.requests = append(core.requests, request)
	core.tasks = append(core.tasks, task)
	deadline, hasDeadline := ctx.Deadline()
	core.hadDeadline = append(core.hadDeadline, hasDeadline)
	core.timeLeft = append(core.timeLeft, time.Until(deadline))
	if core.cancelOnTask == task && core.cancelFunction != nil {
		core.cancelFunction()
		return adapters.AgentRunResult{}, ctx.Err()
	}
	replies := core.replies[task]
	if len(replies) == 0 {
		return intakeDefaultReply(task)
	}
	if len(replies) > 1 {
		core.replies[task] = replies[1:]
	}
	return replies[0].result, replies[0].err
}

// Fork is never used by the intake.
func (core *intakeFakeCore) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", errors.New("the intake never forks a session")
}

// callsFor lists the requests sent for one task.
func (core *intakeFakeCore) callsFor(task string) []adapters.AgentRunRequest {
	found := []adapters.AgentRunRequest{}
	for index, recordedTask := range core.tasks {
		if recordedTask == task {
			found = append(found, core.requests[index])
		}
	}
	return found
}

// intakeTaskOfPrompt reads the task name from the first prompt line "Task: <task>.".
func intakeTaskOfPrompt(prompt string) string {
	firstLine := strings.SplitN(prompt, "\n", 2)[0]
	return strings.TrimSuffix(strings.TrimPrefix(firstLine, "Task: "), ".")
}

// intakeDefaultReply is an empty proposal, one good criterion, or an error for a rewrite.
func intakeDefaultReply(task string) (adapters.AgentRunResult, error) {
	switch task {
	case intakeTestTaskPropose:
		return intakeStructuredResult(`{"prefills":[],"questions":[]}`), nil
	case intakeTestTaskDraft:
		return intakeStructuredResult(intakeCriteriaJSON(intakeTestCriterion{"SC1", intakeTestGoodCriterion, "deterministic", ""})), nil
	}
	return adapters.AgentRunResult{}, errIntakeTestNoScriptedReply
}

// intakeStructuredResult is a completed run whose structured output is the given JSON text.
func intakeStructuredResult(structuredOutput string) adapters.AgentRunResult {
	return adapters.AgentRunResult{
		SessionID:            "session-intake",
		StructuredOutputJSON: json.RawMessage(structuredOutput),
		Usage:                adapters.Usage{Model: intakeTestProfileModel, InputTokens: 100, OutputTokens: 50},
		StopReason:           adapters.StopReasonCompleted,
		NumTurns:             1,
	}
}

// intakeReply wraps a structured output as a successful reply.
func intakeReply(structuredOutput string) intakeCoreReply {
	return intakeCoreReply{result: intakeStructuredResult(structuredOutput)}
}

// intakeTestCriterion is one criterion the fake core returns.
type intakeTestCriterion struct {
	ID     string `json:"id"`
	Text   string `json:"text"`
	Check  string `json:"check"`
	Rubric string `json:"rubric,omitempty"`
}

// intakeCriteriaJSON builds a criteria proposal as the criterion_rewrite schema describes it.
func intakeCriteriaJSON(criteria ...intakeTestCriterion) string {
	document := map[string][]intakeTestCriterion{"criteria": criteria}
	encoded, err := json.Marshal(document)
	if err != nil {
		// The struct always marshals; broken output would make the test fail loudly.
		return "not json: " + err.Error()
	}
	return string(encoded)
}

// intakeFakeUsePolicyService returns a scripted verdict, records each call and applies a regulated
// verdict itself (autonomy capped at L1, domain recorded). CheckIntentAutonomy is the real S24 guard.
type intakeFakeUsePolicyService struct {
	verdict                   models.PolicyVerdict
	classifyError             error
	classifiedGoals           []string
	applyError                error
	appliedVerdicts           []models.PolicyVerdict
	askedCountWhenApplied     int
	prompter                  *intakeScriptedPrompter
	realPolicy                shared.UsePolicyService
	checkedAutonomyIntentGoal []string
}

// ClassifyRequest records the goal and returns the scripted verdict and error.
func (policy *intakeFakeUsePolicyService) ClassifyRequest(ctx context.Context, goal string) (models.PolicyVerdict, error) {
	policy.classifiedGoals = append(policy.classifiedGoals, goal)
	return policy.verdict, policy.classifyError
}

// ApplyVerdictToIntent records the call and caps autonomy at L1 for a regulated verdict.
func (policy *intakeFakeUsePolicyService) ApplyVerdictToIntent(intent *models.IntentContract, verdict models.PolicyVerdict) (models.PolicyApplication, error) {
	policy.appliedVerdicts = append(policy.appliedVerdicts, verdict)
	if policy.prompter != nil {
		policy.askedCountWhenApplied = len(policy.prompter.asked)
	}
	if policy.applyError != nil {
		return models.PolicyApplication{}, policy.applyError
	}
	previousAutonomy := string(intent.Autonomy)
	if intent.Autonomy == models.AutonomyApproveFirstRuns || intent.Autonomy == models.AutonomyAutomatic {
		intent.Autonomy = models.AutonomyApproveEach
	}
	intent.RegulatedDomain = verdict.RegulatedDomain
	return models.PolicyApplication{
		AutonomyLowered:  previousAutonomy != string(intent.Autonomy),
		PreviousAutonomy: previousAutonomy,
		Autonomy:         string(intent.Autonomy),
		RegulatedDomain:  verdict.RegulatedDomain,
	}, nil
}

// CheckIntentAutonomy runs the real S24 guard.
func (policy *intakeFakeUsePolicyService) CheckIntentAutonomy(intent *models.IntentContract) error {
	policy.checkedAutonomyIntentGoal = append(policy.checkedAutonomyIntentGoal, intent.Goal)
	return policy.realPolicy.CheckIntentAutonomy(intent)
}

// intakeAllowVerdict is the verdict of an ordinary, allowed goal.
func intakeAllowVerdict() models.PolicyVerdict {
	return models.PolicyVerdict{Decision: models.PolicyDecisionAllow, DecidedBy: models.PolicyDecidedByClassifier, PolicyVersion: "1.0.0"}
}

// intakeRegulatedVerdict is the verdict of a goal in a regulated domain.
func intakeRegulatedVerdict(domain string) models.PolicyVerdict {
	return models.PolicyVerdict{
		Decision:        models.PolicyDecisionAllowWithConditions,
		Category:        models.PolicyCategoryRegulatedDomain,
		ForcedAutonomy:  models.PolicyForcedAutonomyRegulated,
		RegulatedDomain: domain,
		DecidedBy:       models.PolicyDecidedByRules,
		RuleIDs:         []string{"regulated-" + domain},
		PolicyVersion:   "1.0.0",
	}
}

// intakeSpamRefusal is a refused verdict and the refusal error S24 returns with it.
func intakeSpamRefusal() (models.PolicyVerdict, error) {
	verdict := models.PolicyVerdict{
		Decision:      models.PolicyDecisionRefuse,
		Category:      models.PolicyCategorySpam,
		Reasons:       []string{"Sends bulk email without consent."},
		Alternatives:  []string{"Email only people who opted in"},
		DecidedBy:     models.PolicyDecidedByRules,
		RuleIDs:       []string{"spam-purchased-list"},
		PolicyVersion: "1.0.0",
	}
	refusal := sharederrors.NewErrRequestRefused(verdict.Category, verdict.RuleIDs, verdict.Reasons, verdict.Alternatives)
	return verdict, refusal
}

// intakeFakeRecipeService matches the configured recipe (or none) and records every call.
type intakeFakeRecipeService struct {
	recipe       *models.Recipe
	matchError   error
	getError     error
	pinError     error
	matchedGoals []string
	gotIDs       []string
	pins         []string
}

// ListRecipes is not used by the intake.
func (recipes *intakeFakeRecipeService) ListRecipes() ([]models.RecipeSummary, error) {
	return []models.RecipeSummary{}, nil
}

// GetRecipe returns the configured recipe, or ErrRecipeNotFound.
func (recipes *intakeFakeRecipeService) GetRecipe(id string) (*models.Recipe, error) {
	recipes.gotIDs = append(recipes.gotIDs, id)
	if recipes.getError != nil {
		return nil, recipes.getError
	}
	if recipes.recipe == nil || recipes.recipe.ID != id {
		return nil, intakeerrors.NewErrRecipeNotFound(id)
	}
	return recipes.recipe, nil
}

// MatchRecipe returns the configured recipe's summary, or nil when there is none.
func (recipes *intakeFakeRecipeService) MatchRecipe(goal string) (*models.RecipeSummary, error) {
	recipes.matchedGoals = append(recipes.matchedGoals, goal)
	if recipes.matchError != nil {
		return nil, recipes.matchError
	}
	if recipes.recipe == nil {
		return nil, nil
	}
	return &models.RecipeSummary{ID: recipes.recipe.ID, Version: recipes.recipe.Version, Title: recipes.recipe.Title}, nil
}

// PinRecipe records "id@version" and returns the configured error.
func (recipes *intakeFakeRecipeService) PinRecipe(id string, version string) error {
	recipes.pins = append(recipes.pins, id+"@"+version)
	return recipes.pinError
}

// intakeTestRecipe is a recipe with the given slots.
func intakeTestRecipe(slots ...models.RecipeSlot) *models.Recipe {
	return &models.Recipe{
		SchemaVersion: models.CurrentRecipeSchemaVersion,
		ID:            intakeTestRecipeID,
		Version:       intakeTestRecipeVersion,
		Title:         "Post to X",
		Slots:         slots,
	}
}

// intakeFakeProfileService returns the embedded interviewer profile's values.
type intakeFakeProfileService struct {
	profile        models.AgentProfile
	systemPrompt   string
	getError       error
	promptError    error
	requestedNames []string
}

// newIntakeFakeProfileService returns the interviewer as S08 embeds it, with nil tool lists.
func newIntakeFakeProfileService() *intakeFakeProfileService {
	return &intakeFakeProfileService{
		profile: models.AgentProfile{
			SchemaVersion:    models.CurrentAgentProfileSchemaVersion,
			Name:             models.ProfileInterviewer,
			Model:            intakeTestProfileModel,
			SystemPromptFile: "interviewer.md",
			Mode:             models.ProfileModeReadonly,
			MaxTurns:         20,
			TokenBudget:      100000,
			ExternalWrites:   models.ExternalWritesDeny,
			Source:           models.ProfileSourceEmbedded,
		},
		systemPrompt: intakeTestSystemPrompt,
	}
}

// GetProfile records the name and returns a copy of the profile.
func (profiles *intakeFakeProfileService) GetProfile(name string) (*models.AgentProfile, error) {
	profiles.requestedNames = append(profiles.requestedNames, name)
	if profiles.getError != nil {
		return nil, profiles.getError
	}
	profile := profiles.profile
	return &profile, nil
}

// ListProfiles is not used by the intake.
func (profiles *intakeFakeProfileService) ListProfiles() ([]models.AgentProfile, error) {
	return []models.AgentProfile{profiles.profile}, nil
}

// GetSystemPrompt returns the fixed system prompt.
func (profiles *intakeFakeProfileService) GetSystemPrompt(models.AgentProfile) (string, error) {
	return profiles.systemPrompt, profiles.promptError
}

// GetToolCatalog is not used by the intake.
func (profiles *intakeFakeProfileService) GetToolCatalog() (*models.ToolCatalog, error) {
	return &models.ToolCatalog{}, nil
}

// intakeIntentWriteFailingStore is a memory store whose WriteFile fails only for intent.yaml.
type intakeIntentWriteFailingStore struct {
	*storage.MemoryFileStore
}

func (store intakeIntentWriteFailingStore) WriteFile(relativePath string, data []byte) error {
	if relativePath == intakeTestIntentFileName {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.WriteFile(relativePath, data)
}

// intakeAuditAppendFailingStore is a memory store whose AppendFile fails for audit.jsonl while failAppends is set.
type intakeAuditAppendFailingStore struct {
	*storage.MemoryFileStore
	failAppends bool
}

func (store *intakeAuditAppendFailingStore) AppendFile(relativePath string, data []byte) error {
	if store.failAppends && relativePath == testAuditFileName {
		return testutil.ErrDiskFull
	}
	return store.MemoryFileStore.AppendFile(relativePath, data)
}

// intakeTestOptions changes how newTestIntakeService builds the service.
type intakeTestOptions struct {
	skipInit  bool                                                         // no `forge init` first
	wrapStore func(memoryStore *storage.MemoryFileStore) storage.FileStore // wraps the store the service uses
	clock     func() time.Time                                             // default testutil.FixedClock()
}

// intakeTestHarness is the intake service plus every fake and real dependency, for assertions.
type intakeTestHarness struct {
	service          IntakeService
	memoryStore      *storage.MemoryFileStore
	phaseService     shared.PhaseService
	intentService    IntentService
	intentRepository intakerepositories.IntentRepository
	slotEngine       SlotEngine
	policy           *intakeFakeUsePolicyService
	recipes          *intakeFakeRecipeService
	profiles         *intakeFakeProfileService
	core             *intakeFakeCore
	sink             *testutil.RecordingEventSink
	prompter         *intakeScriptedPrompter
	logOutput        *bytes.Buffer
}

// newTestIntakeService builds the real intake service after `forge init` on a memory store, with real
// S03 PhaseService, S04 IntentService/IntentRepository and S25 SlotEngine, and fakes for the rest.
func newTestIntakeService(t *testing.T, options intakeTestOptions) *intakeTestHarness {
	t.Helper()

	memoryStore := storage.NewMemoryFileStore()
	if !options.skipInit {
		memoryStore = newInitializedStore(t)
	}
	var fileStore storage.FileStore = memoryStore
	if options.wrapStore != nil {
		fileStore = options.wrapStore(memoryStore)
	}
	clock := options.clock
	if clock == nil {
		clock = testutil.FixedClock()
	}
	logOutput := &bytes.Buffer{}
	logger := slog.New(slog.NewTextHandler(logOutput, nil))
	intentRepository := intakerepositories.NewIntentRepository(fileStore)
	prompter := newIntakeScriptedPrompter(intakeCompleteAnswers())
	harness := &intakeTestHarness{
		memoryStore:      memoryStore,
		phaseService:     newTestPhaseService(fileStore, clock),
		intentService:    NewIntentService(intentRepository, testutil.DiscardLogger()),
		intentRepository: intentRepository,
		slotEngine:       slotEngineNewEngine(t),
		recipes:          &intakeFakeRecipeService{},
		profiles:         newIntakeFakeProfileService(),
		core:             newIntakeFakeCore(),
		sink:             &testutil.RecordingEventSink{},
		prompter:         prompter,
		logOutput:        logOutput,
	}
	harness.policy = &intakeFakeUsePolicyService{
		verdict:    intakeAllowVerdict(),
		prompter:   prompter,
		realPolicy: shared.NewUsePolicyService(nil, nil, shared.UsePolicySettings{}, testutil.DiscardLogger(), testutil.FixedClock()),
	}
	harness.service = NewIntakeService(IntakeDependencies{
		PhaseService:     harness.phaseService,
		UsePolicyService: harness.policy,
		RecipeService:    harness.recipes,
		SlotEngine:       harness.slotEngine,
		IntentService:    harness.intentService,
		IntentRepository: intentRepository,
		ProfileService:   harness.profiles,
		CoreAdapter:      harness.core,
		EventSink:        harness.sink,
	}, IntakeSettings{WorkingDirectory: intakeTestWorkingDirectory}, logger, clock)
	return harness
}

// intakeTestRequest is the request of `forge intake "<intakeTestGoal>"`.
func intakeTestRequest() requests.IntakeRequest {
	return requests.IntakeRequest{Goal: intakeTestGoal}
}

// runIntake runs the intake with the harness prompter and a background context.
func (harness *intakeTestHarness) runIntake(request requests.IntakeRequest) (*models.IntentContract, error) {
	return harness.service.RunIntake(context.Background(), request, harness.prompter)
}

// signIntent signs as the default signer with a background context.
func (harness *intakeTestHarness) signIntent() (*models.IntentContract, error) {
	return harness.service.SignIntent(context.Background(), requests.SignIntentRequest{SignedBy: requests.DefaultSignerName})
}

// intakeStatus is the stored status of the intake phase.
func (harness *intakeTestHarness) intakeStatus(t *testing.T) models.PhaseStatus {
	t.Helper()
	return loadStoredState(t, harness.memoryStore).Phases[models.PhaseIntake].Status
}

// requireNoIntentFile fails when intent.yaml exists.
func (harness *intakeTestHarness) requireNoIntentFile(t *testing.T) {
	t.Helper()
	exists, err := harness.memoryStore.FileExists(intakeTestIntentFileName)
	requireNoError(t, err, "checking for intent.yaml")
	if exists {
		t.Errorf("expected no intent.yaml, but one was written")
	}
}

// savedIntent reads intent.yaml back through a fresh repository.
func (harness *intakeTestHarness) savedIntent(t *testing.T) *models.IntentContract {
	t.Helper()
	intent, err := intakerepositories.NewIntentRepository(harness.memoryStore).FindIntent()
	requireNoError(t, err, "reading the saved intent.yaml")
	return intent
}

// fileBytes reads one file of the memory store.
func (harness *intakeTestHarness) fileBytes(t *testing.T, relativePath string) []byte {
	t.Helper()
	data, err := harness.memoryStore.ReadFile(relativePath)
	requireNoError(t, err, "reading "+relativePath)
	return data
}

// saveIntent writes an intent straight into the memory store, the way an earlier run left it.
func (harness *intakeTestHarness) saveIntent(t *testing.T, intent *models.IntentContract) {
	t.Helper()
	requireNoError(t, intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(intent), "saving the intent for the test")
}

// saveSignedIntent signs the intent with its correct content hash and saves it.
func (harness *intakeTestHarness) saveSignedIntent(t *testing.T, intent *models.IntentContract) string {
	t.Helper()
	intent.Signature = nil
	contentHash, err := harness.intentService.IntentHash(intent)
	requireNoError(t, err, "hashing the intent for the test")
	intent.Signature = &models.IntentSignature{SignedBy: "user", SignedAt: testutil.FixedTime, ContentHash: contentHash}
	harness.saveIntent(t, intent)
	return contentHash
}

// intakeSignableIntent is an intent with no signing problem: every required slot filled, one testable criterion.
func intakeSignableIntent() *models.IntentContract {
	return &models.IntentContract{
		SchemaVersion:       models.CurrentIntentSchemaVersion,
		Goal:                intakeTestGoal,
		OwnerTimezone:       "UTC",
		Trigger:             models.IntentTrigger{Type: models.IntentTriggerSchedule, Every: "daily 09:00"},
		Outputs:             []models.NamedSource{{Name: "destination", Value: "x.com/me"}},
		Autonomy:            models.AutonomyApproveEach,
		IrreversibleActions: []models.IrreversibleAction{{Action: "publish posts"}},
		SuccessCriteria:     []models.SuccessCriterion{{ID: "SC1", Text: intakeTestGoodCriterion, Check: models.CriterionCheckDeterministic}},
		Budget:              models.IntentBudget{LLMUSDPerMonth: 20},
		FailurePolicy:       models.FailurePolicy{Notify: "forge status", On: []string{"run_failed"}},
		Assumptions: []models.Assumption{
			{Slot: "autonomy", Value: "L1"},
			{Slot: "irreversible_actions", Value: "publish posts"},
			{Slot: "accounts", Value: "my X account"},
			{Slot: "schedule", Value: "daily 09:00"},
			{Slot: "outputs", Value: "x.com/me"},
			{Slot: "budget", Value: "20"},
			{Slot: "owner_timezone", Value: "UTC", Assumed: true},
			{Slot: "inputs", Value: "none", Assumed: true},
			{Slot: "failure_notify", Value: "forge status", Assumed: true},
		},
	}
}

// intakeEngineQuestions returns the engine's round-one question for each base slot, keyed by slot.
func intakeEngineQuestions(t *testing.T) map[string]models.Question {
	t.Helper()
	engine := slotEngineNewEngine(t)
	states := engine.OpenSlots(&models.IntentContract{Goal: intakeTestGoal}, nil)
	questions := map[string]models.Question{}
	for _, question := range engine.NextQuestions(states, 16) {
		questions[question.Slot] = question
	}
	return questions
}

// intakeRequireDraftIncomplete fails unless err is ErrIntakeDraftIncomplete (exit 5) and returns it.
func intakeRequireDraftIncomplete(t *testing.T, err error) *intakeerrors.ErrIntakeDraftIncomplete {
	t.Helper()
	var incompleteError *intakeerrors.ErrIntakeDraftIncomplete
	if !errors.As(err, &incompleteError) {
		t.Fatalf("expected ErrIntakeDraftIncomplete, got %v", err)
	}
	requireExitCode(t, err, sharederrors.ExitCodeGateNotPassed)
	return incompleteError
}

// intakeProblemWithPrefix returns the first problem that starts with the prefix, or "".
func intakeProblemWithPrefix(problems []string, prefix string) string {
	for _, problem := range problems {
		if strings.HasPrefix(problem, prefix) {
			return problem
		}
	}
	return ""
}

// intakeFindAssumption returns the intent's assumption for the slot.
func intakeFindAssumption(t *testing.T, intent *models.IntentContract, slot string) models.Assumption {
	t.Helper()
	for _, assumption := range intent.Assumptions {
		if assumption.Slot == slot {
			return assumption
		}
	}
	t.Fatalf("no assumption for slot %q in %+v", slot, intent.Assumptions)
	return models.Assumption{}
}
