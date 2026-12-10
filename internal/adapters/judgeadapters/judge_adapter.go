package judgeadapters

import (
	"context"
	"encoding/json"

	"harness_cli/internal/adapters/eventadapters"
)

// JudgeAdapter asks an isolated judge for a verdict. It never sees builder sessions.
type JudgeAdapter interface {
	// Judge asks for one verdict on the request's rubric and materials.
	Judge(ctx context.Context, request JudgeRequest) (JudgeResult, error)
}

// JudgeRequest is one rubric, the materials to judge and the verdict schema.
type JudgeRequest struct {
	RunID            string          `json:"run_id"`
	RubricText       string          `json:"rubric_text"`
	MaterialsJSON    json.RawMessage `json:"materials"`
	OutputSchemaJSON json.RawMessage `json:"output_schema,omitempty"`
	Model            string          `json:"model"`
}

// JudgeResult is the verdict and which model family gave it.
type JudgeResult struct {
	VerdictJSON json.RawMessage     `json:"verdict"`
	ModelFamily string              `json:"model_family"`
	FellBack    bool                `json:"fell_back"`
	Usage       eventadapters.Usage `json:"usage"`
}
