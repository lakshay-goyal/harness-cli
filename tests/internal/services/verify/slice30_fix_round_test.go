package verify_test

import (
	"strings"
	"testing"

	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/repositories/sharedrepositories"
	"harness_cli/internal/requests"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// Fix 13: the verify fix loop is explicitly TypeScript-only; a Python project gets a clear not-fixable block.
func TestSlice30FixLoopIsExplicitlyTypeScriptOnly(t *testing.T) {
	fixture := newFixLoopFixture(t)
	intent := fixture.intentService.intent
	intent.Target = &sharedmodels.ProductTarget{Framework: "python"}
	fixture.queueVerify(fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage))

	outcome, err := fixture.run(requests.VerifyRequest{}, 1)
	_ = err
	if outcome.Blocked == nil {
		t.Fatalf("expected a blocked report for a python fix loop, got %+v", outcome)
	}
	if !strings.Contains(strings.ToLower(outcome.Blocked.Reason), "typescript") {
		t.Errorf("blocked reason = %q, want TypeScript-only explanation", outcome.Blocked.Reason)
	}
	if len(fixture.coreAdapter.requests) != 0 {
		t.Errorf("expected no builder call, got %d", len(fixture.coreAdapter.requests))
	}
}

type slice30VerifyYesPrompter struct {
	questions []string
	answer    string
}

func (prompter *slice30VerifyYesPrompter) AsksPerson() bool { return true }
func (prompter *slice30VerifyYesPrompter) Ask(question sharedmodels.Question) (sharedmodels.Answer, error) {
	prompter.questions = append(prompter.questions, question.ID)
	if prompter.answer == "" {
		return sharedmodels.Answer{Values: []string{sharedmodels.ConfirmAnswerNo}}, nil
	}
	return sharedmodels.Answer{Values: []string{prompter.answer}}, nil
}

// Fix 5: after two failed tries and a person's yes the next fix uses the stronger model from the bench pass table.
func TestSlice30FixStrongerModelAskAndUseAfterTwoFailedTries(t *testing.T) {
	fixture := newFixLoopFixture(t)
	configStore := storage.NewMemoryFileStore()
	configService := shared.NewProjectConfigService(sharedrepositories.NewProjectConfigRepository(configStore), testutil.DiscardLogger(), testutil.FixedClock())
	if err := configService.SaveConfig(&sharedmodels.ProjectConfig{Models: sharedmodels.ProjectModels{Default: "base/model", Stronger: "strong/passed"}}); err != nil {
		t.Fatal(err)
	}
	fixture.configService = configService
	table := `{"schema_version":1,"run_directory":"r","rows":[{"task_id":"t","model":"strong/passed","passed":true,"pass_rate":1,"repetitions":3}]}`
	if err := fixture.projectStore.MemoryFileStore.WriteFile(".forge-bench/runs/r1/model_table.json", []byte(table)); err != nil {
		t.Fatal(err)
	}
	fixture.queueVerify(
		fixLoopDraftFailAnswer(fixLoopFirstReportPath, fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-2.json", fixLoopDraftMessage),
		fixLoopDraftFailAnswer("reports/verify-2026-11-28T09-00-3.json", fixLoopDraftMessage),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-4.json", false),
		fixLoopPassAnswer("reports/verify-2026-11-28T09-00-5.json", true),
	)
	fixture.queueBuilder(fixLoopDraftAnswer(t, "1"), fixLoopDraftAnswer(t, "2"), fixLoopDraftAnswer(t, "3"))
	prompter := &slice30VerifyYesPrompter{answer: sharedmodels.ConfirmAnswerYes}
	outcome, err := fixture.newService().RunFixLoop(fixture.ctx, types.FixLoopRequest{Verify: requests.VerifyRequest{}, MaxTries: 3, Prompter: prompter})
	if err != nil {
		t.Fatalf("RunFixLoop: %v (outcome %+v)", err, outcome)
	}
	if len(fixture.coreAdapter.requests) != 3 {
		t.Fatalf("expected three tries, got %d", len(fixture.coreAdapter.requests))
	}
	if fixture.coreAdapter.requests[2].Model != "strong/passed" {
		t.Errorf("third try model = %q, want strong/passed", fixture.coreAdapter.requests[2].Model)
	}
	asked := false
	for _, id := range prompter.questions {
		if id == shared.StrongerModelDecisionID {
			asked = true
		}
	}
	if !asked {
		t.Errorf("expected stronger model question, got %v", prompter.questions)
	}
	config, _ := configService.LoadConfig()
	if !shared.StrongerModelAllowed(config, false, nil) {
		t.Error("expected recorded yes in config after answer")
	}
}
