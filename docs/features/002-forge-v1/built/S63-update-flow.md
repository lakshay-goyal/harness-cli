# S63 built: Update flow (`forge update`)

A change to a deployed workflow goes through one path. The architect writes a whole new spec in a fresh session.
Forge builds, verifies and simulates that spec in a copy of the live project. It then runs the copy beside the
untouched live version in a shadow simulation. Only after that does it install the new version and start a canary.
`forge update --check` promotes the canary or rolls it back. `forge update --abort` stops an update.
`forge update --reinstall` puts back into production the version that `forge rollback` made live. When that version is
deployed already and only its Python packages are broken, it installs just those (feature 012). The live version
keeps serving the whole time.

## What was built
- `UpdateService` (constructor `NewUpdateService(UpdateDependencies)`, 19 dependencies, the first nil one is
  `ErrUpdateMisconfigured`). It has five methods, each one feature function that reads top to bottom:
  - `UpdateWithRequest(ctx, request, prompter)`, which is `forge update "<change>"`. It runs these stages:
    prepare (copy both workspaces), propose (architect, one repair), plan (S52), build (S46, then the forge.lock
    connector findings and the regression nodes), verify (S54, scoped to L1), shadow, and accept (question
    `update_accept` when S52's `reaccept` needs it). Then it installs (undeploy, mirror, `RecordVersion`, deploy)
    and saves the record as `canary`.
  - `Update(ctx, change, prompter)`: the contract method, trigger `user_request`.
  - `CheckUpdate(ctx)`. While the canary runs, it reports progress. A `tripped` monitor rolls the canary back.
    Once the deployment is `live`, it calls S56 `Promote`, and a refusal rolls back.
  - `AbortUpdate(ctx)`. For `canary`, `installing` and `recovery_failed` it rolls back with cause `user` (status
    `aborted`). For any other status it discards the update, and warns when the live version's Python cannot run it
    (feature 012).
  - `ReinstallLiveVersion(ctx)`. It restores the stored `spec.yaml`, `forge.lock` and `prompts/*`, then rebuilds,
    runs a full verify, records the simulate gate by `verifier`, and installs without `RecordVersion`.
- `ShadowRunService` (`NewShadowRunService(logger)`) and the pure `CompareShadowLedgers`.
- `UpdateWorkspaceRepository` (`NewUpdateWorkspaceRepository(forgeFileStore, projectFileStore)`).
- Command `forge update` with `--trigger`, `--detail`, `--claims`, `--check`, `--abort`, `--reinstall`, `--json`.
- **Not wired yet.** S68 (wire-wave-8) must do three things. First, build the repository, `NewShadowRunService`,
  a `CandidateServicesFactory` over two `LocalFileStore`s per workspace, and `NewUpdateService`. Second, register
  `newUpdateCommand(updateService)` in `root_command.go`. Third, add the e2e test T33 (spec §8).

## Files by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/update_result.go` | statuses, modes, causes, `UpdateRecord`, `UpdateWorkspace`, `ShadowComparison`, `UpdateResult` |
| errors | `internal/apperrors/update_errors.go` | the 24 errors of §4.7, plus `ErrUpdateVersionFileUnsafe` (exit 1) |
| repository | `internal/repositories/update_workspace_repository.go` | record load/save/archive, `CopyLive`, `InstallIntoLive`, `DeleteWorkspace`, `RestoreVersionFiles` |
| service | `internal/services/update_service.go` | ports (`CandidateServices`, `CandidateServicesFactory`), `UpdateRequest`, interface, constructor, the four feature functions, then every stage in call order |
| service | `internal/services/update_service_guards.go` | `ValidateUpdateRequest`, start guards, plan, canary and re-accept rules, the regression rule, the strict proposal decode and checks |
| service | `internal/services/shadow_run.go` | `RunShadow`, `CompareShadowLedgers`, `fixedClock` |
| command | `internal/cli/update_command.go` | `forge update`, `updateResultOutput` (the `--json` shape) |

The spec splits the service over `update_service_{ports,architect,plan,canary,reinstall}.go`. Those files were
merged into `update_service.go` and `update_service_guards.go`, as the beginner-first rule (D39) requires. Every
§4 name and signature is unchanged.

## Rules
- **One update at a time.** `updates/current/update.json` is saved as `preparing` before anything is copied. A
  second update gets `ErrUpdateInProgress` (exit 4).
- **Start checks** (nothing is written when they fail): the deployment must be `live` (exit 5); spec.yaml must
  hash to the deployment's `spec_hash` (exit 4); and the live version's `meta.json` must name the same hash. When
  only `meta.json` differs, the message ends with `run forge update --reinstall`.
- **The live project is touched only in install.** Before install, any failure or Ctrl-C ends the update as
  `failed`. The record goes to `updates/history/<id>.json` with the error code, and both workspaces are deleted.
- **Install, rollback and recovery ignore Ctrl-C** (`context.WithoutCancel`). A failed install step puts the
  baseline back and deploys it again (`ErrUpdateInstallFailed`). If that also fails, the status is
  `recovery_failed`, the workspaces are kept, and the message says to run `forge update --abort` (exit 1).
- **The architect** runs in a new session with no write allowlist. The change and the live spec go into data
  blocks whose closing tags are escaped. The output is decoded strictly (at most 1 MiB, no unknown field, nothing
  after it), then checked with `CheckSpec`. There is one repair in the same session, and at most 20 problems are
  reported (exit 7).
- **L1 scope** is S52's L1 nodes, plus every node whose forge.lock connector changed, plus every regression
  fixture's failed node that still exists. The list is in spec order and is never nil. A fixture passes only when
  its node was removed, or its L1 result is `pass` or `warn`. A fixture without a failed node fails.
- **Shadow.** The baseline and the candidate are simulated on `7d`, seed 1, with no faults, both from one fixed
  clock. The ledgers are compared by (time in UTC, node, connector, operation). A difference is expected only on
  an impacted, removed, lock or regression node.
- **Canary rollback** never calls S56 `Rollback` and never changes `versions/live.json`.
- The log has one Info `update stage` line per stage, a Warn on rollback and an Error on recovery failure. It never
  holds the change text, a prompt or a spec.

## Data on disk
- `updates/current/update.json` is the running record (2-space JSON).
- `updates/history/<update-id>.json` holds finished records.
- `updates/current/{baseline,candidate}/project/…` are the workspaces. Their Forge folder is at `…/project/.forge/`.
- `audit.jsonl` gets the entries `update_canary_started`, `update_promoted`, `update_rolled_back` and
  `update_reinstalled`.

## How to try it
The command is not registered until S68. Run the tests instead:
```bash
go test ./internal/services/ -run 'Update|Shadow|Reinstall|CheckUpdate|AbortUpdate|RollbackAndAbort' -count=1
go test ./internal/repositories/ -run UpdateWorkspaceRepository -count=1
go test ./internal/cli/ -run UpdateCommand -count=1
```

## Deviations and open items
- The service code lives in two files instead of six (D39).
- `ErrUpdateVersionFileUnsafe` was added. `RestoreVersionFiles` refuses any stored path that is not exactly
  `spec.yaml`, `forge.lock` or `prompts/<name>`, and it writes nothing when it refuses (T43).
- `DeleteWorkspace` refuses any path outside `updates/current/`, so a damaged record cannot delete live files.
- The verify report (and its HTML page) is added to the candidate's `Files`, so deleting the workspace removes it.
- `DeleteWorkspace` also sweeps the workspace folders (review F02). It deletes every file directly in the workspace
  Forge folder and its `research/`, `acceptance/`, `profiles/`, `judge/`, `judge/holistic/`, `regressions/`,
  `reports/` and `sessions/`, in the
  project folder and every §4.3 project folder, and in the per-node folders (`src/nodes/<id>/`, `evals/<id>/`,
  `tests/fixtures/<id>/`, and on the Forge side `judge/<id>/`, `judge/<id>/run/`, `evals/<id>/`) of the workspace's
  nodes. `CopyLive` runs the same sweep before copying, so files a rejected update generated can never reach a new
  candidate or the live project. For this, `UpdateWorkspace` gained `NodeIDs` (`node_ids`). `CopyLive` fills it with
  the live nodes, and the service adds the candidate spec's nodes after propose (or after the reinstall restore),
  before the build runs. A folder or node id that leads outside `updates/current/` is refused before anything is
  deleted.
- Simulation outputs (`sim/<run-id>/`) inside a workspace's Forge folder are not swept. The FileStore cannot list
  sub-folders, and the run ids are random. Nothing reads them after the update ends, and they
  never reach live, so only disk space is lost. Open item: a later spec may add a folder delete to `FileStore`.
- A cancel that arrives during the last stage (for example while the `update_accept` question waits) is caught at
  the start of install. The update fails with `ErrUpdateCancelled` and live stays untouched (review F03).
- A failed shadow keeps its comparison in the record, so the history shows the unexpected differences (review F04).
- A nil `Prompter` (an automated caller such as S55 or S65) is allowed. When the plan needs re-acceptance, the
  update fails with `ErrUpdateNotAccepted` (exit 7) before install, because nobody can say yes (review F05).
- Ctrl-C and signals (review F08): install, rollback and recovery ignore a cancelled context (D11). The binary does
  not yet turn SIGINT into a context cancel, because `cmd/forge` and `internal/cli/execute.go` belong to the wiring
  specs. Until S68 (or a later wiring spec) wraps the root context in `signal.NotifyContext`, a SIGINT kills the
  process. If that happens mid-install, `update.json` stays `installing`, and `forge update --abort` puts the
  baseline back and deploys it (R37).
- A rollback skips S51 `Undeploy` when the deployment is already `undeployed`, because S51 refuses to undeploy
  twice. This happens after a failed install or recovery.
- `CheckUpdate` treats S55's `ErrMonitorTripped` (returned together with the report) as the tripped result.
