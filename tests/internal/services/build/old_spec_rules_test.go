package build_test

import (
	"fmt"
	"strings"
	"testing"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/intakemodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/storage"
	"harness_cli/internal/testutil"
)

// 012 slice 8 review F01 (D59): the refusals new in slice 8 are errors only for a spec with a target. For an older spec
// without one they are warnings, and the build still builds it, as it did before.

// oldSpecWithTarget makes the spec a new one: it names its framework.
func oldSpecWithTarget(spec *designmodels.WorkflowSpec, framework string) *designmodels.WorkflowSpec {
	spec.Target = &sharedmodels.ProductTarget{Framework: framework}
	return spec
}

// oldSpecWarnings returns the paths of the problems that are warnings and of those that are errors.
func oldSpecWarnings(problems []designmodels.SpecValidationProblem) (warningPaths []string, errorPaths []string) {
	for _, problem := range problems {
		if problem.Warning {
			warningPaths = append(warningPaths, problem.Path)
			continue
		}
		errorPaths = append(errorPaths, problem.Path)
	}
	return warningPaths, errorPaths
}

// oldSpecExpectOne checks that CheckSpec gives exactly one problem at the path, as a warning or as an error.
func oldSpecExpectOne(t *testing.T, problems []designmodels.SpecValidationProblem, path string, isWarning bool) {
	t.Helper()

	warningPaths, errorPaths := oldSpecWarnings(problems)
	wantWarnings, wantErrors := []string{}, []string{path}
	if isWarning {
		wantWarnings, wantErrors = []string{path}, []string{}
	}
	if fmt.Sprint(warningPaths) != fmt.Sprint(wantWarnings) || fmt.Sprint(errorPaths) != fmt.Sprint(wantErrors) {
		t.Errorf("expected warnings %v and errors %v, got %+v", wantWarnings, wantErrors, problems)
	}
}

func TestFreeTextOnFailOfAStepThatIsNotACheckIsAWarningForAnOldSpecAndAnErrorForANewOne(t *testing.T) {
	targets := oneCheckAllTargets(t)
	for _, framework := range oneCheckAllFrameworks {
		if framework == intakemodels.FrameworkAgentSDK {
			continue // it has its own spec shape; see the Agent SDK test below
		}
		for _, isOld := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/old=%v", framework, isOld), func(t *testing.T) {
				spec := newXPostingCompileSpec()
				if !isOld {
					oldSpecWithTarget(spec, framework)
				}
				spec.Nodes[1].OnFail = "tell the owner" // the llm node

				problems := targets[framework].CheckSpec(spec, testutil.NewXPostingIntent())

				oldSpecExpectOne(t, problems, "nodes[1].on_fail", isOld)
				compileError := oneCheckCompiles(targets[framework], spec)
				if isOld && compileError != nil {
					t.Errorf("an older spec must still build, got %v", compileError)
				}
				if !isOld && compileError == nil {
					t.Error("a new spec with free text in on_fail must be refused by the build")
				}
			})
		}
	}
}

func TestFreeTextOnFailOfACheckStaysAnErrorForEveryOldSpecThatWasRefusedBefore(t *testing.T) {
	targets := oneCheckAllTargets(t)
	for _, framework := range oneCheckAllFrameworks {
		if framework == intakemodels.FrameworkAgentSDK || framework == intakemodels.FrameworkN8n {
			continue // n8n never refused it before slice 8, so for n8n it is a warning; see the next test
		}
		t.Run(framework, func(t *testing.T) {
			spec := newXPostingCompileSpec()
			spec.Nodes[2].OnFail = "tell the owner" // the check node

			problems := targets[framework].CheckSpec(spec, testutil.NewXPostingIntent())

			oldSpecExpectOne(t, problems, "nodes[2].on_fail", false)
			if oneCheckCompiles(targets[framework], spec) == nil {
				t.Error("the build must still refuse free text in the on_fail of a check")
			}
		})
	}
}

func TestN8nNeverRefusedFreeTextOnFailSoItIsAWarningForAnOldSpecOnACheckToo(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkN8n]
	spec := newXPostingCompileSpec()
	spec.Nodes[2].OnFail = "tell the owner"

	problems := target.CheckSpec(spec, testutil.NewXPostingIntent())

	oldSpecExpectOne(t, problems, "nodes[2].on_fail", true)
	if err := oneCheckCompiles(target, spec); err != nil {
		t.Errorf("an older spec must still build, got %v", err)
	}
}

func TestSchemaNamedRecordIsAWarningForAnOldSpecAndAnErrorForANewOne(t *testing.T) {
	targets := oneCheckAllTargets(t)
	for _, framework := range []string{
		intakemodels.FrameworkTypeScript, intakemodels.FrameworkPython, intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph,
	} {
		for _, isOld := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s/old=%v", framework, isOld), func(t *testing.T) {
				spec := newXPostingCompileSpec()
				if !isOld {
					oldSpecWithTarget(spec, framework)
				}
				spec.Schemas["Record"] = designmodels.JSONSchemaSubset{Type: "object"}

				problems := targets[framework].CheckSpec(spec, testutil.NewXPostingIntent())

				oldSpecExpectOne(t, problems, "schemas.Record", isOld)
				compileError := oneCheckCompiles(targets[framework], spec)
				if isOld && compileError != nil {
					t.Errorf("an older spec must still build, got %v", compileError)
				}
				if !isOld && compileError == nil {
					t.Error("a new spec with a schema named Record must be refused by the build")
				}
			})
		}
	}
}

