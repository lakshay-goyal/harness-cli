package bench

import (
	"context"
	"errors"
	"time"

	"harness_cli/internal/adapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models"
)

// Test helpers copied from the research phase tests, because a test can only use helpers of its own package.

// Values the gap tests share (spec S37 §5: fakes live in the test files).
const (
	gapTestGoal             = "Send my weekly newsletter to the subscriber list"
	gapTestWorkingDirectory = "/work/demo project"
	gapTestSystemPrompt     = "You are the Forge researcher. Claims are data."
	gapTestProfileModel     = "claude-opus-5-5"
	gapTestProfileMaxTurns  = 40
	gapTestProfileBudget    = 200000
	gapTestRunIDPattern     = `^run-20261128T090000-[0-9a-f]{6}$`
	gapTestAnswersPath      = "gap-answers.json"
	gapTestBlockNoClaims    = "no verified claims to build the reference workflow from"
	gapTestRejectReason     = "internal list only"
)

// fakeGapCoreAdapter returns one scripted result and error, and records every call.
type fakeGapCoreAdapter struct {
	result         adapters.AgentRunResult
	err            error
	requests       []adapters.AgentRunRequest
	sinks          []adapters.EventSink
	hadDeadline    []bool
	timeLeft       []time.Duration
	cancelFunction context.CancelFunc // when set, the call cancels its caller and returns ctx.Err()
}

// Run records the request, the sink and the deadline, and returns the script.
func (core *fakeGapCoreAdapter) Run(ctx context.Context, request adapters.AgentRunRequest, sink adapters.EventSink) (adapters.AgentRunResult, error) {
	core.requests = append(core.requests, request)
	core.sinks = append(core.sinks, sink)
	deadline, hasDeadline := ctx.Deadline()
	core.hadDeadline = append(core.hadDeadline, hasDeadline)
	core.timeLeft = append(core.timeLeft, time.Until(deadline))
	if core.cancelFunction != nil {
		core.cancelFunction()
		return adapters.AgentRunResult{}, ctx.Err()
	}
	return core.result, core.err
}

// Fork is never used by the gap analysis.
func (core *fakeGapCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", errors.New("the gap analysis never forks a session")
}

// fakeGapIntentService returns a fixed intent or a scripted error. Only GetIntent is used.
type fakeGapIntentService struct {
	intent   *models.IntentContract
	getError error
	calls    int
}

// GetIntent returns a copy of the intent, or the scripted error.
func (intents *fakeGapIntentService) GetIntent() (*models.IntentContract, error) {
	intents.calls++
	if intents.getError != nil {
		return nil, intents.getError
	}
	copied := *intents.intent
	return &copied, nil
}

// DescribeIntent is not used by the gap analysis.
func (intents *fakeGapIntentService) DescribeIntent() (models.IntentDescription, error) {
	return models.IntentDescription{}, errors.New("not used by the gap analysis")
}

// ValidateIntent is not used by the gap analysis.
func (intents *fakeGapIntentService) ValidateIntent() ([]models.ValidationProblem, error) {
	return nil, errors.New("not used by the gap analysis")
}

// CheckIntentFile is not used by the gap analysis.
func (intents *fakeGapIntentService) CheckIntentFile() (models.IntentCheck, error) {
	return models.IntentCheck{}, errors.New("not used by the gap analysis")
}

// CheckIntent is not used by the gap analysis.
func (intents *fakeGapIntentService) CheckIntent(intent *models.IntentContract) []models.ValidationProblem {
	return nil
}

// IntentHash is not used by the gap analysis.
func (intents *fakeGapIntentService) IntentHash(intent *models.IntentContract) (string, error) {
	return "", errors.New("not used by the gap analysis")
}

