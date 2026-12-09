# S46 built: Build orchestrator (`forge build`, node by node, the builder writes only bodies and prompts)

`forge build` runs these steps in order: compile (S34), generate the node tests (S39), then go through the nodes in
spec order. For each body node (`llm`, `agent`, `transform`, `check`, `branch`) the builder agent returns a strict
`node_body` JSON answer. Forge checks that answer and writes `prompts/<id>.md` (llm only) and `src/nodes/<id>/body.ts`
itself. Then the node's L1 tests run (S42). The build stops at the first node that does not pass. When every node
passes, the project is compiled again as a load check, the verifier gate `build_compiled` is recorded and the build
phase is completed. A re-run reuses a body that already carries this spec's marker and still passes its tests.
The command, service, writer, mapper and DTO exist and are tested, but they are **not wired** yet.
`internal/app/app.go` and `internal/cli/root_command.go` belong to wire-wave-6 (S53). S53 builds the service with the
§8 wiring, registers `newBuildCommand(buildService)` and adds the e2e rows T26–T28.

## Command
| command | flags | output | exit codes |
|---|---|---|---|
| `forge build` (no arguments) | `--json` | the table below, or one `BuildDTO` | 0 built · 1 run id, body read/write · 2 settings, narrowed allowlist, extra argument · 3 spec/intent/profile missing · 5 phase out of order · 6 node failed L1, final load check failed · 7 inconclusive L1, builder turn limit · 9 builder failed or invalid twice, L1 infra, node missing, core upstream · 10 cancelled, aborted, budget |

```
Build of x-scheduled-posts (spec 3fa9c1d2e4b5)
  next_post  action     templated  L1 pass
  draft      llm        built      no L1    1 run  $0.42
  guard      check      built      L1 pass  1 run  $0.31
  approve    human      templated  L1 pass
  publish    action     templated  L1 pass
  record     store      templated  L1 pass
Files: 48 templated, 3 written by the builder · 6 test files
Builder cost this run: $0.73 · gate build_compiled approved
Next: forge verify
```
When the build stops, each failure is printed indented under its node (`    fail  <assertion>: <message>`). Later
nodes show `not started`, the gate line says `not approved` and there is no `Next:` line. The result is printed
first, then one `Error:` line. With `--json` the result is one indented `BuildDTO` and nothing else on stdout.

## Files, by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/build_result.go` | `BuildResult`, `NodeBuildRecord`, `NodeBodyOutput`, the build statuses and node actions |
| errors | `internal/apperrors/build_errors.go` | the 13 errors of §4.7 |
| asset | `internal/assets/schemas/node_body.schema.json`, `internal/assets/build_schema_assets.go` | `NodeBodySchemaJSON`, the strict answer schema (only `type`, `properties`, `required`, `additionalProperties`, `description`) |
| service | `internal/services/node_body_writer.go` | `NodeKindHasBody/Prompt/L1Tests`, `NodeBodyPath`, `NodePromptPath`, `BuilderMarkerLine`, `ParseNodeBodyOutput`, `MatchesWriteAllowlist`, `NodeBodyWriter` (`PathsFor`, `WriteNodeBody`, `CurrentBody`, `CurrentPrompt`) |
| service | `internal/services/build_service_prompt.go` | `NodePromptInput`, `BuildNodePrompt`. It is in its own file because S62 (fix loop) reuses it |
| service | `internal/services/build_service.go`, `build_service_guards.go` | `BuildService.Build` (the story), `NewBuildService`, `BuildDependencies`, `BuildSettings`; the guards decide settings, allowlist, read-only tools, stop reasons, L1 stops and the result status |
| dto | `internal/dtos/build_dto.go` | `BuildDTO`, `BuildNodeDTO` |
| mapper | `internal/mappers/build_mapper.go` | `ToBuildDTO`: two-decimal costs, `<assertion>: <message>` failures, control characters → `?` |
| command | `internal/cli/build_command.go` | `newBuildCommand(buildService)` |

## Rules worth knowing
- Order: settings (absolute `ProjectDirectory`, a `RandomSource`) → `StartPhase(build)` → spec, intent, `builder`
  profile, system prompt → every body/prompt path checked against the profile's `write_allowlist` (before compile)
  → compile → generate tests → node loop → compile again → `RecordGate(build_compiled)` → `CompletePhase(build)`.
- The builder gets only the profile's `Read`, `Glob` and `Grep` tools and a write allowlist of the node's own one or
  two paths. Forge writes the files with the atomic `FileStore.WriteFile`, prompt first, then the body.
- Every body starts with `// forge:builder node=<id> spec=<spec hash>`. Only an exact first line counts (no CRLF,
  no BOM). A marked body is reused if its L1 tests pass (kinds without L1 tests are reused at once). If they fail, it
  is rebuilt with the failures quoted.
- An answer that breaks a §4.3 rule gets exactly one retry, with the problem quoted in an `answer_problem` block. A
  second bad answer is exit 9 and nothing is written for that node.
- Stop reasons: `max_turns` 7, `budget` 10, `aborted` 10, `error` or an unknown reason 9. A core error is checked
  first: if the context is done it is a cancel (10); a typed error keeps its exit code; any other error is wrapped
  as exit 9.
- L1 statuses: `fail` blocks the phase (`node <id> failed L1: <assertion>`, exit 6). `unknown` and `skipped` block it
  with the first note (exit 7). `error_infra`, or an L1 result that does not hold exactly this node, is exit 9 with no
  block. `llm`, `agent` and `branch` nodes, and unknown kinds, get no L1 call.
- The result status follows the returned error's exit code: none → built, 6 → failed, 7 → blocked, 10 → cancelled,
  anything else → error. Every run's cost is added to the result; `AddBuildCost` is never called (the S07 event
  sink adds it).

## Data on disk (project folder)
| path | writer |
|---|---|
| `src/nodes/<id>/body.ts` (body kinds) | `forge build`, marked first line, overwrites the S34 stub |
| `prompts/<id>.md` (llm nodes) | `forge build`, before the body |
| everything else (templates, tests, fixtures, `.forge/state.json` gate) | S34, S39, S03, never written by S46 |

## How to try it (after S53 wires it)
```bash
forge build           # compile, build each body, L1 per node, gate build_compiled
forge build --json    # the same result as one BuildDTO
forge build           # again: marked bodies that still pass are "reused", 0 builder runs
```

## Tests
41 of 44 manifest rows are green: 41 Go tests in `internal/apperrors`, `internal/services`, `internal/mappers` and
`internal/cli`. T26–T28 are e2e rows handed to wire-wave-6 (S53, `tests/e2e/wave_06_e2e_test.go`). They were not
written here.

## Checks (`make verify`, second run: exit 0)
| check | result |
|---|---|
| fmt-check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test-race | passed on the second run. On the first run, `TestRedactTextHandlesLargeTexts` (secret scanner, not S46 code) went over its 30 s limit under `-race` (33–41 s, at load average 17–23 from the parallel wave-6 builds) |
| test-e2e | passed (existing e2e suite only) |
| test-sidecars | passed (TypeScript and Python) |
| test-runtime | passed |
| cover | passed (92.2%, minimum 60%) |
| lint | NOT RUN (golangci-lint is not installed) |
| e2e T26–T28 | NOT RUN (handed to S53, wire-wave-6) |
