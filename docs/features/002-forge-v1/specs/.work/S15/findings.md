# S15 findings (code and spec facts relied on; checked 2026-11-28)

- `sidecars/` does not exist (ls repo root) → S15 creates `sidecars/typescript/` from nothing; S09 creates `sidecars/protocol/`.
- `Makefile:25` `test` = Go only; `Makefile:47` NOT RUN wording `lint: NOT RUN (golangci-lint is not installed)`; `Makefile:49` verify list has no sidecar target (S02 adds `test-sidecars`).
- `.gitignore` has no `node_modules` entry → `sidecars/typescript/.gitignore`.
- `internal/testutil/testutil.go:14` FixedTime 2026-11-28 09:00 UTC → TS fake clock uses the same instant.
- `internal/config/config.go:16,22,26` FORGE_LOG_LEVEL default `warn`, values debug|info|warn|error → TS logger uses the same names.
- Local toolchain: node v24.22.0, python 3.14.6 (CI must not assume them).
- S07 §4.1 (specs/S07-core-adapter-contract.md:77-164): AgentRunRequest/AgentRunResult/Usage snake_case tags; json.RawMessage for output_schema / structured_output; StopReason consts; SDK result → Forge mapping table (:154-164).
- S07 §4.3 (:191-241): Event{at, run_id, type, data, schema_version=1}; 11 type consts; payload structs ToolCallData{tool_use_id, tool_name, input}, ToolResultData{tool_use_id, is_error, text}, GateDecisionData{tool_name, decision allow|deny|capture, reason}, AssistantTextData{text}, ErrorData{message, code}.
- S07 §4.4 (:262-265): the Go adapter adds run_started, one usage and run_finished itself; S07 D04 (:55) exactly one usage event per run, cost on run_finished.
- S08 §4 (specs/S08-agent-profiles-tool-gate.md:172-187): ToolCallRequest{phase, profile_name, tool_name, input_json, target_path?, effect_class?}; ToolCallDecision{allow, capture, rule, reason}; R10 (:33) blank phase → deny invalid_request.
- S08 R04 (:27): max_turns and token_budget must be > 0 in every profile.
- S09 work notes (.work/S09/cases.md): max line 8 MiB both directions, shutdown grace 2 s, integer ids from 1, Forge → sidecar request timeout 5 s, transcripts in sidecars/protocol/conformance/ (format owned by S09; spec not on disk yet).
- 06-contracts.md §6: methods, error codes -32001..-32004; §4 FORGE_SIDECAR_HOME.

## Update after S08/S09 were written (coordinator, 2026-11-28)
- S09 §4.1 (specs/S09-sidecar-protocol-go-client.md:62-73): 8 MiB lines; hello first, any other method before hello → -32600; params always object, unknown fields ignored; shutdown → `{}` + exit 0 within 2 s; gate wait ≤ 5 s; capture → tool does not run, model gets a stub; hello capabilities only for methods whose transcripts pass.
- S09 §4.2 (:75-92): hello params forge_version + protocol_version; agent.run params add phase, raw JSON as `output_schema_json`; result keys session_id, final_text, structured_output_json, usage, stop_reason with additionalProperties false (no num_turns); gate params run_id, phase, profile_name, tool_name, input_json, target_path, effect_class; decision allow, capture, rule, reason.
- S09 §4.3 (:94-101) error_codes.json; §4.5 (:168-195) transcript format with fake_core {events, tool_calls, result | error{code}}, steps from forge|sidecar, raw steps, $any_* placeholders; §4.6 (:197-208) 8 transcripts 01..08.
- S08 D12 (:60) Bash and Agent never in the catalog; D19 (:67) no bare allowedTools, never bypassPermissions, every call to the gate.
