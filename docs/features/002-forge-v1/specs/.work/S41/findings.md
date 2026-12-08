# S41 findings
- internal/apperrors/validation_errors.go:6-21 ErrInvalidInput (node_id). internal/apperrors/project_errors.go:23-37 not-found shape.
- internal/services/project_service.go:31-50 deps struct + New<Thing>; internal/apperrors/error_interfaces.go:10,16 ExitCoder/ErrorCoder.
- S07 §4.3 (S07 spec lines 196-236): EventType* consts; ToolCallData{ToolUseID, ToolName, Input}; ToolResultData{ToolUseID, IsError, Text};
  AssistantTextData{Text}; RunFinishedData{StopReason, NumTurns, Usage}; stop reasons completed|max_turns|budget|aborted|error (§5 S07).
- S05 §4.1 (S05 spec lines 107-150): SpecNode.Tools, StepCap (agent needs tools and step_cap ≥ 1, W19), Covers, Out.Schema, Verify.Thresholds (0..1, ASCII keys).
- S05 SpecService.GetSpec("") errors ErrSpecNotFound(3)/ErrLoadingSpec(1). S04 IntentRepository.FindIntent fs.ErrNotExist.
- S18 §4: judge RunID pattern ^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$; ErrJudge* exit 9; JudgeResult.FellBack.
- S21 §4: NodeResult, CheckFailure, CheckStatus*, CombineCheckStatuses (fail > error_infra > unknown > warn > pass).
- S22 (REFINEMENTS): default agent step estimate uses step_cap; S08 tool catalog 8 tools (gate rejects others) — agent node tools in spec are names only.
- S22 D15: errors in services/<x>_errors.go when Owns has no apperrors file.
