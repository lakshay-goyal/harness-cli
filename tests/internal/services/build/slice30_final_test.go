package build_test

import (
	"bytes"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/models/verifymodels"
	"harness_cli/internal/services/build"
)

// Final major: the real test-kit message for a missing fixture is a test cause with no builder repair.
func TestSlice30FinalMissingFixtureMessageIsTestCause(t *testing.T) {
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("fixture tests/fixtures/guard/cases/missing.json is missing"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	result, err := fixture.run()
	if err != nil {
		t.Fatalf("expected missing fixture regeneration to pass, got %v", err)
	}
	if result.Failure == nil || result.Failure.Cause != build.CauseTest {
		t.Errorf("failure = %+v, want test cause", result.Failure)
	}
	guardRuns := 0
	for _, nodeID := range fixture.coreAdapter.requestNodeIDs {
		if nodeID == "guard" {
			guardRuns++
		}
	}
	if guardRuns != 1 {
		t.Errorf("expected zero repair builder calls for missing fixture, got %d guard runs", guardRuns)
	}
}

// Final minor: camelCase missing_input fields keep their case and match the bound schema.
func TestSlice30FinalCamelCaseMissingInputMatchesRequiredField(t *testing.T) {
	spec := buildServiceXPostingSpec()
	spec.Schemas["DraftPost"] = designmodels.JSONSchemaSubset{
		Type: "object", Required: []string{"publishedAt"}, Properties: map[string]designmodels.JSONSchemaSubset{
			"publishedAt": {Type: "string"},
		},
	}
	spec.Nodes[2].In = map[string]string{"publishedAt": "draft.out.publishedAt"}
	fixture := newBuildServiceFixture(t, spec)
	fixture.settings.RandomSource = bytes.NewReader(bytes.Repeat(buildServiceTestRandomBytes, 20))
	fixture.l1Runner.resultsByNode["guard"] = []verifymodels.NodeResult{
		slice30GuardFailure("WorkflowError: missing_input: node guard needs field publishedAt of draft, which has none"),
		{ID: "guard", Status: sharedmodels.CheckStatusPass},
	}
	repair := &slice30FakeSpecRepair{}
	prompter := &slice30AskingPrompter{answer: sharedmodels.ConfirmAnswerYes}
	if _, err := slice30RunWithRepair(t, fixture, repair, prompter); err != nil {
		t.Fatalf("expected code repair to pass, got %v", err)
	}
	if repair.calls != 0 {
		t.Errorf("required camelCase field must be a code cause, not spec repair (calls=%d)", repair.calls)
	}
}

// Final minor: Python hiding scan ignores string and triple-quoted literal contents.
func TestSlice30FinalPythonHidingIgnoresTripleQuotedLiterals(t *testing.T) {
	cases := []string{
		"def body(inputs, context):\n    prompt = \"\"\"\n    except: pass\n    catch {}\n    \"\"\"\n    return prompt\n",
		"def body(inputs, context):\n    text = 'except: pass'\n    return text\n",
		"# except: pass\n\ndef body(inputs, context):\n    return 1\n",
	}
	for _, body := range cases {
		if problems := build.FindHidingProblems("python", body, nil); len(problems) != 0 {
			t.Errorf("expected no hiding problem in literal/comment, got %+v for %q", problems, body)
		}
	}
	real := "def body(inputs, context):\n    try:\n        return run()\n    except ValueError:\n        pass\n"
	if problems := build.FindHidingProblems("python", real, nil); len(problems) == 0 {
		t.Error("expected a real except: pass to still be found")
	}
}
