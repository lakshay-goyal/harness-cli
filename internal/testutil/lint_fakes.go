package testutil

import "harness_cli/internal/models/designmodels"

// LintLinearSpec returns a small passing spec, as a new struct on every call:
// read_rows (action, out Row) → draft (llm, in row: read_rows.out, out Draft) → publish (action, in text: draft.out.text).
// Row requires title; Draft requires text and has an optional link.
func LintLinearSpec() *designmodels.WorkflowSpec {
	return &designmodels.WorkflowSpec{
		Version: designmodels.CurrentWorkflowSpecVersion,
		ID:      "lint-linear",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			fixtureRowSchemaName: {
				Type:       fixtureObjectType,
				Required:   []string{fixtureTitleField},
				Properties: map[string]designmodels.JSONSchemaSubset{fixtureTitleField: {Type: fixtureStringType}},
			},
			fixtureDraftSchemaName: {
				Type:     fixtureObjectType,
				Required: []string{fixtureTextField},
				Properties: map[string]designmodels.JSONSchemaSubset{
					fixtureTextField: {Type: fixtureStringType},
					"link":           {Type: fixtureStringType},
				},
			},
		},
		Nodes: []designmodels.SpecNode{
			{ID: fixtureReadRowsNodeID, Kind: designmodels.NodeKindAction, Out: designmodels.NodeOutput{Schema: fixtureRowSchemaName}},
			{ID: fixtureDraftNodeID, Kind: designmodels.NodeKindLLM, In: map[string]string{"row": "read_rows.out"}, Out: designmodels.NodeOutput{Schema: fixtureDraftSchemaName}},
			{ID: fixturePublishNodeID, Kind: designmodels.NodeKindAction, In: map[string]string{fixtureTextField: "draft.out.text"}},
		},
		Edges: [][2]string{{fixtureReadRowsNodeID, fixtureDraftNodeID}, {fixtureDraftNodeID, fixturePublishNodeID}},
	}
}

// LintMapLoopSpec returns a passing spec whose only cycle passes through a map node, as a new struct on every call:
// read_rows (out Rows, an array of Row) → each_row (map, out Row) → draft (out Draft) → each_row.
func LintMapLoopSpec() *designmodels.WorkflowSpec {
	rowSchema := designmodels.JSONSchemaSubset{
		Type:       fixtureObjectType,
		Required:   []string{fixtureTitleField},
		Properties: map[string]designmodels.JSONSchemaSubset{fixtureTitleField: {Type: fixtureStringType}},
	}
	return &designmodels.WorkflowSpec{
		Version: designmodels.CurrentWorkflowSpecVersion,
		ID:      "lint-map-loop",
		Intent:  ".forge/intent.yaml",
		Trigger: designmodels.SpecTrigger{Type: designmodels.SpecTriggerManual},
		Schemas: map[string]designmodels.JSONSchemaSubset{
			"Rows":               {Type: "array", Items: &rowSchema},
			fixtureRowSchemaName: rowSchema,
			fixtureDraftSchemaName: {
				Type:       fixtureObjectType,
				Required:   []string{fixtureTextField},
				Properties: map[string]designmodels.JSONSchemaSubset{fixtureTextField: {Type: fixtureStringType}},
			},
		},
		Nodes: []designmodels.SpecNode{
			{ID: fixtureReadRowsNodeID, Kind: designmodels.NodeKindAction, Out: designmodels.NodeOutput{Schema: "Rows"}},
			{ID: fixtureEachRowNodeID, Kind: designmodels.NodeKindMap, In: map[string]string{"rows": "read_rows.out"}, Out: designmodels.NodeOutput{Schema: fixtureRowSchemaName}},
			{ID: fixtureDraftNodeID, Kind: designmodels.NodeKindLLM, In: map[string]string{fixtureTitleField: "each_row.out.title"}, Out: designmodels.NodeOutput{Schema: fixtureDraftSchemaName}},
		},
		Edges: [][2]string{{fixtureReadRowsNodeID, fixtureEachRowNodeID}, {fixtureEachRowNodeID, fixtureDraftNodeID}, {fixtureDraftNodeID, fixtureEachRowNodeID}},
	}
}
