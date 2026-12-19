package agent_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"harness_cli/internal/models/designmodels"
	"harness_cli/internal/services/agent"
	"harness_cli/internal/services/shared"
	"harness_cli/internal/testutil"
	"harness_cli/internal/types"
)

// designVariantFakeService records the variant count run_design asks for.
type designVariantFakeService struct {
	counts    []int
	guidances []string
}

func (service *designVariantFakeService) ProposeVariants(context.Context, int) ([]designmodels.DesignVariant, error) {
	return nil, nil
}

func (service *designVariantFakeService) RunDesign(ctx context.Context, count int, _ types.Prompter) (designmodels.DesignOutcome, error) {
	service.counts = append(service.counts, count)
	service.guidances = append(service.guidances, shared.DesignGuidance(ctx))
	return designmodels.DesignOutcome{DesignRunID: "run-1"}, nil
}

func (service *designVariantFakeService) PickVariant(string) error { return nil }

func (service *designVariantFakeService) DiffVariants(string, string) (designmodels.VariantDiff, error) {
	return designmodels.VariantDiff{}, nil
}

func (service *designVariantFakeService) RepairSpec(context.Context, types.SpecRepairRequest, types.Prompter) (designmodels.SpecRepairOutcome, error) {
	return designmodels.SpecRepairOutcome{}, nil
}

func (service *designVariantFakeService) ConfirmHandEditedSpec(context.Context, types.Prompter) (designmodels.SpecEditOutcome, error) {
	return designmodels.SpecEditOutcome{}, nil
}

// newDesignVariantToolbox builds a toolbox whose run_design records the count it is given.
func newDesignVariantToolbox(t *testing.T) (*agent.Toolbox, *designVariantFakeService) {
	t.Helper()

	designService := &designVariantFakeService{}
	toolbox := agent.NewToolbox(types.ToolboxDependencies{
		DesignService:          designService,
		FrameworkChangeService: &testutil.FakeFrameworkChangeService{},
		Logger:                 testutil.DiscardLogger(),
	}, types.ToolboxSettings{ProjectDirectory: t.TempDir()})
	return toolbox, designService
}

// T1: run_design defaults to one variant, accepts 1 to 3, and falls back to one for out-of-range values.
func TestRunDesignToolDefaultsToOneVariantAndAcceptsOneToThree(t *testing.T) {
	testCases := []struct {
		name       string
		arguments  string
		wantCounts []int
	}{
		{name: "no arguments", arguments: "{}", wantCounts: []int{1}},
		{name: "blank arguments", arguments: "", wantCounts: []int{1}},
		{name: "one", arguments: `{"variants":1}`, wantCounts: []int{1}},
		{name: "two", arguments: `{"variants":2}`, wantCounts: []int{2}},
		{name: "three", arguments: `{"variants":3}`, wantCounts: []int{3}},
		{name: "zero falls back to one", arguments: `{"variants":0}`, wantCounts: []int{1}},
		{name: "four falls back to one", arguments: `{"variants":4}`, wantCounts: []int{1}},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			toolbox, designService := newDesignVariantToolbox(t)

			result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "run_design", Arguments: testCase.arguments}, &testutil.FakeQuestionPrompter{})

			if result.IsError {
				t.Fatalf("run_design failed: %s", result.Text)
			}
			if len(designService.counts) != 1 || designService.counts[0] != testCase.wantCounts[0] {
				t.Errorf("expected counts %v, got %v", testCase.wantCounts, designService.counts)
			}
		})
	}
}

// T1: the run_design tool schema tells the model 1 to 3 with default 1.
func TestRunDesignToolSchemaSaysOneIsTheDefault(t *testing.T) {
	toolbox, _ := newDesignVariantToolbox(t)

	var parameters struct {
		Properties struct {
			Variants struct {
				Minimum     int    `json:"minimum"`
				Maximum     int    `json:"maximum"`
				Description string `json:"description"`
			} `json:"variants"`
		} `json:"properties"`
	}
	found := false
	for _, definition := range toolbox.Definitions() {
		if definition.Function.Name != "run_design" {
			continue
		}
		found = true
		if err := json.Unmarshal(definition.Function.Parameters, &parameters); err != nil {
			t.Fatalf("run_design schema is not JSON: %v", err)
		}
	}
	if !found {
		t.Fatal("expected run_design among the tool definitions")
	}
	variants := parameters.Properties.Variants
	if variants.Minimum != 1 || variants.Maximum != 3 || !strings.Contains(variants.Description, "default 1") {
		t.Errorf("unexpected run_design variants schema %+v", variants)
	}
}

// After a failed design the agent passes guidance; the design run receives it, and a guidance too long is refused.
func TestRunDesignToolPassesGuidanceToTheDesignRun(t *testing.T) {
	toolbox, designService := newDesignVariantToolbox(t)

	result := toolbox.Run(context.Background(), types.ToolCall{ID: "call", Name: "run_design",
		Arguments: `{"guidance":"no AI step; write the file with file.write"}`}, &testutil.FakeQuestionPrompter{})
	tooLong := toolbox.Run(context.Background(), types.ToolCall{ID: "call-2", Name: "run_design",
		Arguments: `{"guidance":"` + strings.Repeat("x", 1001) + `"}`}, &testutil.FakeQuestionPrompter{})

	if result.IsError || len(designService.guidances) != 1 || designService.guidances[0] != "no AI step; write the file with file.write" {
		t.Errorf("result = %+v, guidances = %q; want the guidance given to the design run", result, designService.guidances)
	}
	if !tooLong.IsError || !strings.Contains(tooLong.Text, "guidance") || len(designService.guidances) != 1 {
		t.Errorf("result = %+v, want a guidance over 1000 characters refused before any design run", tooLong)
	}
}
