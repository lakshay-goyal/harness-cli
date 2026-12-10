package design

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"harness_cli/internal/apperrors/sharederrors"
	"harness_cli/internal/models"
)

// The S05 fixtures S52 compares (internal/testutil/testdata/specs).
const (
	specDiffValidFixture     = "x_posting_valid.yaml"
	specDiffLinkedInFixture  = "x_posting_v2_linkedin.yaml"
	specDiffReorderedFixture = "x_posting_valid_reordered.yaml"
)

// specDiffWorkedExampleJSON is the diff of spec §4.5, written as JSON.
const specDiffWorkedExampleJSON = `{"schema_version":1,
 "added_nodes":[{"id":"publish_linkedin","kind":"action","effects":"external_write"}],
 "removed_nodes":[],
 "changed_nodes":[{"node_id":"draft","old_kind":"llm","new_kind":"llm","old_effects":"none","new_effects":"none",
   "fields":[{"path":"prompt","old":"\"prompts/draft.md@3\"","new":"\"prompts/draft.md@4\""}]}],
 "added_edges":[["approve","publish_linkedin"],["publish_linkedin","record"]],
 "removed_edges":[], "changed_schemas":[], "spec_changes":[],
 "prompt_changes":[{"node_id":"draft","old_path":"prompts/draft.md","new_path":"prompts/draft.md","old_version":3,"new_version":4}],
 "model_changes":[], "connector_changes":[]}`

// specDiffAnyText in an expected FieldChange means "any non-empty JSON text".
const specDiffAnyText = "<any non-empty>"

// specDiffPair loads x_posting_valid.yaml twice, applies prepareBoth to both copies and changeNew to the second.
func specDiffPair(t *testing.T, prepareBoth func(*models.WorkflowSpec), changeNew func(*models.WorkflowSpec)) (*models.WorkflowSpec, *models.WorkflowSpec) {
	t.Helper()

	oldSpec := loadTestdataSpec(t, specDiffValidFixture)
	newSpec := loadTestdataSpec(t, specDiffValidFixture)
	if prepareBoth != nil {
		prepareBoth(oldSpec)
		prepareBoth(newSpec)
	}
	if changeNew != nil {
		changeNew(newSpec)
	}
	return oldSpec, newSpec
}

// specDiffNode returns a pointer to the node with that id so a test can change it in place.
func specDiffNode(t *testing.T, spec *models.WorkflowSpec, nodeID string) *models.SpecNode {
	t.Helper()

	for index := range spec.Nodes {
		if spec.Nodes[index].ID == nodeID {
			return &spec.Nodes[index]
		}
	}
	t.Fatalf("node %q is not in the spec", nodeID)
	return nil
}

// specDiffRemoveNode drops a node and every edge that touches it.
func specDiffRemoveNode(spec *models.WorkflowSpec, nodeID string) {
	keptNodes := []models.SpecNode{}
	for _, node := range spec.Nodes {
		if node.ID != nodeID {
			keptNodes = append(keptNodes, node)
		}
	}
	keptEdges := [][2]string{}
	for _, edge := range spec.Edges {
		if edge[0] != nodeID && edge[1] != nodeID {
			keptEdges = append(keptEdges, edge)
		}
	}
	spec.Nodes = keptNodes
	spec.Edges = keptEdges
}

// specDiffSmallSpec builds a spec with the given nodes and edges and a manual trigger.
func specDiffSmallSpec(nodes []models.SpecNode, edges [][2]string) *models.WorkflowSpec {
	return &models.WorkflowSpec{
		Version: models.CurrentWorkflowSpecVersion,
		ID:      "small",
		Intent:  ".forge/intent.yaml",
		Trigger: models.SpecTrigger{Type: models.SpecTriggerManual},
		Nodes:   nodes,
		Edges:   edges,
	}
}

// specDiffJSON returns value as JSON text, the way the diff stores old and new values.
func specDiffJSON(t *testing.T, value any) string {
	t.Helper()

	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("could not turn %v into JSON: %v", value, err)
	}
	return string(data)
}

// specDiffEmpty returns the diff of two equal specs: every list empty but not nil.
func specDiffEmpty() models.SpecDiff {
	return models.SpecDiff{
		SchemaVersion:    models.CurrentSpecDiffSchemaVersion,
		AddedNodes:       []models.NodeSummary{},
		RemovedNodes:     []models.NodeSummary{},
		ChangedNodes:     []models.NodeChange{},
		AddedEdges:       [][2]string{},
		RemovedEdges:     [][2]string{},
		ChangedSchemas:   []string{},
		SpecChanges:      []models.FieldChange{},
		PromptChanges:    []models.PromptChange{},
		ModelChanges:     []models.ModelChange{},
		ConnectorChanges: []models.ConnectorChange{},
	}
}

// specDiffAssertEqual compares two diffs; a nil and an empty ChangedClaims count as the same.
func specDiffAssertEqual(t *testing.T, got models.SpecDiff, want models.SpecDiff) {
	t.Helper()

	if len(got.ChangedClaims) == 0 {
		got.ChangedClaims = nil
	}
	if len(want.ChangedClaims) == 0 {
		want.ChangedClaims = nil
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("unexpected diff\n got: %+v\nwant: %+v", got, want)
	}
}

// specDiffAssertFields compares field changes; specDiffAnyText accepts any non-empty value.
func specDiffAssertFields(t *testing.T, got []models.FieldChange, want []models.FieldChange) {
	t.Helper()

	if len(got) != len(want) {
		t.Fatalf("expected fields %+v, got %+v", want, got)
	}
	for index := range want {
		if got[index].Path != want[index].Path {
			t.Errorf("field %d: expected path %q, got %q", index, want[index].Path, got[index].Path)
		}
		specDiffAssertText(t, want[index].Path+" old", got[index].Old, want[index].Old)
		specDiffAssertText(t, want[index].Path+" new", got[index].New, want[index].New)
	}
}

// specDiffAssertText checks one old or new value of a field change.
func specDiffAssertText(t *testing.T, label string, got string, want string) {
	t.Helper()

	if want == specDiffAnyText {
		if got == "" {
			t.Errorf("%s: expected a value, got none", label)
		}
		return
	}
	if got != want {
		t.Errorf("%s: expected %q, got %q", label, want, got)
	}
}

// specDiffOnlyChangedNode returns the one changed node of a diff, failing when there is not exactly one.
func specDiffOnlyChangedNode(t *testing.T, diff models.SpecDiff, nodeID string) models.NodeChange {
	t.Helper()

	if len(diff.ChangedNodes) != 1 {
		t.Fatalf("expected one changed node %q, got %+v", nodeID, diff.ChangedNodes)
	}
	if diff.ChangedNodes[0].NodeID != nodeID {
		t.Fatalf("expected changed node %q, got %q", nodeID, diff.ChangedNodes[0].NodeID)
	}
	return diff.ChangedNodes[0]
}

