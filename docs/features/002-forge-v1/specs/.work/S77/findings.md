# S77 findings (code facts and the earlier-spec contracts S77 relies on)

## Current code (skeleton; reference domain `project`)
- internal/apperrors/exit_codes.go:6-12 — exit codes 0–4 exist today; 5–10 are added by S02 (06-contracts §3).
- internal/apperrors/exit_codes.go:16-27 — `ExitCodeFor` asks the error (`ExitCoder`); unknown errors → 1.
- internal/apperrors/error_interfaces.go:10,16 — `ExitCoder`, `ErrorCoder` interfaces every typed error implements.
- internal/apperrors/project_errors.go:5-37 — error shape to copy: struct, `NewErrXxx`, `Error()`, `ExitCode()`, `ErrorCode()`.
- internal/storage/file_store.go:15-21 — `FileStore{ReadFile, WriteFile, FileExists, RootDirectory}`; S02 adds
  `AppendFile`, `ListFiles`, `DeleteFile` (specs/S02-foundation-code-seams.md:23-27).
- internal/services/project_service.go:39-64 — service shape: constructor with repository, logger, clock; log Error and
  return a typed error on failure; Info on success.
- internal/repositories/project_repository.go:31-65 — repository shape over FileStore (Save/Find/Exists).
- internal/requests/init_project_request.go:24 — `Validate()` shape.
- internal/cli/init_command.go:16 — command shape (S02 refactors to take service interfaces).
- internal/testutil/testutil.go:17,22,31 — `FixedClock`, `DiscardLogger`, `FailingFileStore`.
- S02 R19 (specs/S02-foundation-code-seams.md:40) — `runCommandForTest(t, command, stdin, args...)`.

## TypeScript runtime (S26, S27)
- specs/S27-ts-runtime-effects.md:183-216 — `EffectGate`: modes `live|simulate`; `EffectGateOptions{mode, now,
  connector?, ledgerPath?, simulateResult?}`; reasons `unknown_mode|missing_connector|missing_ledger|not_a_write|
  invalid_request|connector_mismatch`; `EffectGateError` code `effect_gate_refused`.
- specs/S27-ts-runtime-effects.md:35-38 (R14–R17) — construction checks; simulate never calls a connector; reads are
  refused with `not_a_write`.
- specs/S27-ts-runtime-effects.md:427-429 (E17–E19) — `"Live"`, `""`, `"deploy"` are unknown modes (tests T28 table).
- specs/S27-ts-runtime-effects.md:271-284 — `ConnectorClient{name, call(operation, input, options?), close()}`,
  `ConnectorCallOptions{idempotencyKey?}`, `ConnectorCallError` kinds `status|timeout|malformed|tool_error|invalid_input`;
  messages never hold the response body or tool text (E32, :442).
- specs/S27-ts-runtime-effects.md:505 (T48) — boundary test scans only the six S27 files.
- specs/S26-ts-runtime-core.md:56,78 (R34, D18) — `ConnectorError.code` is `unauthorized` for 401 and 403, else
  `connector_error`; 401/403 are not retried.

## Compiled project (S34)
- specs/S34-ts-compiler-scaffold.md:28 (R07) — every file under `typescript/project/` is rendered (directory discovery),
  so `project/src/probe.ts` lands in every compiled project as `src/probe.ts`.
- specs/S34-ts-compiler-scaffold.md:77 (D17), :479-480 (T18, T19) — goldens in
  `internal/services/testdata/golden/typescript/{x_posting,all_kinds}/` hold every non-runtime file and `files.txt`;
  refreshed with `go test ./internal/services/ -run Golden -update`. `src/runtime/**` is not in goldens.
- specs/S34-ts-compiler-scaffold.md:484 (T23) — every rendered `.ts` must use strippable syntax; relative imports end in `.ts`.
- specs/S34-ts-compiler-scaffold.md:262-267 — `NodeDefinition{id, kind, effects, connector?, operation?, inputs, …}`;
  `ConnectorRegistry{get(name)}` (WorkflowError `connector_not_configured`).
