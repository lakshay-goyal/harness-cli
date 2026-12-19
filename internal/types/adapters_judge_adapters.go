package types

import (
	"context"
	"encoding/json"
)

// JudgeAdapter asks an isolated judge for a verdict. It never sees builder sessions.
type JudgeAdapter interface {
	// Judge asks for one verdict on the request's rubric and materials.
	Judge(ctx context.Context, request JudgeRequest) (JudgeResult, error)
}

// JudgeRequest is one rubric, the materials to judge and the verdict schema.
type JudgeRequest struct {
	RunID string `json:"run_id"`
	// EventRunID is the run id the call's core events are saved under; blank means RunID (see AgentRunRequest).
	EventRunID       string          `json:"-"`
	RubricText       string          `json:"rubric_text"`
	MaterialsJSON    json.RawMessage `json:"materials"`
	OutputSchemaJSON json.RawMessage `json:"output_schema,omitempty"`
	Model            string          `json:"model"`
	// Role says what the call is for, such as "quote_verifier". It is only for the model_call event: no judge ever sees it.
	Role string `json:"-"`
	// TaskCard is the fixed task card prepended to the judge prompt. It is data for the task, never a model choice.
	TaskCard string `json:"-"`
	// ThinkingLevel is the level sent to a core judge; blank sends no thinking option.
	ThinkingLevel string `json:"-"`
	// ThinkingTokenLimit is the thinking token limit sent to a core judge (0 for off).
	ThinkingTokenLimit int `json:"-"`
}

// JudgePromptContext gives judge-using services the signed intent, fixed framework and difficulty they need for the
// task card and thinking level of a judge call. Both fields may be nil.
type JudgePromptContext struct {
	IntentService IntentService
	PhaseService  PhaseService
}

// JudgeResult is the verdict and which model family gave it.
type JudgeResult struct {
	VerdictJSON json.RawMessage `json:"verdict"`
	ModelFamily string          `json:"model_family"`
	FellBack    bool            `json:"fell_back"`
	Usage       Usage           `json:"usage"`
}

// What a judge or helper call is for: the role of its model_call event.
const (
	ModelRoleUsePolicy      = "use_policy"
	ModelRoleQuoteVerifier  = "quote_verifier"
	ModelRoleSpecReview     = "spec_review"
	ModelRoleEvalSet        = "eval_set_generator"
	ModelRoleLLMEval        = "llm_eval"
	ModelRoleTrajectoryEval = "trajectory_eval"
	ModelRoleHolisticJudge  = "holistic_judge"
	ModelRoleMonitor        = "monitor"
	ModelRoleInterviewer    = "interviewer"
	ModelRoleGapAnalysis    = "gap_analysis"
	ModelRoleClaimRecheck   = "claim_recheck"
	ModelRoleAdoptInference = "adopt_inference"
	ModelRoleChatSummary    = "chat_summary"
	ModelRoleChatReflection = "chat_reflection"
	ModelRoleComplexity     = "complexity_facts"
	ModelRoleResearchFacet  = "research_facet"
	ModelRoleDesign         = "design_architect"
	ModelRoleDesignRepair   = "design_repair"
	ModelRoleBuildNode      = "build_node"
	ModelRoleFrameworkPort  = "framework_port"
	ModelRoleFixLoop        = "fix_loop"
	ModelRoleBuildCause     = "build_cause"
	ModelRoleUpdate         = "update_architect"
	ModelRoleChat           = "chat_agent"
)