// T01
func TestDiffOfThePRDLinkedInChangeMatchesTheWorkedExample(t *testing.T) {
	service := NewSpecDiffService()
	oldSpec := loadTestdataSpec(t, specDiffValidFixture)
	newSpec := loadTestdataSpec(t, specDiffLinkedInFixture)

	diff := service.Diff(oldSpec, newSpec)

	want := specDiffEmpty()
	want.AddedNodes = []models.NodeSummary{{ID: "publish_linkedin", Kind: "action", Effects: "external_write"}}
	want.ChangedNodes = []models.NodeChange{{
		NodeID: "draft", OldKind: "llm", NewKind: "llm", OldEffects: "none", NewEffects: "none",
		Fields: []models.FieldChange{{Path: "prompt", Old: `"prompts/draft.md@3"`, New: `"prompts/draft.md@4"`}},
	}}
	want.AddedEdges = [][2]string{{"approve", "publish_linkedin"}, {"publish_linkedin", "record"}}
	want.PromptChanges = []models.PromptChange{{NodeID: "draft", OldPath: "prompts/draft.md", NewPath: "prompts/draft.md", OldVersion: 3, NewVersion: 4}}
	specDiffAssertEqual(t, diff, want)
	var expectedJSON bytes.Buffer
	if err := json.Compact(&expectedJSON, []byte(specDiffWorkedExampleJSON)); err != nil {
		t.Fatalf("the worked example JSON is broken: %v", err)
	}
	if gotJSON := specDiffJSON(t, diff); gotJSON != expectedJSON.String() {
		t.Errorf("expected JSON\n%s\ngot\n%s", expectedJSON.String(), gotJSON)
	}
}

// T02
func TestDiffIgnoresOrderOnlyChanges(t *testing.T) {
	testCases := []struct {
		name        string
		oldFixture  string
		newFixture  string
		prepareBoth func(spec *models.WorkflowSpec)
		changeOld   func(spec *models.WorkflowSpec)
	}{
		{
			name:       "the reordered fixture (E01)",
			oldFixture: specDiffValidFixture,
			newFixture: specDiffReorderedFixture,
		},
		{
			name:       "nodes in reverse order (E02)",
			oldFixture: specDiffValidFixture, newFixture: specDiffValidFixture,
			changeOld: func(spec *models.WorkflowSpec) {
				reversed := []models.SpecNode{}
				for index := len(spec.Nodes) - 1; index >= 0; index-- {
					reversed = append(reversed, spec.Nodes[index])
				}
				spec.Nodes = reversed
			},
		},
		{
			name:       "edges in reverse order and one edge twice (E02)",
			oldFixture: specDiffValidFixture, newFixture: specDiffValidFixture,
			changeOld: func(spec *models.WorkflowSpec) {
				reversed := [][2]string{{"approve", "publish"}}
				for index := len(spec.Edges) - 1; index >= 0; index-- {
					reversed = append(reversed, spec.Edges[index])
				}
				spec.Edges = reversed
			},
		},
		{
			name:       "tools reordered (E03)",
			oldFixture: specDiffValidFixture, newFixture: specDiffValidFixture,
			prepareBoth: func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Tools = []string{"Read", "Grep"} },
			changeOld:   func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Tools = []string{"Grep", "Read"} },
		},
		{
			name:       "secrets reordered",
			oldFixture: specDiffValidFixture, newFixture: specDiffValidFixture,
			changeOld: func(spec *models.WorkflowSpec) { spec.Secrets = []string{"GOOGLE_SHEETS_TOKEN", "X_API_TOKEN"} },
		},
		{
			name:       "data_egress reordered",
			oldFixture: specDiffValidFixture, newFixture: specDiffValidFixture,
			prepareBoth: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "publish").DataEgress = []string{"api.x.com", "upload.x.com"}
			},
			changeOld: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "publish").DataEgress = []string{"upload.x.com", "api.x.com"}
			},
		},
		{
			name:       "covers reordered",
			oldFixture: specDiffValidFixture, newFixture: specDiffValidFixture,
			changeOld: func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").Covers = []string{"SC2", "SC1"} },
		},
		{
			name:       "schema required reordered",
			oldFixture: specDiffValidFixture, newFixture: specDiffValidFixture,
			changeOld: func(spec *models.WorkflowSpec) {
				postRow := spec.Schemas["PostRow"]
				postRow.Required = []string{"scheduled_for", "status", "text", "row_id"}
				spec.Schemas["PostRow"] = postRow
			},
		},
		{
			name:       "schema required reordered inside properties and items (EC04)",
			oldFixture: specDiffValidFixture, newFixture: specDiffValidFixture,
			prepareBoth: func(spec *models.WorkflowSpec) { spec.Schemas["Nested"] = specDiffNestedSchema("name", "handle") },
			changeOld:   func(spec *models.WorkflowSpec) { spec.Schemas["Nested"] = specDiffNestedSchema("handle", "name") },
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := NewSpecDiffService()
			oldSpec := loadTestdataSpec(t, testCase.oldFixture)
			newSpec := loadTestdataSpec(t, testCase.newFixture)
			if testCase.prepareBoth != nil {
				testCase.prepareBoth(oldSpec)
				testCase.prepareBoth(newSpec)
			}
			if testCase.changeOld != nil {
				testCase.changeOld(oldSpec)
			}

			diff := service.Diff(oldSpec, newSpec)

			specDiffAssertEqual(t, diff, specDiffEmpty())
			if !SpecDiffIsEmpty(diff) {
				t.Error("expected SpecDiffIsEmpty to be true")
			}
		})
	}
}

// specDiffNestedSchema builds a schema whose nested object and array items carry required lists in the given order.
func specDiffNestedSchema(firstRequired string, secondRequired string) models.JSONSchemaSubset {
	author := models.JSONSchemaSubset{
		Type:     "object",
		Required: []string{firstRequired, secondRequired},
		Properties: map[string]models.JSONSchemaSubset{
			"name":   {Type: "string"},
			"handle": {Type: "string"},
		},
	}
	tagItem := author
	return models.JSONSchemaSubset{
		Type:       "object",
		Required:   []string{"author", "tags"},
		Properties: map[string]models.JSONSchemaSubset{"author": author, "tags": {Type: "array", Items: &tagItem}},
	}
}

