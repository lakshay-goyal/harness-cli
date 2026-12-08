# S34 review (fresh context, 2026-11-28)

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F1 | major | R28, §4.6, Q06, T39 | Idempotency key was `"sha256:" + hex(...)`; settled fact and S27 Q09 say hashes are bare lowercase hex. | Key is now bare 64-char lowercase hex; `idempotencyKeyFor` comment, Q06 and T39 updated. |
| F2 | major | R33, §4.4, T04 | `NodeCommandFailedError` was a typed error in `internal/adapters` (breaks D16). | Removed. `CheckVersion` returns `apperrors.ErrNodeVersionUnreadable` on a non-zero exit (signature `(string, error)` kept for S42/S43/S44/S40); T04, T28 updated. |
| F3 | major | §4.5, §5 #5, T37–T41, T45, §8 | Project TS tests stored as `tests/forge/*.test.ts` would be run in place by `make test-runtime` (S28 D07 runs every `*.test.ts` under internal/assets/typescript) and fail: they import `src/runtime/` and `src/workflow.ts`, which exist only in a compiled project. | Stored as `*.test.ts.tmpl` (no actions, render byte for byte); they run in a compiled project through T42. |
| F4 | major | §4.6 run_workflow / simulation_adapter, T45 | Seam: `runWorkflowOnce` swallows every node error into `failed`, so S35 R25 reasons `retry_exhausted` / `unresolved` (read by S44 E19) could never appear. | Added `NodeContextOptions.rethrowRuntimeErrors` (simulate only): non-`WorkflowError` errors are rethrown after the span and RunRecord are written; failed message = `<failed_node>: <error_code>`. T45 extended. |
| F5 | major | D20 | Simulation `stateDirectory` unspecified: RunRecords and `store` files could be written into the live `.forge/` state during a simulation. | D20: `stateDirectory` = the S35 run directory (folder of `context.runtime.traceFile`); T45 asserts it. |
| F6 | minor | §4.6 toSimulationTrigger, D20 | Trigger comment omitted `type`; coordinator asked both specs to state the seam facts alike. | Comment now says `{type, …}`; D20 states `simulationWorkflow`, `type`, `spec-<12 hex>` not semver. |
| F7 | minor | §4.9 | `runWorkflowOnce` says spans go to `runTracePath(state, runId)` while the sim gives `traceFile`; reader must infer live `traceFile = runTracePath`. | Left; consistent once live sets `traceFile` to that path. |
| F8 | minor | S35 seam | Simulating a webhook/manual workflow always refuses with `no_fire_times` (events `[]`). | Left: S36 D08 and S44 E11 map it to L3 `unknown`. |

Cross-spec:
- cross-spec: S36 must drop the stale §8 line "Extending `make test-runtime` to TypeScript tests outside `runtime/` (S43 flag): S45" — S28 D07 already did it; S34's project tests are `*.test.ts.tmpl` and run through S34 T42.
- cross-spec: S35 must wrap `performOnce` in `createKillAwareIdempotencyStore` (S34 uses only `performOnce`, S27 D04) — applied in S35's own review.

check_spec: ok

## Late cross-spec fixes
| item | section | change |
|---|---|---|
| connector error code into run output (R10 cross-spec) | R29, R35, D21, §4.9, E41, T46 | The failing error's `code` goes unchanged into the span `error_code` (S27 field) and `RunSummary.error_code`, so a connector 401/403 ends `unauthorized` (S26 R34). No mapping table in S34. S27's `RunRecord` is not changed (it has no code field). T46 is a TS test in `tests/forge/run_workflow.test.ts.tmpl`, keeping the `.test.ts.tmpl` layout. |

VERDICT: pass
