# S77 built: Live read probe

## What was built
- `forge probe [--node <id>]… [--json]`: makes the real read calls of the compiled workflow with the user's
  credentials, once per read node, to confirm auth and scopes before deploy. It never writes. It prints the result
  and exits 0 only when the probe `passed`; `failed`, `incomplete` and `no_read_nodes` exit 6.
- `forge deploy --probe` (on the command built by `newDeployCommandWithProbe`): probe first, deploy only after a passed
  probe. Without `--probe` the output is S51's, byte for byte. `--probe` on S51's `newDeployCommand` fails closed with
  exit 9 (`live_probe_unavailable`).
- Update flow: when S52's plan lists `live_read_probe`, a new stage `probing` runs after `shadowing` and before
  `accepting`. It probes the candidate workspace's read nodes of the `connector_change` findings (connectors from the
  live project). A probe error fails the update through S63's R30. Without a read node to probe it logs
  `live read probe not applicable` and goes on.
- TypeScript: effect-gate mode `probe` (refuses every write, may hold no connector or ledger), the runtime module
  `runtime/probe.ts`, and the project file `src/probe.ts` (rendered into every compiled project).

## Files by layer
| layer | file |
|---|---|
| runtime (TS) | `internal/assets/typescript/runtime/effect_gate.ts` (mode `probe`), `internal/assets/typescript/runtime/probe.ts` |
| project template | `internal/assets/typescript/project/src/probe.ts` (verbatim, §4.3) |
| model | `internal/models/live_probe.go` (`LiveProbeRecord`, statuses, triggers, `UpdateStatusProbing`, `LiveProbeTarget`, `ProbedDeployment`) |
| errors | `internal/apperrors/live_read_probe_errors.go` (11 errors of §4.5) |
| repository | `internal/repositories/live_probe_repository.go` |
| request | `internal/requests/probe_request.go` |
| service | `internal/services/live_probe_service.go`: interface, constructor, `ProbeLive`, `ProbeWorkspace`, the shared story `runProbe`, the deploy decorator `NewProbeCheckedDeployService` |
| guards | `internal/services/live_probe_service_guards.go`: dependency checks, `checkReadNodes`, `checkWorkspaceDirectory`, `checkProbeEntry`, `checkConnectorsFile`, `checkSecretNames`, the strict report decode (`decodeLiveProbeReport`, `overallLiveProbeStatus`), `lastStderrLine`, the problem list |
| update flow | `internal/services/update_service.go`: optional `UpdateDependencies.LiveProbeService`, the `probe` stage, `probeCandidate`, `probeNodeIDs` |
| DTO / mapper | `internal/dtos/live_probe_dto.go`, `internal/mappers/live_probe_mapper.go` |
| commands | `internal/cli/probe_command.go` (new), `internal/cli/deploy_command.go` (`--probe`, `newDeployCommandWithProbe`, `buildDeployCommand`) |
| goldens | `internal/services/testdata/golden/typescript/{x_posting,all_kinds}/` regenerated with `-update` (Q04): `files.txt` and `src/probe.ts` |

Per the beginner-first rule (D39) the spec's `live_probe_service_report.go`, `probe_checked_deploy.go` and
`update_service_probe.go` are merged into the service, guards and update service files. Every §4 name and signature is kept.

## Rules
- Only `action` nodes with effects `read` and a connector run; triggers only seed `{fired_at}`. Every other call goes to
  the probe gate, which refuses it (`write_refused`). One call per node, no retry.
- 401 is `auth_failed`, 403 `scope_missing`, a missing input `skipped`; anything else `error`. Only `passed` passes.
- Before node starts: `src/probe.ts` (exit 3), `connectors.json` in the live project (exit 3), every required secret
  set and not blank (exit 9, names only, sorted). A secret value is read only to test it is not blank.
- Go accepts a report only when the exit code (0 or 1), the strict JSON line, every §4.6 pattern and the recomputed
  status all agree; otherwise `live_probe_run_failed` (exit 9). The detail is only the last `forge probe: ` stderr
  line, cut to 200 characters and redacted. Cancel is exit 10, a timeout `timed_out`.
- Records and logs hold names and outcomes only: never inputs, outputs, error messages or secret values.

## Data on disk
`.forge/probes/<run-id>.json` (schema_version 1, written atomically). The TypeScript probe writes no file. The probe
takes no run lock and writes no deploy file.

## Wiring still needed (S85, wire-wave-12)
Build `repositories.NewLiveProbeRepository(forgeFileStore)` and `services.NewLiveProbeService(...)` (spec §8), wrap the
deploy chain outermost with `services.NewProbeCheckedDeployService`, register `newDeployCommandWithProbe(...)` in place
of `newDeployCommand(...)` and `newProbeCommand(liveProbeService)`, pass `LiveProbeService` in `UpdateDependencies`,
and add e2e rows T32–T35. This spec does not touch `app.go` or `root_command.go`.

## How to try it
```bash
cd internal/assets/typescript && node --test runtime/probe.test.ts runtime/effect_gate_probe.test.ts
go test ./internal/services/ -run 'LiveProbe|ProbeLive|ProbeWorkspace|DecodeLiveProbe|ProbeChecked|DeployWithProbe|UpdateRunsLiveProbe|UpdateSkipsLiveProbe|UpdateWithoutProbe|UpdateWithoutLiveProbeService|UpdateProbeNodeList|CompiledProjectProbe'
go test ./internal/cli/ -run 'ProbeCommand|DeployCommand'
```
After wiring: `forge probe`, `forge probe --node next_post --json`, `forge deploy --probe`.