// T03
func TestDiffListsEveryChangedNodeFieldInContractOrder(t *testing.T) {
	testCases := []struct {
		name           string
		nodeID         string
		prepareBoth    func(spec *models.WorkflowSpec)
		changeNew      func(spec *models.WorkflowSpec)
		expectedFields []models.FieldChange
	}{
		{
			name: "kind", nodeID: "guard",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "guard").Kind = models.NodeKindTransform },
			expectedFields: []models.FieldChange{{Path: "kind", Old: `"check"`, New: `"transform"`}},
		},
		{
			name: "uses", nodeID: "next_post",
			changeNew: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "next_post").Uses = "mcp:google-sheets/read_range"
			},
			expectedFields: []models.FieldChange{{Path: "uses", Old: `"mcp:google-sheets/read_rows"`, New: `"mcp:google-sheets/read_range"`}},
		},
		{
			name: "effects", nodeID: "next_post",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "next_post").Effects = models.NodeEffectWrite },
			expectedFields: []models.FieldChange{{Path: "effects", Old: `"read"`, New: `"write"`}},
		},
		{
			name: "model", nodeID: "draft",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Model = "tier:smart" },
			expectedFields: []models.FieldChange{{Path: "model", Old: `"tier:fast"`, New: `"tier:smart"`}},
		},
		{
			name: "prompt", nodeID: "draft",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Prompt = "prompts/draft.md@4" },
			expectedFields: []models.FieldChange{{Path: "prompt", Old: `"prompts/draft.md@3"`, New: `"prompts/draft.md@4"`}},
		},
		{
			name: "in", nodeID: "draft",
			changeNew: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "draft").In = map[string]string{"row": "next_post.out.text"}
			},
			expectedFields: []models.FieldChange{{Path: "in", Old: `{"row":"next_post.out"}`, New: `{"row":"next_post.out.text"}`}},
		},
		{
			name: "out", nodeID: "draft",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Out.Schema = "PostRow" },
			expectedFields: []models.FieldChange{{Path: "out", Old: `{"schema":"DraftPost"}`, New: `{"schema":"PostRow"}`}},
		},
		{
			name: "rules reordered is a change", nodeID: "guard",
			changeNew: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "guard").Rules = []string{"banned_terms", "links_resolve_200", "no_duplicate_last_30d"}
			},
			expectedFields: []models.FieldChange{{
				Path: "rules",
				Old:  `["no_duplicate_last_30d","links_resolve_200","banned_terms"]`,
				New:  `["banned_terms","links_resolve_200","no_duplicate_last_30d"]`,
			}},
		},
		{
			name: "on_fail", nodeID: "guard",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "guard").OnFail = "stop" },
			expectedFields: []models.FieldChange{{Path: "on_fail", Old: `"route(approve)"`, New: `"stop"`}},
		},
		{
			name: "human.when", nodeID: "approve",
			prepareBoth:    func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Human.When = "first_run" },
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Human.When = "always" },
			expectedFields: []models.FieldChange{{Path: "human.when", Old: `"first_run"`, New: `"always"`}},
		},
		{
			name: "human.channel", nodeID: "approve",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Human.Channel = "slack" },
			expectedFields: []models.FieldChange{{Path: "human.channel", Old: `"email"`, New: `"slack"`}},
		},
		{
			name: "human.timeout", nodeID: "approve",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Human.Timeout = "8h" },
			expectedFields: []models.FieldChange{{Path: "human.timeout", Old: `"4h"`, New: `"8h"`}},
		},
		{
			name: "idempotency_key", nodeID: "publish",
			changeNew: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "publish").IdempotencyKey = "sha256(next_post.out.text)"
			},
			expectedFields: []models.FieldChange{{Path: "idempotency_key", Old: `"sha256(next_post.out.row_id)"`, New: `"sha256(next_post.out.text)"`}},
		},
		{
			name: "replay", nodeID: "publish",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").Replay = models.NodeReplaySafe },
			expectedFields: []models.FieldChange{{Path: "replay", Old: `"unsafe"`, New: `"safe"`}},
		},
		{
			name: "retry", nodeID: "record",
			changeNew: func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "record").Retry.Max = 5 },
			expectedFields: []models.FieldChange{{
				Path: "retry",
				Old:  specDiffJSON(t, models.RetryPolicy{On: []string{"429", "5xx"}, Max: 3, Backoff: "exponential"}),
				New:  specDiffJSON(t, models.RetryPolicy{On: []string{"429", "5xx"}, Max: 5, Backoff: "exponential"}),
			}},
		},
		{
			name: "rate_limit", nodeID: "publish",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").RateLimit = "research://claims/C8" },
			expectedFields: []models.FieldChange{{Path: "rate_limit", Old: `"research://claims/C7"`, New: `"research://claims/C8"`}},
		},
		{
			name: "timeout", nodeID: "publish",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "publish").Timeout = "45s" },
			expectedFields: []models.FieldChange{{Path: "timeout", Old: `"30s"`, New: `"45s"`}},
		},
		{
			name: "step_cap", nodeID: "guard",
			prepareBoth:    func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "guard").StepCap = 10 },
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "guard").StepCap = 20 },
			expectedFields: []models.FieldChange{{Path: "step_cap", Old: "10", New: "20"}},
		},
		{
			name: "tools are compared sorted", nodeID: "draft",
			prepareBoth:    func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Tools = []string{"Read"} },
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Tools = []string{"Read", "Grep"} },
			expectedFields: []models.FieldChange{{Path: "tools", Old: `["Read"]`, New: `["Grep","Read"]`}},
		},
		{
			name: "data_egress is compared sorted", nodeID: "draft",
			changeNew: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "draft").DataEgress = []string{"api.openai.com", "api.anthropic.com"}
			},
			expectedFields: []models.FieldChange{{Path: "data_egress", Old: `["api.anthropic.com"]`, New: `["api.anthropic.com","api.openai.com"]`}},
		},
		{
			name: "covers is compared sorted", nodeID: "guard",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "guard").Covers = []string{"SC4", "SC2"} },
			expectedFields: []models.FieldChange{{Path: "covers", Old: `["SC2"]`, New: `["SC2","SC4"]`}},
		},
		{
			name: "verify", nodeID: "draft",
			changeNew: func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Verify.K = 3 },
			expectedFields: []models.FieldChange{{
				Path: "verify",
				Old:  specDiffJSON(t, specDiffDraftVerify(5)),
				New:  specDiffJSON(t, specDiffDraftVerify(3)),
			}},
		},
		{
			name: "several fields come in contract order", nodeID: "publish",
			changeNew: func(spec *models.WorkflowSpec) {
				publish := specDiffNode(t, spec, "publish")
				publish.Timeout = "45s"
				publish.Retry.Max = 4
				publish.Uses = "mcp:x/create_thread"
			},
			expectedFields: []models.FieldChange{
				{Path: "uses", Old: `"mcp:x/create_post"`, New: `"mcp:x/create_thread"`},
				{Path: "retry", Old: specDiffAnyText, New: specDiffAnyText},
				{Path: "timeout", Old: `"30s"`, New: `"45s"`},
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := NewSpecDiffService()
			oldSpec, newSpec := specDiffPair(t, testCase.prepareBoth, testCase.changeNew)

			diff := service.Diff(oldSpec, newSpec)

			changedNode := specDiffOnlyChangedNode(t, diff, testCase.nodeID)
			specDiffAssertFields(t, changedNode.Fields, testCase.expectedFields)
			if testCase.name == "kind" && (changedNode.OldKind != "check" || changedNode.NewKind != "transform") {
				t.Errorf("expected kinds check → transform, got %q → %q", changedNode.OldKind, changedNode.NewKind)
			}
		})
	}
}

// specDiffDraftVerify is the verify block of the draft node in x_posting_valid.yaml with the given k.
func specDiffDraftVerify(sampleCount int) models.NodeVerify {
	return models.NodeVerify{
		Evals:      "tests/evals/draft.jsonl",
		Rubric:     "rubrics/voice.md",
		Thresholds: map[string]float64{"schema_valid": 1.0, "rubric_pass": 0.9, "consistency_k5": 0.8},
		K:          sampleCount,
	}
}

