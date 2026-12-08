# S39 review (fresh context, 2026-11-28)

Checked against S34 §4 (`outputPathFor`, `<% %>`, stub rule, `ErrRenderingTemplate`, `ErrWritingCompiledProject`,
`NodeContextOptions`, `createNodeContext`, `resolveInputs`, per-kind run rules), S27 (`simulationLedgerPath`,
`idempotencyStorePath`, `requestApproval`/`checkApproval` timeout R31–R32, performOnce R10–R12), S10 (`Parse`,
`LoadZone`, `NextFireTimes`, `CountFireTimes`), S44 R24/Q06 (`ledger:` asserts) and S46 R06/D15 (caller).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| K1 | major | R10 | Write contract test expected an idempotency key "starting `sha256:`"; the settled fact and S34 (fixed in its review) use bare 64-char lowercase hex. | R10 now expects 64 lowercase hex, no prefix. |
| K2 | major | R08 (REVIEW FLAG) | `ledger:` asserts (S44 R24) would have failed L1 as "assertion is not supported". | R08 leaves `ledger:` entries out of the plan; E35 and T05 added. |
| K3 | major | R14, R16, D08, §4.3 `loadCaseFile`, §8 (CROSS-SPEC) | `"inputs": null` intent unclear; D08/§8 said S46 fills stubs, but S46 D15/Q10 says the user does. | `null` kept on purpose as the unfilled sentinel; a filled file must hold a JSON object (`Record<string, unknown>`, S34 `run(context, inputs)`); `null`, arrays and other values fail naming the file (E36, T26). D08 and §8 now say the user fills them. |
| K4 | minor | §4.1 (S46 flag) | `GenerateNodeTests` did not say what `out` is rooted at, the path form, or which errors it returns. | Interface comment: store rooted at the compiled project, root-relative `/` paths sorted, safe to re-run, errors 2/1/1 only. Signature unchanged (matches S46 R06). |
| K5 | minor | §4.3 (TS tests flag) | Placement under S28's widened `make test-runtime` not stated. | Stated: no `*.test.ts` under `internal/assets/typescript/tests/nodes/` (templates are `.test.ts.tmpl`; support modules need `src/`); T23–T30 run them in a compiled project. |
| K6 | minor | R20 (REVIEW FLAG S34 runtime) | Checked: action returns the connector/EffectResult result, human uses `human.timeout_ms` via S27 `timeout_at`, store `{key, seen}` in `<state>/store/<id>.jsonl`, wait `clock.sleep(timeout_ms)`, map ≤ 1000 items `fan_out_too_large` — all match S34 §4.6. A `store` node with no `idempotency_key` has no defined key in S34. | Left: the store test fails closed in that case; noted for S34's builder. |

check_spec: ok

## Late cross-spec fixes
| item | section | change |
|---|---|---|
| export kinds with test files (optional cross-spec) | R25, D15, §4.1, §5 rows 6-7, T31 | Added exported `NodeKindsWithTestFiles() []string` (the eight R02 kinds, fixed order, new slice per call; a function so there is no global mutable state). T31 checks it equals the generators' `Kind()` set. Named differently from S46's `NodeKindHasL1Tests` so both compile in package `services`; S46 adopting it is a follow-up for S46's owner (not edited here). |

VERDICT: pass
