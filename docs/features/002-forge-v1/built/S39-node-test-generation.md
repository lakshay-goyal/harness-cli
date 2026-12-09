# S39 · Node test generation (built)

**What it is.** A service that writes the L1 node tests of a workflow spec into a compiled TypeScript project
(PRD §10.2). Go writes one plan JSON per node. The plan goes into a three-import test file, and all test logic lives in
verbatim support modules that run on S34's real node wrapper with S27 fixture clients only. It adds no command, model,
DTO or exit code. S46 (`forge build`) will call it, and S42 runs the tests.

**Files by layer**
- `internal/assets/test_template_assets.go`: `NodeTestTemplateFiles` (`//go:embed all:typescript/tests/nodes`; the `all:`
  prefix is needed because `_trigger.test.ts.tmpl` starts with `_`) and `NodeTestTemplateDirectory`.
- `internal/assets/typescript/tests/nodes/`
  - `kinds/<kind>/tests/nodes/NODE_ID.test.ts.tmpl`, one per kind: action, transform, check, human, trigger, store, wait, map.
  - `workflow_trigger/tests/nodes/_trigger.test.ts.tmpl`.
  - `support/tests/nodes/support/`: `node_test_kit.ts` (plan types, `createTestContext`, `sampleFromSchema`,
    `randomFromSchema`, `validateAgainstSchema`, `checkPlanAsserts`, `loadCaseFile`), `action_tests.ts`
    (`expectedErrorPathOutcome`, `FaultAfterEffectGate`), `transform_tests.ts`, `check_tests.ts`, `human_tests.ts`,
    `trigger_tests.ts` and `control_tests.ts`.
- `internal/services/test_generation_service.go`: `TestGenerationService`, `NewTestGenerationService`,
  `NodeKindsWithTestFiles`, and the feature function `GenerateNodeTests`. Below it, in call order: the plan building
  and rendering helpers, the plan structs, `resolveFixtureEntry`, `parsePlanAssert`, `boundInputSchemas`, the eight
  generators (`newNodeTestGenerators`), and the trigger windows (`buildTriggerWindows`, `findZoneOffsetChanges`).
- `internal/services/test_generation_service_guards.go`: nil spec, store and templates, a template for every kind, the
  workflow trigger and the support modules, safe node ids, and when the workflow trigger gets its own test.
- Goldens: `internal/services/test_generation_service_golden/{x_posting,all_kinds}/` plus `files.txt`. Support files are
  compared with the embedded assets, so the goldens do not store them.

**Rules**
- Kinds with a test file: action, transform, check, human, trigger, store, wait and map. llm, agent, branch and unknown
  kinds get none. `_trigger.test.ts` is written only for a schedule or poll trigger when the spec has no trigger node.
- Node ids must match `^[a-z][a-z0-9_]*$`. Otherwise the result is `ErrInvalidInput` `spec` (exit 2).
- Everything is rendered in memory first. Two outputs on one path, or a template that fails, gives `ErrRenderingTemplate`
  (exit 1) and nothing is written. Writes go in byte order of path. A store failure gives `ErrWritingCompiledProject`
  naming the path (exit 1), logged with `path` and `error_code` only.
- Test and support files are always overwritten. Fixture stubs are written only when absent and are never overwritten.
- Asserts: only `out[.field]* ==|!= <literal>`. `ledger:` asserts are left out for S44. Every other form fails its test
  with the R08 text, so it is never skipped.
- Fixtures: a bare name (`^[a-z0-9][a-z0-9_-]{0,63}$`) or a clean path under `tests/fixtures/` ending `.json`. Anything
  else fails its test with the §4.4 text.
- `NewTestGenerationService` refuses a template tree with no template under `kinds/<kind>/` for any kind of
  `NodeKindsWithTestFiles()`, or nothing under `workflow_trigger/` or `support/`. The result is `ErrRenderingTemplate` naming
  the folder, so a wrongly wired file system fails at startup instead of generating no tests.
- Error-path outcomes follow the §4.7 table. A promise that resolves where the table expects a rejection fails. With
  `retry.max: 0`, a failure that `retry.on` lists (S34 fills in 429, 5xx and timeout when `on` is left out) rejects with
  S26's `RetryExhaustedError` after 1 call. Its `lastError` must be the mapped error of the "not retryable" column, with
  that column's status.
- An action definition without a connector or operation (S34 always sets both) gets one failing test,
  `action node <id> has no connector or operation`.
- Trigger expectations come from Go's `internal/cron` in the reference year 2027. There is one window 36 h either side of
  each UTC-offset change, plus 2027-01-31, 2027-02-27 and 2027-12-31 from local midnight. Each window stores its count and
  first 50 instants.
- A schedule or poll trigger without `tz` is tested in the zone S34 compiled into `src/workflow.ts`, which is the intent's
  `owner_timezone` (S34 R22). Go reads it from the `export const trigger: WorkflowTrigger = {…};` line in `out`. When
  `src/workflow.ts` or that line is missing, the zone stays blank and the trigger test fails with the blank-zone text. A
  file that cannot be read, or a trigger line that is not JSON, gives `ErrWritingCompiledProject` naming `src/workflow.ts`.
- Stale test files from a removed node are not deleted. Build cleanup belongs to S46.

**Data on disk (in the compiled project)**
- `tests/nodes/<node>.test.ts`, `tests/nodes/_trigger.test.ts`, and `tests/nodes/support/*.ts` (7 modules).
- `tests/fixtures/<node>/cases/<name>.json` and `tests/fixtures/<node>/mutants/<name>.json` stubs with `"inputs": null`. The
  user fills them in, and until then their tests fail.
- `tests/fixtures/<node>/recorded/<name>.json`: S27 recordings, never stubbed.

**How to try it**
```bash
go test ./internal/services/ -run 'Generator|ResolveFixture|ParsePlanAssert|BoundInputSchemas|Trigger|GenerateNodeTests|NodeKindsWithTestFiles|NodeTestsMatchGolden|GeneratedNodeTests|NodeTestTemplates' -count=1
go test ./internal/services/ -run 'WithRealNode' -v -count=1   # compiles all_kinds with S34 and runs node --test (skips without node ≥ 22.18)
go test ./internal/services/ -run 'TestNodeTestsMatchGolden' -update   # only when the output changes on purpose
```

**Wiring (later).** S45 builds `services.NewTestGenerationService(assets.NodeTestTemplateFiles, logger)` and passes it to S46.
No command is registered.