// T04
func TestDiffListsSpecLevelAndSchemaChanges(t *testing.T) {
	testCases := []struct {
		name                   string
		changeNew              func(spec *models.WorkflowSpec)
		expectedSpecChanges    []models.FieldChange
		expectedChangedSchemas []string
	}{
		{
			name:                "version",
			changeNew:           func(spec *models.WorkflowSpec) { spec.Version = 2 },
			expectedSpecChanges: []models.FieldChange{{Path: "version", Old: "1", New: "2"}},
		},
		{
			name:                "id",
			changeNew:           func(spec *models.WorkflowSpec) { spec.ID = "x-posts" },
			expectedSpecChanges: []models.FieldChange{{Path: "id", Old: `"x-scheduled-posts"`, New: `"x-posts"`}},
		},
		{
			name:                "intent",
			changeNew:           func(spec *models.WorkflowSpec) { spec.Intent = "other.yaml" },
			expectedSpecChanges: []models.FieldChange{{Path: "intent", Old: `".forge/intent.yaml"`, New: `"other.yaml"`}},
		},
		{
			name:                "trigger.type",
			changeNew:           func(spec *models.WorkflowSpec) { spec.Trigger.Type = models.SpecTriggerManual },
			expectedSpecChanges: []models.FieldChange{{Path: "trigger.type", Old: `"schedule"`, New: `"manual"`}},
		},
		{
			name:                "trigger.cron",
			changeNew:           func(spec *models.WorkflowSpec) { spec.Trigger.Cron = "0 9 * * 1-5" },
			expectedSpecChanges: []models.FieldChange{{Path: "trigger.cron", Old: `"0 9,13,18 * * 1-5"`, New: `"0 9 * * 1-5"`}},
		},
		{
			name:                "trigger.every from absent",
			changeNew:           func(spec *models.WorkflowSpec) { spec.Trigger.Every = "5m" },
			expectedSpecChanges: []models.FieldChange{{Path: "trigger.every", Old: "", New: `"5m"`}},
		},
		{
			name:                "trigger.tz",
			changeNew:           func(spec *models.WorkflowSpec) { spec.Trigger.Timezone = "UTC" },
			expectedSpecChanges: []models.FieldChange{{Path: "trigger.tz", Old: `"Europe/London"`, New: `"UTC"`}},
		},
		{
			name:      "secrets are compared sorted",
			changeNew: func(spec *models.WorkflowSpec) { spec.Secrets = append(spec.Secrets, "SLACK_TOKEN") },
			expectedSpecChanges: []models.FieldChange{{
				Path: "secrets",
				Old:  `["GOOGLE_SHEETS_TOKEN","X_API_TOKEN"]`,
				New:  `["GOOGLE_SHEETS_TOKEN","SLACK_TOKEN","X_API_TOKEN"]`,
			}},
		},
		{
			name:                "on_error",
			changeNew:           func(spec *models.WorkflowSpec) { spec.OnError.Notify = "ops" },
			expectedSpecChanges: []models.FieldChange{{Path: "on_error", Old: `{"notify":"intent.failure_policy"}`, New: `{"notify":"ops"}`}},
		},
		{
			name:                   "schema added",
			changeNew:              func(spec *models.WorkflowSpec) { spec.Schemas["Extra"] = models.JSONSchemaSubset{Type: "string"} },
			expectedSpecChanges:    []models.FieldChange{{Path: "schemas.Extra", Old: "", New: specDiffAnyText}},
			expectedChangedSchemas: []string{"Extra"},
		},
		{
			name:                   "schema removed",
			changeNew:              func(spec *models.WorkflowSpec) { delete(spec.Schemas, "PostResult") },
			expectedSpecChanges:    []models.FieldChange{{Path: "schemas.PostResult", Old: specDiffAnyText, New: ""}},
			expectedChangedSchemas: []string{"PostResult"},
		},
		{
			name:                   "schema changed",
			changeNew:              func(spec *models.WorkflowSpec) { specDiffAddSchemaProperty(spec, "DraftPost", "hashtag") },
			expectedSpecChanges:    []models.FieldChange{{Path: "schemas.DraftPost", Old: specDiffAnyText, New: specDiffAnyText}},
			expectedChangedSchemas: []string{"DraftPost"},
		},
		{
			name: "several spec fields come in contract order",
			changeNew: func(spec *models.WorkflowSpec) {
				specDiffAddSchemaProperty(spec, "PostRow", "author")
				specDiffAddSchemaProperty(spec, "DraftPost", "hashtag")
				spec.Secrets = append(spec.Secrets, "SLACK_TOKEN")
				spec.Trigger.Cron = "0 9 * * 1-5"
				spec.Intent = "other.yaml"
			},
			expectedSpecChanges: []models.FieldChange{
				{Path: "intent", Old: `".forge/intent.yaml"`, New: `"other.yaml"`},
				{Path: "trigger.cron", Old: `"0 9,13,18 * * 1-5"`, New: `"0 9 * * 1-5"`},
				{Path: "secrets", Old: specDiffAnyText, New: specDiffAnyText},
				{Path: "schemas.DraftPost", Old: specDiffAnyText, New: specDiffAnyText},
				{Path: "schemas.PostRow", Old: specDiffAnyText, New: specDiffAnyText},
			},
			expectedChangedSchemas: []string{"DraftPost", "PostRow"},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := NewSpecDiffService()
			oldSpec, newSpec := specDiffPair(t, nil, testCase.changeNew)

			diff := service.Diff(oldSpec, newSpec)

			specDiffAssertFields(t, diff.SpecChanges, testCase.expectedSpecChanges)
			expectedSchemas := testCase.expectedChangedSchemas
			if expectedSchemas == nil {
				expectedSchemas = []string{}
			}
			if !reflect.DeepEqual(diff.ChangedSchemas, expectedSchemas) {
				t.Errorf("expected changed schemas %v, got %v", expectedSchemas, diff.ChangedSchemas)
			}
			if len(diff.ChangedNodes) != 0 {
				t.Errorf("expected no changed nodes, got %+v", diff.ChangedNodes)
			}
		})
	}
}

// specDiffAddSchemaProperty adds one string property to a schema of the spec.
func specDiffAddSchemaProperty(spec *models.WorkflowSpec, schemaName string, propertyName string) {
	schema := spec.Schemas[schemaName]
	properties := map[string]models.JSONSchemaSubset{}
	for name, property := range schema.Properties {
		properties[name] = property
	}
	properties[propertyName] = models.JSONSchemaSubset{Type: "string"}
	schema.Properties = properties
	spec.Schemas[schemaName] = schema
}

// specDiffRenameDraft renames the draft node to write_draft and updates every edge and binding that names it.
func specDiffRenameDraft(t *testing.T, spec *models.WorkflowSpec) {
	t.Helper()

	specDiffNode(t, spec, "draft").ID = "write_draft"
	for index := range spec.Edges {
		for end := 0; end < 2; end++ {
			if spec.Edges[index][end] == "draft" {
				spec.Edges[index][end] = "write_draft"
			}
		}
	}
	for index := range spec.Nodes {
		renamedBindings := map[string]string{}
		for input, binding := range spec.Nodes[index].In {
			renamedBindings[input] = strings.Replace(binding, "draft.out", "write_draft.out", 1)
		}
		if len(renamedBindings) > 0 {
			spec.Nodes[index].In = renamedBindings
		}
	}
}

