package agent_test

import (
	"testing"

	"harness_cli/internal/apperrors/verifyerrors"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// 013 HE-2: every tool of the agent either works on a stage or only reads and talks. A new tool must be sorted here.
func TestEveryToolIsSortedByItsStage(t *testing.T) {
	stagesByTool := map[string]string{
		"start_project": "intake", "sign_intent": "intake", "run_research": "research", "decide_gaps": "research",
		"run_design": "design", "repair_spec": "design", "run_build": "build", "run_verify": "verify",
		"run_simulation": "simulate", "collect_acceptance": "acceptance", "render_report": "report",
		"project_status": "", "show_intent": "", "show_spec": "", "lint_spec": "", "show_diagram": "", "check_secrets": "",
		"list_project_files": "", "grep_project": "", "read_project_file": "", "ask_user": "", "remember": "", "forget_memory": "",
	}
	for _, toolName := range agent.NewToolbox(types.ToolboxDependencies{}, types.ToolboxSettings{}).Names() {
		wantedStage, isSorted := stagesByTool[toolName]
		if !isSorted {
			t.Errorf("tool %s is not in this list: decide whether a failure of it must fail forge -p", toolName)
		}
		if stage := agent.StageOfTool(toolName); stage != wantedStage {
			t.Errorf("StageOfTool(%s) = %q, want %q", toolName, stage, wantedStage)
		}
	}
}

// 013 HE-5: the report path comes out of the real text of the verify tool: whole, failed, blocked and cut.
func TestReportPathOfFindsTheSavedReport(t *testing.T) {
	blockedOutcome := verifyOutcomeForTest(1)
	blockedOutcome.Blocked = &verifymodels.BlockedReport{StopReason: verifymodels.BlockedStopTriesExhausted}
	blockedOutcome.BlockedReportPath = "reports/blocked-1.json"
	blockedError := verifyerrors.NewErrVerificationBlocked("reports/verify-1.json", []string{"L3"})
	testCases := []struct {
		name    string
		outcome types.FixLoopOutcome
		err     error
	}{
		{name: "a whole result", outcome: verifyOutcomeForTest(1)},
		{name: "a failed verify", outcome: verifyOutcomeForTest(1), err: blockedError},
		{name: "a blocked verify", outcome: blockedOutcome, err: blockedError},
		{name: "a cut result", outcome: verifyOutcomeForTest(40)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			dependencies := types.ToolboxDependencies{FixLoopService: &scriptedFixLoopService{outcome: testCase.outcome, err: testCase.err}}
			result := runStageTool(t, dependencies, "run_verify")

			reportPath := agent.ReportPathOf(types.ToolCall{Name: "run_verify"}, result)

			if reportPath != ".forge/reports/verify-1.json" {
				t.Errorf("report path = %q in %q", reportPath, result.Text)
			}
		})
	}
	reportResult := runToolOrFail(t, newReportToolbox(t, &testutil.FakeFrameworkChangeService{}, &countingReportService{}), "render_report")
	if reportPath := agent.ReportPathOf(types.ToolCall{Name: "render_report"}, reportResult); reportPath != ".forge/reports/report.html" {
		t.Errorf("report path of render_report = %q in %q", reportPath, reportResult.Text)
	}
	readResult := types.ToolResult{Text: `"report_path": "somewhere.json"`}
	if reportPath := agent.ReportPathOf(types.ToolCall{Name: "read_project_file"}, readResult); reportPath != "" {
		t.Errorf("report path of a file read = %q, want none", reportPath)
	}
}

// 013 HE-2: the text forge -p shows for a failed stage is the error alone.
func TestToolFailureTextLeavesTheDetailsOut(t *testing.T) {
	result := types.ToolResult{Text: "error: the build failed\n" + agent.ToolFailureDetailsStart + "\n{}", IsError: true}

	if text := agent.ToolFailureText(result); text != "the build failed" {
		t.Errorf("text = %q, want the error alone", text)
	}
}

// 013 HE-2: the real signature question needs a yes; the "Continue?" shape is an offer; other questions are neither.
func TestQuestionsThatNeedAYesAreToldFromOffers(t *testing.T) {
	prompter := &confirmingPrompter{answer: sharedmodels.ConfirmAnswerNo}
	toolbox, _ := newUnsignedSignToolbox(t, &testutil.FakeFrameworkChangeService{SignFramework: "python"})
	toolbox.Run(t.Context(), types.ToolCall{ID: "call", Name: "sign_intent"}, prompter)
	if len(prompter.questions) != 1 {
		t.Fatalf("questions = %+v, want the signature question", prompter.questions)
	}
	testCases := []struct {
		name      string
		question  sharedmodels.Question
		needsYes  bool
		isAnOffer bool
	}{
		{name: "the signature", question: prompter.questions[0], needsYes: true},
		{name: "no recommendation", question: sharedmodels.Question{Kind: sharedmodels.QuestionKindConfirm, Default: "no"}, needsYes: true},
		{name: "no is recommended", question: sharedmodels.Question{Kind: sharedmodels.QuestionKindConfirm, Default: "no", Recommended: "no"}, isAnOffer: true},
		{name: "yes is the default", question: sharedmodels.Question{Kind: sharedmodels.QuestionKindConfirm, Default: "yes", Recommended: "yes"}},
		{name: "no default", question: sharedmodels.Question{Kind: sharedmodels.QuestionKindConfirm}},
		{name: "free text", question: sharedmodels.Question{Kind: sharedmodels.QuestionKindFreeText, Default: "no"}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			if agent.NeedsYesOfPerson(testCase.question) != testCase.needsYes || agent.IsOffer(testCase.question) != testCase.isAnOffer {
				t.Errorf("needs a yes = %v, is an offer = %v", agent.NeedsYesOfPerson(testCase.question), agent.IsOffer(testCase.question))
			}
		})
	}
}
