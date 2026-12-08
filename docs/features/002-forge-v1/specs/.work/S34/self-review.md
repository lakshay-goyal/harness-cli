# S34 self-review (spec-reviewer checklist + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §10 | a verification line ran node on the golden dir, which has no runtime copy (would always fail) | replaced by the T42 run, reported NOT RUN on skip |
| F02 | major | §4.6 | prompt stub rule was ambiguous for `prompt:` given as a path | prompt_file fixed to prompts/<id>.md; stub rule by `.md` suffix |
| F03 | minor | §7 T41 | TS test location vs where it can run | stated it runs only inside a compiled project (via T42) |
| F04 | minor | §9 Q01 | body.ts for check/branch refines 06 §7 "only llm/agent/transform" | S34 owns the §7 layout (06 §7 heading); kept as refinement + Q01 for S46 |
| F05 | minor | §8 | S35 (same wave) must export runSimulationCommand; S34 does not depend on it (main.ts exits 2 when missing) | stated in §8; to be relayed to S35 by the orchestrator |
Checks: Owns respected (no dtos/mappers/requests → Q02; shape checks are service guards like S14); hot spots untouched; deps S05/S18/S26/S27 (+ S04 via 06 §5, earlier wave) used only through their §4; 06 names kept (NodeRunner, NodeRunRequest/Result, CompileTarget, CompileResult, FORGE_NODE_COMMAND, ErrNodeNotInstalled exit 9); no goroutines; every R in §7; e2e rows handed to wire-wave-4.
VERDICT: pass (after F01, F02)
| F06 | major | §4.6/§4.9 | S35 seam (written later) differed from the guessed runSimulationCommand | aligned to runSimulationFromArguments + SimulationWorkflow via simulation_adapter.ts (D20), test T45 |
