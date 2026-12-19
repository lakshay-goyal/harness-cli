package shared_test

import (
	"encoding/json"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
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
	allTools := []string{"Read", "Glob", "Grep", "WebSearch", "WebFetch", "read_page", "search_web", "Write", "Edit"}
	expectedByTask := map[string][]string{
		shared.TaskQuestions:                   {},
		shared.TaskDesign:                      {},
		shared.TaskBlockSettings:               {},
		shared.TaskResearchWithOfficialLink:    {"read_page", "search_web"},
		shared.TaskResearchWithoutOfficialLink: {"search_web", "read_page"},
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
	normal := shared.NewResearchWebLimiter(false)
	deep := shared.NewResearchWebLimiter(true)
	if normal.Total() != 12 || normal.PerQuestion() != 3 {
		t.Errorf("expected 12 shared and 3 per question normally, got total %d per %d", normal.Total(), normal.PerQuestion())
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
	if normalBudget.MaxWebCalls != 3 || deepBudget.MaxWebCalls != 8 {
		t.Errorf("expected normal max web 3 and deep max web 8, got %d and %d", normalBudget.MaxWebCalls, deepBudget.MaxWebCalls)
	}
	if deepBudget.MaxWebCalls > 8 || deepBudget.MaxRounds != 5 {
		t.Errorf("expected deep limits 8 web per question and 5 rounds, got %+v", deepBudget)
	}
}

// T6 coverage: every one of the 13 request builders, its role and its task matches the S10 step 2 table for each
// of the six frameworks.
func TestEveryRequestBuilderRoleMatchesTheToolTableForEachFramework(t *testing.T) {
	allTools := []string{"Read", "Glob", "Grep", "WebSearch", "WebFetch", "read_page", "search_web", "Write", "Edit"}
	builders := []struct {
		builder  string
		role     string
		task     string
		expected []string
	}{
		{"research_facet_service.go:buildFacetRequest", sharedmodels.ProfileResearcher, shared.TaskResearchWithoutOfficialLink, []string{"search_web", "read_page"}},
		{"gap_service.go:buildGapRunRequest", sharedmodels.ProfileResearcher, shared.TaskGapAnalysis, []string{}},
		{"design_service.go:buildAgentRequest", sharedmodels.ProfileArchitect, shared.TaskDesign, []string{}},
		{"build_service.go:builderRequest", sharedmodels.ProfileBuilder, shared.TaskBuilderNewStep, []string{}},
		{"framework_export_service.go:portRequest", sharedmodels.ProfileBuilder, shared.TaskBuilderNewStep, []string{}},
		{"intake_service.go:buildInterviewerRequest", sharedmodels.ProfileInterviewer, shared.TaskQuestions, []string{}},
		{"fix_loop_service.go:fixBuilderRequest", sharedmodels.ProfileBuilder, shared.TaskBuilderRepair, []string{"Read"}},
		{"eval_set_generator.go:buildGoldenCaseRunRequest", sharedmodels.ProfileVerifier, shared.TaskReviewerFactCheck, []string{}},
		{"update_service.go:runArchitect", sharedmodels.ProfileArchitect, shared.TaskDesign, []string{}},
		{"claim_recheck_service.go:buildClaimRecheckRequest", sharedmodels.ProfileResearcher, shared.TaskResearchWithoutOfficialLink, []string{"search_web", "read_page"}},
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

// m4 regression: an explicit profile 0 lowers the limit, a missing field uses the default, and an explicit
// override lower cap survives the deep-research raise.
func TestProfileExplicitZeroAndDeepResearchLowering(t *testing.T) {
	t.Run("explicit zero lowers tool calls", func(t *testing.T) {
		zeroed := replaceProfileLine(validBuilderProfileYAML, "max_tool_calls", "max_tool_calls: 0")
		service := newTestProfileService(writeOverrideFilesForTest(t, map[string]string{"builder.yaml": zeroed}))
		profile, err := service.GetProfile(sharedmodels.ProfileBuilder)
		if err != nil {
			t.Fatalf("expected explicit zero profile to load, got %v", err)
		}
		limits := shared.EffectiveTaskLimits(shared.TaskBuilderRepair, *profile, false)
		if limits.MaxToolCalls != 0 {
			t.Errorf("expected explicit max_tool_calls 0 to lower the repair limit, got %+v", limits)
		}
		budget := shared.NewTaskToolBudget(shared.TaskBudgetOptions{Task: shared.TaskBuilderRepair, Role: sharedmodels.ProfileBuilder, Profile: *profile})
		if decision, _ := budget.CheckCall("Read", json.RawMessage(`{"file_path":"a.ts"}`)); decision.Allow {
			t.Errorf("expected explicit max_tool_calls 0 to refuse Read, got %+v", decision)
		}
	})
	t.Run("missing field uses default", func(t *testing.T) {
		missing := replaceProfileLine(validBuilderProfileYAML, "max_tool_calls", "")
		service := newTestProfileService(writeOverrideFilesForTest(t, map[string]string{"builder.yaml": missing}))
		profile, err := service.GetProfile(sharedmodels.ProfileBuilder)
		if err != nil {
			t.Fatalf("expected profile with missing field to load, got %v", err)
		}
		limits := shared.EffectiveTaskLimits(shared.TaskBuilderRepair, *profile, false)
		if limits.MaxToolCalls != 4 {
			t.Errorf("expected missing max_tool_calls to use default 4, got %+v", limits)
		}
	})
	t.Run("explicit zero research tool calls refuses web", func(t *testing.T) {
		zeroed := replaceProfileLine(validResearcherProfileYAML, "max_tool_calls", "max_tool_calls: 0")
		zeroed = replaceProfileLine(zeroed, "max_web_calls", "max_web_calls: 3")
		service := newTestProfileService(writeOverrideFilesForTest(t, map[string]string{"researcher.yaml": zeroed}))
		profile, err := service.GetProfile(sharedmodels.ProfileResearcher)
		if err != nil {
			t.Fatalf("expected explicit zero tool calls profile to load, got %v", err)
		}
		limits := shared.EffectiveTaskLimits(shared.TaskResearchWithoutOfficialLink, *profile, false)
		if limits.MaxToolCalls != 0 || limits.MaxWebCalls != 3 {
			t.Errorf("expected explicit max_tool_calls 0 with web 3, got %+v", limits)
		}
		budget := shared.NewTaskToolBudget(shared.TaskBudgetOptions{Task: shared.TaskResearchWithoutOfficialLink, Role: sharedmodels.ProfileResearcher,
			Profile: *profile, SharedWeb: shared.NewResearchWebLimiter(false)})
		for _, call := range []struct {
			tool  string
			input string
		}{{"WebSearch", `{"query":"crewai tokens"}`}, {"WebFetch", `{"url":"https://example.com/a"}`}} {
			if decision, _ := budget.CheckCall(call.tool, json.RawMessage(call.input)); decision.Allow {
				t.Errorf("expected explicit max_tool_calls 0 to refuse %s, got %+v", call.tool, decision)
			}
		}
		if stats := budget.Stats(); stats.TotalToolCalls != 0 || stats.Used != 0 || stats.WebCalls != 0 {
			t.Errorf("expected no tool call consumed with explicit max_tool_calls 0, got %+v", stats)
		}
	})
	t.Run("explicit web zero lowers research", func(t *testing.T) {
		zeroed := replaceProfileLine(validResearcherProfileYAML, "max_web_calls", "max_web_calls: 0")
		service := newTestProfileService(writeOverrideFilesForTest(t, map[string]string{"researcher.yaml": zeroed}))
		profile, err := service.GetProfile(sharedmodels.ProfileResearcher)
		if err != nil {
			t.Fatalf("expected explicit zero web profile to load, got %v", err)
		}
		limits := shared.EffectiveTaskLimits(shared.TaskResearchWithoutOfficialLink, *profile, false)
		if limits.MaxWebCalls != 0 {
			t.Errorf("expected explicit max_web_calls 0 to lower the web limit, got %+v", limits)
		}
		budget := shared.NewTaskToolBudget(shared.TaskBudgetOptions{Task: shared.TaskResearchWithoutOfficialLink, Role: sharedmodels.ProfileResearcher,
			Profile: *profile, SharedWeb: shared.NewResearchWebLimiter(false)})
		if decision, _ := budget.CheckCall("WebFetch", json.RawMessage(`{"url":"https://example.com"}`)); decision.Allow {
			t.Errorf("expected explicit max_web_calls 0 to refuse WebFetch, got %+v", decision)
		}
	})
	t.Run("lower override survives deep raise", func(t *testing.T) {
		lowered := replaceProfileLine(validResearcherProfileYAML, "max_web_calls", "max_web_calls: 2")
		service := newTestProfileService(writeOverrideFilesForTest(t, map[string]string{"researcher.yaml": lowered}))
		profile, err := service.GetProfile(sharedmodels.ProfileResearcher)
		if err != nil {
			t.Fatalf("expected lowered researcher profile to load, got %v", err)
		}
		limits := shared.EffectiveTaskLimits(shared.TaskResearchWithoutOfficialLink, *profile, true)
		if limits.MaxWebCalls != 2 {
			t.Errorf("expected the user's max_web_calls 2 to survive deep research, got %+v", limits)
		}
		embeddedService := newTestProfileService(storage.NewMemoryFileStore())
		embedded, err := embeddedService.GetProfile(sharedmodels.ProfileResearcher)
		if err != nil {
			t.Fatalf("expected embedded researcher profile, got %v", err)
		}
		deepLimits := shared.EffectiveTaskLimits(shared.TaskResearchWithoutOfficialLink, *embedded, true)
		if deepLimits.MaxWebCalls != 8 {
			t.Errorf("expected embedded researcher deep limit 8, got %+v", deepLimits)
		}
	})
}

// m3 regression: every one of the 13 request builders calls ApplyTaskPolicy, so its tools, max_turns and budget
// come from the one S10 policy instead of a fixed literal.
func TestEveryRequestBuilderCallsApplyTaskPolicy(t *testing.T) {
	builders := map[string][]string{
		"../../../../internal/services/research/research_facet_service.go":  {"buildFacetRequest"},
		"../../../../internal/services/research/gap_service.go":             {"buildGapRunRequest"},
		"../../../../internal/services/design/design_service.go":            {"buildAgentRequest"},
		"../../../../internal/services/build/build_service.go":              {"builderRequest"},
		"../../../../internal/services/build/framework_export_service.go":   {"portRequest"},
		"../../../../internal/services/intake/intake_service.go":            {"buildInterviewerRequest"},
		"../../../../internal/services/verify/fix_loop_service.go":          {"fixBuilderRequest"},
		"../../../../internal/services/verify/eval_set_generator.go":        {"buildGoldenCaseRunRequest"},
		"../../../../internal/services/monitor/update_service.go":           {"runArchitect"},
		"../../../../internal/services/monitor/claim_recheck_service.go":    {"buildClaimRecheckRequest"},
		"../../../../internal/services/adopt/script_inference.go":           {"buildScriptRunRequest"},
		"../../../../internal/services/shared/use_policy_service.go":        {"buildClassifierRequest"},
		"../../../../internal/adapters/judgeadapters/core_judge_adapter.go": {"buildRunRequest"},
	}
	fileSet := token.NewFileSet()
	checked := 0
	for fileName, functionNames := range builders {
		parsedFile, err := parser.ParseFile(fileSet, fileName, nil, 0)
		if err != nil {
			t.Fatalf("could not parse %s: %v", fileName, err)
		}
		for _, functionName := range functionNames {
			found := false
			for _, declaration := range parsedFile.Decls {
				function, isFunc := declaration.(*ast.FuncDecl)
				if !isFunc || function.Name.Name != functionName {
					continue
				}
				found = true
				checked++
				if !functionCallsApplyTaskPolicy(function) {
					t.Errorf("%s:%s does not call ApplyTaskPolicy", fileName, functionName)
				}
			}
			if !found {
				t.Errorf("%s: function %s not found", fileName, functionName)
			}
		}
	}
	if checked != 13 {
		t.Errorf("expected 13 request builders, checked %d", checked)
	}
}

// functionCallsApplyTaskPolicy reports whether the function body calls shared.ApplyTaskPolicy.
func functionCallsApplyTaskPolicy(function *ast.FuncDecl) bool {
	called := false
	ast.Inspect(function.Body, func(node ast.Node) bool {
		call, isCall := node.(*ast.CallExpr)
		if !isCall {
			return true
		}
		switch function := call.Fun.(type) {
		case *ast.SelectorExpr:
			if function.Sel.Name == "ApplyTaskPolicy" {
				called = true
				return false
			}
		case *ast.Ident:
			if function.Name == "ApplyTaskPolicy" {
				called = true
				return false
			}
		}
		return true
	})
	return called
}
