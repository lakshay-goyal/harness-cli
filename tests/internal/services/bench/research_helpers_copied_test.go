package bench_test

import (
	"context"
	"errors"
	"time"

	"harness_cli/internal/adapters/coreadapters"
	"harness_cli/internal/adapters/eventadapters"
	"harness_cli/internal/adapters/prompteradapters"
	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
)

// Test helpers copied from the research package tests, because a test can only use helpers of its own package.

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
	result         coreadapters.AgentRunResult
	err            error
	requests       []coreadapters.AgentRunRequest
	sinks          []eventadapters.EventSink
	hadDeadline    []bool
	timeLeft       []time.Duration
	cancelFunction context.CancelFunc // when set, the call cancels its caller and returns ctx.Err()
}

// Run records the request, the sink and the deadline, and returns the script.
func (core *fakeGapCoreAdapter) Run(ctx context.Context, request coreadapters.AgentRunRequest, sink eventadapters.EventSink) (coreadapters.AgentRunResult, error) {
	core.requests = append(core.requests, request)
	core.sinks = append(core.sinks, sink)
	deadline, hasDeadline := ctx.Deadline()
	core.hadDeadline = append(core.hadDeadline, hasDeadline)
	core.timeLeft = append(core.timeLeft, time.Until(deadline))
	if core.cancelFunction != nil {
		core.cancelFunction()
		return coreadapters.AgentRunResult{}, ctx.Err()
	}
	return core.result, core.err
}

// Fork is never used by the gap analysis.
func (core *fakeGapCoreAdapter) Fork(ctx context.Context, sessionID string) (string, error) {
	return "", errors.New("the gap analysis never forks a session")
}

// fakeGapIntentService returns a fixed intent or a scripted error. Only GetIntent is used.
type fakeGapIntentService struct {
	intent   *intakemodels.IntentContract
	getError error
	calls    int
}

// GetIntent returns a copy of the intent, or the scripted error.
func (intents *fakeGapIntentService) GetIntent() (*intakemodels.IntentContract, error) {
	intents.calls++
	if intents.getError != nil {
		return nil, intents.getError
	}
	copied := *intents.intent
	return &copied, nil
}

// DescribeIntent is not used by the gap analysis.
func (intents *fakeGapIntentService) DescribeIntent() (intakemodels.IntentDescription, error) {
	return intakemodels.IntentDescription{}, errors.New("not used by the gap analysis")
}

// ValidateIntent is not used by the gap analysis.
func (intents *fakeGapIntentService) ValidateIntent() ([]sharedmodels.ValidationProblem, error) {
	return nil, errors.New("not used by the gap analysis")
}

// CheckIntentFile is not used by the gap analysis.
func (intents *fakeGapIntentService) CheckIntentFile() (intakemodels.IntentCheck, error) {
	return intakemodels.IntentCheck{}, errors.New("not used by the gap analysis")
}

// CheckIntent is not used by the gap analysis.
func (intents *fakeGapIntentService) CheckIntent(intent *intakemodels.IntentContract) []sharedmodels.ValidationProblem {
	return nil
}

// IntentHash is not used by the gap analysis.
func (intents *fakeGapIntentService) IntentHash(intent *intakemodels.IntentContract) (string, error) {
	return "", errors.New("not used by the gap analysis")
}

// gapTestIntent is a signed-style intent with every field the prompt's user request block names.
func gapTestIntent() *intakemodels.IntentContract {
	return &intakemodels.IntentContract{
		SchemaVersion: intakemodels.CurrentIntentSchemaVersion,
		Goal:          gapTestGoal,
		OwnerTimezone: "UTC",
		Trigger:       intakemodels.IntentTrigger{Type: intakemodels.IntentTriggerSchedule, Every: "weekly mon 09:00"},
		Inputs:        []intakemodels.NamedSource{{Name: "subscribers", Value: "file://subscribers.csv"}},
		Outputs:       []intakemodels.NamedSource{{Name: "newsletter", Value: "email"}},
		Autonomy:      intakemodels.AutonomyApproveEach,
		Constraints:   []string{"never email people who unsubscribed"},
		SuccessCriteria: []intakemodels.SuccessCriterion{
			{ID: "SC1", Text: "every message has an unsubscribe link", Check: intakemodels.CriterionCheckDeterministic},
		},
	}
}

