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
			"Row": {
				Type:       "object",
				Required:   []string{"title"},
				Properties: map[string]models.JSONSchemaSubset{"title": {Type: "string"}},
			},
			"Draft": {
				Type:     "object",
				Required: []string{"text"},
				Properties: map[string]models.JSONSchemaSubset{
					"text": {Type: "string"},
					"link": {Type: "string"},
				},
			},
		},
		Nodes: []models.SpecNode{
			{ID: "read_rows", Kind: models.NodeKindAction, Out: models.NodeOutput{Schema: "Row"}},
			{ID: "draft", Kind: models.NodeKindLLM, In: map[string]string{"row": "read_rows.out"}, Out: models.NodeOutput{Schema: "Draft"}},
			{ID: "publish", Kind: models.NodeKindAction, In: map[string]string{"text": "draft.out.text"}},
		},
		Edges: [][2]string{{"read_rows", "draft"}, {"draft", "publish"}},
	}
}

// LintMapLoopSpec returns a passing spec whose only cycle passes through a map node, as a new struct on every call:
// read_rows (out Rows, an array of Row) → each_row (map, out Row) → draft (out Draft) → each_row.
func LintMapLoopSpec() *models.WorkflowSpec {
	rowSchema := models.JSONSchemaSubset{
		Type:       "object",
		Required:   []string{"title"},
		Properties: map[string]models.JSONSchemaSubset{"title": {Type: "string"}},
	}
	return &models.WorkflowSpec{
		Version: models.CurrentWorkflowSpecVersion,
		ID:      "lint-map-loop",
		Intent:  ".forge/intent.yaml",
		Trigger: models.SpecTrigger{Type: models.SpecTriggerManual},
		Schemas: map[string]models.JSONSchemaSubset{
			"Rows": {Type: "array", Items: &rowSchema},
			"Row":  rowSchema,
			"Draft": {
				Type:       "object",
				Required:   []string{"text"},
				Properties: map[string]models.JSONSchemaSubset{"text": {Type: "string"}},
			},
		},
		Nodes: []models.SpecNode{
			{ID: "read_rows", Kind: models.NodeKindAction, Out: models.NodeOutput{Schema: "Rows"}},
			{ID: "each_row", Kind: models.NodeKindMap, In: map[string]string{"rows": "read_rows.out"}, Out: models.NodeOutput{Schema: "Row"}},
			{ID: "draft", Kind: models.NodeKindLLM, In: map[string]string{"title": "each_row.out.title"}, Out: models.NodeOutput{Schema: "Draft"}},
		},
		Edges: [][2]string{{"read_rows", "each_row"}, {"each_row", "draft"}, {"draft", "each_row"}},
	}
}