- specs/S34-ts-compiler-scaffold.md:281-288 — `WorkflowError` codes incl. `missing_input`, `connector_not_configured`;
  `callMapped(operation)` maps `ConnectorCallError` (R29: status → S26 `ConnectorError`, timeout → `TimeoutError`,
  malformed → `MalformedResponseError`, tool_error/invalid_input unchanged).
- specs/S34-ts-compiler-scaffold.md:292 — `resolveInputs(definition, outputs)` throws `missing_input`.
- specs/S34-ts-compiler-scaffold.md:302 — `WorkflowModule{specHash, version, trigger, order, edges, nodes}`.
- specs/S34-ts-compiler-scaffold.md:319 — `loadLiveConnectors(projectDirectory, version)` reads `connectors.json` lazily.
- specs/S34-ts-compiler-scaffold.md:321 — per-kind rules: only `action` calls connectors; `trigger` → `{fired_at}`.
- specs/S34-ts-compiler-scaffold.md:356-371 (§4.9) — `main.ts` modes; `connectors.json` shape; no env passed to MCP servers.
- 06-contracts.md §5 S26/S27/S34 block — `NodeRunner.Run(ctx, NodeRunRequest{Directory, Arguments, Environment, Timeout})`
  → `NodeRunResult{ExitCode, Stdout, Stderr, Duration}`; non-zero exit is a result, start failure is an error.

## Deploy (S51), decorator (S65)
- specs/S51-deploy-local-cron.md:356-361 — `DeployService{Deploy(ctx, target), Undeploy, StartRun, DecideRun}`.
- specs/S51-deploy-local-cron.md:388-389 — `NewLiveRunID(now, randomSource)`; `LiveRunIDPattern`.
- specs/S51-deploy-local-cron.md:457,460 — `ErrCompiledWorkflowNotFound` (exit 3), `ErrRunSecretMissing` (exit 9, names only).
- specs/S51-deploy-local-cron.md:62-63 (R39, R40) — required secrets are env names, checked for presence only.
- specs/S51-deploy-local-cron.md:497,505-508 — `forge deploy` flags `--target`, `--json`; `newDeployCommand(deployService)`.
- specs/S65-research-staleness.md:45 (R23), :249-252 — decorator: check before `Deploy` only; other methods pass through.

## Update flow (S52, S63)
- specs/S52-spec-diff-impact.md:187, :252 — `ExtraCheckLiveReadProbe = "live_read_probe"` for class `connector_change`.
- specs/S52-spec-diff-impact.md:190-195, :210 — `ChangeFinding{Class, NodeID, Path, Detail}`; plan `ExtraChecks`.
- specs/S63-update-flow.md:47 (R16) — S63 appends `connector_change` findings per node for lock connector bumps.
- specs/S63-update-flow.md:111-127 — update status constants (no `probing`); in `internal/models/update_result.go` (not owned).
- specs/S63-update-flow.md:310-321 — `CandidateServices{…, SpecService, …}`, factory `OpenWorkspace`.
- specs/S63-update-flow.md:352-374 — `UpdateDependencies` (none may be nil, R42); `NewUpdateService`.
- specs/S63-update-flow.md:386-389 — stage order prepare → propose → plan → build → verify → shadow → accept → install;
  record saved at every status change; file split `update_service_*.go`.
- specs/S63-update-flow.md:68 (R30) — a failing stage before install: status `failed`, error code, archive, delete
  workspaces, live untouched, return the error.
- specs/S63-update-flow.md:297-299 — workspace copy lists: project `src/` files are copied; `connectors.json` is not.

## Secrets, spec
- 06-contracts.md S13 block — `SecretScanner.FindLiteralSecrets`, `RedactText(text, scanner)`; redacting slog handler.
- specs/S05-workflow-spec.md:95 — `WorkflowSpec.Secrets []string` env names only.
- specs/S05-workflow-spec.md:262-270 — `SpecService.GetSpec(path)` and errors.
- 06-contracts.md §5 S05 — `SpecNode{ID, Kind, Uses, Effects, …}`.