func TestSchemaNamesTheTargetNeverAcceptedStayErrorsForAnOldSpec(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkTypeScript]
	spec := newXPostingCompileSpec()
	spec.Schemas["lower_case"] = designmodels.JSONSchemaSubset{Type: "object"}

	problems := target.CheckSpec(spec, testutil.NewXPostingIntent())

	oldSpecExpectOne(t, problems, "schemas.lower_case", false)
	if oneCheckCompiles(target, spec) == nil {
		t.Error("the build must still refuse a schema name that is no type name")
	}
}

func TestAgentSDKOnFailOfTheTriggerIsAWarningForAnOldSpecAndAnErrorForANewOne(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkAgentSDK]
	for _, isOld := range []bool{true, false} {
		t.Run(fmt.Sprintf("old=%v", isOld), func(t *testing.T) {
			spec := newAgentSDKJobSearchSpec()
			if !isOld {
				oldSpecWithTarget(spec, intakemodels.FrameworkAgentSDK)
			}
			spec.Nodes[0].OnFail = "tell the owner" // the trigger node

			problems := target.CheckSpec(spec, agentSDKJobSearchIntent())

			oldSpecExpectOne(t, problems, "nodes[0].on_fail", isOld)
			_, compileError := target.Compile(spec, agentSDKJobSearchIntent(), storage.NewMemoryFileStore())
			if isOld && compileError != nil {
				t.Errorf("an older spec must still build, got %v", compileError)
			}
			if !isOld && compileError == nil {
				t.Error("a new spec must be refused by the build")
			}
		})
	}
}

func TestAgentSDKOnFailOfTheAgentStaysAnErrorForAnOldSpec(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkAgentSDK]
	spec := newAgentSDKJobSearchSpec()
	spec.Nodes[1].OnFail = "stop"

	problems := target.CheckSpec(spec, agentSDKJobSearchIntent())

	oldSpecExpectOne(t, problems, "nodes[1].on_fail", false)
}

// 012 slice 8 review 2, R01: a node id over the length limit is a warning for an older spec, in the build check and in the
// spec rules, and an error for a new one.
func TestTooLongNodeIDIsAWarningForAnOldSpecAndAnErrorForANewOne(t *testing.T) {
	targets := oneCheckAllTargets(t)
	tooLongID := strings.Repeat("a", definitions.MaxNodeIDLength+1)
	lastNodePath := definitions.NodePath(len(newXPostingCompileSpec().Nodes)-1) + ".id"
	for _, isOld := range []bool{true, false} {
		for _, framework := range []string{
			intakemodels.FrameworkTypeScript, intakemodels.FrameworkPython, intakemodels.FrameworkCrewAI, intakemodels.FrameworkLangGraph,
		} {
			t.Run(fmt.Sprintf("%s/old=%v", framework, isOld), func(t *testing.T) {
				spec := oneCheckSpecWithLastID(tooLongID)
				if !isOld {
					oldSpecWithTarget(spec, framework)
				}

				problems := targets[framework].CheckSpec(spec, testutil.NewXPostingIntent())

				oldSpecExpectOne(t, problems, lastNodePath, isOld)
				compileError := oneCheckCompiles(targets[framework], spec)
				if isOld && compileError != nil {
					t.Errorf("an older spec must still build, got %v", compileError)
				}
				if !isOld && compileError == nil {
					t.Error("a new spec with a too long node id must be refused by the build")
				}
			})
		}
		spec := oneCheckSpecWithLastID(tooLongID)
		if !isOld {
			oldSpecWithTarget(spec, intakemodels.FrameworkTypeScript)
		}
		ruleProblems := oneCheckSpecService().CheckSpec(spec)
		if isOld && len(ruleProblems) != 0 {
			t.Errorf("the spec rules must not refuse a too long id of an older spec, got %+v", ruleProblems)
		}
		if !isOld && len(ruleProblems) != 1 {
			t.Errorf("the spec rules must refuse a too long id of a new spec, got %+v", ruleProblems)
		}
	}
}

func TestNodeIDShapeStaysAnErrorForAnOldSpec(t *testing.T) {
	target := oneCheckAllTargets(t)[intakemodels.FrameworkTypeScript]
	spec := oneCheckSpecWithLastID("Bad-ID")

	problems := target.CheckSpec(spec, testutil.NewXPostingIntent())

	oldSpecExpectOne(t, problems, definitions.NodePath(len(spec.Nodes)-1)+".id", false)
}

// 012 slice 8 review 2, R02: the warning about an on_fail text says that the text is ignored, for every target.
func TestOnFailWarningSaysTheTextIsIgnored(t *testing.T) {
	targets := oneCheckAllTargets(t)
	for _, framework := range []string{intakemodels.FrameworkTypeScript, intakemodels.FrameworkPython, intakemodels.FrameworkN8n} {
		t.Run(framework, func(t *testing.T) {
			spec := newXPostingCompileSpec()
			spec.Nodes[1].OnFail = "tell the owner"

			problems := targets[framework].CheckSpec(spec, testutil.NewXPostingIntent())

			if len(problems) != 1 || !problems[0].Warning || !strings.Contains(problems[0].Message, "ignore") {
				t.Errorf("expected one warning that says the text is ignored, got %+v", problems)
			}
		})
	}
	agentSpec := newAgentSDKJobSearchSpec()
	agentSpec.Nodes[0].OnFail = "tell the owner"
	problems := targets[intakemodels.FrameworkAgentSDK].CheckSpec(agentSpec, agentSDKJobSearchIntent())
	if len(problems) != 1 || !strings.Contains(problems[0].Message, "ignore") {
		t.Errorf("agent-sdk: expected one warning that says the text is ignored, got %+v", problems)
	}
}
