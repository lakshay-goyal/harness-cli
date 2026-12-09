package services

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/models"
)

// reverifyPlannerLayerNames are the five verify layers, in plan order.
func reverifyPlannerLayerNames() []string {
	return []string{"L0", "L1", "L2", "L3", "L4"}
}

// reverifyPlannerFixtureNodeIDs is every node id of x_posting_valid.yaml in file order.
func reverifyPlannerFixtureNodeIDs() []string {
	return []string{"next_post", "draft", "guard", "approve", "publish", "record"}
}

// reverifyPlannerBaseChecks are the extra checks every non-empty plan has (D04).
func reverifyPlannerBaseChecks() []string {
	return []string{models.ExtraCheckRegressionTests, models.ExtraCheckShadowRun, models.ExtraCheckCanary}
}

// reverifyPlannerRun diffs two specs, runs Impact on the new one and plans the re-verify.
func reverifyPlannerRun(oldSpec *models.WorkflowSpec, newSpec *models.WorkflowSpec) models.ReverifyPlan {
	service := NewSpecDiffService()
	diff := service.Diff(oldSpec, newSpec)
	return service.PlanReverify(diff, service.Impact(diff, newSpec))
}

// reverifyPlannerLayers builds the expected five layers: L0, L3 and L4 with outerScope, L1 and L2 as given.
func reverifyPlannerLayers(outerScope string, layerOne models.LayerPlan, layerTwo models.LayerPlan) []models.LayerPlan {
	return []models.LayerPlan{
		reverifyPlannerLayer("L0", models.LayerPlan{Scope: outerScope}),
		reverifyPlannerLayer("L1", layerOne),
		reverifyPlannerLayer("L2", layerTwo),
		reverifyPlannerLayer("L3", models.LayerPlan{Scope: outerScope}),
		reverifyPlannerLayer("L4", models.LayerPlan{Scope: outerScope}),
	}
}

// reverifyPlannerLayer names a layer and turns its nil lists into empty ones.
func reverifyPlannerLayer(layerName string, layer models.LayerPlan) models.LayerPlan {
	layer.Layer = layerName
	if layer.NodeIDs == nil {
		layer.NodeIDs = []string{}
	}
	if layer.Edges == nil {
		layer.Edges = [][2]string{}
	}
	return layer
}

// reverifyPlannerAssertLayers compares the five layers of a plan.
func reverifyPlannerAssertLayers(t *testing.T, plan models.ReverifyPlan, want []models.LayerPlan) {
	t.Helper()

	if !reflect.DeepEqual(plan.Layers, want) {
		t.Errorf("unexpected layers\n got: %+v\nwant: %+v", plan.Layers, want)
	}
}

// reverifyPlannerAssertStrings compares two string lists; an expected nil means an empty, non-nil list.
func reverifyPlannerAssertStrings(t *testing.T, label string, got []string, want []string) {
	t.Helper()

	impactAnalysisAssertList(t, label, got, want)
}

// reverifyPlannerFindingKeys returns "class node path" for every finding, in order.
func reverifyPlannerFindingKeys(plan models.ReverifyPlan) []string {
	keys := []string{}
	for _, finding := range plan.Findings {
		keys = append(keys, finding.Class+" "+finding.NodeID+" "+finding.Path)
	}
	return keys
}

// T15
func TestPlanForThePRDChangeIsMajorAndFull(t *testing.T) {
	oldSpec := loadTestdataSpec(t, specDiffValidFixture)
	newSpec := loadTestdataSpec(t, specDiffLinkedInFixture)

	plan := reverifyPlannerRun(oldSpec, newSpec)

	if plan.SchemaVersion != models.CurrentSpecDiffSchemaVersion || plan.NoChanges {
		t.Errorf("expected schema version 1 and changes, got %d and no_changes %v", plan.SchemaVersion, plan.NoChanges)
	}
	reverifyPlannerAssertStrings(t, "findings", reverifyPlannerFindingKeys(plan), []string{
		"new_external_effect publish_linkedin added",
		"prompt_change draft prompt",
		"logic_change  edge",
		"logic_change  edge",
	})
	if len(plan.Findings) == 4 {
		reverifyPlannerAssertStrings(t, "details", []string{plan.Findings[1].Detail, plan.Findings[2].Detail, plan.Findings[3].Detail}, []string{
			"prompts/draft.md@3 → prompts/draft.md@4", "approve → publish_linkedin", "publish_linkedin → record",
		})
	}
	reverifyPlannerAssertStrings(t, "classes", plan.Classes, []string{models.ChangeClassExternalEffect, models.ChangeClassPrompt, models.ChangeClassLogic})
	if plan.Bump != models.VersionBumpMajor || plan.Reaccept != models.ReacceptAlways {
		t.Errorf("expected major and always, got %q and %q", plan.Bump, plan.Reaccept)
	}
	allNodes := []string{"next_post", "draft", "guard", "approve", "publish", "publish_linkedin", "record"}
	allEdges := [][2]string{
		{"next_post", "draft"}, {"draft", "guard"}, {"guard", "approve"}, {"approve", "publish"},
		{"approve", "publish_linkedin"}, {"publish", "record"}, {"publish_linkedin", "record"},
	}
	reverifyPlannerAssertLayers(t, plan, reverifyPlannerLayers(models.LayerScopeFull,
		models.LayerPlan{Scope: models.LayerScopeFull, NodeIDs: allNodes},
		models.LayerPlan{Scope: models.LayerScopeFull, Edges: allEdges}))
	reverifyPlannerAssertStrings(t, "extra checks", plan.ExtraChecks, append(reverifyPlannerBaseChecks(), models.ExtraCheckCompareWithPrevious))
	reverifyPlannerAssertStrings(t, "claims to recheck", plan.ClaimsToRecheck, nil)
}

