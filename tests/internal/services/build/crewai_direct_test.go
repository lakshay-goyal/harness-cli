package build_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"harness_cli/compile-target/definitions"
	python "harness_cli/compile-target/python"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// crewAIBlockSpec is the news-email design built from blocks, with role fields and a code.custom step.
func crewAIBlockSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: 1, ID: "news-email", Intent: ".forge/intent.yaml",
		Target:  &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer},
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerSchedule, Cron: "0 7 * * *", Timezone: "UTC"},
		Nodes: []designmodels.SpecNode{
			{ID: "start", Kind: designmodels.NodeKindTrigger},
			{ID: "write_summary", Kind: designmodels.NodeKindLLM, Block: "text.write", Role: "Sports editor", Goal: "Write the sports news summary.", Backstory: "You edit sports news.",
				Settings: map[string]any{"prompt": "Summarise the news items."}, In: map[string]string{"items": "start.out.items"}, Out: designmodels.NodeOutput{Schema: "Summary"}},
			{ID: "research", Kind: designmodels.NodeKindAgent, Block: "agent.task", Settings: map[string]any{"prompt": "Find today's news.", "tools": []any{"web_search"}, "step_cap": float64(5)},
				In: map[string]string{"text": "write_summary.out.text"}},
			{ID: "ask", Kind: designmodels.NodeKindHuman, Block: "approval.ask", Settings: map[string]any{"channel": "cli", "message": "Send the news email?"}, In: map[string]string{"text": "research.out.text"}},
			{ID: "shape", Kind: designmodels.NodeKindTransform, Block: "code.custom", Settings: map[string]any{"source": "def body(inputs, context):\n    return {\"ok\": True}\n", "language": "python"}},
			{ID: "send", Kind: designmodels.NodeKindAction, Block: "email.send", Settings: map[string]any{"to": "owner@example.com", "subject": "News", "body": "{{ write_summary.out.text }}"}},
		},
		Edges: [][2]string{{"start", "write_summary"}, {"write_summary", "research"}, {"research", "ask"}, {"ask", "shape"}, {"shape", "send"}},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Summary": {Type: "object", Required: []string{"text"}, Properties: map[string]designmodels.JSONSchemaSubset{"text": {Type: "string"}}},
		},
	}
}

// T2: role, goal and backstory defaults match the Python orchestrator and a step's own fields win.
func TestCrewAIAgentProfileDefaultsAndOverrides(t *testing.T) {
	textWrite := designmodels.SpecNode{ID: "write", Kind: designmodels.NodeKindLLM, Block: "text.write"}
	role, goal, backstory := definitions.CrewAIAgentProfile(textWrite)
	if role != "News editor" || goal != definitions.CrewAIGoalTextWrite || backstory != definitions.CrewAIBackstoryTextWrite {
		t.Errorf("text.write default profile = %q %q %q", role, goal, backstory)
	}
	override := textWrite
	override.Role, override.Goal, override.Backstory = "Sports editor", "Write sports.", "You edit sports."
	role, goal, backstory = definitions.CrewAIAgentProfile(override)
	if role != "Sports editor" || goal != "Write sports." || backstory != "You edit sports." {
		t.Errorf("override profile = %q %q %q", role, goal, backstory)
	}
	spec := &designmodels.WorkflowSpec{Nodes: []designmodels.SpecNode{
		{ID: "trigger", Kind: designmodels.NodeKindTrigger},
		{ID: "write", Kind: designmodels.NodeKindLLM, Block: "text.write", Role: "News editor"},
		{ID: "task", Kind: designmodels.NodeKindAgent, Block: "agent.task"},
	}}
	if roles := definitions.CrewAIAgentRoles(spec); !reflect.DeepEqual(roles, []string{"News editor", "Task agent"}) {
		t.Errorf("expected roles [News editor Task agent], got %v", roles)
	}
}

// T6: the glossary and slice notes document the CrewAI direct build, agents, crews and used tokens.
func TestCrewAIDocsAndGlossaryAreUpdated(t *testing.T) {
	glossary, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "docs", "glossary.md"))
	if err != nil {
		t.Fatalf("could not read docs/glossary.md: %v", err)
	}
	for _, term := range []string{"CrewAI agent step", "CrewAI crew", "CrewAI storage folder", "Used tokens (CrewAI)"} {
		if !strings.Contains(string(glossary), term) {
			t.Errorf("docs/glossary.md must define %q", term)
		}
	}
	if _, err := os.Stat(filepath.Join("..", "..", "..", "..", "docs", "features", "012-harness-quality", "reviews", "slice-20-notes.md")); err != nil {
		t.Errorf("slice-20-notes.md is missing: %v", err)
	}
}

