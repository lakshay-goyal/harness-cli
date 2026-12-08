# S17 brief · sidecar-core-adapter
Row (08-workflow.md:40): S17 | sidecar-core-adapter | REQ-C02, REQ-C03, REQ-SAFE03 | depends S07, S08, S09 | wave 2 | deep |
Owns `internal/adapters/{sidecar_core_adapter,core_adapter_factory}*` (+ built/S17 doc). No errors file, no config file.
SPEC-NOTES: sidecarCoreAdapter over sidecar.Client: map request/result, events → sink, gate.decide_tool_call via
ToolCallDecider (S08 service), fail closed, Fork, abort on ctx, token-budget stop, typed errors (9, 10);
core_adapter_factory choosing scripted/sidecar-ts/sidecar-py from FORGE_CORE and building ProcessSpec. Fake client in tests.
Cards: REQ-C02 (PRD §5.1 adapter keeps core swappable), REQ-C03 (Q02 polyglot sidecars), REQ-SAFE03 (PRD §14 phase-scoped permissions, gate fails closed).
Decisions: D02 (polyglot, FORGE_CORE), D04 (parallel safety), D06 (goroutines only sidecar/adapters/RunBounded, ADR 0005), D12 (SDK names cited).
06-contracts §5 S17: NewSidecarCoreAdapter(client sidecar.Client, decider ToolCallDecider) adapters.CoreAdapter; ToolCallDecider{DecideToolCall}.
§4 env: FORGE_CORE (S07), FORGE_CORE_SCRIPT, FORGE_SIDECAR_HOME, FORGE_SIDECAR_TIMEOUT (S09). §3 exit 9/10. §6 protocol.
Deps used: S07 §4.1 types, §4.3 events + payload structs, §4.4 NewScriptedCoreAdapter(path) (CoreAdapter, error), §4.6 CoreConfig,
§4.8 ErrCoreUpstream; S08 models.ToolCallRequest/Decision, Rule* consts, Profile* consts, testutil Allow/DenyAllToolCallDecider;
S09 §4.2 wire shapes (phase on agent.run, run_id on gate, _json suffix), §4.4 Client/Handlers/ProcessSpec/Start, §4.7 SidecarConfig, §4.8 errors.
Problem found: S09 Start fixes Handlers before a Client exists → 06 constructor cannot receive events → SidecarStarter param.
Problem found: AgentRunRequest has no Phase; wire needs phase → derive from profile (no profile maps to deploy).
Problem found: S09 agent.run result has no num_turns → NumTurns 0 (Q).