// T16
func TestPlanClassifiesEachKindOfChange(t *testing.T) {
	testCases := []struct {
		name             string
		prepareBoth      func(spec *models.WorkflowSpec)
		changeNew        func(spec *models.WorkflowSpec)
		expectedClasses  []string
		expectedBump     string
		expectedReaccept string
	}{
		{
			name:            "uses change on an external_write node (E07)",
			changeNew:       func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").Uses = "mcp:x/create_thread" },
			expectedClasses: []string{models.ChangeClassExternalEffect}, expectedBump: models.VersionBumpMajor, expectedReaccept: models.ReacceptAlways,
		},
		{
			name:            "uses change on a read node (E08)",
			changeNew:       func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "next_post").Uses = "mcp:airtable/list_records" },
			expectedClasses: []string{models.ChangeClassConnector}, expectedBump: models.VersionBumpMinor, expectedReaccept: models.ReacceptNever,
		},
		{
			name: "effects read to external_write (E09)",
			changeNew: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "next_post").Effects = models.NodeEffectExternalWrite
			},
			expectedClasses: []string{models.ChangeClassExternalEffect}, expectedBump: models.VersionBumpMajor, expectedReaccept: models.ReacceptAlways,
		},
		{
			name:            "effects external_write to none (E10)",
			changeNew:       func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").Effects = models.NodeEffectNone },
			expectedClasses: []string{models.ChangeClassLogic}, expectedBump: models.VersionBumpMinor, expectedReaccept: models.ReacceptIfOutputsChange,
		},
		{
			name: "human node removed (E11)",
			changeNew: func(spec *models.WorkflowSpec) {
				specDiffRemoveNode(spec, "approve")
				spec.Edges = append(spec.Edges, [2]string{"guard", "publish"})
			},
			expectedClasses: []string{models.ChangeClassAutonomy, models.ChangeClassLogic}, expectedBump: models.VersionBumpMajor, expectedReaccept: models.ReacceptAlways,
		},
		{
			name:            "only trigger.cron (E12)",
			changeNew:       func(spec *models.WorkflowSpec) { spec.Trigger.Cron = "0 9 * * 1-5" },
			expectedClasses: []string{models.ChangeClassConfigTuning}, expectedBump: models.VersionBumpPatch, expectedReaccept: models.ReacceptNever,
		},
		{
			name:            "only retry.max (E13)",
			changeNew:       func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").Retry.Max = 5 },
			expectedClasses: []string{models.ChangeClassConfigTuning}, expectedBump: models.VersionBumpPatch, expectedReaccept: models.ReacceptNever,
		},
		{
			name:            "model change on an action node (E21)",
			prepareBoth:     func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").Model = "tier:fast" },
			changeNew:       func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").Model = "tier:smart" },
			expectedClasses: []string{models.ChangeClassModelSwap}, expectedBump: models.VersionBumpMinor, expectedReaccept: models.ReacceptAlways,
		},
		{
			name:            "prompt change",
			changeNew:       func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Prompt = "prompts/draft.md@4" },
			expectedClasses: []string{models.ChangeClassPrompt}, expectedBump: models.VersionBumpMinor, expectedReaccept: models.ReacceptIfOutputsChange,
		},
		{
			name:            "rate_limit claim change",
			changeNew:       func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").RateLimit = "research://claims/C8" },
			expectedClasses: []string{models.ChangeClassStaleClaim}, expectedBump: models.VersionBumpMinor, expectedReaccept: models.ReacceptIfLimitTightened,
		},
		{
			name:            "verify change (Q05)",
			changeNew:       func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Verify.K = 3 },
			expectedClasses: []string{models.ChangeClassConfigTuning}, expectedBump: models.VersionBumpPatch, expectedReaccept: models.ReacceptNever,
		},
		{
			name:            "covers change (Q05)",
			changeNew:       func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "guard").Covers = []string{"SC2", "SC4"} },
			expectedClasses: []string{models.ChangeClassLogic}, expectedBump: models.VersionBumpMinor, expectedReaccept: models.ReacceptIfOutputsChange,
		},
		{
			name:            "human.channel change",
			changeNew:       func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Human.Channel = "slack" },
			expectedClasses: []string{models.ChangeClassConfigTuning}, expectedBump: models.VersionBumpPatch, expectedReaccept: models.ReacceptNever,
		},
		{
			name:            "human.when change",
			changeNew:       func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Human.When = "always" },
			expectedClasses: []string{models.ChangeClassLogic}, expectedBump: models.VersionBumpMinor, expectedReaccept: models.ReacceptIfOutputsChange,
		},
		{
			name:            "kind changed away from human (EC12)",
			changeNew:       func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Kind = models.NodeKindCheck },
			expectedClasses: []string{models.ChangeClassAutonomy}, expectedBump: models.VersionBumpMajor, expectedReaccept: models.ReacceptAlways,
		},
		{
			name: "human node added (EC13)",
			changeNew: func(spec *models.WorkflowSpec) {
				spec.Nodes = append(spec.Nodes, models.SpecNode{
					ID: "review", Kind: models.NodeKindHuman, In: map[string]string{"draft": "draft.out"},
					Human: &models.HumanGate{When: "always", Channel: "email", Timeout: "1h"},
				})
				spec.Edges = append(spec.Edges, [2]string{"guard", "review"})
			},
			expectedClasses: []string{models.ChangeClassLogic}, expectedBump: models.VersionBumpMinor, expectedReaccept: models.ReacceptIfOutputsChange,
		},
		{
			name: "write node added (EC14)",
			changeNew: func(spec *models.WorkflowSpec) {
				spec.Nodes = append(spec.Nodes, models.SpecNode{
					ID: "archive", Kind: models.NodeKindAction, Uses: "mcp:drive/upload", Effects: models.NodeEffectWrite,
				})
				spec.Edges = append(spec.Edges, [2]string{"record", "archive"})
			},
			expectedClasses: []string{models.ChangeClassLogic}, expectedBump: models.VersionBumpMinor, expectedReaccept: models.ReacceptIfOutputsChange,
		},
		{
			name: "prompt and retry.max together: minor outranks patch (R14)",
			changeNew: func(spec *models.WorkflowSpec) {
				publish := specDiffNode(t, spec, "publish")
				publish.Prompt = "prompts/publish.md@1"
				publish.Retry.Max = 5
			},
			expectedClasses: []string{models.ChangeClassPrompt, models.ChangeClassConfigTuning}, expectedBump: models.VersionBumpMinor, expectedReaccept: models.ReacceptIfOutputsChange,
		},
		{
			name: "rate_limit claim and rules together: if_limit_tightened outranks if_outputs_change (R14)",
			changeNew: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "publish").RateLimit = "research://claims/C8"
				specDiffNode(t, spec, "draft").Rules = []string{"no_links"}
			},
			expectedClasses: []string{models.ChangeClassStaleClaim, models.ChangeClassLogic}, expectedBump: models.VersionBumpMinor, expectedReaccept: models.ReacceptIfLimitTightened,
		},
		{
			name:            "only trigger.type",
			changeNew:       func(spec *models.WorkflowSpec) { spec.Trigger.Type = models.SpecTriggerWebhook },
			expectedClasses: []string{models.ChangeClassLogic}, expectedBump: models.VersionBumpMinor, expectedReaccept: models.ReacceptIfOutputsChange,
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			oldSpec, newSpec := specDiffPair(t, testCase.prepareBoth, testCase.changeNew)

			plan := reverifyPlannerRun(oldSpec, newSpec)

			reverifyPlannerAssertStrings(t, "classes", plan.Classes, testCase.expectedClasses)
			if plan.Bump != testCase.expectedBump {
				t.Errorf("expected bump %q, got %q", testCase.expectedBump, plan.Bump)
			}
			if plan.Reaccept != testCase.expectedReaccept {
				t.Errorf("expected re-accept %q, got %q", testCase.expectedReaccept, plan.Reaccept)
			}
		})
	}
}

