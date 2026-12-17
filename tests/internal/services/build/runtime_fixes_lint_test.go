package build_test

import (
	"strings"
	"testing"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/services/design"
	"harness_cli/internal/services/lintrules"
	"harness_cli/internal/testutil"
)

// These tests are slice 14a of feature 012 (row T10): the build and the lint know the optional binding "?" and
// the on_fail route on every kind of step. They are red until slice 14a is built.

// runtimeFixesObeyingFrameworks are the four frameworks whose engines obey stop and route on every step (D45, D117).
var runtimeFixesObeyingFrameworks = []string{
	intakemodels.FrameworkTypeScript, intakemodels.FrameworkPython, intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph,
}

// T10 (D45, D117): on a step that is not a check, route(<id>) must name a direct successor in typescript, python, crewai
// and langgraph, because their engines now act on it; a route to a later step is refused with a problem at on_fail.
func TestRouteOnAStepThatIsNotACheckMustNameADirectSuccessor(t *testing.T) {
	targets := oneCheckAllTargets(t)
	for _, framework := range runtimeFixesObeyingFrameworks {
		t.Run(framework, func(t *testing.T) {
			spec := oldSpecWithTarget(newXPostingCompileSpec(), framework)
			spec.Nodes[1].OnFail = "route(publish)" // draft is an llm step; its only successor is guard

			paths := oneCheckPaths(targets[framework].CheckSpec(spec, testutil.NewXPostingIntent()))

			if len(paths) != 1 || paths[0] != definitions.NodePath(1)+".on_fail" {
				t.Errorf("expected one problem at the on_fail of the llm step, got %q", paths)
			}
			if oneCheckCompiles(targets[framework], spec) == nil {
				t.Error("expected Compile to refuse the route to a step that is not a direct successor")
			}
		})
	}
}

// T10 (D45): a route to a direct successor stays accepted on a step that is not a check, in the four frameworks.
func TestRouteToADirectSuccessorOnAStepThatIsNotACheckIsAccepted(t *testing.T) {
	targets := oneCheckAllTargets(t)
	for _, framework := range runtimeFixesObeyingFrameworks {
		t.Run(framework, func(t *testing.T) {
			spec := oldSpecWithTarget(newXPostingCompileSpec(), framework)
			spec.Nodes[1].OnFail = "route(guard)"

			problems := targets[framework].CheckSpec(spec, testutil.NewXPostingIntent())

			if len(problems) != 0 {
				t.Errorf("expected no problem, got %+v", problems)
			}
		})
	}
}

// T10 (D45, D117): n8n does not wire a route yet. A route on a step that is not a check is a warning that names the
// step, not a refusal, and the spec still compiles.
func TestN8nWarnsAboutARouteOnAStepThatIsNotACheck(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkN8n]
	spec := oldSpecWithTarget(newXPostingCompileSpec(), intakemodels.FrameworkN8n)
	spec.Nodes[1].OnFail = "route(guard)"

	problems := target.CheckSpec(spec, testutil.NewXPostingIntent())

	if len(problems) != 1 {
		t.Fatalf("expected one warning, got %+v", problems)
	}
	if !problems[0].Warning || problems[0].Path != "nodes[1].on_fail" || !strings.Contains(problems[0].Message, `"draft"`) {
		t.Errorf("expected a warning at nodes[1].on_fail that names the step draft, got %+v", problems[0])
	}
	if compileError := oneCheckCompiles(target, spec); compileError != nil {
		t.Errorf("a warning must not stop the build, got %v", compileError)
	}
}

// T10 (D45, D117): the Agent SDK engine does not wire a route yet either: a warning that names the agent step.
func TestAgentSDKWarnsAboutARouteOnTheAgentStep(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkAgentSDK]
	spec := oldSpecWithTarget(newAgentSDKJobSearchSpec(), intakemodels.FrameworkAgentSDK)
	spec.Nodes[1].OnFail = "route(daily)"

	problems := target.CheckSpec(spec, agentSDKJobSearchIntent())

	if len(problems) != 1 {
		t.Fatalf("expected one warning, got %+v", problems)
	}
	if !problems[0].Warning || problems[0].Path != "nodes[1].on_fail" || !strings.Contains(problems[0].Message, `"find_jobs"`) {
		t.Errorf("expected a warning at nodes[1].on_fail that names the step find_jobs, got %+v", problems[0])
	}
}

