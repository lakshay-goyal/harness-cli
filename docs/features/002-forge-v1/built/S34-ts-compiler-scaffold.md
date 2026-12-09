# S34 built: TypeScript compiler scaffold (`forge compile`)

`forge compile` turns `spec.yaml` (in `FORGE_DIR`) plus the intent into a TypeScript project in the project folder
(`FORGE_PROJECT_DIR`) or `--out`, then checks it with Node. The command, the service and the target exist and are
tested, but they are **not wired** yet: `internal/app/app.go` and `internal/cli/root_command.go` belong to
wire-wave-4, which registers `newCompileCommand` with the §4.10 wiring and adds the e2e rows T43–T44.

## Command
| command | flags | output | exit codes |
|---|---|---|---|
| `forge compile` (no arguments) | `--target` (default `typescript`), `--out` (default the project folder) | 3-line summary on stdout | 0 · 1 render/write · 2 target, `--out`, spec invalid or unsupported, extra argument · 3 spec or intent missing · 6 `--check` failed · 9 node missing, too old or unreadable |

```
Compiled spec x-scheduled-posts to typescript in /home/user/my-x-scheduler
  files:  41 (templated 38, LLM-owned 3, kept 0)
  check:  node v22.18.0 loaded src/main.ts (5 nodes)
```

## Files, by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/compile.go` | `CompileTargetTypeScript`, `CompileResult` (plus `SpecID`, `NodeCount` for the summary) |
| errors | `internal/apperrors/compile_errors.go` | the 9 errors of §4.2; `ErrCompileCheckFailed` unwraps to exit 6 (its field is called `ExitCode`) |
| config | `internal/config/node_config.go` | `FORGE_NODE_COMMAND` (blank → `node`, NUL or line break → exit 2), `NodeCheckTimeout` 60 s |
| adapter | `internal/adapters/node_runner.go` | `NodeRunner` on S18's `ProcessRunner`: `Run`, `CheckVersion` (10 s) |
| assets | `internal/assets/typescript_template_assets.go` | `TypeScriptTemplateFiles` embeds `typescript/project` and `typescript/nodes` |
| assets | `internal/assets/typescript/project/**` | `package.json.tmpl`, `tsconfig.json`, `connectors.example.json.tmpl`, `src/main.ts`, `src/workflow.ts.tmpl`, `src/schemas.ts.tmpl`, the verbatim harness `src/forge/*.ts`, and the project tests (`tests/forge/*`) |
| assets | `internal/assets/typescript/nodes/<kind>/**` | one `node.ts.tmpl` per kind (11), `body.ts.stub.tmpl` for llm/agent/transform/check/branch, `prompts/NODE_ID.md.stub.tmpl` for llm |
| service | `internal/services/template_renderer.go` | template discovery by walking, `<% %>` delimiters, `NODE_ID` paths, `.stub.tmpl`, runtime copy |
| service | `internal/services/typescript_target.go` | `NewTypeScriptTarget` and the target's `Compile` story (hash → order → data → render → collision check → kept stubs → write → result) |
| service | `internal/services/typescript_target_definitions.go` | canonical node `definition` JSON, `uses`/binding/key/retry/on_fail/time-zone mapping, Kahn's order |
| service | `internal/services/typescript_target_schemas.go` | `src/schemas.ts` types and closed JSON Schemas |
| service | `internal/services/compile_service.go`, `compile_service_guards.go` | `CompileService.Compile`: target → `--out` → node version → spec + CheckSpec → intent → target → `--check` → log |
| command | `internal/cli/compile_command.go` | `newCompileCommand(compileService)` |
| test data | `internal/services/testdata/golden/typescript/{x_posting,all_kinds}/` | goldens written by `go test ./internal/services/ -run Golden -update` |

## Rules worth knowing
- Node is checked **before** anything is read or written (`node --version` ≥ v22.18.0, pre-release suffix ignored), and
  `node src/main.ts --check` runs **after** writing (60 s). The first stdout line must be exactly
  `{"ok":true,"nodes":<n>,"spec_hash":"<hash>"}`; a timeout is exit 6 `timed out after 60s`, a cancel comes back unchanged.
- Every output is computed in memory first; collisions and unsupported spec parts stop the compile with nothing
  written. Files are written in byte order of path, each atomically; a failed write names its path.
- `.stub.tmpl` outputs (prompts and bodies) are LLM-owned: written only when absent and listed in `KeptFiles` when
  they exist, so a recompile never erases what `forge build` wrote.
- Spec text reaches TypeScript only as JSON (`encoding/json`); node ids must match `^[a-z][a-z0-9_]*$` because they
  become paths and identifiers.
- The node wrapper composes `withRetry` → `IdempotencyStore.performOnce` → `EffectGate.perform` → connector, mapping
  `ConnectorCallError` inside the effect, so a 4xx releases the key and a 5xx on an `unsafe` write stops with
  `IdempotencyError unresolved` instead of posting twice. The failing error's `code` (for example `unauthorized`)
  is carried to the span and `RunSummary.error_code` unchanged.

## Data on disk
| path | writer |
|---|---|
| `<project>/package.json`, `tsconfig.json`, `connectors.example.json`, `src/**`, `tests/forge/**` | `forge compile` (rewritten every time) |
| `<project>/prompts/<id>.md`, `src/nodes/<id>/body.ts` | `forge compile` only when absent; `forge build` (S46) after |
| `<project>/src/runtime/**` | copied from S26/S27 (no `*.test.ts`) |
| `<project>/.forge/runs/<run-id>/{run.json,trace.jsonl}`, `approvals/`, `store/<id>.jsonl`, `idempotency.jsonl` | the compiled project at run time |

`forge compile` changes no phase in `state.json` (D18).

## Tests
Go: manifest rows T01–T20 and T22–T59 green (T43–T44 are e2e rows handed to wire-wave-4). T42 compiles `all_kinds`
with the real runtime and runs `node src/main.ts --check` and `node --test "tests/**/*.test.ts"` (22 TypeScript test
cases, T37–T41, T45, T46) on Node 24.22: passed. **T21 is red (dispute)**: it forbids an ISO time in any output, but
the test fixture `tests/forge/fixtures/workflow_fixture.ts` that §4.5 says every project carries holds
`new Date("2026-12-09T09:00:00.000Z")`. Production code cannot change that file; the fixture (or T21's scan) needs a
fix by the test owner.

## How to try it
```bash
go test ./internal/services/ -run 'TypeScript|Compile|Golden|RealNode' -v
go test ./internal/services/ -run Golden -update   # after an intended template change; review the diff
```
After wire-wave-4: `forge compile` in a project with `spec.yaml` and `intent.yaml`, then `node src/main.ts --check`
or `npm test` in the project folder.