// T17
func TestPlanScopesLayersAndAddsExtraChecks(t *testing.T) {
	publishEdges := [][2]string{{"approve", "publish"}, {"publish", "record"}}
	testCases := []struct {
		name           string
		prepareBoth    func(spec *models.WorkflowSpec)
		changeNew      func(spec *models.WorkflowSpec)
		expectedLayers []models.LayerPlan
		expectedChecks []string
	}{
		{
			name:      "only trigger.cron skips L1 and L2 (E12)",
			changeNew: func(spec *models.WorkflowSpec) { spec.Trigger.Cron = "0 9 * * 1-5" },
			expectedLayers: reverifyPlannerLayers(models.LayerScopeFull,
				models.LayerPlan{Scope: models.LayerScopeSkip}, models.LayerPlan{Scope: models.LayerScopeSkip}),
			expectedChecks: append(reverifyPlannerBaseChecks(), models.ExtraCheckTriggerFakeClockTests),
		},
		{
			name:      "only trigger.type adds no fake-clock tests",
			changeNew: func(spec *models.WorkflowSpec) { spec.Trigger.Type = models.SpecTriggerWebhook },
			expectedLayers: reverifyPlannerLayers(models.LayerScopeFull,
				models.LayerPlan{Scope: models.LayerScopeSkip}, models.LayerPlan{Scope: models.LayerScopeSkip}),
			expectedChecks: reverifyPlannerBaseChecks(),
		},
		{
			name:      "retry.max scopes L1 to the node and its downstream (E13)",
			changeNew: func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").Retry.Max = 5 },
			expectedLayers: reverifyPlannerLayers(models.LayerScopeFull,
				models.LayerPlan{Scope: models.LayerScopeScoped, NodeIDs: []string{"publish", "record"}},
				models.LayerPlan{Scope: models.LayerScopeScoped, Edges: publishEdges}),
			expectedChecks: reverifyPlannerBaseChecks(),
		},
		{
			name:        "model swap adds every llm and agent node to L1 (E21)",
			prepareBoth: func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").Model = "tier:fast" },
			changeNew:   func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").Model = "tier:smart" },
			expectedLayers: reverifyPlannerLayers(models.LayerScopeFull,
				models.LayerPlan{Scope: models.LayerScopeScoped, NodeIDs: []string{"draft", "publish", "record"}},
				models.LayerPlan{Scope: models.LayerScopeScoped, Edges: publishEdges}),
			expectedChecks: reverifyPlannerBaseChecks(),
		},
		{
			name: "a major change runs every layer in full (E09)",
			changeNew: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "next_post").Effects = models.NodeEffectExternalWrite
			},
			expectedLayers: reverifyPlannerLayers(models.LayerScopeFull,
				models.LayerPlan{Scope: models.LayerScopeFull, NodeIDs: reverifyPlannerFixtureNodeIDs()},
				models.LayerPlan{Scope: models.LayerScopeFull, Edges: specDiffFixtureEdges()}),
			expectedChecks: reverifyPlannerBaseChecks(),
		},
		{
			name: "every extra check is added once, in order",
			changeNew: func(spec *models.WorkflowSpec) {
				spec.Trigger.Cron = "0 9 * * 1-5"
				spec.Trigger.Timezone = "UTC"
				specDiffNode(t, spec, "draft").Prompt = "prompts/draft.md@4"
				specDiffNode(t, spec, "next_post").Uses = "mcp:airtable/list_records"
				specDiffNode(t, spec, "publish").RateLimit = "research://claims/C8"
			},
			expectedChecks: append(reverifyPlannerBaseChecks(),
				models.ExtraCheckTriggerFakeClockTests, models.ExtraCheckCompareWithPrevious,
				models.ExtraCheckLiveReadProbe, models.ExtraCheckReResearchClaims),
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			oldSpec, newSpec := specDiffPair(t, testCase.prepareBoth, testCase.changeNew)

			plan := reverifyPlannerRun(oldSpec, newSpec)

			if testCase.expectedLayers != nil {
				reverifyPlannerAssertLayers(t, plan, testCase.expectedLayers)
			}
			reverifyPlannerAssertStrings(t, "extra checks", plan.ExtraChecks, testCase.expectedChecks)
		})
	}
}