// T10 (D45, D117): a route on the trigger node is not wired in agent-sdk yet either, and gets a warning naming it.
func TestAgentSDKWarnsAboutARouteOnTheTrigger(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkAgentSDK]
	spec := oldSpecWithTarget(newAgentSDKJobSearchSpec(), intakemodels.FrameworkAgentSDK)
	spec.Nodes[0].OnFail = "route(find_jobs)"

	problems := target.CheckSpec(spec, agentSDKJobSearchIntent())

	if len(problems) != 1 {
		t.Fatalf("expected one warning, got %+v", problems)
	}
	if !problems[0].Warning || problems[0].Path != "nodes[0].on_fail" || !strings.Contains(problems[0].Message, `"daily"`) {
		t.Errorf("expected a warning at nodes[0].on_fail that names the step daily, got %+v", problems[0])
	}
	if compileError := oneCheckCompiles(target, spec); compileError != nil {
		t.Errorf("a warning must not stop the build, got %v", compileError)
	}
}

// T10 (D45): the optional marker is in the binding pattern of the compile targets, of design (W21) and of lint (L0-02),
// and the two copies of the pattern stay equal.
func TestBindingPatternsKnowTheOptionalMarker(t *testing.T) {
	acceptedBindings := []string{"next_post.out.link?", "next_post.out.author.name?"}
	refusedBindings := []string{"next_post.out?", "next_post.out.?", "next_post.out.link??", "next_post.out.link ?"}

	for _, binding := range acceptedBindings {
		if !design.BindingPattern.MatchString(binding) {
			t.Errorf("design.BindingPattern must accept %q", binding)
		}
		if !definitions.BindingPattern.MatchString(binding) && !strings.Contains(binding, "author") { // the compile targets take one field
			t.Errorf("definitions.BindingPattern must accept %q", binding)
		}
	}
	for _, binding := range refusedBindings {
		if design.BindingPattern.MatchString(binding) {
			t.Errorf("design.BindingPattern must refuse %q", binding)
		}
		if definitions.BindingPattern.MatchString(binding) {
			t.Errorf("definitions.BindingPattern must refuse %q", binding)
		}
	}
	if lintrules.InputBindingPatternText != design.BindingPattern.String() {
		t.Errorf("the two copies of the binding pattern differ:\nlint:   %s\ndesign: %s", lintrules.InputBindingPatternText, design.BindingPattern.String())
	}
}

// T5, T10: a binding that ends in ? compiles to an optional binding in the node definition of TypeScript and in
// forge_workflow.json of Python; a binding without it is not optional.
func TestOptionalBindingReachesTheNodeDefinitions(t *testing.T) {
	spec := newXPostingCompileSpec()
	spec.Nodes[1].In = map[string]string{"row": "next_post.out", "link": "next_post.out.link?"} // link is not required by PostRow
	typeScriptStore := newTypeScriptTargetRecordingStore()
	pythonStore := newTypeScriptTargetRecordingStore()

	_, typeScriptError := newTypeScriptTargetForTest(t, typeScriptTargetTestTemplates()).Compile(spec, testutil.NewXPostingIntent(), typeScriptStore)
	_, pythonError := newPythonTargetForTest(t, "python").Compile(spec, testutil.NewXPostingIntent(), pythonStore)

	if typeScriptError != nil || pythonError != nil {
		t.Fatalf("expected both targets to compile a binding that ends in ?, got %v and %v", typeScriptError, pythonError)
	}
	typeScriptDefinition := strings.Join(strings.Fields(typeScriptTargetDefinitionOf(t, typeScriptStore, "draft")), "")
	pythonWorkflow := strings.Join(strings.Fields(typeScriptTargetReadFile(t, pythonStore, "forge_workflow.json")), "")
	if !strings.Contains(typeScriptDefinition, `"link":{"node":"next_post","field":"link","optional":true}`) {
		t.Errorf("expected link to be an optional binding in the TypeScript definition, got %s", typeScriptDefinition)
	}
	if strings.Contains(typeScriptDefinition, `"row":{"node":"next_post","optional"`) {
		t.Errorf("row has no ? and must not be optional, got %s", typeScriptDefinition)
	}
	if !strings.Contains(pythonWorkflow, `"link":{"field":"link","node":"next_post","optional":true}`) && !strings.Contains(pythonWorkflow, `"link":{"node":"next_post","field":"link","optional":true}`) {
		t.Errorf("expected link to be an optional binding in forge_workflow.json, got %s", pythonWorkflow)
	}
}

// T10: the shape tests above rely on the design spec check too: a spec whose binding ends in ? passes W21.
func TestDesignSpecCheckAcceptsAnOptionalBinding(t *testing.T) {
	spec := newXPostingCompileSpec()
	spec.Nodes[1].In = map[string]string{"row": "next_post.out", "link": "next_post.out.link?"}

	problems := oneCheckSpecService().CheckSpec(spec)

	for _, problem := range problems {
		if strings.Contains(problem.Path, ".in") && !problem.Warning {
			t.Errorf("a binding that ends in ? must pass the spec check, got %+v", problem)
		}
	}
}