// T05
func TestDiffTreatsARenameAsRemoveAndAdd(t *testing.T) {
	service := NewSpecDiffService()
	oldSpec, newSpec := specDiffPair(t, nil, func(spec *models.WorkflowSpec) { specDiffRenameDraft(t, spec) })

	diff := service.Diff(oldSpec, newSpec)

	expectedRemoved := []models.NodeSummary{{ID: "draft", Kind: "llm", Effects: "none"}}
	expectedAdded := []models.NodeSummary{{ID: "write_draft", Kind: "llm", Effects: "none"}}
	if !reflect.DeepEqual(diff.RemovedNodes, expectedRemoved) {
		t.Errorf("expected removed %+v, got %+v", expectedRemoved, diff.RemovedNodes)
	}
	if !reflect.DeepEqual(diff.AddedNodes, expectedAdded) {
		t.Errorf("expected added %+v, got %+v", expectedAdded, diff.AddedNodes)
	}
	for _, changedNode := range diff.ChangedNodes {
		if changedNode.NodeID == "draft" || changedNode.NodeID == "write_draft" {
			t.Errorf("a renamed node must not also be a changed node, got %+v", changedNode)
		}
	}
}

// T06
func TestDiffParsesPromptVersions(t *testing.T) {
	testCases := []struct {
		name           string
		oldPrompt      string
		newPrompt      string
		expectedChange models.PromptChange
	}{
		{"version bump", "prompts/draft.md@3", "prompts/draft.md@4", models.PromptChange{OldPath: "prompts/draft.md", NewPath: "prompts/draft.md", OldVersion: 3, NewVersion: 4}},
		{"no version becomes a version (E05)", "prompts/draft.md", "prompts/draft.md@2", models.PromptChange{OldPath: "prompts/draft.md", NewPath: "prompts/draft.md", OldVersion: 0, NewVersion: 2}},
		{"version that is not a number (E06)", "p.md@1", "p.md@x", models.PromptChange{OldPath: "p.md", NewPath: "p.md@x", OldVersion: 1, NewVersion: 0}},
		{"path change", "prompts/draft.md@3", "prompts/post.md@3", models.PromptChange{OldPath: "prompts/draft.md", NewPath: "prompts/post.md", OldVersion: 3, NewVersion: 3}},
		{"two at signs use the last (EC18)", "base.md@1", "a@3@4", models.PromptChange{OldPath: "base.md", NewPath: "a@3", OldVersion: 1, NewVersion: 4}},
		{"at sign with nothing after it (EC18)", "base.md@1", "a@", models.PromptChange{OldPath: "base.md", NewPath: "a@", OldVersion: 1, NewVersion: 0}},
		{"negative version (EC18)", "base.md@1", "a@-1", models.PromptChange{OldPath: "base.md", NewPath: "a@-1", OldVersion: 1, NewVersion: 0}},
		{"leading zeros are still a whole number (EC18)", "base.md@1", "a@007", models.PromptChange{OldPath: "base.md", NewPath: "a", OldVersion: 1, NewVersion: 7}},
		{"version too large for an int (EC18)", "base.md@1", "a@99999999999999999999", models.PromptChange{OldPath: "base.md", NewPath: "a@99999999999999999999", OldVersion: 1, NewVersion: 0}},
		{"only a version (EC18)", "base.md@1", "@2", models.PromptChange{OldPath: "base.md", NewPath: "", OldVersion: 1, NewVersion: 2}},
		{"prompt removed (EC18)", "base.md@1", "", models.PromptChange{OldPath: "base.md", NewPath: "", OldVersion: 1, NewVersion: 0}},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := NewSpecDiffService()
			oldSpec, newSpec := specDiffPair(t,
				func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Prompt = testCase.oldPrompt },
				func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Prompt = testCase.newPrompt })

			diff := service.Diff(oldSpec, newSpec)

			expected := testCase.expectedChange
			expected.NodeID = "draft"
			if !reflect.DeepEqual(diff.PromptChanges, []models.PromptChange{expected}) {
				t.Errorf("expected prompt changes [%+v], got %+v", expected, diff.PromptChanges)
			}
		})
	}
}

// T07
func TestDiffRecordsModelAndConnectorChanges(t *testing.T) {
	t.Run("model change", func(t *testing.T) {
		service := NewSpecDiffService()
		oldSpec, newSpec := specDiffPair(t, nil, func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "draft").Model = "tier:smart" })

		diff := service.Diff(oldSpec, newSpec)

		expected := []models.ModelChange{{NodeID: "draft", Old: "tier:fast", New: "tier:smart"}}
		if !reflect.DeepEqual(diff.ModelChanges, expected) {
			t.Errorf("expected model changes %+v, got %+v", expected, diff.ModelChanges)
		}
	})

	testCases := []struct {
		name            string
		nodeID          string
		oldUses         string
		newUses         string
		expectedOldName string
		expectedNewName string
	}{
		{name: "connector names come from mcp:<connector>/<operation>", nodeID: "next_post", oldUses: "mcp:google-sheets/read_rows", newUses: "mcp:airtable/list_records", expectedOldName: "google-sheets", expectedNewName: "airtable"},
		{name: "a value without mcp: is kept whole", nodeID: "next_post", oldUses: "mcp:google-sheets/read_rows", newUses: "http:get", expectedOldName: "google-sheets", expectedNewName: "http:get"},
		{name: "blank uses gives a blank connector (EC17)", nodeID: "guard", oldUses: "", newUses: "mcp:x/check", expectedOldName: "", expectedNewName: "x"},
		{name: "mcp: without a slash is kept whole (EC17)", nodeID: "next_post", oldUses: "mcp:google-sheets/read_rows", newUses: "mcp:x", expectedOldName: "google-sheets", expectedNewName: "mcp:x"},
		{name: "mcp: with an empty connector is kept whole (EC17)", nodeID: "next_post", oldUses: "mcp:google-sheets/read_rows", newUses: "mcp:/op", expectedOldName: "google-sheets", expectedNewName: "mcp:/op"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := NewSpecDiffService()
			oldSpec, newSpec := specDiffPair(t,
				func(spec *models.WorkflowSpec) { specDiffNode(t, spec, testCase.nodeID).Uses = testCase.oldUses },
				func(spec *models.WorkflowSpec) { specDiffNode(t, spec, testCase.nodeID).Uses = testCase.newUses })

			diff := service.Diff(oldSpec, newSpec)

			expected := []models.ConnectorChange{{
				NodeID: testCase.nodeID, OldUses: testCase.oldUses, NewUses: testCase.newUses,
				OldConnector: testCase.expectedOldName, NewConnector: testCase.expectedNewName,
			}}
			if !reflect.DeepEqual(diff.ConnectorChanges, expected) {
				t.Errorf("expected connector changes %+v, got %+v", expected, diff.ConnectorChanges)
			}
		})
	}
}