// T1: CrewAI is built directly through the Python family; no TypeScript intermediate, pinned requirements, shared cases.
func TestCrewAIStrategyBuildsDirectlyWithTheBuilderAndNoTypeScriptIntermediate(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: "crewai", Hosting: sharedmodels.HostingThisComputer}
	pythonRunner := &directBuildFakePythonRunner{}
	dependencies := directBuildDependencies(fixture, nil, pythonRunner)
	strategies := build.NewBuildStrategies(dependencies, fixture.settings, testutil.DiscardLogger(), fixture.clock)

	result, err := directBuildRun(fixture, directBuildDependencies(fixture, strategies, pythonRunner))

	if err != nil {
		t.Fatalf("expected the CrewAI build to pass, got %v", err)
	}
	if !reflect.DeepEqual(fixture.compileService.targetNames, []string{"crewai", "crewai"}) {
		t.Errorf("expected two CrewAI compiles, got %v", fixture.compileService.targetNames)
	}
	if fixture.exportService.calls != 0 {
		t.Errorf("expected no legacy export or port run, got %d", fixture.exportService.calls)
	}
	for _, request := range fixture.coreAdapter.requests {
		if string(request.OutputSchemaJSON) != string(assets.PythonBodySchemaJSON) {
			t.Errorf("expected the python_body schema for CrewAI, got %s", request.OutputSchemaJSON)
		}
		if !strings.Contains(request.Prompt, "in Python") || strings.Contains(request.Prompt, "TypeScript") {
			t.Errorf("expected a Python-only builder prompt, got %q", request.Prompt)
		}
	}
	if result.Export.Framework != "crewai" || !result.Export.Exported || result.Export.TestStatus != shared.TestStatusTested || result.Export.TestedFolder != "exports/crewai" {
		t.Errorf("expected a tested CrewAI export, got %+v", result.Export)
	}
	if result.TestStatus != shared.TestStatusTested || result.TestedFolder != "exports/crewai" || !result.GateApproved {
		t.Errorf("expected tested CrewAI result and gate, got %+v", result)
	}
	// Shared cases are copied into the CrewAI export for the same runner Node uses.
	if _, readErr := fixture.memoryStore.ReadFile("exports/crewai/tests/fixtures/guard/mutants/duplicate_post.json"); readErr != nil {
		t.Errorf("expected the shared case copied into exports/crewai, got %v", readErr)
	}
	// The builder runs after every real sample run with the CrewAI product environment.
	requests := pythonRunner.requests
	if len(requests) == 0 || !strings.Contains(strings.Join(requests[0].Environment, "\n"), "CREWAI_STORAGE_DIR=") {
		t.Errorf("expected CREWAI_STORAGE_DIR in the product run environment, got %v", requests)
	}
}

