# S81 review (fresh-context spec reviewer, wave 12), 2026-12-09

Read: S81 §1–§10, 02-requirements REQ-C21, 05-architecture §8, 08-workflow S81 row, decisions D27–D36 (D32 Owns extension),
CROSS-SPEC "from wave 12 writers". Grepped S51 `DeployService`, `RunOutcome`, `RunListDTO`/`RunRowDTO`/`ToRunListDTO`, command
constructors; S55 `CheckMonitors` (R01, R11–R17), `MonitorReportDTO`, `ToMonitorReportDTO`, `newMonitorCommand`, `MonitorCheckAuth`,
`MonitorStatusTripped`, `IsAuthFailureErrorCode`; S53/S61 registrations; S65:252; S77 D12/R23. No REFINEMENTS section for S81.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| RV1 | major | §2 R15, T19 | R15 said the feature makes "no network call, start no process". But the post-run step calls S55 `CheckMonitors`, which makes a judge-drift model call (S55 R12) through the judge adapter (codex process / network) whenever a baseline and samples exist. The requirement contradicted its own dependency and T19 could not prove it. | R15 now scopes the ban to S81's own code, names S55's judge call and S55's files as the only outside effects, and states that the `notify` channel is never sent to, so no notification is a live external write (05 §8.4). T19 proves the dependency structs hold no adapter/runner/connector and the decorator's only outside call is `CheckMonitors`. |
| RV2 | major | §2 R20, E29, T22 | `TakeUnseenNotifications` always saved `seen_count`, so every `forge runs` / `forge monitor` would create or rewrite `notifications_seen.json` even with no notifications: output stayed byte-compatible, but the read-only S51/S55 commands gained a hidden write. | R20: with nothing returned and no correction needed, no file is written. E29 and T22 cover it (no `SaveSeenCount`, no marker created without a notifications file). |
| RV3 | minor | §2 R05, Q06 | After every scheduled run (and every `forge approve`/`reject` that ends a run) the full `CheckMonitors` runs, including the judge call, so each production run may spend judge tokens and the command waits for it. | Left: REQ-C21 ("monitor check after each finished production run") and S55 D08 anticipate it; S55 skips the judge without a baseline; the cost is visible in S55's llm_cost check. Worth an RFC note. |
| RV4 | minor | §2 R12 | Two processes (a scheduled run and `forge approve`) could finish at the same moment; list-then-append can write one key twice. | Left: S51's run lock serialises runs; the window is tiny and a duplicate line is harmless (the reader shows it twice). |
| RV5 | minor | §2 R23, R24 | `forge runs` / `forge monitor` built with notifications make two service calls (list or check, then `TakeUnseenNotifications`), unlike S51's "each makes exactly one service call". | Left: decided by D32 (show unread notifications on those commands); old constructors keep one call (R26). |
| RV6 | minor | §3 | D13 is listed after D17 (order only). | Left: cosmetic. |

Checked and fine (focus points):
- Decorator chain: D03 and §8 give S51 → S65 → S81 → S77 (outermost), the same as S77 D12 and decisions D36. S81 returns
  `(DeployService, error)`; S65 returns `DeployService` (S65:252) and passes `StartRun`/`DecideRun` through; S77 R23 passes all four
  S51 methods through; S81 R01 passes `Deploy`/`Undeploy` through. Only S77 needs to be outermost (`DeployWithProbe`).
- Run result never changes: R02, R05, R06, R16 (T05, T08, T09, T20); monitor/notify errors are logged, never returned.
- Notifications stay local (D05, Q02, R15): a `local_file` line plus a log line; channel stored as text, sanitised on print (R28).
- Byte-compatibility: `notifications` fields are `omitempty` on `RunListDTO` (S51 `{Runs}`) and `MonitorReportDTO` (S55), so JSON
  without notifications is unchanged (E37, T24, T26); the text block is printed only when something is unseen; old constructors
  `newRunsCommand(runQueryService, deployService)` and `newMonitorCommand(monitorService)` keep S51/S55 signatures and make no
  notification call (R26, E39); S51/S55 test files are not touched (§7 uses new `*_notifications_test.go` files). With RV2 no extra file.
- Names match S51/S55 §4. §5 files are inside the S81 Owns cell (+ D32 extension, implicit apperrors, built doc); no file overlaps
  S77's Owns (S77 owns `deploy_command*`, S81 adds `ToNotificationDTOs` to `deploy_mapper.go`, which S77 only reads).
- REQ-C21 closed: run-end hook tests (T05–T09, T20), consecutive-failure (T15, T32) and auth-error (T13, T14, T31) notification
  tests, and a monitor error never fails the run record (T05, T08, R16).
- CROSS-SPEC wave-12 line for S81 (S85 chain, constructors, registrations, e2e, 06-contracts §2 rows) is in §8. Nothing else aimed at S81.

`check_spec.sh`: ok after fixes.

VERDICT: pass