// specDiffFixtureSummaries is every node of x_posting_valid.yaml as the diff summarises it.
func specDiffFixtureSummaries() []models.NodeSummary {
	return []models.NodeSummary{
		{ID: "next_post", Kind: "action", Effects: "read"},
		{ID: "draft", Kind: "llm", Effects: "none"},
		{ID: "guard", Kind: "check", Effects: "none"},
		{ID: "approve", Kind: "human", Effects: "none"},
		{ID: "publish", Kind: "action", Effects: "external_write"},
		{ID: "record", Kind: "action", Effects: "write"},
	}
}

// specDiffFixtureEdges is every edge of x_posting_valid.yaml in file order.
func specDiffFixtureEdges() [][2]string {
	return [][2]string{{"next_post", "draft"}, {"draft", "guard"}, {"guard", "approve"}, {"approve", "publish"}, {"publish", "record"}}
}

// T08
func TestDiffTreatsNilSpecsAsEmpty(t *testing.T) {
	t.Run("old nil: every node is added (E17)", func(t *testing.T) {
		service := NewSpecDiffService()

		diff := service.Diff(nil, loadTestdataSpec(t, specDiffValidFixture))

		if !reflect.DeepEqual(diff.AddedNodes, specDiffFixtureSummaries()) {
			t.Errorf("expected every node added, got %+v", diff.AddedNodes)
		}
		if !reflect.DeepEqual(diff.AddedEdges, specDiffFixtureEdges()) {
			t.Errorf("expected every edge added, got %+v", diff.AddedEdges)
		}
		if len(diff.RemovedNodes) != 0 || len(diff.RemovedEdges) != 0 || len(diff.ChangedNodes) != 0 {
			t.Errorf("expected nothing removed or changed, got %+v", diff)
		}
	})

	t.Run("new nil: every node is removed", func(t *testing.T) {
		service := NewSpecDiffService()

		diff := service.Diff(loadTestdataSpec(t, specDiffValidFixture), nil)

		if !reflect.DeepEqual(diff.RemovedNodes, specDiffFixtureSummaries()) {
			t.Errorf("expected every node removed, got %+v", diff.RemovedNodes)
		}
		if !reflect.DeepEqual(diff.RemovedEdges, specDiffFixtureEdges()) {
			t.Errorf("expected every edge removed, got %+v", diff.RemovedEdges)
		}
		if len(diff.AddedNodes) != 0 || len(diff.AddedEdges) != 0 || len(diff.ChangedNodes) != 0 {
			t.Errorf("expected nothing added or changed, got %+v", diff)
		}
	})

	t.Run("both nil: empty diff (E18)", func(t *testing.T) {
		service := NewSpecDiffService()

		diff := service.Diff(nil, nil)

		specDiffAssertEqual(t, diff, specDiffEmpty())
		if !SpecDiffIsEmpty(diff) {
			t.Error("expected SpecDiffIsEmpty to be true")
		}
	})
}

// specDiffUnsortedSpec loads the fixture and puts every set-like list out of sorted order.
func specDiffUnsortedSpec(t *testing.T) *models.WorkflowSpec {
	t.Helper()

	spec := loadTestdataSpec(t, specDiffValidFixture)
	specDiffNode(t, spec, "draft").Tools = []string{"Read", "Grep"}
	specDiffNode(t, spec, "publish").Covers = []string{"SC2", "SC1"}
	specDiffNode(t, spec, "publish").DataEgress = []string{"upload.x.com", "api.x.com"}
	postRow := spec.Schemas["PostRow"]
	postRow.Required = []string{"text", "row_id", "status", "scheduled_for"}
	spec.Schemas["PostRow"] = postRow
	spec.Schemas["Nested"] = specDiffNestedSchema("name", "handle")
	return spec
}

// T09
func TestDiffDoesNotChangeItsInputs(t *testing.T) {
	service := NewSpecDiffService()
	oldSpec := specDiffUnsortedSpec(t)
	newSpec := specDiffUnsortedSpec(t)
	specDiffNode(t, newSpec, "draft").Prompt = "prompts/draft.md@4"
	specDiffNode(t, newSpec, "draft").Tools = []string{"Write", "Read", "Grep"}
	specDiffNode(t, newSpec, "guard").Rules = []string{"banned_terms", "no_duplicate_last_30d"}
	newSpec.Secrets = []string{"Z_TOKEN", "X_API_TOKEN", "GOOGLE_SHEETS_TOKEN"}
	oldSnapshot := specDiffUnsortedSpec(t)
	newSnapshot := specDiffUnsortedSpec(t)
	specDiffNode(t, newSnapshot, "draft").Prompt = "prompts/draft.md@4"
	specDiffNode(t, newSnapshot, "draft").Tools = []string{"Write", "Read", "Grep"}
	specDiffNode(t, newSnapshot, "guard").Rules = []string{"banned_terms", "no_duplicate_last_30d"}
	newSnapshot.Secrets = []string{"Z_TOKEN", "X_API_TOKEN", "GOOGLE_SHEETS_TOKEN"}

	firstDiff := service.Diff(oldSpec, newSpec)
	secondDiff := service.Diff(oldSpec, newSpec)
	sameSpecDiff := service.Diff(oldSpec, oldSpec)
	service.Impact(firstDiff, newSpec)

	if !reflect.DeepEqual(oldSpec, oldSnapshot) {
		t.Error("Diff changed the old spec")
	}
	if !reflect.DeepEqual(newSpec, newSnapshot) {
		t.Error("Diff or Impact changed the new spec")
	}
	if !reflect.DeepEqual(firstDiff, secondDiff) {
		t.Errorf("two calls gave different diffs:\n%+v\n%+v", firstDiff, secondDiff)
	}
	if !SpecDiffIsEmpty(sameSpecDiff) {
		t.Errorf("the same spec passed twice must give an empty diff, got %+v", sameSpecDiff)
	}
}

// T21
func TestNextVersionAppliesSemverResets(t *testing.T) {
	testCases := []struct {
		currentVersion  string
		bump            string
		expectedVersion string
	}{
		{"v1.2.3", models.VersionBumpMinor, "v1.3.0"},
		{"v1.2.3", models.VersionBumpPatch, "v1.2.4"},
		{"v1.2.3", models.VersionBumpNone, "v1.2.3"},
		{"v1.2.3", models.VersionBumpMajor, "v2.0.0"},
		{"v1.2.0", models.VersionBumpMajor, "v2.0.0"},
		{"v0.9.9", models.VersionBumpPatch, "v0.9.10"},
		{"v0.0.0", models.VersionBumpPatch, "v0.0.1"},
		{"v999999.999999.999998", models.VersionBumpPatch, "v999999.999999.999999"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.currentVersion+" "+testCase.bump, func(t *testing.T) {
			service := NewSpecDiffService()

			nextVersion, err := service.NextVersion(testCase.currentVersion, testCase.bump)

			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if nextVersion != testCase.expectedVersion {
				t.Errorf("expected %q, got %q", testCase.expectedVersion, nextVersion)
			}
		})
	}
}

