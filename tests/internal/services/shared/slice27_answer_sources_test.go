package shared_test

import (
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
)

// T5: every fact needs a known source (requirement id, fact id or block name); invention is removed or refused.
func TestSlice27SourcedAnswerNeedsKnownSourceAndAllowsUnknownReason(t *testing.T) {
	catalog := shared.AnswerSourceCatalog{
		RequirementIDs: map[string]bool{"R1": true, "R2": true},
		FactIDs:        map[string]bool{"C7": true},
		BlockNames:     map[string]bool{"feed.read": true},
	}
	answer := shared.SourcedAnswer{Facts: []shared.SourcedAnswerFact{
		{Field: "schedule", Value: "every hour", Source: "R1"},
		{Field: "rate limit", Value: "15 minutes", Source: "C7"},
		{Field: "source", Value: "AI news feed", Source: "feed.read"},
		{Field: "invented", Value: "weekly marketing report", Source: "made-up-source"},
		{Field: "no source", Value: "daily"},
	}}
	kept, problems := shared.ValidateSourcedAnswer(answer, catalog)
	if len(kept) != 3 {
		t.Fatalf("expected only the three sourced facts kept, got %+v", kept)
	}
	if len(problems) != 2 || !strings.Contains(strings.Join(problems, "; "), "made-up-source") {
		t.Errorf("expected the invented facts refused with reasons, got %v", problems)
	}
	for _, fact := range kept {
		if fact.Source == "made-up-source" || fact.Source == "" || strings.Contains(fact.Value, "weekly marketing") {
			t.Errorf("invented fact accepted: %+v", fact)
		}
	}

	unknown := shared.SourcedAnswer{Unknown: "the user did not say what time to send"}
	keptUnknown, unknownProblems := shared.ValidateSourcedAnswer(unknown, catalog)
	if len(unknownProblems) != 0 || len(keptUnknown) != 0 {
		t.Errorf("expected unknown with a reason accepted as the legal escape, got %+v %v", keptUnknown, unknownProblems)
	}
}

// T5: closed lists of blocks, frameworks, models and settings are checked by Go; an invented name is refused.
func TestSlice27ClosedListNamesAreCheckedByGo(t *testing.T) {
	lists := map[string][]string{
		"block":     {"feed.read", "email.send"},
		"framework": {"typescript", "python"},
		"model":     {"claude-opus-5-5"},
		"setting":   {"url", "to"},
	}
	kept, problems := shared.CheckClosedAnswerNames(map[string]string{
		"block":     "feed.read",
		"framework": "typescript",
		"model":     "claude-opus-5-5",
		"setting":   "to",
	}, lists)
	if len(problems) != 0 || len(kept) != 4 {
		t.Fatalf("expected four valid closed-list names, got %+v %v", kept, problems)
	}
	_, problems = shared.CheckClosedAnswerNames(map[string]string{
		"block": "magic.read", "framework": "ruby", "model": "invented-model", "setting": "magic",
	}, lists)
	if len(problems) != 4 {
		t.Fatalf("expected every invented name refused, got %v", problems)
	}
	line := shared.ClosedValuesPromptLine("block", []string{"feed.read", "email.send"})
	if !strings.Contains(line, "feed.read") || !strings.Contains(line, `"unknown": "reason"`) {
		t.Errorf("expected closed values and unknown escape in prompt line, got %q", line)
	}
	namesLine := shared.ClosedNamesPromptLine("block", []string{"feed.read", "email.send"})
	if namesLine != "Use only these block names: feed.read, email.send. Never invent another one." {
		t.Errorf("expected the names without the unknown escape, got %q", namesLine)
	}
}

// T5: decoding a sourced answer JSON object refuses an invented source.
func TestSlice27DecodeSourcedAnswerRefusesInventedFact(t *testing.T) {
	raw := json.RawMessage(`{"facts":[{"field":"recipient","value":"ceo@example.com","source":"R9"}]}`)
	_, problems := shared.DecodeSourcedAnswer(raw, shared.AnswerSourceCatalog{RequirementIDs: map[string]bool{"R1": true}})
	if len(problems) != 1 || !strings.Contains(problems[0], "R9") {
		t.Errorf("expected invented source R9 refused, got %v", problems)
	}
}

// prompter that answers like a person for the ask-to-raise tests.
type slice27PersonAnswerPrompter struct {
	answer    string
	questions []sharedmodels.Question
}

func (prompter *slice27PersonAnswerPrompter) AsksPerson() bool { return true }
func (prompter *slice27PersonAnswerPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question)
	return sharedmodels.Answer{QuestionID: question.ID, Values: []string{prompter.answer}}, nil
}

// T4: asking to raise thinking happens only with a person and only raises on yes; it never raises alone.
func TestSlice27AskToRaiseThinkingOnlyOnPersonYes(t *testing.T) {
	phaseService, _ := newSharedTestPhaseService(t)
	if err := phaseService.SetDifficulty(sharedmodels.ComplexityScore{Number: 2, SetBy: sharedmodels.ComplexitySetByForge}); err != nil {
		t.Fatalf("SetDifficulty: %v", err)
	}
	noPrompter := &slice27PersonAnswerPrompter{answer: sharedmodels.ConfirmAnswerNo}
	raised, err := shared.AskToRaiseThinking(phaseService, noPrompter, "two repairs failed")
	if err != nil || raised || len(noPrompter.questions) != 1 {
		t.Fatalf("expected one question and no raise on no, got raised=%v questions=%d err=%v", raised, len(noPrompter.questions), err)
	}
	state, _ := phaseService.CurrentState()
	if state.Difficulty.Number != 2 {
		t.Errorf("number must stay 2 on a no, got %d", state.Difficulty.Number)
	}
	raised, err = shared.AskToRaiseThinking(phaseService, nil, "two repairs failed")
	if err != nil || raised {
		t.Errorf("no person must never raise, got raised=%v err=%v", raised, err)
	}
	yesPrompter := &slice27PersonAnswerPrompter{answer: sharedmodels.ConfirmAnswerYes}
	raised, err = shared.AskToRaiseThinking(phaseService, yesPrompter, "two repairs failed")
	if err != nil || !raised {
		t.Fatalf("expected raise on explicit yes, got raised=%v err=%v", raised, err)
	}
	state, _ = phaseService.CurrentState()
	if state.Difficulty.Number != 3 || state.Difficulty.SetBy != sharedmodels.ComplexitySetByUser {
		t.Errorf("expected user-raised number 3, got %+v", state.Difficulty)
	}
	_ = testutil.FixedClock
}
