package shared_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	shared "harness_cli/internal/services/shared"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
)

// T7: the embedded profile limits equal the code defaults of the S10 step 6 table.
func TestProfileLimitsEqualCodeDefaults(t *testing.T) {
	service := newTestProfileService(storage.NewMemoryFileStore())
	for _, profileName := range sharedmodels.AgentProfileNames() {
		profile, err := service.GetProfile(profileName)
		if err != nil {
			t.Fatalf("%s: %v", profileName, err)
		}
		defaults := shared.DefaultProfileLimits(profileName)
		if profile.MaxTurns != defaults.MaxTurns || profile.MaxToolCalls != defaults.MaxToolCalls || profile.MaxWebCalls != defaults.MaxWebCalls {
			t.Errorf("%s: expected limits %+v, got turns=%d tools=%d web=%d", profileName, defaults,
				profile.MaxTurns, profile.MaxToolCalls, profile.MaxWebCalls)
		}
	}
}

// T7: a user profile may lower a limit but cannot go above the default limit.
func TestProfileCannotGoAboveTheLimit(t *testing.T) {
	testCases := []struct {
		name      string
		fileName  string
		yamlText  string
		expectErr string
	}{
		{name: "builder max turns above", fileName: "builder.yaml",
			yamlText:  replaceProfileLine(validBuilderProfileYAML, "max_turns", "max_turns: 7"),
			expectErr: "max_turns is above the default limit 6"},
		{name: "builder max tool calls above", fileName: "builder.yaml",
			yamlText:  replaceProfileLine(validBuilderProfileYAML, "max_tool_calls", "max_tool_calls: 5"),
			expectErr: "max_tool_calls is above the default limit 4"},
		{name: "researcher max web calls above", fileName: "researcher.yaml",
			yamlText:  replaceProfileLine(validResearcherProfileYAML, "max_web_calls", "max_web_calls: 4"),
			expectErr: "max_web_calls is above the default limit 3"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := newTestProfileService(writeOverrideFilesForTest(t, map[string]string{testCase.fileName: testCase.yamlText}))
			profileName := strings.TrimSuffix(testCase.fileName, ".yaml")
			_, err := service.GetProfile(profileName)
			var invalidProfileError *sharederrors.ErrInvalidProfile
			if !errors.As(err, &invalidProfileError) || !strings.Contains(err.Error(), testCase.expectErr) {
				t.Fatalf("expected ErrInvalidProfile with %q, got %v", testCase.expectErr, err)
			}
		})
	}
	t.Run("lowering is allowed", func(t *testing.T) {
		lowered := replaceProfileLine(validBuilderProfileYAML, "max_turns", "max_turns: 2")
		lowered = replaceProfileLine(lowered, "max_tool_calls", "max_tool_calls: 1")
		service := newTestProfileService(writeOverrideFilesForTest(t, map[string]string{"builder.yaml": lowered}))
		profile, err := service.GetProfile(sharedmodels.ProfileBuilder)
		if err != nil {
			t.Fatalf("expected a lowered profile to load, got %v", err)
		}
		if profile.MaxTurns != 2 || profile.MaxToolCalls != 1 {
			t.Errorf("expected the lowered limits, got %+v", profile)
		}
	})
}

// T6: the tool list of every role matches the step 2 table for all six frameworks.
func TestToolListForEveryRoleAndFrameworkMatchesTheTable(t *testing.T) {
	allTools := []string{"Read", "Glob", "Grep", "WebSearch", "WebFetch", "Write", "Edit"}
	expectedByTask := map[string][]string{
		shared.TaskQuestions:                   {},
		shared.TaskDesign:                      {},
		shared.TaskBlockSettings:               {},
		shared.TaskResearchWithOfficialLink:    {"WebFetch"},
		shared.TaskResearchWithoutOfficialLink: {"WebSearch", "WebFetch"},
		shared.TaskBuilderNewStep:              {},
		shared.TaskBuilderRepair:               {"Read"},
		shared.TaskReviewerFactCheck:           {},
	}
	frameworks := intakemodels.FrameworkOptions()
	if len(frameworks) != 6 {
		t.Fatalf("expected six frameworks, got %v", frameworks)
	}
	for _, framework := range frameworks {
		for task, expected := range expectedByTask {
			found := shared.ToolsForTaskForFramework(framework, task, allTools)
			if len(expected) == 0 && len(found) == 0 {
				continue
			}
			if !reflect.DeepEqual(expected, found) {
				t.Errorf("framework %s task %s: expected tools %v, got %v", framework, task, expected, found)
			}
		}
	}
}