// T18
func TestPlanUsesCallerSetAutonomyAndClaims(t *testing.T) {
	t.Run("changed claim (E15)", func(t *testing.T) {
		service := NewSpecDiffService()
		spec := loadTestdataSpec(t, specDiffValidFixture)
		diff := service.Diff(spec, spec)
		diff.ChangedClaims = []string{"C7"}

		plan := service.PlanReverify(diff, service.Impact(diff, spec))

		if len(plan.Findings) != 1 || plan.Findings[0].Class != models.ChangeClassStaleClaim || plan.Findings[0].Path != "claim" {
			t.Errorf("expected one stale_claim finding with path claim, got %+v", plan.Findings)
		}
		reverifyPlannerAssertStrings(t, "claims to recheck", plan.ClaimsToRecheck, []string{"C7"})
		if plan.Bump != models.VersionBumpMinor || plan.Reaccept != models.ReacceptIfLimitTightened {
			t.Errorf("expected minor and if_limit_tightened, got %q and %q", plan.Bump, plan.Reaccept)
		}
		reverifyPlannerAssertLayers(t, plan, reverifyPlannerLayers(models.LayerScopeFull,
			models.LayerPlan{Scope: models.LayerScopeScoped, NodeIDs: []string{"publish", "record"}},
			models.LayerPlan{Scope: models.LayerScopeScoped, Edges: [][2]string{{"approve", "publish"}, {"publish", "record"}}}))
		reverifyPlannerAssertStrings(t, "extra checks", plan.ExtraChecks, append(reverifyPlannerBaseChecks(), models.ExtraCheckReResearchClaims))
	})

	t.Run("autonomy change (E16)", func(t *testing.T) {
		service := NewSpecDiffService()
		spec := loadTestdataSpec(t, specDiffValidFixture)
		diff := service.Diff(spec, spec)
		diff.AutonomyChange = &models.ValueChange{Old: "L1", New: "L2"}

		plan := service.PlanReverify(diff, service.Impact(diff, spec))

		expectedFindings := []models.ChangeFinding{{Class: models.ChangeClassAutonomy, Path: "autonomy", Detail: "L1 → L2"}}
		if !reflect.DeepEqual(plan.Findings, expectedFindings) {
			t.Errorf("expected findings %+v, got %+v", expectedFindings, plan.Findings)
		}
		if plan.Bump != models.VersionBumpMajor || plan.Reaccept != models.ReacceptAlways {
			t.Errorf("expected major and always, got %q and %q", plan.Bump, plan.Reaccept)
		}
		reverifyPlannerAssertLayers(t, plan, reverifyPlannerLayers(models.LayerScopeFull,
			models.LayerPlan{Scope: models.LayerScopeFull, NodeIDs: reverifyPlannerFixtureNodeIDs()},
			models.LayerPlan{Scope: models.LayerScopeFull, Edges: specDiffFixtureEdges()}))
	})

	t.Run("claims to recheck come from claims and old and new rate limits, sorted", func(t *testing.T) {
		service := NewSpecDiffService()
		oldSpec, newSpec := specDiffPair(t, nil, func(spec *models.WorkflowSpec) {
			specDiffNode(t, spec, "publish").RateLimit = "research://claims/C9"
		})
		diff := service.Diff(oldSpec, newSpec)
		diff.ChangedClaims = []string{"C4"}

		plan := service.PlanReverify(diff, service.Impact(diff, newSpec))

		reverifyPlannerAssertStrings(t, "claims to recheck", plan.ClaimsToRecheck, []string{"C4", "C7", "C9"})
	})
}

