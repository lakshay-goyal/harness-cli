# S58 brief · agent-sdk-target

Task row (08-workflow.md:83): S58 | agent-sdk-target | REQ-F14 | depends S05, S34 | wave 7 | standard |
Owns: int/services/agent_sdk_target*, int/assets/agentsdk/**, int/assets/agentsdk_assets.go, int/services/testdata/golden/agentsdk/**
Implicit (D16): int/apperrors/agent_sdk_target_errors.go, *.test.ts beside owned TS assets.
Same wave (cannot rely on): S53..S60, incl. S57 n8n target.

SPEC-NOTES: Agent SDK CompileTarget for agent-kind roots: TS project on the Claude Agent SDK with tool allowlist,
step cap, structured output; golden tests; SDK names from docs, cited.

REQ-F14 (02-requirements.md:28): §8 phase 3 · n8n JSON and Agent SDK compile targets · two more CompileTargets ·
golden-file tests per target. PRD 00-prd.md:378 "Agent SDK agent (an agent-kind root) | open-ended goals | v1.5";
PRD node kinds 00-prd.md:217 "agent | bounded sub-agent with a tool allowlist and step cap | trajectory eval: tool-use
correctness, step budget, no out-of-allowlist calls". PRD 00-prd.md:748 job-search "Ideal workflow (agent-kind root)".

Contracts: 06-contracts §1 `forge compile [--target typescript|n8n|agent-sdk] [--out dir]` (S34 command; S57/S58 targets);
§5 CompileTarget{Name(); Compile(spec, intent, out storage.FileStore) (models.CompileResult, error)} (S34, services);
05-architecture §3.7 "S34 owns CompileTarget; S57/S58 add targets; wiring registers them"; §3.8 templates discovered by dir.
Decisions: D07 (zero npm deps in tests; SDK loaded lazily live only), D12 (SDK names from docs), D16 (implicit owns).
S34 §4: CompileResult fields; errors ErrCompileSpecUnsupported(2) NodeID/Field/Reason, ErrRenderingTemplate(1),
ErrWritingCompiledProject(1); outputPathFor(templatePath, root, nodeID) (path, llmOwned); delims <% %>, missingkey=error;
.stub.tmpl written only when absent; D16 CompileService runs Node check only for target "typescript".
S15 D20 pins @anthropic-ai/claude-agent-sdk 0.3.332; S15 §4.5 option names (tools, maxTurns, outputFormat, permissionMode,
settingSources, hooks PreToolUse onFailure block, canUseTool, cwd, abortController, systemPrompt, model).
S05 §4.1 SpecNode fields Tools, StepCap, Out.Schema, Prompt, Model, Effects; agent requires tools, step_cap ≥ 1, effects.
S41 D03: step = one tool_call; max_turns also fails the cap. S41 Q01: trajectory source may come from S58.
