package build_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/builderrors"
	"harness_cli/internal/assets"
	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/models/sharedmodels"
	"harness_cli/internal/services/build"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// pythonUnknownFixture is a build of the x-posting design for one framework.
func pythonUnknownFixture(t *testing.T, framework string) *buildServiceFixture {
	t.Helper()
	fixture := newBuildServiceFixture(t, buildServiceXPostingSpec())
	fixture.intentService.intent.Target = &sharedmodels.ProductTarget{Framework: framework, Hosting: sharedmodels.HostingThisComputer}
	return fixture
}

// SP-4, PQ-9: a Python builder may say "unknown" like the TypeScript one. Forge asks once more, then stops with the
// builder's reason and writes no file.
func TestPythonBuildStopsWithTheReasonAfterTwoUnknownAnswers(t *testing.T) {
	fixture := pythonUnknownFixture(t, "python")
	fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{
		buildServiceAnswer(`{"unknown":"no brand voice is given"}`, 0.1),
		buildServiceAnswer(`{"unknown":"the brand voice is still missing"}`, 0.1),
	}

	_, err := directBuildRun(fixture, directBuildDependencies(fixture, nil, &directBuildFakePythonRunner{}))

	var unknownError *builderrors.ErrBuilderUnknown
	if !errors.As(err, &unknownError) || !strings.Contains(err.Error(), "the brand voice is still missing") {
		t.Fatalf("expected ErrBuilderUnknown with the reason, got %v", err)
	}
	if len(fixture.coreAdapter.requests) != 2 {
		t.Errorf("expected one new try, got %d builder calls", len(fixture.coreAdapter.requests))
	}
	if exists, _ := fixture.memoryStore.FileExists("exports/python/nodes/draft_body.py"); exists {
		t.Error("expected no body written for an unknown answer")
	}
}

// SP-4, PQ-9: after one unknown answer the next prompt quotes the reason, and a good answer is built.
func TestPythonBuilderGetsOneNewTryAfterAnUnknownAnswer(t *testing.T) {
	fixture := pythonUnknownFixture(t, "langgraph")
	fixture.coreAdapter.answersByNode["draft"] = []buildServiceCoreAnswer{buildServiceAnswer(`{"unknown":"no brand voice is given"}`, 0.1)}

	_, err := directBuildRun(fixture, directBuildDependencies(fixture, nil, &directBuildFakePythonRunner{}))

	if err != nil {
		t.Fatalf("expected the second answer to be built, got %v", err)
	}
	problemText, present := buildPromptBlock(fixture.coreAdapter.requests[1].Prompt, "answer_problem")
	if !present || !strings.Contains(problemText, "unknown: no brand voice is given") {
		t.Errorf("expected the reason in the second prompt, got %q", problemText)
	}
}

// SP-4: the parser accepts a short reason alone and refuses a blank or too long one.
func TestParsePythonBodyOutputChecksTheUnknownReason(t *testing.T) {
	draft := designmodels.SpecNode{ID: "draft", Kind: designmodels.NodeKindLLM}
	testCases := []struct {
		name        string
		reason      string
		wantProblem string
	}{
		{name: "a reason", reason: "no brand voice is given"},
		{name: "a blank reason", reason: "  ", wantProblem: "unknown needs a reason"},
		{name: "a long reason", reason: strings.Repeat("r", 301), wantProblem: "unknown reason is longer than 300 bytes"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			output, problem := build.ParsePythonBodyOutput(json.RawMessage(`{"unknown":"`+testCase.reason+`"}`), draft)

			if testCase.wantProblem == "" && (problem != nil || output.Unknown != testCase.reason) {
				t.Errorf("expected the reason accepted, got %+v and %v", output, problem)
			}
			if testCase.wantProblem != "" && (problem == nil || !strings.Contains(problem.Error(), testCase.wantProblem)) {
				t.Errorf("expected a problem with %q, got %v", testCase.wantProblem, problem)
			}
		})
	}
}