// T19
func TestPlanForAnEmptyDiffDoesNothing(t *testing.T) {
	spec := loadTestdataSpec(t, specDiffValidFixture)

	plan := reverifyPlannerRun(spec, spec)

	if !plan.NoChanges {
		t.Error("expected NoChanges")
	}
	if plan.Findings == nil || len(plan.Findings) != 0 {
		t.Errorf("expected an empty, non-nil findings list, got %#v", plan.Findings)
	}
	reverifyPlannerAssertStrings(t, "classes", plan.Classes, nil)
	reverifyPlannerAssertStrings(t, "extra checks", plan.ExtraChecks, nil)
	reverifyPlannerAssertStrings(t, "claims to recheck", plan.ClaimsToRecheck, nil)
	if plan.Bump != models.VersionBumpNone || plan.Reaccept != models.ReacceptNever {
		t.Errorf("expected none and never, got %q and %q", plan.Bump, plan.Reaccept)
	}
	reverifyPlannerAssertLayers(t, plan, reverifyPlannerLayers(models.LayerScopeSkip,
		models.LayerPlan{Scope: models.LayerScopeSkip}, models.LayerPlan{Scope: models.LayerScopeSkip}))
}

// T20
func TestPlanFindingsAreOrderedByClassNodeAndPath(t *testing.T) {
	oldSpec, newSpec := specDiffPair(t, nil, func(spec *models.WorkflowSpec) {
		specDiffNode(t, spec, "record").Retry.Max = 4
		specDiffNode(t, spec, "publish").Timeout = "60s"
		specDiffNode(t, spec, "publish").Retry.Max = 4
		specDiffNode(t, spec, "approve").Human.Timeout = "8h"
		specDiffNode(t, spec, "approve").Human.Channel = "slack"
		specDiffNode(t, spec, "guard").Rules = []string{"banned_terms", "links_resolve_200", "no_duplicate_last_30d"}
		specDiffNode(t, spec, "next_post").Covers = []string{"SC1", "SC5"}
		specDiffNode(t, spec, "draft").Prompt = "prompts/draft.md@4"
	})

	firstPlan := reverifyPlannerRun(oldSpec, newSpec)
	secondPlan := reverifyPlannerRun(oldSpec, newSpec)

	reverifyPlannerAssertStrings(t, "findings", reverifyPlannerFindingKeys(firstPlan), []string{
		"prompt_change draft prompt",
		"logic_change next_post covers",
		"logic_change guard rules",
		"config_tuning approve human.channel",
		"config_tuning approve human.timeout",
		"config_tuning publish retry",
		"config_tuning publish timeout",
		"config_tuning record retry",
	})
	if !reflect.DeepEqual(firstPlan, secondPlan) {
		t.Errorf("two calls gave different plans:\n%+v\n%+v", firstPlan, secondPlan)
	}

	t.Run("a mix with spec-level changes is stable", func(t *testing.T) {
		mixedOld, mixedNew := specDiffPair(t, nil, func(spec *models.WorkflowSpec) {
			spec.Intent = "other.yaml"
			spec.Trigger.Cron = "0 9 * * 1-5"
			specDiffNode(t, spec, "publish").Timeout = "60s"
			specDiffRemoveNode(spec, "guard")
		})

		firstMixedPlan := reverifyPlannerRun(mixedOld, mixedNew)
		secondMixedPlan := reverifyPlannerRun(mixedOld, mixedNew)

		if !reflect.DeepEqual(firstMixedPlan, secondMixedPlan) {
			t.Errorf("two calls gave different plans:\n%+v\n%+v", firstMixedPlan, secondMixedPlan)
		}
	})
}