// T1/T4/T6: the CrewAI compile writes pinned requirements, named agent fields, blocks and Python code.custom.
func TestCrewAICompileWritesPinnedRequirementsNamedAgentsAndPythonBlocks(t *testing.T) {
	outputStore := storage.NewMemoryFileStore()
	target, err := python.NewTarget("crewai", assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the CrewAI target: %v", err)
	}
	intent := testutil.NewJobSearchIntent()
	if problems := target.CheckSpec(crewAIBlockSpec(), intent); len(problems) > 0 {
		t.Fatalf("expected CheckSpec to accept the CrewAI demo blocks, got %+v", problems)
	}

	result, err := target.Compile(crewAIBlockSpec(), intent, outputStore)

	if err != nil {
		t.Fatalf("expected the CrewAI demo to compile, got %v", err)
	}
	requirements := typeScriptTargetReadFile(t, outputStore, "requirements.txt")
	for _, line := range []string{"crewai==1.15.52", "mcp==1.30.0"} {
		if !strings.Contains(requirements, line) {
			t.Errorf("requirements.txt = %q, want %q", requirements, line)
		}
	}
	gitignore := typeScriptTargetReadFile(t, outputStore, ".gitignore")
	if !strings.Contains(gitignore, ".crewai/") {
		t.Errorf(".gitignore = %q, want .crewai/", gitignore)
	}
	if exists, _ := outputStore.FileExists("src/main.ts"); exists {
		t.Error("the CrewAI export must have no TypeScript intermediate")
	}
	orchestrator := typeScriptTargetReadFile(t, outputStore, "orchestrator.py")
	for _, wanted := range []string{"allow_delegation", "News editor", "_STORAGE_FOLDER", "CrewWorkflowLlm"} {
		if !strings.Contains(orchestrator, wanted) {
			t.Errorf("orchestrator must contain %q", wanted)
		}
	}
	workflowText := typeScriptTargetReadFile(t, outputStore, python.WorkflowFile)
	var workflow struct {
		Framework string           `json:"framework"`
		Nodes     []map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal([]byte(workflowText), &workflow); err != nil {
		t.Fatalf("forge_workflow.json is not JSON: %v", err)
	}
	if workflow.Framework != "crewai" {
		t.Errorf("framework = %q, want crewai", workflow.Framework)
	}
	byID := map[string]map[string]any{}
	for _, node := range workflow.Nodes {
		byID[node["id"].(string)] = node
	}
	if byID["write_summary"]["role"] != "Sports editor" || byID["write_summary"]["goal"] != "Write the sports news summary." || byID["write_summary"]["backstory"] != "You edit sports news." {
		t.Errorf("named agent fields missing: %v", byID["write_summary"])
	}
	if byID["research"]["block"] != "agent.task" || byID["ask"]["block"] != "approval.ask" {
		t.Errorf("agent.task and approval.ask blocks must compile for CrewAI: %v %v", byID["research"], byID["ask"])
	}
	shapeBody := typeScriptTargetReadFile(t, outputStore, "nodes/shape_body.py")
	if !strings.Contains(shapeBody, `return {"ok": True}`) {
		t.Errorf("code.custom must write Python into the body, got %q", shapeBody)
	}
	for _, file := range result.Files {
		if strings.HasPrefix(file, "src/") {
			t.Errorf("the CrewAI export must have no src/ file, got %q", file)
		}
	}
}

// T4/T6: code.custom refuses TypeScript in CrewAI, and agent.task/approval.ask are supported there.
func TestCrewAICodeCustomRefusesTypeScriptAndSupportsBlocks(t *testing.T) {
	target, err := python.NewTarget("crewai", assets.PythonProjectFiles, assets.PythonNodeBodyStubTemplate, typeScriptTargetFixedHash)
	if err != nil {
		t.Fatalf("could not build the CrewAI target: %v", err)
	}
	spec := crewAIBlockSpec()
	for index := range spec.Nodes {
		if spec.Nodes[index].ID == "shape" {
			spec.Nodes[index].Settings["language"] = "typescript"
		}
	}
	problems := target.CheckSpec(spec, testutil.NewJobSearchIntent())
	if len(problems) == 0 || !strings.Contains(problems[0].Message, "python") {
		t.Errorf("expected code.custom language refused for CrewAI, got %+v", problems)
	}
	catalogue, err := definitions.DefaultBlockCatalogue()
	if err != nil {
		t.Fatal(err)
	}
	for _, block := range []string{"agent.task", "approval.ask", "text.write", "code.custom"} {
		if !catalogue.FrameworkSupports("crewai", block) {
			t.Errorf("expected %s supported for CrewAI", block)
		}
	}
}

// T1: the compile service check for CrewAI does not add TypeScript target problems.
func TestCheckSpecForFrameworkCrewAIDoesNotCallTypeScriptTarget(t *testing.T) {
	tsTarget := &directBuildCountingTarget{name: "typescript", problems: []designmodels.SpecValidationProblem{{Path: "nodes[0].uses", Message: "typescript says no"}}}
	crewTarget := &directBuildCountingTarget{name: "crewai"}
	fixture := newCompileServiceFixture()
	fixture.targets = []types.CompileTarget{crewTarget, tsTarget}
	checker, isChecker := fixture.build(t).(types.SpecBuildChecker)
	if !isChecker {
		t.Fatal("expected the compile service to be the build check")
	}
	problems, err := checker.CheckSpecForFramework("crewai", newXPostingCompileSpec(), testutil.NewXPostingIntent())
	if err != nil || len(problems) != 0 {
		t.Errorf("expected crewai to pass without TypeScript problems, got %+v and %v", problems, err)
	}
	if crewTarget.calls != 1 || tsTarget.calls != 0 {
		t.Errorf("expected one crewai check and no TypeScript check, got %d and %d", crewTarget.calls, tsTarget.calls)
	}
}

// T1: the CrewAI load check is ready only with framework_available true and the pinned version.
func TestCrewAILoadCheckNeedsFrameworkAvailableTrueAndPinnedVersion(t *testing.T) {
	pinnedVersion := readFrameworkVersions(t).Frameworks["crewai"].Version
	for _, testCase := range []struct {
		name      string
		available string
		version   string
		wantReady bool
	}{
		{name: "available at pinned version", available: "true", version: pinnedVersion, wantReady: true},
		{name: "not installed", available: "false", version: "", wantReady: false},
		{name: "other version", available: "true", version: "1.15.51", wantReady: false},
	} {
		t.Run(testCase.name, func(t *testing.T) {
			runner := &compileFakeProcessRunner{result: types.ProcessResult{Stdout: []byte(
				`{"check":"ok","framework":"crewai","nodes":5,"spec_hash":"` + typeScriptTargetTestHash +
					`","framework_available":` + testCase.available + `,"framework_version":"` + testCase.version + `"}` + "\n")}}
			compileService := compileWithOutputStore(t, runner, storage.NewMemoryFileStore(), nil)
			result, err := compileService.Compile(context.Background(), "crewai", "/project/exports/crewai")
			if err != nil {
				t.Fatalf("expected compile to finish, got %v", err)
			}
			if result.BuiltNotRun == testCase.wantReady {
				t.Errorf("built_not_run = %v, want ready=%v", result.BuiltNotRun, testCase.wantReady)
			}
		})
	}
}
