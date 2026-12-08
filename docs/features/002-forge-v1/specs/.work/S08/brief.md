# S08 brief
Task row (08-workflow.md:31): S08 · agent-profiles-tool-gate · REQ-C04, REQ-SAFE03, REQ-SAFE04 · depends S02 · wave 1 · deep ·
Owns: internal/models/{agent_profile,tool_call}.go, internal/assets/profiles/*, internal/assets/profile_assets.go,
internal/repositories/profile_repository*, internal/services/{tool_gate_service,profile_service}*, internal/apperrors/profile_errors.go,
internal/testutil/profile_fakes.go (+ docs/features/002-forge-v1/built/S08-agent-profiles-tool-gate.md).

Cards (02-requirements.md): REQ-C04 (:60) one profile per phase, profile model + embedded defaults (PRD §5.2 agent-profiles, plan-mode).
REQ-SAFE03 (:47) phase-scoped permissions; researcher can't write code; builder can't make live external writes (PRD §14).
REQ-SAFE04 (:48) gate intercepts every external_write outside deploy; fails closed; policy error → deny (PRD §14).

Contracts (06-contracts.md §5 S08, lines 229-238): AgentProfile{Name, Model, SystemPromptFile, Mode plan|build|readonly, AllowedTools,
WriteAllowlist, ReadDenylist, MaxTurns, TokenBudget, ExternalWrites deny|capture|allow}; ToolCallRequest{Phase, ProfileName, ToolName,
InputJSON, TargetPath, EffectClass read|write|external_write|unknown}; ToolCallDecision{Allow, Capture, Reason};
ProfileRepository{FindProfile, ListProfiles}; ToolGateService{DecideToolCall never errors}. Overrides .forge/profiles/*.yaml.
§6 gate.decide_tool_call: ToolCallRequest → ToolCallDecision, timeout 5 s or error ⇒ deny (S09/S15 side).
S17 (06-contracts.md:292-295) consumes: ToolCallDecider{DecideToolCall}, NewCoreJudgeAdapter(core, judgeProfile models.AgentProfile).
Decisions: D01 yaml.v3 in repositories only; D08 default models; 05-architecture §8 safety 1,4,5; §5 judges never see builder sessions,
rubrics/held-out in .forge/judge outside builder read allowlist; §7 schema_version everywhere, YAML only in repositories.
SPEC-NOTES S08: researcher .forge/research/**; architect spec.yaml, variants/**; builder src/nodes/*/body.ts, prompts/**; builders can't
read .forge/judge/**, rubrics; decision-table test; unknown tool, outside allowlist, traversal/symlink, external_write outside deploy → capture, internal error → deny.
