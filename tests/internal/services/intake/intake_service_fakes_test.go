package intake_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	intake "harness_cli/internal/services/intake"
	"harness_cli/internal/types"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/intakeerrors"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/deployrepositories"
	"harness_cli/internal/repositories/intakerepositories"
	"harness_cli/internal/repositories/sharedrepositories"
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
	intakeTestTaskListQuotes   = "list_criteria_quotes"
	intakeTestTaskDraft        = "draft_criteria"
	intakeTestTaskRewrite      = "rewrite_criteria"
	intakeTestRunIDPattern     = `^run-20261128T090000-[0-9a-f]{6}$`
	intakeTestBlockedReason    = "the use policy refused the request (spam)"
	intakeTestSkippedCallLog   = "interviewer call skipped"
	intakeTestRoundOneLimit    = 5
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
	asked           []sharedmodels.Question
	failOnAsk       int // 1-based; 0 means never
	failError       error
	cancelOnFailure context.CancelFunc
}

// newIntakeScriptedPrompter builds a prompter that gives the answers.
func newIntakeScriptedPrompter(answers map[string][]string) *intakeScriptedPrompter {
	return &intakeScriptedPrompter{answers: answers}
}

// Ask records the question and returns the next scripted answer.
func (prompter *intakeScriptedPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.asked = append(prompter.asked, question)
	if prompter.failOnAsk == len(prompter.asked) {
		if prompter.cancelOnFailure != nil {
			prompter.cancelOnFailure()
		}
		return sharedmodels.Answer{}, prompter.failError
	}
	texts := prompter.answers[question.Slot]
	if len(texts) == 0 {
		answer, hasDefault := prompteradapters.DefaultAnswer(question)
		if !hasDefault {
			return sharedmodels.Answer{}, sharederrors.NewErrAnswerMissing(question.ID, question.Slot, intakeTestAnswersPath)
		}
		return answer, nil
	}
	if len(texts) > 1 {
		prompter.answers[question.Slot] = texts[1:]
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{texts[0]}}, nil
}