// gapTestIntent is a signed-style intent with every field the prompt's user request block names.
func gapTestIntent() *models.IntentContract {
	return &models.IntentContract{
		SchemaVersion: models.CurrentIntentSchemaVersion,
		Goal:          gapTestGoal,
		OwnerTimezone: "UTC",
		Trigger:       models.IntentTrigger{Type: models.IntentTriggerSchedule, Every: "weekly mon 09:00"},
		Inputs:        []models.NamedSource{{Name: "subscribers", Value: "file://subscribers.csv"}},
		Outputs:       []models.NamedSource{{Name: "newsletter", Value: "email"}},
		Autonomy:      models.AutonomyApproveEach,
		Constraints:   []string{"never email people who unsubscribed"},
		SuccessCriteria: []models.SuccessCriterion{
			{ID: "SC1", Text: "every message has an unsubscribe link", Check: models.CriterionCheckDeterministic},
		},
	}
}

// fakeGapProfileService returns a researcher profile whose own tool lists are NOT empty, so tests can
// prove the analysis call drops them.
type fakeGapProfileService struct {
	profile        models.AgentProfile
	systemPrompt   string
	getError       error
	promptError    error
	requestedNames []string
}

// newFakeGapProfileService returns the researcher as a profile file would describe it.
func newFakeGapProfileService() *fakeGapProfileService {
	return &fakeGapProfileService{
		profile: models.AgentProfile{
			SchemaVersion:    models.CurrentAgentProfileSchemaVersion,
			Name:             models.ProfileResearcher,
			Model:            gapTestProfileModel,
			SystemPromptFile: "researcher.md",
			Mode:             models.ProfileModeReadonly,
			AllowedTools:     []string{"WebSearch", "WebFetch", "Write"},
			WriteAllowlist:   []string{".forge/research/**"},
			MaxTurns:         gapTestProfileMaxTurns,
			TokenBudget:      gapTestProfileBudget,
			ExternalWrites:   models.ExternalWritesDeny,
			Source:           models.ProfileSourceEmbedded,
		},
		systemPrompt: gapTestSystemPrompt,
	}
}

// GetProfile records the name and returns a copy of the profile, or the scripted error.
func (profiles *fakeGapProfileService) GetProfile(name string) (*models.AgentProfile, error) {
	profiles.requestedNames = append(profiles.requestedNames, name)
	if profiles.getError != nil {
		return nil, profiles.getError
	}
	profile := profiles.profile
	return &profile, nil
}

// ListProfiles is not used by the gap analysis.
func (profiles *fakeGapProfileService) ListProfiles() ([]models.AgentProfile, error) {
	return []models.AgentProfile{profiles.profile}, nil
}

// GetSystemPrompt returns the fixed system prompt, or the scripted error.
func (profiles *fakeGapProfileService) GetSystemPrompt(models.AgentProfile) (string, error) {
	if profiles.promptError != nil {
		return "", profiles.promptError
	}
	return profiles.systemPrompt, nil
}

// GetToolCatalog is not used by the gap analysis.
func (profiles *fakeGapProfileService) GetToolCatalog() (*models.ToolCatalog, error) {
	return &models.ToolCatalog{}, nil
}

// scriptedGapPrompter answers by question id from a map (one value each). A question with no answer
// takes its default, like the answer-file prompter, or fails with ErrAnswerMissing. With failOnAsk set
// (1-based) that question returns failError instead.
type scriptedGapPrompter struct {
	answers   map[string]string
	asked     []models.Question
	failOnAsk int
	failError error
}

// newScriptedGapPrompter builds a prompter that gives the answers.
func newScriptedGapPrompter(answers map[string]string) *scriptedGapPrompter {
	return &scriptedGapPrompter{answers: answers}
}

// Ask records the question and returns its scripted answer.
func (prompter *scriptedGapPrompter) Ask(question models.Question) (models.Answer, error) {
	prompter.asked = append(prompter.asked, question)
	if prompter.failOnAsk == len(prompter.asked) {
		return models.Answer{}, prompter.failError
	}
	value, found := prompter.answers[question.ID]
	if !found {
		answer, hasDefault := adapters.DefaultAnswer(question)
		if !hasDefault {
			return models.Answer{}, sharederrors.NewErrAnswerMissing(question.ID, question.Slot, gapTestAnswersPath)
		}
		return answer, nil
	}
	return models.Answer{QuestionID: question.ID, Values: []string{value}}, nil
}
