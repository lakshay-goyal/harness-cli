package testutil

import "harness_cli/internal/models"

// LintLinearSpec returns a small passing spec, as a new struct on every call:
// read_rows (action, out Row) → draft (llm, in row: read_rows.out, out Draft) → publish (action, in text: draft.out.text).
// Row requires title; Draft requires text and has an optional link.
func LintLinearSpec() *models.WorkflowSpec {
	return &models.WorkflowSpec{
		Version: models.CurrentWorkflowSpecVersion,
		ID:      "lint-linear",
		Intent:  ".forge/intent.yaml",
		Trigger: models.SpecTrigger{Type: models.SpecTriggerManual},
		Schemas: map[string]models.JSONSchemaSubset{
			fixtureRowSchemaName: {
				Type:       fixtureObjectType,
				Required:   []string{fixtureTitleField},
				Properties: map[string]models.JSONSchemaSubset{fixtureTitleField: {Type: fixtureStringType}},
			},
			fixtureDraftSchemaName: {
				Type:     fixtureObjectType,
				Required: []string{fixtureTextField},
				Properties: map[string]models.JSONSchemaSubset{
					fixtureTextField: {Type: fixtureStringType},
					"link":           {Type: fixtureStringType},
				},
			},
		},
		Nodes: []models.SpecNode{
			{ID: fixtureReadRowsNodeID, Kind: models.NodeKindAction, Out: models.NodeOutput{Schema: fixtureRowSchemaName}},
			{ID: fixtureDraftNodeID, Kind: models.NodeKindLLM, In: map[string]string{"row": "read_rows.out"}, Out: models.NodeOutput{Schema: fixtureDraftSchemaName}},
			{ID: fixturePublishNodeID, Kind: models.NodeKindAction, In: map[string]string{fixtureTextField: "draft.out.text"}},
		},
		Edges: [][2]string{{fixtureReadRowsNodeID, fixtureDraftNodeID}, {fixtureDraftNodeID, fixturePublishNodeID}},
	}
}

// LintMapLoopSpec returns a passing spec whose only cycle passes through a map node, as a new struct on every call:
// read_rows (out Rows, an array of Row) → each_row (map, out Row) → draft (out Draft) → each_row.
func LintMapLoopSpec() *models.WorkflowSpec {
	rowSchema := models.JSONSchemaSubset{
		Type:       fixtureObjectType,
		Required:   []string{fixtureTitleField},
		Properties: map[string]models.JSONSchemaSubset{fixtureTitleField: {Type: fixtureStringType}},
	}
	return &models.WorkflowSpec{
		Version: models.CurrentWorkflowSpecVersion,
		ID:      "lint-map-loop",
		Intent:  ".forge/intent.yaml",
		Trigger: models.SpecTrigger{Type: models.SpecTriggerManual},
		Schemas: map[string]models.JSONSchemaSubset{
			"Rows":               {Type: "array", Items: &rowSchema},
			fixtureRowSchemaName: rowSchema,
			fixtureDraftSchemaName: {
				Type:       fixtureObjectType,
				Required:   []string{fixtureTextField},
				Properties: map[string]models.JSONSchemaSubset{fixtureTextField: {Type: fixtureStringType}},
			},
		},
		Nodes: []models.SpecNode{
			{ID: fixtureReadRowsNodeID, Kind: models.NodeKindAction, Out: models.NodeOutput{Schema: "Rows"}},
			{ID: fixtureEachRowNodeID, Kind: models.NodeKindMap, In: map[string]string{"rows": "read_rows.out"}, Out: models.NodeOutput{Schema: fixtureRowSchemaName}},
			{ID: fixtureDraftNodeID, Kind: models.NodeKindLLM, In: map[string]string{fixtureTitleField: "each_row.out.title"}, Out: models.NodeOutput{Schema: fixtureDraftSchemaName}},
		},
		Edges: [][2]string{{fixtureReadRowsNodeID, fixtureEachRowNodeID}, {fixtureEachRowNodeID, fixtureDraftNodeID}, {fixtureDraftNodeID, fixtureEachRowNodeID}},
	}
}