// T23
func TestEveryFieldPathHasAClass(t *testing.T) {
	expectedClassOrder := []string{
		models.ChangeClassAutonomy, models.ChangeClassExternalEffect, models.ChangeClassModelSwap, models.ChangeClassPrompt,
		models.ChangeClassConnector, models.ChangeClassStaleClaim, models.ChangeClassLogic, models.ChangeClassConfigTuning,
	}
	reverifyPlannerAssertStrings(t, "class order", ChangeClassOrder(), expectedClassOrder)
	knownClasses := map[string]bool{}
	for _, className := range ChangeClassOrder() {
		knownClasses[className] = true
	}

	t.Run("node fields", func(t *testing.T) {
		paths := []string{}
		for _, value := range nodeFieldValues(reverifyPlannerFullNode()) {
			paths = append(paths, value.Path)
		}

		reverifyPlannerAssertStrings(t, "node field paths", paths, []string{
			"kind", "uses", "effects", "model", "prompt", "in", "out", "rules", "on_fail",
			"human.when", "human.channel", "human.timeout", "idempotency_key", "replay", "retry",
			"rate_limit", "timeout", "step_cap", "tools", "data_egress", "covers", "verify",
		})
		changes := []models.NodeChange{
			{NodeID: "n", OldKind: "human", NewKind: "check", OldEffects: "read", NewEffects: "external_write"},
			{NodeID: "n", OldKind: "llm", NewKind: "llm", OldEffects: "none", NewEffects: "none"},
		}
		for _, path := range paths {
			for _, change := range changes {
				if className := classifyNodeField(path, change); !knownClasses[className] {
					t.Errorf("node path %q gives unknown class %q", path, className)
				}
			}
		}
	})

	t.Run("spec fields", func(t *testing.T) {
		spec := loadTestdataSpec(t, specDiffValidFixture)
		paths := []string{}
		for _, value := range specFieldValues(spec) {
			paths = append(paths, value.Path)
		}

		fixedPaths := []string{"version", "id", "intent", "trigger.type", "trigger.cron", "trigger.every", "trigger.tz", "secrets", "on_error"}
		if len(paths) < len(fixedPaths) {
			t.Fatalf("expected at least the fixed spec paths %v, got %v", fixedPaths, paths)
		}
		reverifyPlannerAssertStrings(t, "spec field paths", paths[:len(fixedPaths)], fixedPaths)
		for _, path := range paths[len(fixedPaths):] {
			if !strings.HasPrefix(path, "schemas.") {
				t.Errorf("unexpected spec field path %q after the fixed ones", path)
			}
		}
	})

	expectedSpecClasses := map[string]string{
		"version": models.ChangeClassLogic, "id": models.ChangeClassLogic, "intent": models.ChangeClassLogic,
		"trigger.type": models.ChangeClassLogic, "trigger.cron": models.ChangeClassConfigTuning,
		"trigger.every": models.ChangeClassConfigTuning, "trigger.tz": models.ChangeClassConfigTuning,
		"secrets": models.ChangeClassConfigTuning, "on_error": models.ChangeClassConfigTuning,
		"schemas.PostRow": models.ChangeClassLogic,
	}
	for path, expectedClass := range expectedSpecClasses {
		t.Run("spec path "+path, func(t *testing.T) {
			service := NewSpecDiffService()
			diff := specDiffEmpty()
			diff.SpecChanges = []models.FieldChange{{Path: path, Old: `"a"`, New: `"b"`}}

			plan := service.PlanReverify(diff, models.ImpactAnalysis{})

			if len(plan.Findings) != 1 || plan.Findings[0].Class != expectedClass || plan.Findings[0].Path != path {
				t.Errorf("expected one %s finding for %q, got %+v", expectedClass, path, plan.Findings)
			}
		})
	}
}

