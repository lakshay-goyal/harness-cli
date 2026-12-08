package adapters

import (
	"encoding/json"
	"errors"
	"strings"
)

// The JSON shapes the sidecar core adapter sends and accepts (S09 §4.2). They use the wire's snake_case names,
// including the "_json" suffix, so they are kept apart from AgentRunRequest and AgentRunResult.

// agentRunParams are the params of agent.run.
type agentRunParams struct {
	RunID            string          `json:"run_id"`
	Phase            string          `json:"phase"`
	ProfileName      string          `json:"profile_name"`
	SystemPrompt     string          `json:"system_prompt,omitempty"`
	Prompt           string          `json:"prompt"`
	Model            string          `json:"model"`
	AllowedTools     []string        `json:"allowed_tools"`   // never null: [] when empty
	WriteAllowlist   []string        `json:"write_allowlist"` // never null: [] when empty
	MaxTurns         int             `json:"max_turns,omitempty"`
	TokenBudget      int             `json:"token_budget,omitempty"`
	OutputSchemaJSON json.RawMessage `json:"output_schema_json,omitempty"`
	ResumeSessionID  string          `json:"resume_session_id,omitempty"`
	WorkingDirectory string          `json:"working_directory"`
}

// agentRunWireResult is the result of agent.run, and the partial result a host puts in error.data.
type agentRunWireResult struct {
	SessionID            string          `json:"session_id"`
	FinalText            string          `json:"final_text"`
	StructuredOutputJSON json.RawMessage `json:"structured_output_json,omitempty"`
	Usage                Usage           `json:"usage"`
	StopReason           string          `json:"stop_reason"`
}

// errorWithData is the method S09's remote errors have, which returns the response's error.data.
type errorWithData interface {
	ErrorData() json.RawMessage
}

// agentForkParams are the params of agent.fork.
type agentForkParams struct {
	SessionID string `json:"session_id"`
}

// agentForkWireResult is the result of agent.fork.
type agentForkWireResult struct {
	SessionID string `json:"session_id"`
}

// agentAbortParams are the params of agent.abort.
type agentAbortParams struct {
	RunID string `json:"run_id"`
}

// agentAbortWireResult is the result of agent.abort. aborted false is not a failure.
type agentAbortWireResult struct {
	Aborted bool `json:"aborted"`
}

// agentEventParams are the params of an agent.event notification.
type agentEventParams struct {
	RunID string         `json:"run_id"`
	Event agentWireEvent `json:"event"`
}

// agentWireEvent is the event inside agent.event. The host's "at" is ignored: the event log stamps it.
type agentWireEvent struct {
	RunID string          `json:"run_id"`
	Type  string          `json:"type"`
	Data  json.RawMessage `json:"data"`
}

// gateRequestParams are the params of a gate.decide_tool_call request.
type gateRequestParams struct {
	RunID       string          `json:"run_id"`
	Phase       string          `json:"phase"`
	ProfileName string          `json:"profile_name"`
	ToolName    string          `json:"tool_name"`
	InputJSON   json.RawMessage `json:"input_json"`
	TargetPath  string          `json:"target_path,omitempty"`
	EffectClass string          `json:"effect_class,omitempty"`
}

// toAgentRunParams turns a run request into agent.run params. The phase comes from the profile, never from the caller.
func toAgentRunParams(request AgentRunRequest, phase string) agentRunParams {
	return agentRunParams{
		RunID:            request.RunID,
		Phase:            phase,
		ProfileName:      request.ProfileName,
		SystemPrompt:     request.SystemPrompt,
		Prompt:           request.Prompt,
		Model:            request.Model,
		AllowedTools:     emptyListWhenNil(request.AllowedTools),
		WriteAllowlist:   emptyListWhenNil(request.WriteAllowlist),
		MaxTurns:         request.MaxTurns,
		TokenBudget:      request.TokenBudget,
		OutputSchemaJSON: request.OutputSchemaJSON,
		ResumeSessionID:  request.ResumeSessionID,
		WorkingDirectory: request.WorkingDirectory,
	}
}

// toAgentRunResult turns a checked wire result into an AgentRunResult. A blank usage model takes the request's model.
func toAgentRunResult(wireResult agentRunWireResult, requestModel string) AgentRunResult {
	return AgentRunResult{
		SessionID:            wireResult.SessionID,
		FinalText:            wireResult.FinalText,
		StructuredOutputJSON: presentJSONOrNil(wireResult.StructuredOutputJSON),
		Usage:                usageWithModel(wireResult.Usage, requestModel),
		StopReason:           wireResult.StopReason,
	}
}

// partialResultFrom reads the partial result a host put in the error's data (-32002/-32003/-32004).
// It reports false when there is no data, the data cannot be read, or its session id or usage breaks the rules.
func partialResultFrom(callError error, requestModel string) (AgentRunResult, bool) {
	var dataError errorWithData
	if !errors.As(callError, &dataError) {
		return AgentRunResult{}, false
	}
	var wireResult agentRunWireResult
	if err := json.Unmarshal(dataError.ErrorData(), &wireResult); err != nil {
		return AgentRunResult{}, false
	}
	if partialResultProblem(wireResult) != "" {
		return AgentRunResult{}, false
	}
	return toAgentRunResult(wireResult, requestModel), true
}

// emptyListWhenNil returns an empty list for nil, so the wire gets [] instead of null.
func emptyListWhenNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// isMissingJSON reports whether raw JSON is absent or the literal null.
func isMissingJSON(rawJSON json.RawMessage) bool {
	trimmedJSON := strings.TrimSpace(string(rawJSON))
	return trimmedJSON == "" || trimmedJSON == "null"
}

// presentJSONOrNil returns nil for absent or null JSON, else the JSON unchanged.
func presentJSONOrNil(rawJSON json.RawMessage) json.RawMessage {
	if isMissingJSON(rawJSON) {
		return nil
	}
	return rawJSON
}
