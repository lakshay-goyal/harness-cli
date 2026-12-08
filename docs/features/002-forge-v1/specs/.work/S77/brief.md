# S77 brief · live-read-probe

## Task row (08-workflow.md:104)
| S77 | live-read-probe | REQ-C18 | depends S27, S34, S51, S52, S63, S65 | wave 12 | deep |
Owns: `int/assets/typescript/runtime/{probe,effect_gate}*`, `int/assets/typescript/project/src/probe*`,
`int/services/{live_probe_service,probe_checked_deploy,update_service}*`, `int/models/live_probe.go`,
`int/repositories/live_probe_repository*`, `int/requests/probe_request*`, `int/dtos/live_probe_dto.go`,
`int/mappers/live_probe_mapper*`, `int/cli/{probe_command,deploy_command}*`.
Implicit (WRITER-BRIEF §7, D16): `internal/apperrors/live_read_probe_errors.go`, `*.test.ts` beside owned TS.

## Requirement card REQ-C18 (02-requirements.md:78)
§10.2 live read probe, §8.2 connector bump. Optional live read probe with the user's credentials: read-only calls
only, to confirm auth and scopes before deploy and after a connector version bump. Build: probe run of read nodes in
a mode where every write is refused; used by deploy (opt-in) and by the update flow's `live_read_probe` check.
Keep working: a write attempt in probe mode is refused and fails the probe; read node results recorded; update flow
runs the probe for a connector change.

## Gap brief (GAP-BRIEF.md:48-59) and wave rules (GAP-BRIEF.md:1-15)
- PRD 00-prd.md:614 "Live read probe (optional, with the user's credentials): read-only calls only, to confirm auth
  and scopes before deploy" (L1, action column of §10.2); :535 §8.2 "Connector version bump | L1 contract tests … ·
  live read probe | minor | No".
- S52 `ExtraCheckLiveReadProbe = "live_read_probe"` for `connector_change` (S52:187, :252); S39:365 says deploy-time;
  S63 does not run it today.
- Probe mode of the compiled TS project: runs only `effects: read` nodes with real credentials, refuses every write in
  the effect gate (S27); a write attempt fails the probe. `forge probe`; `forge deploy --probe` through decorator
  `NewProbeCheckedDeployService`; S63 runs the probe when the plan lists `live_read_probe`.
- Results per node ok / auth_failed / scope_missing / error, redacted. No probe unless asked (flag) or the plan needs it.
- Decorator shape copies S65 `NewClaimCheckedDeployService(inner, recheck)` (S65:252). Never edit S51 files.
- Wiring is S85 (wave 13); e2e rows `e2e (handed to wire-wave-12)`.

## Decisions
- D27 (decisions.md:31): gaps covered by S74–S84 + S85.
- D28 (decisions.md:32): S77 may change update_service, effect_gate, deploy_command; deploy-side behaviour is a
  decorator; earlier tests change only where the new requirement changes the expected value.

## Contracts depended on
- 06-contracts §3 exit codes 1,2,3,6,9,10. §2 files (adds `probes/<run-id>.json`). §7 TS layout, runtime modules.
  §8 ids: node ids `[a-z][a-z0-9_]*`, run ids `run-<UTC>-<6 hex>`.
- S27 §4.3 EffectGate (modes live|simulate; reasons), §4.5 ConnectorClient/ConnectorCallError.
- S34 §4.6 NodeDefinition, ConnectorRegistry, `callMapped`, `resolveInputs`, `loadLiveConnectors`; §4.9 main.ts modes,
  `connectors.json`; NodeRunner adapter (06 §5 S26/S27/S34 block); goldens D17, T18/T19.
- S26 R34/D18: ConnectorError code `unauthorized` for 401 and 403.
- S51 §4.4 DeployService, `NewLiveRunID`; §4.6 errors; §4.8 `newDeployCommand(deployService)`; R39/R40 secrets names only.
- S52 §4.4 plan `ExtraChecks`, finding classes. S63 §4.1 statuses, §4.4 UpdateDependencies/CandidateServices, stage order,
  R30 failure handling, R42 nil check. S65 §4.6 decorator. S13 SecretScanner / RedactText. S05 SpecService.GetSpec, Secrets.