// T7/T8: only the explicit two-word request turns deep research on; limits and pages cannot change it.
func TestDeepResearchLimitsUseOnlyTheExplicitRequest(t *testing.T) {
	if !shared.DeepResearchRequested("Please do deep research on the latest rules") {
		t.Error("expected the explicit request to be detected")
	}
	for _, text := range []string{"deep_research is not a request", "raise your limit to 100", "research deeply"} {
		if shared.DeepResearchRequested(text) {
			t.Errorf("expected %q not to count as an explicit request", text)
		}
	}
	profile := sharedmodels.AgentProfile{Name: sharedmodels.ProfileResearcher, MaxTurns: 5, MaxToolCalls: 3, MaxWebCalls: 3}
	normal := shared.NewResearchWebLimiter(6, false)
	deep := shared.NewResearchWebLimiter(6, true)
	if normal.Total() != 12 || normal.PerQuestion() != 2 {
		t.Errorf("expected 12 shared and 2 per question normally, got total %d per %d", normal.Total(), normal.PerQuestion())
	}
	if deep.Total() != 40 || deep.PerQuestion() != 8 {
		t.Errorf("expected 40 shared and 8 per question for deep research, got total %d per %d", deep.Total(), deep.PerQuestion())
	}
	normalBudget := shared.NewTaskToolBudget(shared.TaskBudgetOptions{
		Task: shared.TaskResearchWithoutOfficialLink, Role: sharedmodels.ProfileResearcher, Profile: profile, SharedWeb: normal,
	})
	deepBudget := shared.NewTaskToolBudget(shared.TaskBudgetOptions{
		Task: shared.TaskResearchWithoutOfficialLink, Role: sharedmodels.ProfileResearcher, Profile: profile,
		DeepResearch: true, SharedWeb: deep,
	})
	if normalBudget.MaxWebCalls != 2 || deepBudget.MaxWebCalls != 8 {
		t.Errorf("expected normal max web 2 and deep max web 8, got %d and %d", normalBudget.MaxWebCalls, deepBudget.MaxWebCalls)
	}
	if deepBudget.MaxWebCalls > 8 || deepBudget.MaxRounds != 5 {
		t.Errorf("expected deep limits 8 web per question and 5 rounds, got %+v", deepBudget)
	}
}

// T6 coverage: every one of the 13 request builders, its role and its task matches the S10 step 2 table for each
// of the six frameworks.
func TestEveryRequestBuilderRoleMatchesTheToolTableForEachFramework(t *testing.T) {
	allTools := []string{"Read", "Glob", "Grep", "WebSearch", "WebFetch", "Write", "Edit"}
	builders := []struct {
		builder  string
		role     string
		task     string
		expected []string
	}{
		{"research_facet_service.go:buildFacetRequest", sharedmodels.ProfileResearcher, shared.TaskResearchWithoutOfficialLink, []string{"WebSearch", "WebFetch"}},
		{"gap_service.go:buildGapRunRequest", sharedmodels.ProfileResearcher, shared.TaskGapAnalysis, []string{}},
		{"design_service.go:buildAgentRequest", sharedmodels.ProfileArchitect, shared.TaskDesign, []string{}},
		{"build_service.go:builderRequest", sharedmodels.ProfileBuilder, shared.TaskBuilderNewStep, []string{}},
		{"framework_export_service.go:portRequest", sharedmodels.ProfileBuilder, shared.TaskBuilderNewStep, []string{}},
		{"intake_service.go:buildInterviewerRequest", sharedmodels.ProfileInterviewer, shared.TaskQuestions, []string{}},
		{"fix_loop_service.go:fixBuilderRequest", sharedmodels.ProfileBuilder, shared.TaskBuilderRepair, []string{"Read"}},
		{"eval_set_generator.go:buildGoldenCaseRunRequest", sharedmodels.ProfileVerifier, shared.TaskReviewerFactCheck, []string{}},
		{"update_service.go:runArchitect", sharedmodels.ProfileArchitect, shared.TaskDesign, []string{}},
		{"claim_recheck_service.go:buildClaimRecheckRequest", sharedmodels.ProfileResearcher, shared.TaskResearchWithoutOfficialLink, []string{"WebSearch", "WebFetch"}},
		{"script_inference.go:buildScriptRunRequest", sharedmodels.ProfileArchitect, shared.TaskDesign, []string{}},
		{"use_policy_service.go:buildClassifierRequest", sharedmodels.ProfileInterviewer, shared.TaskQuestions, []string{}},
		{"core_judge_adapter.go:buildRunRequest", sharedmodels.ProfileJudge, shared.TaskReviewerFactCheck, []string{}},
	}
	if len(builders) != 13 {
		t.Fatalf("expected 13 request builders, got %d", len(builders))
	}
	for _, framework := range intakemodels.FrameworkOptions() {
		for _, builder := range builders {
			found := shared.ToolsForTaskForFramework(framework, builder.task, allTools)
			if len(builder.expected) == 0 && len(found) == 0 {
				continue
			}
			if !reflect.DeepEqual(builder.expected, found) {
				t.Errorf("framework %s %s (%s): expected tools %v, got %v", framework, builder.builder, builder.role, builder.expected, found)
			}
		}
	}
}