// specDiffAssertInvalidInput checks that err is ErrInvalidInput for that field, with exit code 2.
func specDiffAssertInvalidInput(t *testing.T, err error, expectedField string) {
	t.Helper()

	var invalidInputError *sharederrors.ErrInvalidInput
	if !errors.As(err, &invalidInputError) {
		t.Fatalf("expected ErrInvalidInput, got %v", err)
	}
	if invalidInputError.Field != expectedField {
		t.Errorf("expected field %q, got %q", expectedField, invalidInputError.Field)
	}
	if invalidInputError.ExitCode() != sharederrors.ExitCodeInvalidInput {
		t.Errorf("expected exit code %d, got %d", sharederrors.ExitCodeInvalidInput, invalidInputError.ExitCode())
	}
}

// T22
func TestNextVersionRejectsBadVersionsAndBumps(t *testing.T) {
	testCases := []struct {
		name           string
		currentVersion string
		bump           string
		expectedField  string
	}{
		{"missing v (E23)", "1.2.3", models.VersionBumpMinor, "version"},
		{"two parts (E23)", "v1.2", models.VersionBumpMinor, "version"},
		{"leading zero (E23)", "v01.2.3", models.VersionBumpMinor, "version"},
		{"pre-release suffix (E23)", "v1.2.3-rc.1", models.VersionBumpMinor, "version"},
		{"part over 999999 (E23)", "v1000000.0.0", models.VersionBumpMinor, "version"},
		{"empty version (EC37)", "", models.VersionBumpMinor, "version"},
		{"leading space (EC37)", " v1.2.3", models.VersionBumpMinor, "version"},
		{"uppercase V (EC37)", "V1.2.3", models.VersionBumpMinor, "version"},
		{"four parts (EC37)", "v1.2.3.4", models.VersionBumpMinor, "version"},
		{"build suffix (EC37)", "v1.2.3+build", models.VersionBumpMinor, "version"},
		{"plus sign (EC37)", "v+1.2.3", models.VersionBumpMinor, "version"},
		{"negative part (EC37)", "v1.-2.3", models.VersionBumpMinor, "version"},
		{"unknown bump (E24)", "v1.2.3", "huge", "bump"},
		{"empty bump (EC37)", "v1.2.3", "", "bump"},
		{"uppercase bump (EC37)", "v1.2.3", "Major", "bump"},
		{"bump with a space (EC37)", "v1.2.3", " minor", "bump"},
		{"both bad: version is reported (EC37)", "1.2.3", "huge", "version"},
		{"bump none with a bad version (EC38)", "v01.0.0", models.VersionBumpNone, "version"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := NewSpecDiffService()

			nextVersion, err := service.NextVersion(testCase.currentVersion, testCase.bump)

			specDiffAssertInvalidInput(t, err, testCase.expectedField)
			if nextVersion != "" {
				t.Errorf("expected no version on error, got %q", nextVersion)
			}
		})
	}
}

// T24
func TestDiffTreatsMissingOptionalBlocksAsAbsent(t *testing.T) {
	testCases := []struct {
		name                string
		changeOld           func(spec *models.WorkflowSpec)
		changeNew           func(spec *models.WorkflowSpec)
		expectedNodeID      string
		expectedFields      []models.FieldChange
		expectedSpecChanges []models.FieldChange
	}{
		{
			name:           "human block added",
			changeOld:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Human = nil },
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Human = specDiffHumanGate() },
			expectedNodeID: "approve",
			expectedFields: []models.FieldChange{
				{Path: "human.when", Old: "", New: `"first_run"`},
				{Path: "human.channel", Old: "", New: `"email"`},
				{Path: "human.timeout", Old: "", New: `"4h"`},
			},
		},
		{
			name:           "human block removed",
			changeOld:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Human = specDiffHumanGate() },
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Human = nil },
			expectedNodeID: "approve",
			expectedFields: []models.FieldChange{
				{Path: "human.when", Old: `"first_run"`, New: ""},
				{Path: "human.channel", Old: `"email"`, New: ""},
				{Path: "human.timeout", Old: `"4h"`, New: ""},
			},
		},
		{
			name:      "empty human block equals no human block (EC06)",
			changeOld: func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Human = nil },
			changeNew: func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "approve").Human = &models.HumanGate{} },
		},
		{
			name:           "retry block added",
			changeOld:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "record").Retry = nil },
			expectedNodeID: "record",
			expectedFields: []models.FieldChange{{
				Path: "retry", Old: "",
				New: specDiffJSON(t, models.RetryPolicy{On: []string{"429", "5xx"}, Max: 3, Backoff: "exponential"}),
			}},
		},
		{
			name:      "empty retry block equals no retry block (EC06)",
			changeOld: func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "record").Retry = nil },
			changeNew: func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "record").Retry = &models.RetryPolicy{} },
		},
		{
			name:                "on_error block added",
			changeOld:           func(spec *models.WorkflowSpec) { spec.OnError = nil },
			expectedSpecChanges: []models.FieldChange{{Path: "on_error", Old: "", New: `{"notify":"intent.failure_policy"}`}},
		},
		{
			name:      "empty on_error block equals no on_error block (EC06)",
			changeOld: func(spec *models.WorkflowSpec) { spec.OnError = nil },
			changeNew: func(spec *models.WorkflowSpec) { spec.OnError = &models.SpecErrorPolicy{} },
		},
		{
			name:           "step_cap from absent (EC10)",
			changeNew:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "guard").StepCap = 5 },
			expectedNodeID: "guard",
			expectedFields: []models.FieldChange{{Path: "step_cap", Old: "", New: "5"}},
		},
		{
			name:           "step_cap back to absent (EC10)",
			changeOld:      func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "guard").StepCap = 5 },
			expectedNodeID: "guard",
			expectedFields: []models.FieldChange{{Path: "step_cap", Old: "5", New: ""}},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := NewSpecDiffService()
			oldSpec, newSpec := specDiffPair(t, nil, testCase.changeNew)
			if testCase.changeOld != nil {
				testCase.changeOld(oldSpec)
			}

			diff := service.Diff(oldSpec, newSpec)

			if testCase.expectedNodeID != "" {
				changedNode := specDiffOnlyChangedNode(t, diff, testCase.expectedNodeID)
				specDiffAssertFields(t, changedNode.Fields, testCase.expectedFields)
				return
			}
			if len(diff.ChangedNodes) != 0 {
				t.Errorf("expected no changed nodes, got %+v", diff.ChangedNodes)
			}
			specDiffAssertFields(t, diff.SpecChanges, testCase.expectedSpecChanges)
		})
	}
}

// specDiffHumanGate is a human block with plain values.
func specDiffHumanGate() *models.HumanGate {
	return &models.HumanGate{When: "first_run", Channel: "email", Timeout: "4h"}
}

