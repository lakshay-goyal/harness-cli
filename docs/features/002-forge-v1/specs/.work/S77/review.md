# S77 review (fresh-context spec reviewer, wave 12), 2026-12-09

Read: S77 §1–§10, 02-requirements REQ-C18, GAP-BRIEF §S77, 05-architecture §8, 06-contracts §3, 08-workflow S77 row,
decisions D27–D36, CROSS-SPEC "from wave 12 writers". Grepped S51 `DeployService`, S65 `NewClaimCheckedDeployService`,
S63 R30/R37/R42/status list/stage order, S68 R11 (update wiring), S52 `ChangeFinding`/`connector_change`, S34 `NodeRunner`.
No REFINEMENTS section for S77.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| RV1 | block | §2 R31, §5 rows 12/14, T30 | R31 made `LiveProbeService` a required `UpdateDependencies` field (new R42 nil check). S68 R11 builds the update service without it and fails the whole App with `ErrBuildingApplication` when `NewUpdateService` errors. S77 merges in wave 12, S85 wires it in wave 13: in between, every `forge` command exits 1 and S77's own `make verify` (e2e, S68 T08) fails. Not signature-compatible at run time. | R31 now: nil is accepted (no R42 check, S63's R42 table unchanged); when R28's node list is non-empty and the service is nil the update fails through S63 R30 with `ErrLiveProbeUnavailable` (exit 9), fail closed. §4.7 comment, §5 rows 12/14, T30 (new name, new file), §8 wiring note and the error message updated. |
| RV2 | major | §2 R10, R11, R16; E18; T08, T16 | The `ErrLiveProbeRunFailed` detail was "the last non-blank stderr line". The probe process's stderr also carries Node output and the stderr of MCP servers the connectors start, which may print connector responses. `RedactText` removes only secrets, so response data (PII) could reach an error message and the `Error` log (R19). The close-failure line (R10) had no fixed format and could carry an error message. | `runProbeMain` writes only fixed `forge probe: …` lines (usage, `could not close connector <name>`, `unexpected <error name>`); the detail is the last line with that prefix, redacted, else empty; other stderr never reaches a detail, error, log or record. E18, T08, T16 extended. |
| RV3 | minor | §5 row 14 | S63 tests that assert the exact saved status sequence for a plan listing `live_read_probe` with a read node gain `probing`. | Row 14 says only that expected sequence changes (D28 allows expected-value changes). |
| RV4 | minor | §6 | No edge row for a crash while `update.json` has status `probing`. S63 R37 already treats any non-canary/installing/recovery status as "discard" (`aborted`), and `forge update` reports `ErrUpdateInProgress` naming the status, so behaviour is defined. | Left: no new behaviour; builder may add the case to T27. |
| RV5 | minor | §2 R07 | `error_code` is taken from the thrown error's `code`, which an MCP server can influence; the pattern `^[a-z][a-z0-9_]{0,63}$` limits it to a short identifier. | Left: bounded, no free text; matches S27/S26 code handling. |
| RV6 | minor | §8 | The probe trusts the spec's `effects: read` label; a mislabelled write gets one live call. | Left: already an RFC risk in CROSS-SPEC; target-pair allowlist + idempotency-key check + probe gate are the guards. |

Checked and fine (focus points):
- Writes refused: probe gate refuses every `perform` before validation and cannot hold a connector or ledger (R01, R02, T01);
  the probe registry forwards only target (connector, operation) pairs without an idempotency key, everything else goes to the
  refusing gate (R05, E11, T04); write, llm and agent nodes never run (D01). Live and simulate unchanged (R03, T02).
- Fail closed: `skipped`, `incomplete`, `no_read_nodes` are never a pass (R08, D05); strict report decoding (R16); missing
  entry/connectors/secret stop before any process (R14).
- Secrets: spec `secrets` names only; values read only to test non-blank, never kept (R14, R32, T14, T35).
- Nothing from responses stored or logged: outputs in memory only (R06, R09, E29, T05); record strings pattern-checked (R16);
  logs hold ids and counts (R19, T21); stderr now restricted (RV2).
- Probe only when asked: `forge probe` (manual), `forge deploy --probe` (R26; without the flag S51 output byte-identical, E23),
  or the update plan's `live_read_probe` with read nodes (R28–R30). The decorator's four S51 methods pass straight through (R23, T22).
- Decorator order D12 = S51 → S65 → S81 → S77 (outermost), matching D36 and S81; `ProbeDeployService` embeds S51's four-method
  `DeployService`; `NewClaimCheckedDeployService` returns `DeployService` (S65:252), so only the outermost can add `DeployWithProbe`.
- S63 compatibility: `NewUpdateService` signature unchanged; `UpdateStatusProbing` declared in S77's model (D14); failures use
  S63 R30 unchanged; reinstall path untouched (R30).
- §5 files are inside the S77 Owns cell + D29 goldens. Exit codes match 06-contracts §3. No wave-12 dependency.
- REQ-C18 closed: write in probe mode refused and fails the probe (T01, T04); node results recorded (T18); update runs the probe for
  a connector change (T27).
- CROSS-SPEC wave-12 lines for S77: S85 chain/registration/e2e and 06-contracts closeout are in §8. The line "S63 UpdateDependencies
  gains required LiveProbeService" is outdated by RV1 (see cross-spec below).

Cross-spec: S85 must still pass `LiveProbeService` in `UpdateDependencies` (now optional at construction, so a missing wire is
caught only by an update that must probe: S85 should add a wiring assertion that `App.UpdateService` got it). The CROSS-SPEC line
"gains required LiveProbeService" should read "gains optional LiveProbeService (R31)".

`check_spec.sh`: ok after fixes.

VERDICT: pass