// fakeGapProfileService returns a researcher profile whose own tool lists are NOT empty, so tests can
// prove the analysis call drops them.
type fakeGapProfileService struct {
	profile        sharedmodels.AgentProfile
	systemPrompt   string
	getError       error
	promptError    error
	requestedNames []string
}

// newFakeGapProfileService returns the researcher as a profile file would describe it.
func newFakeGapProfileService() *fakeGapProfileService {
	return &fakeGapProfileService{
		profile: sharedmodels.AgentProfile{
			SchemaVersion:    sharedmodels.CurrentAgentProfileSchemaVersion,
			Name:             sharedmodels.ProfileResearcher,
			Model:            gapTestProfileModel,
			SystemPromptFile: "researcher.md",
			Mode:             sharedmodels.ProfileModeReadonly,
			AllowedTools:     []string{"WebSearch", "WebFetch", "Write"},
			WriteAllowlist:   []string{".forge/research/**"},
			MaxTurns:         gapTestProfileMaxTurns,
			TokenBudget:      gapTestProfileBudget,
			ExternalWrites:   sharedmodels.ExternalWritesDeny,
			Source:           sharedmodels.ProfileSourceEmbedded,
		},
		systemPrompt: gapTestSystemPrompt,
	}
}

// GetProfile records the name and returns a copy of the profile, or the scripted error.
func (profiles *fakeGapProfileService) GetProfile(name string) (*sharedmodels.AgentProfile, error) {
	profiles.requestedNames = append(profiles.requestedNames, name)
	if profiles.getError != nil {
		return nil, profiles.getError
	}
	profile := profiles.profile
	return &profile, nil
}

// ListProfiles is not used by the gap analysis.
func (profiles *fakeGapProfileService) ListProfiles() ([]sharedmodels.AgentProfile, error) {
	return []sharedmodels.AgentProfile{profiles.profile}, nil
}

// GetSystemPrompt returns the fixed system prompt, or the scripted error.
func (profiles *fakeGapProfileService) GetSystemPrompt(sharedmodels.AgentProfile) (string, error) {
	if profiles.promptError != nil {
		return "", profiles.promptError
	}
	return profiles.systemPrompt, nil
}

// GetToolCatalog is not used by the gap analysis.
func (profiles *fakeGapProfileService) GetToolCatalog() (*sharedmodels.ToolCatalog, error) {
	return &sharedmodels.ToolCatalog{}, nil
}

// scriptedGapPrompter answers by question id from a map (one value each). A question with no answer
// takes its default, like the answer-file prompter, or fails with ErrAnswerMissing. With failOnAsk set
// (1-based) that question returns failError instead.
type scriptedGapPrompter struct {
	answers   map[string]string
	asked     []sharedmodels.Question
	failOnAsk int
	failError error
}

// newScriptedGapPrompter builds a prompter that gives the answers.
func newScriptedGapPrompter(answers map[string]string) *scriptedGapPrompter {
	return &scriptedGapPrompter{answers: answers}
}

// Ask records the question and returns its scripted answer.
func (prompter *scriptedGapPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.asked = append(prompter.asked, question)
	if prompter.failOnAsk == len(prompter.asked) {
		return sharedmodels.Answer{}, prompter.failError
	}
	value, found := prompter.answers[question.ID]
	if !found {
		answer, hasDefault := prompteradapters.DefaultAnswer(question)
		if !hasDefault {
			return sharedmodels.Answer{}, sharederrors.NewErrAnswerMissing(question.ID, question.Slot, gapTestAnswersPath)
		}
		return answer, nil
	}
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{value}}, nil
}