// reverifyPlannerFullNode is a node with every field of §4.3 set.
func reverifyPlannerFullNode() models.SpecNode {
	return models.SpecNode{
		ID: "n", Kind: models.NodeKindAgent, Uses: "mcp:x/do", Effects: models.NodeEffectWrite, Model: "tier:fast",
		Prompt: "p.md@1", In: map[string]string{"a": "m.out"}, Out: models.NodeOutput{Schema: "S"},
		Rules: []string{"r"}, OnFail: "stop", Human: &models.HumanGate{When: "w", Channel: "email", Timeout: "1h"},
		IdempotencyKey: "k", Replay: models.NodeReplaySafe, Retry: &models.RetryPolicy{Max: 1},
		RateLimit: "research://claims/C1", Timeout: "30s", Tools: []string{"Read"}, StepCap: 5,
		DataEgress: []string{"h.example"}, Covers: []string{"SC1"}, Verify: models.NodeVerify{K: 1},
	}
}

// T27
func TestPlanGivesOneFindingPerChangedField(t *testing.T) {
	testCases := []struct {
		name             string
		changeNew        func(spec *models.WorkflowSpec)
		expectedFindings []string
		expectedDetails  []string // nil when the case does not check details
	}{
		{
			name: "uses and effects change to external_write together (EC15)",
			changeNew: func(spec *models.WorkflowSpec) {
				nextPost := specDiffNode(t, spec, "next_post")
				nextPost.Uses = "mcp:x/create_post"
				nextPost.Effects = models.NodeEffectExternalWrite
			},
			expectedFindings: []string{"new_external_effect next_post uses", "new_external_effect next_post effects"},
		},
		{
			name: "uses and effects change away from external_write together (EC15)",
			changeNew: func(spec *models.WorkflowSpec) {
				publish := specDiffNode(t, spec, "publish")
				publish.Uses = "mcp:drive/upload"
				publish.Effects = models.NodeEffectWrite
			},
			expectedFindings: []string{"connector_change publish uses", "logic_change publish effects"},
		},
		{
			name:             "a model set where there was none reads (none) as the old value",
			changeNew:        func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").Model = "tier:smart" },
			expectedFindings: []string{"model_swap publish model"},
			expectedDetails:  []string{"(none) → tier:smart"},
		},
		{
			name:             "a model taken away reads (none) as the new value",
			changeNew:        func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Model = "" },
			expectedFindings: []string{"model_swap draft model"},
			expectedDetails:  []string{"tier:fast → (none)"},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			oldSpec, newSpec := specDiffPair(t, nil, testCase.changeNew)

			plan := reverifyPlannerRun(oldSpec, newSpec)

			reverifyPlannerAssertStrings(t, "findings", reverifyPlannerFindingKeys(plan), testCase.expectedFindings)
			if testCase.expectedDetails != nil {
				reverifyPlannerAssertStrings(t, "details", reverifyPlannerFindingDetails(plan), testCase.expectedDetails)
			}
		})
	}
}

// reverifyPlannerFindingDetails returns the detail of every finding, in order.
func reverifyPlannerFindingDetails(plan models.ReverifyPlan) []string {
	details := []string{}
	for _, finding := range plan.Findings {
		details = append(details, finding.Detail)
	}
	return details
}

// T29
func TestPlanModelSwapListsEachNodeOnce(t *testing.T) {
	t.Run("spec without llm or agent nodes", func(t *testing.T) {
		oldSpec := specDiffSmallSpec([]models.SpecNode{{ID: "a", Kind: models.NodeKindAction, Model: "tier:fast"}, {ID: "b", Kind: models.NodeKindAction}}, [][2]string{{"a", "b"}})
		newSpec := specDiffSmallSpec([]models.SpecNode{{ID: "a", Kind: models.NodeKindAction, Model: "tier:smart"}, {ID: "b", Kind: models.NodeKindAction}}, [][2]string{{"a", "b"}})

		plan := reverifyPlannerRun(oldSpec, newSpec)

		reverifyPlannerAssertLayers(t, plan, reverifyPlannerLayers(models.LayerScopeFull,
			models.LayerPlan{Scope: models.LayerScopeScoped, NodeIDs: []string{"a", "b"}},
			models.LayerPlan{Scope: models.LayerScopeScoped, Edges: [][2]string{{"a", "b"}}}))
	})

	t.Run("model swap on an llm node that is already impacted", func(t *testing.T) {
		oldSpec, newSpec := specDiffPair(t, nil, func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Model = "tier:smart" })

		plan := reverifyPlannerRun(oldSpec, newSpec)

		if len(plan.Layers) != 5 {
			t.Fatalf("expected five layers, got %+v", plan.Layers)
		}
		reverifyPlannerAssertStrings(t, "L1 nodes", plan.Layers[1].NodeIDs, []string{"draft", "guard", "approve", "publish", "record"})
	})
}