// SP-4: every builder prompt that offers "unknown" is sent with a schema that has the field, names the object of that
// schema in its return line, and holds each document once.
func TestBuilderPromptsOfferOnlyWhatTheirSchemaAllows(t *testing.T) {
	testCases := []struct {
		framework  string
		returnLine string
		schema     []byte
	}{
		{framework: "typescript", returnLine: "RETURN: JSON with the node_body object", schema: assets.NodeBodySchemaJSON},
		{framework: "agent-sdk", returnLine: "RETURN: JSON with the node_body object", schema: assets.NodeBodySchemaJSON},
		{framework: "python", returnLine: "RETURN: JSON with the python_body object", schema: assets.PythonBodySchemaJSON},
		{framework: "crewai", returnLine: "RETURN: JSON with the python_body object", schema: assets.PythonBodySchemaJSON},
		{framework: "langgraph", returnLine: "RETURN: JSON with the python_body object", schema: assets.PythonBodySchemaJSON},
		{framework: "n8n", returnLine: "RETURN: JSON with the node_body object", schema: assets.NodeBodySchemaJSON},
	}
	for _, testCase := range testCases {
		t.Run(testCase.framework, func(t *testing.T) {
			spec := buildPromptTestSpec()
			prompt := slice30PromptFor(t, testCase.framework, spec.Nodes[0], spec)

			var schema struct {
				Properties map[string]json.RawMessage `json:"properties"`
			}
			if err := json.Unmarshal(testCase.schema, &schema); err != nil {
				t.Fatalf("the schema is not JSON: %v", err)
			}
			if _, hasUnknown := schema.Properties["unknown"]; strings.Contains(prompt, `"unknown"`) && !hasUnknown {
				t.Error("the prompt offers unknown, but its schema forbids it")
			}
			if !strings.Contains(prompt, testCase.returnLine) {
				t.Errorf("expected %q in the task card, got:\n%s", testCase.returnLine, prompt)
			}
			if strings.Count(prompt, strings.TrimSpace(assets.PythonNodeContextAPI)) > 1 {
				t.Error("expected the Python context document once")
			}
		})
	}
}

// defaultRolePromptService gives the builder the role file Forge ships, as a real project does.
type defaultRolePromptService struct {
	*buildServiceFakeProfileService
	rolePrompt string
}

// GetSystemPrompt returns the shipped role file.
func (service *defaultRolePromptService) GetSystemPrompt(sharedmodels.AgentProfile) (string, error) {
	return service.rolePrompt, nil
}

// shippedBuilderRole reads the builder role file Forge ships.
func shippedBuilderRole(t *testing.T) string {
	t.Helper()
	content, err := assets.ProfileFiles.ReadFile("profiles/builder.md")
	if err != nil {
		t.Fatalf("could not read the builder role: %v", err)
	}
	return string(content)
}

// SP-5: nothing in a Python builder request names a TypeScript file, and the request itself says where Forge writes
// the answer, because a project can have its own copy of the role file.
func TestPythonBuilderRequestsNameNoTypeScriptFile(t *testing.T) {
	for _, framework := range []string{"python", "crewai", "langgraph"} {
		t.Run(framework, func(t *testing.T) {
			fixture := pythonUnknownFixture(t, framework)
			dependencies := directBuildDependencies(fixture, nil, &directBuildFakePythonRunner{})
			dependencies.ProfileService = &defaultRolePromptService{buildServiceFakeProfileService: fixture.profileService, rolePrompt: shippedBuilderRole(t)}

			if _, err := directBuildRun(fixture, dependencies); err != nil {
				t.Fatalf("expected the build to pass, got %v", err)
			}

			if len(fixture.coreAdapter.requests) == 0 {
				t.Fatal("expected builder requests")
			}
			for _, request := range fixture.coreAdapter.requests {
				if strings.Contains(request.SystemPrompt+request.Prompt+string(request.OutputSchemaJSON), "body.ts") {
					t.Errorf("a %s request names body.ts:\n%s\n%s", framework, request.SystemPrompt, request.Prompt)
				}
				if !strings.Contains(request.Prompt, "Do not write any file") {
					t.Errorf("expected the file rule in the call's own prompt, got:\n%s", request.Prompt)
				}
			}
			if !strings.Contains(fixture.coreAdapter.requests[0].Prompt, "exports/"+framework+"/nodes/draft_body.py") {
				t.Errorf("expected the real path of the step in the prompt")
			}
		})
	}
}

// SP-5: the n8n builder prompt and the shipped role name no TypeScript file.
func TestN8nBuilderPromptNamesNoTypeScriptFile(t *testing.T) {
	spec := buildPromptTestSpec()
	intent := testutil.NewXPostingIntent()
	intent.Target = &sharedmodels.ProductTarget{Framework: "n8n"}

	prompt := shippedBuilderRole(t) + build.BuildNodePrompt(types.NodePromptInput{Node: spec.Nodes[0], Spec: spec, Intent: intent})

	if strings.Contains(prompt, "body.ts") || !strings.Contains(prompt, "Do not write any file") {
		t.Errorf("expected the file rule and no body.ts, got:\n%s", prompt)
	}
}