// AnswerForSlot exposes a scripted answer for a slot without consuming it, like an --answers file.
func (prompter *intakeScriptedPrompter) AnswerForSlot(slotID string) ([]string, bool) {
	texts := prompter.answers[slotID]
	if len(texts) == 0 {
		return nil, false
	}
	return append([]string{}, texts...), true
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
func (prompter *intakeScriptedPrompter) askedQuestion(t *testing.T, slot string) sharedmodels.Question {
	t.Helper()
	for index := len(prompter.asked) - 1; index >= 0; index-- {
		if prompter.asked[index].Slot == slot {
			return prompter.asked[index]
		}
	}
	t.Fatalf("slot %q was never asked; asked %v", slot, prompter.askedSlots())
	return sharedmodels.Question{}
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
	result types.AgentRunResult
	err    error
}

// intakeFakeCore answers interviewer calls from a queue per task (the last reply repeats) and records
// every request. With cancelOnTask set it cancels the caller during that task's call.
type intakeFakeCore struct {
	replies        map[string][]intakeCoreReply
	requests       []types.AgentRunRequest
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
func (core *intakeFakeCore) Run(ctx context.Context, request types.AgentRunRequest, sink types.EventSink) (types.AgentRunResult, error) {
	task := intakeTaskOfPrompt(request.Prompt)
	core.requests = append(core.requests, request)
	core.tasks = append(core.tasks, task)
	deadline, hasDeadline := ctx.Deadline()
	core.hadDeadline = append(core.hadDeadline, hasDeadline)
	core.timeLeft = append(core.timeLeft, time.Until(deadline))
	if core.cancelOnTask == task && core.cancelFunction != nil {
		core.cancelFunction()
		return types.AgentRunResult{}, ctx.Err()
	}
	replies := core.replies[task]
	if len(replies) == 0 {
		return intakeDefaultReplyForPrompt(task, request.Prompt)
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
func (core *intakeFakeCore) callsFor(task string) []types.AgentRunRequest {
	found := []types.AgentRunRequest{}
	for index, recordedTask := range core.tasks {
		if recordedTask == task {
			found = append(found, core.requests[index])
		}
	}
	return found
}

// intakeTaskOfPrompt reads the task name from the "Task: <task>." line, or from the card's "TASK: <task>: ..." line.
func intakeTaskOfPrompt(prompt string) string {
	for _, line := range strings.Split(prompt, "\n") {
		if strings.HasPrefix(line, "Task: ") {
			return strings.TrimSuffix(strings.TrimPrefix(line, "Task: "), ".")
		}
	}
	for _, line := range strings.Split(prompt, "\n") {
		if strings.HasPrefix(line, "TASK: ") {
			rest := strings.TrimPrefix(line, "TASK: ")
			if name, _, found := strings.Cut(rest, ":"); found {
				return strings.TrimSpace(name)
			}
			return strings.TrimSpace(rest)
		}
	}
	return ""
}

// intakeDefaultReplyForPrompt is an empty proposal, one good criterion driven by the prompt's goal, or an error.
func intakeDefaultReplyForPrompt(task string, prompt string) (types.AgentRunResult, error) {
	switch task {
	case intakeTestTaskPropose:
		return intakeStructuredResult(`{"prefills":[],"questions":[]}`), nil
	case intakeTestTaskListQuotes:
		return intakeStructuredResult(`{"quotes":[]}`), nil
	case intakeTestTaskDraft:
		return intakeStructuredResult(intakeCriteriaJSON(intakeTestCriterion{ID: "SC1", Text: "The request is done as asked", Check: "deterministic", Evidence: intakeTestGoalFromPrompt(prompt)})), nil
	case "complexity_facts":
		return intakeStructuredResult(complexityUnknownFormJSON()), nil
	}
	return types.AgentRunResult{}, errIntakeTestNoScriptedReply
}

// intakeTestGoalFromPrompt reads the goal from the <forge_data> JSON block of an interviewer prompt.
func intakeTestGoalFromPrompt(prompt string) string {
	start := strings.LastIndex(prompt, "<forge_data>")
	end := strings.LastIndex(prompt, "</forge_data>")
	if start < 0 || end < start {
		return intakeTestGoal
	}
	var data map[string]any
	if json.Unmarshal([]byte(prompt[start+len("<forge_data>"):end]), &data) != nil {
		return intakeTestGoal
	}
	if goal, ok := data["goal"].(string); ok && strings.TrimSpace(goal) != "" {
		return goal
	}
	return intakeTestGoal
}

// intakeStructuredResult is a completed run whose structured output is the given JSON text.
func intakeStructuredResult(structuredOutput string) types.AgentRunResult {
	return types.AgentRunResult{
		SessionID:            "session-intake",
		StructuredOutputJSON: json.RawMessage(structuredOutput),
		Usage:                types.Usage{Model: intakeTestProfileModel, InputTokens: 100, OutputTokens: 50},
		StopReason:           coreadapters.StopReasonCompleted,
		NumTurns:             1,
	}
}

// intakeReply wraps a structured output as a successful reply.
func intakeReply(structuredOutput string) intakeCoreReply {
	return intakeCoreReply{result: intakeStructuredResult(structuredOutput)}
}

// intakeTestCriterion is one criterion the fake core returns.
type intakeTestCriterion struct {
	ID       string `json:"id"`
	Text     string `json:"text"`
	Check    string `json:"check"`
	Rubric   string `json:"rubric,omitempty"`
	Evidence string `json:"evidence,omitempty"`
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
	verdict                   sharedmodels.PolicyVerdict
	classifyError             error
	classifiedGoals           []string
	applyError                error
	appliedVerdicts           []sharedmodels.PolicyVerdict
	askedCountWhenApplied     int
	prompter                  *intakeScriptedPrompter
	realPolicy                types.UsePolicyService
	checkedAutonomyIntentGoal []string
}

// ClassifyRequest records the goal and returns the scripted verdict and error.
func (policy *intakeFakeUsePolicyService) ClassifyRequest(ctx context.Context, goal string) (sharedmodels.PolicyVerdict, error) {
	policy.classifiedGoals = append(policy.classifiedGoals, goal)
	return policy.verdict, policy.classifyError
}

// ApplyVerdictToIntent records the call and caps autonomy at L1 for a regulated verdict.
func (policy *intakeFakeUsePolicyService) ApplyVerdictToIntent(intent *intakemodels.IntentContract, verdict sharedmodels.PolicyVerdict) (sharedmodels.PolicyApplication, error) {
	policy.appliedVerdicts = append(policy.appliedVerdicts, verdict)
	if policy.prompter != nil {
		policy.askedCountWhenApplied = len(policy.prompter.asked)
	}
	if policy.applyError != nil {
		return sharedmodels.PolicyApplication{}, policy.applyError
	}
	previousAutonomy := string(intent.Autonomy)
	if intent.Autonomy == intakemodels.AutonomyApproveFirstRuns || intent.Autonomy == intakemodels.AutonomyAutomatic {
		intent.Autonomy = intakemodels.AutonomyApproveEach
	}
	intent.RegulatedDomain = verdict.RegulatedDomain
	return sharedmodels.PolicyApplication{
		AutonomyLowered:  previousAutonomy != string(intent.Autonomy),
		PreviousAutonomy: previousAutonomy,
		Autonomy:         string(intent.Autonomy),
		RegulatedDomain:  verdict.RegulatedDomain,
	}, nil
}

// CheckIntentAutonomy runs the real S24 guard.
func (policy *intakeFakeUsePolicyService) CheckIntentAutonomy(intent *intakemodels.IntentContract) error {
	policy.checkedAutonomyIntentGoal = append(policy.checkedAutonomyIntentGoal, intent.Goal)
	return policy.realPolicy.CheckIntentAutonomy(intent)
}

// intakeAllowVerdict is the verdict of an ordinary, allowed goal.
func intakeAllowVerdict() sharedmodels.PolicyVerdict {
	return sharedmodels.PolicyVerdict{Decision: sharedmodels.PolicyDecisionAllow, DecidedBy: sharedmodels.PolicyDecidedByClassifier, PolicyVersion: "1.0.0"}
}

// intakeRegulatedVerdict is the verdict of a goal in a regulated domain.
func intakeRegulatedVerdict(domain string) sharedmodels.PolicyVerdict {
	return sharedmodels.PolicyVerdict{
		Decision:        sharedmodels.PolicyDecisionAllowWithConditions,
		Category:        sharedmodels.PolicyCategoryRegulatedDomain,
		ForcedAutonomy:  sharedmodels.PolicyForcedAutonomyRegulated,
		RegulatedDomain: domain,
		DecidedBy:       sharedmodels.PolicyDecidedByRules,
		RuleIDs:         []string{"regulated-" + domain},
		PolicyVersion:   "1.0.0",
	}
}

// intakeSpamRefusal is a refused verdict and the refusal error S24 returns with it.
func intakeSpamRefusal() (sharedmodels.PolicyVerdict, error) {
	verdict := sharedmodels.PolicyVerdict{
		Decision:      sharedmodels.PolicyDecisionRefuse,
		Category:      sharedmodels.PolicyCategorySpam,
		Reasons:       []string{"Sends bulk email without consent."},
		Alternatives:  []string{"Email only people who opted in"},
		DecidedBy:     sharedmodels.PolicyDecidedByRules,
		RuleIDs:       []string{"spam-purchased-list"},
		PolicyVersion: "1.0.0",
	}
	refusal := sharederrors.NewErrRequestRefused(verdict.Category, verdict.RuleIDs, verdict.Reasons, verdict.Alternatives)
	return verdict, refusal
}

// intakeFakeRecipeService matches the configured recipe (or none) and records every call.
type intakeFakeRecipeService struct {
	recipe       *intakemodels.Recipe
	matchError   error
	getError     error
	pinError     error
	matchedGoals []string
	gotIDs       []string
	pins         []string
}

// ListRecipes is not used by the intake.
func (recipes *intakeFakeRecipeService) ListRecipes() ([]intakemodels.RecipeSummary, error) {
	return []intakemodels.RecipeSummary{}, nil
}

// GetRecipe returns the configured recipe, or ErrRecipeNotFound.
func (recipes *intakeFakeRecipeService) GetRecipe(id string) (*intakemodels.Recipe, error) {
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
func (recipes *intakeFakeRecipeService) MatchRecipe(goal string) (*intakemodels.RecipeSummary, error) {
	recipes.matchedGoals = append(recipes.matchedGoals, goal)
	if recipes.matchError != nil {
		return nil, recipes.matchError
	}
	if recipes.recipe == nil {
		return nil, nil
	}
	return &intakemodels.RecipeSummary{ID: recipes.recipe.ID, Version: recipes.recipe.Version, Title: recipes.recipe.Title}, nil
}

// GuardRecipeCanBePinned returns the configured error of PinRecipe.
func (recipes *intakeFakeRecipeService) GuardRecipeCanBePinned(string, string) error {
	return recipes.pinError
}

// PinRecipe records "id@version" and returns the configured error.
func (recipes *intakeFakeRecipeService) PinRecipe(id string, version string) error {
	recipes.pins = append(recipes.pins, id+"@"+version)
	return recipes.pinError
}

// intakeTestRecipe is a recipe with the given slots.
func intakeTestRecipe(slots ...intakemodels.RecipeSlot) *intakemodels.Recipe {
	return &intakemodels.Recipe{
		SchemaVersion: intakemodels.CurrentRecipeSchemaVersion,
		ID:            intakeTestRecipeID,
		Version:       intakeTestRecipeVersion,
		Title:         "Post to X",
		Slots:         slots,
	}
}

// intakeFakeProfileService returns the embedded interviewer profile's values.
type intakeFakeProfileService struct {
	profile        sharedmodels.AgentProfile
	systemPrompt   string
	getError       error
	promptError    error
	requestedNames []string
}

// newIntakeFakeProfileService returns the interviewer as S08 embeds it, with nil tool lists.
func newIntakeFakeProfileService() *intakeFakeProfileService {
	return &intakeFakeProfileService{
		profile: sharedmodels.AgentProfile{
			SchemaVersion:    sharedmodels.CurrentAgentProfileSchemaVersion,
			Name:             sharedmodels.ProfileInterviewer,
			Model:            intakeTestProfileModel,
			SystemPromptFile: "interviewer.md",
			Mode:             sharedmodels.ProfileModeReadonly,
			MaxTurns:         20,
			TokenBudget:      100000,
			ExternalWrites:   sharedmodels.ExternalWritesDeny,
			Source:           sharedmodels.ProfileSourceEmbedded,
		},
		systemPrompt: intakeTestSystemPrompt,
	}
}

// GetProfile records the name and returns a copy of the profile.
func (profiles *intakeFakeProfileService) GetProfile(name string) (*sharedmodels.AgentProfile, error) {
	profiles.requestedNames = append(profiles.requestedNames, name)
	if profiles.getError != nil {
		return nil, profiles.getError
	}
	profile := profiles.profile
	return &profile, nil
}

// ListProfiles is not used by the intake.
func (profiles *intakeFakeProfileService) ListProfiles() ([]sharedmodels.AgentProfile, error) {
	return []sharedmodels.AgentProfile{profiles.profile}, nil
}

// GetSystemPrompt returns the fixed system prompt.
func (profiles *intakeFakeProfileService) GetSystemPrompt(sharedmodels.AgentProfile) (string, error) {
	return profiles.systemPrompt, profiles.promptError
}

// GetToolCatalog is not used by the intake.
func (profiles *intakeFakeProfileService) GetToolCatalog() (*sharedmodels.ToolCatalog, error) {
	return &sharedmodels.ToolCatalog{}, nil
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
	skipInit     bool                                                       // no `forge init` first
	withConfig   bool                                                       // wire .forge/config.json
	withRubrics  bool                                                       // wire the rubric file repository
	wrapStore    func(memoryStore *storage.MemoryFileStore) types.FileStore // wraps the store the service uses
	clock        func() time.Time                                           // default testutil.FixedClock()
	pythonFinder types.PythonFinder
	lookPath     func(string) (string, error)
}

// intakeTestHarness is the intake service plus every fake and real dependency, for assertions.
type intakeTestHarness struct {
	service          types.IntakeService
	memoryStore      *storage.MemoryFileStore
	phaseService     *testutil.ContinuedPhasesRecorder
	intentService    types.IntentService
	intentRepository types.IntentRepository
	slotEngine       types.SlotEngine
	policy           *intakeFakeUsePolicyService
	recipes          *intakeFakeRecipeService
	profiles         *intakeFakeProfileService
	core             *intakeFakeCore
	sink             *testutil.RecordingEventSink
	prompter         *intakeScriptedPrompter
	savedAnswers     types.SavedAnswerService
	config           types.ProjectConfigService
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
	var fileStore types.FileStore = memoryStore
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
		phaseService:     &testutil.ContinuedPhasesRecorder{PhaseService: newTestPhaseService(fileStore, clock)},
		intentService:    intake.NewIntentService(intentRepository, testutil.DiscardLogger()),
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
		realPolicy: shared.NewUsePolicyService(nil, nil, types.UsePolicySettings{}, testutil.DiscardLogger(), testutil.FixedClock()),
	}
	harness.savedAnswers = intake.NewSavedAnswerService(intakerepositories.NewSavedAnswersRepository(fileStore), testutil.DiscardLogger(), clock)
	if options.withConfig {
		harness.config = shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(fileStore), testutil.DiscardLogger(), clock)
		harness.savedAnswers = intake.NewSavedAnswerServiceWithConfig(intakerepositories.NewSavedAnswersRepository(fileStore), harness.config, testutil.DiscardLogger(), clock)
	}
	harness.service = intake.NewIntakeService(types.IntakeDependencies{
		PhaseService:     harness.phaseService,
		UsePolicyService: harness.policy,
		RecipeService:    harness.recipes,
		SlotEngine:       harness.slotEngine,
		IntentService:    harness.intentService,
		IntentRepository: intentRepository,
		ProfileService:   harness.profiles,
		CoreAdapter:      harness.core,
		EventSink:        harness.sink,
		SavedAnswers:     harness.savedAnswers,
		Config:           harness.config,
		RubricRepository: rubricRepository(options.withRubrics, fileStore),
		PythonFinder:     options.pythonFinder,
		LookPath:         options.lookPath,
		// deployment.json is read only to refuse reopening a signed contract a deployed workflow runs.
		DeploymentRepository: deployrepositories.NewDeploymentRepository(fileStore),
	}, types.IntakeSettings{WorkingDirectory: intakeTestWorkingDirectory}, logger, clock)
	return harness
}

// intakeTestRequest is the request of `forge intake "<intakeTestGoal>"`.
func intakeTestRequest() requests.IntakeRequest {
	return requests.IntakeRequest{Goal: intakeTestGoal}
}

// runIntake runs the intake with the harness prompter and a background context.
func (harness *intakeTestHarness) runIntake(request requests.IntakeRequest) (*intakemodels.IntentContract, error) {
	return harness.service.RunIntake(context.Background(), request, harness.prompter)
}

// signIntent signs as the default signer with a background context.
func (harness *intakeTestHarness) signIntent() (*intakemodels.IntentContract, error) {
	return harness.service.SignIntent(context.Background(), requests.SignIntentRequest{SignedBy: requests.DefaultSignerName})
}

// intakeStatus is the stored status of the intake phase.
func (harness *intakeTestHarness) intakeStatus(t *testing.T) sharedmodels.PhaseStatus {
	t.Helper()
	return loadStoredState(t, harness.memoryStore).Phases[sharedmodels.PhaseIntake].Status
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
func (harness *intakeTestHarness) savedIntent(t *testing.T) *intakemodels.IntentContract {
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
func (harness *intakeTestHarness) saveIntent(t *testing.T, intent *intakemodels.IntentContract) {
	t.Helper()
	requireNoError(t, intakerepositories.NewIntentRepository(harness.memoryStore).SaveIntent(intent), "saving the intent for the test")
}

// saveSignedIntent signs the intent with its correct content hash and saves it.
func (harness *intakeTestHarness) saveSignedIntent(t *testing.T, intent *intakemodels.IntentContract) string {
	t.Helper()
	intent.Signature = nil
	contentHash, err := harness.intentService.IntentHash(intent)
	requireNoError(t, err, "hashing the intent for the test")
	intent.Signature = &intakemodels.IntentSignature{SignedBy: "user", SignedAt: testutil.FixedTime, ContentHash: contentHash}
	harness.saveIntent(t, intent)
	return contentHash
}

// intakeSignableIntent is an intent with no signing problem: every required slot filled, one testable criterion.
func intakeSignableIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		SchemaVersion:       intakemodels.CurrentIntentSchemaVersion,
		Goal:                intakeTestGoal,
		OwnerTimezone:       "UTC",
		Trigger:             intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "daily 09:00"},
		Outputs:             []intakemodels.NamedSource{{Name: "destination", Value: "x.com/me"}},
		Autonomy:            intakemodels.AutonomyApproveEach,
		IrreversibleActions: []intakemodels.IrreversibleAction{{Action: "publish posts"}},
		SuccessCriteria:     []intakemodels.SuccessCriterion{{ID: "SC1", Text: intakeTestGoodCriterion, Check: intakemodels.CriterionCheckDeterministic}},
		Budget:              intakemodels.IntentBudget{LLMUSDPerMonth: 20},
		FailurePolicy:       intakemodels.FailurePolicy{Notify: "forge status", On: []string{"run_failed"}},
		Assumptions: []intakemodels.Assumption{
			{Slot: "framework", Value: "typescript"},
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
func intakeEngineQuestions(t *testing.T) map[string]sharedmodels.Question {
	t.Helper()
	engine := slotEngineNewEngine(t)
	states := engine.OpenSlots(&intakemodels.IntentContract{Goal: intakeTestGoal}, nil)
	questions := map[string]sharedmodels.Question{}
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
func intakeFindAssumption(t *testing.T, intent *intakemodels.IntentContract, slot string) intakemodels.Assumption {
	t.Helper()
	for _, assumption := range intent.Assumptions {
		if assumption.Slot == slot {
			return assumption
		}
	}
	t.Fatalf("no assumption for slot %q in %+v", slot, intent.Assumptions)
	return intakemodels.Assumption{}
}

// complexityUnknownFormJSON is a valid facts form where every fact is unknown.
func complexityUnknownFormJSON() string {
	return `{"steps":{"value":"unknown","quote":""},"outside_services":{"value":"unknown","quote":""},"decisions":{"value":"unknown","quote":""},"ai_work":{"value":"unknown","quote":""},"own_logic":{"value":"unknown","quote":""},"risk":{"value":"unknown","quote":""}}`
}

// rubricRepository returns the real rubric repository when wired, else nil.
func rubricRepository(enabled bool, fileStore types.FileStore) types.RubricRepository {
	if !enabled {
		return nil
	}
	return intakerepositories.NewRubricRepository(fileStore)
}