// T32
func TestPlanClaimsToRecheckAreSortedAndUnique(t *testing.T) {
	service := NewSpecDiffService()
	oldSpec, newSpec := specDiffPair(t,
		func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").RateLimit = "10/min" },
		func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").RateLimit = "research://claims/C7" })
	diff := service.Diff(oldSpec, newSpec)
	diff.ChangedClaims = []string{"C9", "C4", "C9"}

	plan := service.PlanReverify(diff, service.Impact(diff, newSpec))

	reverifyPlannerAssertStrings(t, "claims to recheck", plan.ClaimsToRecheck, []string{"C4", "C7", "C9"})
	claimFindings := 0
	for _, finding := range plan.Findings {
		if finding.Path == "claim" {
			claimFindings++
		}
	}
	if claimFindings != 2 {
		t.Errorf("expected one claim finding per distinct claim (2), got %d in %+v", claimFindings, plan.Findings)
	}

	t.Run("a claim reference with an extra slash cites no claim", func(t *testing.T) {
		oldSpecWithClaim, newSpecWithExtraPath := specDiffPair(t, nil, func(spec *models.WorkflowSpec) {
			specDiffNode(t, spec, "publish").RateLimit = "research://claims/C7/extra"
		})

		extraPathPlan := reverifyPlannerRun(oldSpecWithClaim, newSpecWithExtraPath)

		reverifyPlannerAssertStrings(t, "claims to recheck", extraPathPlan.ClaimsToRecheck, []string{"C7"})
	})
}

// T35
func TestPlanWithAnEmptyImpactSkipsScopedLayers(t *testing.T) {
	service := NewSpecDiffService()
	oldSpec, newSpec := specDiffPair(t, nil, func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Prompt = "prompts/draft.md@4" })
	diff := service.Diff(oldSpec, newSpec)

	plan := service.PlanReverify(diff, models.ImpactAnalysis{})

	reverifyPlannerAssertLayers(t, plan, reverifyPlannerLayers(models.LayerScopeFull,
		models.LayerPlan{Scope: models.LayerScopeSkip}, models.LayerPlan{Scope: models.LayerScopeSkip}))
	reverifyPlannerAssertStrings(t, "classes", plan.Classes, []string{models.ChangeClassPrompt})
}

// T36
func TestDiffImpactAndPlanNeverReturnNilLists(t *testing.T) {
	testCases := []struct {
		name    string
		oldSpec *models.WorkflowSpec
		newSpec *models.WorkflowSpec
	}{
		{"both specs nil", nil, nil},
		{"equal specs", loadTestdataSpec(t, specDiffValidFixture), loadTestdataSpec(t, specDiffValidFixture)},
		{"only trigger.cron changed", loadTestdataSpec(t, specDiffValidFixture), specDiffCronChanged(t)},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := NewSpecDiffService()

			diff := service.Diff(testCase.oldSpec, testCase.newSpec)
			impact := service.Impact(diff, testCase.newSpec)
			plan := service.PlanReverify(diff, impact)

			for label, value := range map[string]any{"diff": diff, "impact": impact, "plan": plan} {
				data, err := json.Marshal(value)
				if err != nil {
					t.Fatalf("could not turn the %s into JSON: %v", label, err)
				}
				if strings.Contains(string(data), "null") {
					t.Errorf("the %s has a nil list: %s", label, data)
				}
			}
			if len(plan.Layers) != len(reverifyPlannerLayerNames()) {
				t.Fatalf("expected five layers, got %+v", plan.Layers)
			}
			for index, layerName := range reverifyPlannerLayerNames() {
				if plan.Layers[index].Layer != layerName {
					t.Errorf("layer %d: expected %s, got %s", index, layerName, plan.Layers[index].Layer)
				}
			}
		})
	}
}

// specDiffCronChanged loads the fixture with only trigger.cron changed.
func specDiffCronChanged(t *testing.T) *models.WorkflowSpec {
	t.Helper()

	spec := loadTestdataSpec(t, specDiffValidFixture)
	spec.Trigger.Cron = "0 9 * * 1-5"
	return spec
}