// T25
func TestDiffTreatsBlankEffectsAsNone(t *testing.T) {
	t.Run("blank to none and none to blank are no change (EC11)", func(t *testing.T) {
		service := NewSpecDiffService()
		blankToNoneOld, blankToNoneNew := specDiffPair(t, nil, func(spec *models.WorkflowSpec) {
			specDiffNode(t, spec, "draft").Effects = models.NodeEffectNone
		})
		noneToBlankNew, noneToBlankOld := specDiffPair(t, nil, func(spec *models.WorkflowSpec) {
			specDiffNode(t, spec, "draft").Effects = models.NodeEffectNone
		})

		blankToNoneDiff := service.Diff(blankToNoneOld, blankToNoneNew)
		noneToBlankDiff := service.Diff(noneToBlankOld, noneToBlankNew)

		specDiffAssertEqual(t, blankToNoneDiff, specDiffEmpty())
		specDiffAssertEqual(t, noneToBlankDiff, specDiffEmpty())
	})

	t.Run("blank to read reports none as the old effects", func(t *testing.T) {
		service := NewSpecDiffService()
		oldSpec, newSpec := specDiffPair(t, nil, func(spec *models.WorkflowSpec) {
			specDiffNode(t, spec, "draft").Effects = models.NodeEffectRead
		})

		diff := service.Diff(oldSpec, newSpec)

		changedNode := specDiffOnlyChangedNode(t, diff, "draft")
		if changedNode.OldEffects != "none" || changedNode.NewEffects != "read" {
			t.Errorf("expected effects none → read, got %q → %q", changedNode.OldEffects, changedNode.NewEffects)
		}
		specDiffAssertFields(t, changedNode.Fields, []models.FieldChange{{Path: "effects", Old: `"none"`, New: `"read"`}})
	})
}

// T26
func TestDiffKeepsListOrderInsideRetryAndVerify(t *testing.T) {
	testCases := []struct {
		name         string
		nodeID       string
		prepareBoth  func(spec *models.WorkflowSpec) // nil when only the shared fixtures are set
		changeNew    func(spec *models.WorkflowSpec)
		expectedPath string
	}{
		{
			name: "retry.on reordered (EC07)", nodeID: "record", expectedPath: "retry",
			changeNew: func(spec *models.WorkflowSpec) { specDiffNode(t, spec, "record").Retry.On = []string{"5xx", "429"} },
		},
		{
			name: "verify.mutants reordered (EC08)", nodeID: "guard", expectedPath: "verify",
			changeNew: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "guard").Verify.Mutants = []string{"banned_term", "dead_link", "duplicate_post"}
			},
		},
		{
			name: "verify.fixtures reordered (EC08)", nodeID: "next_post", expectedPath: "verify",
			changeNew: func(spec *models.WorkflowSpec) {
				nextPost := specDiffNode(t, spec, "next_post")
				nextPost.Verify.Fixtures = []string{"tests/fixtures/b.csv", "tests/fixtures/a.csv"}
			},
		},
		{
			name: "verify with a NaN threshold on both sides still shows a fixtures change", nodeID: "next_post", expectedPath: "verify",
			prepareBoth: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "next_post").Verify.Thresholds = map[string]float64{"rubric_pass": math.NaN()}
			},
			changeNew: func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "next_post").Verify.Fixtures = []string{"tests/fixtures/c.csv"}
			},
		},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			service := NewSpecDiffService()
			prepareBoth := func(spec *models.WorkflowSpec) {
				specDiffNode(t, spec, "next_post").Verify.Fixtures = []string{"tests/fixtures/a.csv", "tests/fixtures/b.csv"}
				if testCase.prepareBoth != nil {
					testCase.prepareBoth(spec)
				}
			}
			oldSpec, newSpec := specDiffPair(t, prepareBoth, testCase.changeNew)

			diff := service.Diff(oldSpec, newSpec)

			changedNode := specDiffOnlyChangedNode(t, diff, testCase.nodeID)
			specDiffAssertFields(t, changedNode.Fields, []models.FieldChange{{Path: testCase.expectedPath, Old: specDiffAnyText, New: specDiffAnyText}})
		})
	}
}

// T28
func TestDiffAddsPromptModelAndConnectorChangesOnlyWhenThoseFieldsChange(t *testing.T) {
	service := NewSpecDiffService()
	oldSpec, newSpec := specDiffPair(t, nil, func(spec *models.WorkflowSpec) {
		specDiffNode(t, spec, "guard").Rules = []string{"banned_terms"}
		specDiffNode(t, spec, "draft").Verify.K = 3
		specDiffNode(t, spec, "publish").Timeout = "45s"
	})

	diff := service.Diff(oldSpec, newSpec)

	if diff.PromptChanges == nil || len(diff.PromptChanges) != 0 {
		t.Errorf("expected an empty, non-nil prompt change list, got %#v", diff.PromptChanges)
	}
	if diff.ModelChanges == nil || len(diff.ModelChanges) != 0 {
		t.Errorf("expected an empty, non-nil model change list, got %#v", diff.ModelChanges)
	}
	if diff.ConnectorChanges == nil || len(diff.ConnectorChanges) != 0 {
		t.Errorf("expected an empty, non-nil connector change list, got %#v", diff.ConnectorChanges)
	}
	if len(diff.ChangedNodes) != 3 {
		t.Errorf("expected three changed nodes, got %+v", diff.ChangedNodes)
	}
}

// T33
func TestSpecDiffIsEmptyCountsCallerSetFields(t *testing.T) {
	withAutonomy := specDiffEmpty()
	withAutonomy.AutonomyChange = &models.ValueChange{Old: "L1", New: "L2"}
	withClaims := specDiffEmpty()
	withClaims.ChangedClaims = []string{"C1"}
	withRemovedEdge := specDiffEmpty()
	withRemovedEdge.RemovedEdges = [][2]string{{"a", "b"}}
	withSpecChange := specDiffEmpty()
	withSpecChange.SpecChanges = []models.FieldChange{{Path: "intent", Old: `"a"`, New: `"b"`}}
	testCases := []struct {
		name          string
		diff          models.SpecDiff
		expectedEmpty bool
	}{
		{"zero value with nil lists", models.SpecDiff{}, true},
		{"empty lists", specDiffEmpty(), true},
		{"caller set an autonomy change", withAutonomy, false},
		{"caller set changed claims", withClaims, false},
		{"only a removed edge", withRemovedEdge, false},
		{"only a spec change", withSpecChange, false},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			isEmpty := SpecDiffIsEmpty(testCase.diff)

			if isEmpty != testCase.expectedEmpty {
				t.Errorf("expected SpecDiffIsEmpty %v, got %v", testCase.expectedEmpty, isEmpty)
			}
		})
	}
}

// T37
func TestNextVersionRefusesABumpPastTheLimit(t *testing.T) {
	testCases := []struct {
		currentVersion string
		bump           string
	}{
		{"v999999.0.0", models.VersionBumpMajor},
		{"v1.999999.0", models.VersionBumpMinor},
		{"v1.2.999999", models.VersionBumpPatch},
	}
	for _, testCase := range testCases {
		t.Run(testCase.currentVersion+" "+testCase.bump, func(t *testing.T) {
			service := NewSpecDiffService()

			nextVersion, err := service.NextVersion(testCase.currentVersion, testCase.bump)

			specDiffAssertInvalidInput(t, err, "version")
			if nextVersion != "" {
				t.Errorf("expected no version on error, got %q", nextVersion)
			}
		})
	}
}
