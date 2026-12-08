# S35 review (fresh context, 2026-11-28)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| G1 | major | R20, §4.7, T16, §5 sample | `createKillAwareIdempotencyStore` wrapped only `begin`/`commit`; S34's wrapper uses only `performOnce` (S27 D04), whose inner begin/commit bypass the wrapper, so R20 ("no disk after a kill") did not hold for generated workflows. The sample workflow also used begin/commit directly. | `performOnce` now calls `requireAlive` first; R20 and T16 name it; the sample workflow uses `performOnce` around the gated effect (S34 order). |
| G2 | major | §4.3 main.ts snippet | Snippet passed `workflow` (in `main.ts` that is the `WorkflowModule`, which is not a `SimulationWorkflow`) through a static import; S34 R30 uses a dynamic import and `simulationWorkflow`. Coordinator asked both specs to state the seam alike. | Snippet now matches S34 R30; says `workflow` is only the parameter name. |
| G3 | minor | §4.2 `version`, `seed` comments | `"v0.1.0"` read as a format; seed comment said S34 puts it in `RetryPolicy.seed` directly. | Comments: version is `spec-<12 hex>` (not semver); S34 derives the per-node seed from it. |
| G4 | minor | R33 | Tests were said to run from `internal/assets/typescript/runtime`; S28 D07 runs `make test-runtime` from `internal/assets/typescript`. | R33: cwd-independent (`import.meta.url`), runs under S28's target. |
| G5 | minor | §8 | Seam facts (`simulationWorkflow`, `type`, version, S34 rethrowing runtime errors for R25) not stated. | Added to §8. |
| G6 | minor | R21 | After a kill, S34's `runWorkflowOnce` still writes the span and RunRecord (not gated calls) into the run directory. | Left: these are not ledger or idempotency lines; R29 determinism is unaffected. |

Seam check with S34 (REVIEW FLAG): names and files agree — `sim/simulation_types.ts` (`SimulationWorkflow`, `SimulationRunContext`, `SimulationRuntime`, `SimulationTrigger` with `type`, `FireOutcome`, `ApprovalQuestion`/`ApprovalDecision`), `sim/run_simulation.ts` (`runSimulationFromArguments(argv, workflow, io?)`), S34 `src/forge/simulation_adapter.ts` `toSimulationWorkflow`. S36 T14 confirms with real Node; nothing new for S36 from this spec.

check_spec: ok
VERDICT: pass
