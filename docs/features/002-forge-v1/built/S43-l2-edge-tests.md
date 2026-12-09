# S43 · L2 edge tests · what was built

No command and no wiring: S45 (wire-wave-5) connects `EdgeTestService` to S42's runner and the verify service.

## What it does
`RunEdgeTests(ctx)` loads the spec, then for every distinct edge in spec order:
1. runs a static Go schema-compatibility check (`CheckEdgeCompatibility`);
2. for data edges that did not fail, writes `tests/edges/<from>__<to>.test.ts` and runs it with `EdgeTestFileRunner`.
The TypeScript test runs the real producer, validates its output against its declared schema, feeds it to the real
consumer and validates the consumer output. Control edges (no binding) are `skipped` with a note; a spec with only
control edges gives layer `unknown`.

## Files by layer
- assets: `internal/assets/typescript/tests/edges/edge_harness.ts` (+ `edge_harness.test.ts`, not embedded),
  `edge.test.ts.tmpl`, `internal/assets/edge_template_assets.go`
- services: `schema_compatibility.go` (pure static check), `edge_test_service.go` (feature function `RunEdgeTests`
  and helpers), `edge_test_service_guards.go` (context and testable-edge guards)

## Rules
- `error_infra` (not `fail`) when node is missing, a file cannot be written, or the runner fails; the context error is returned unchanged.
- Spec text is JSON-encoded (`json.MarshalIndent`, so `<`, `>`, `&`, U+2028/9 are escaped) into the test file; never logged.
- Logs: one `l2 edge tests finished` info record and one warn per `error_infra` edge.

## Data on disk
`tests/edges/edge_harness.ts` (once per run) and one `tests/edges/<from>__<to>.test.ts` per tested edge. Stale files are left alone.

## Try it
```
go test ./internal/services/ ./internal/assets/ -run 'Edge|ParseOutputBinding|CheckEdgeCompatibility'
node --test internal/assets/typescript/tests/edges/edge_harness.test.ts
```

## Review fixes
- Node ids are checked against S05's `nodeIDPattern` before an edge is tested; an unsafe id fails the edge and no file is written.
- Bindings are parsed with S05's `bindingPattern` (no second regex).
- uri and email samples follow minLength and maxLength; date-time with a length rule stays unsatisfiable.
- The note `tested <n> data edges` counts only edges whose test file was run.

## Checks
- passed: fmt-check, vet, build, test, test-race, test-e2e, test-sidecars, test-runtime, cover (total 91.7% at review time)
- not run: lint (golangci-lint is not installed)
- not written here: T23 e2e (owned by S45)
