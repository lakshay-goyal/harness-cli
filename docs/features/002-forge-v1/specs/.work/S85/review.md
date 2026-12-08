# S85 review (fresh context, 2026-12-09)

Checked against REVIEWER-BRIEF.md, decisions D27–D37, CROSS-SPEC.md lines R-W12a, R-W12b and "S79 Q07 RESOLVED", and the current §4/§7/§8 of S74–S84 (every constructor and command constructor S85 calls was grepped in its owner spec; all names and signatures match).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | §1, R06, D02, D03, §4.1 row 8, §4.3 | Deploy chain lacked S75's `NewAblationGuardedDeployService` (R-W12a 1). It must sit directly on S51, inside S65. | Chain is now S51 → S75 guard → S65 → S81 → S77. The guard is built in the last statement of `addWaveEightServices` (where S68 builds S65), so update keeps the raw S51 service (S68 Q02). Reason updated in D02. R06 and D02 now list which commands get the outermost value. New command test T03a and edge case E13. |
| F02 | major | R12, D09, D10, §4.1, §4.4 step 5 | No-research design needs the **shared** S80 `DataHandlingSummaryService` (S75 §8 step 5 as revised), but S85 built it only as a local value. R12 still said "eight steps" (S75 now has nine). | Added the unexported `App.dataHandlingSummaryService`, set in `addDisclosingDesignService` and reused in step 5. Declared `noResearchServices` in the App struct. R12 now names steps 1–8 plus step 9 = R06. D09 and D10 are re-sourced to the revised S75 §8. |
| F03 | major | §1, R05, D07, T05, §4.1 | S85 still said S77 makes `LiveProbeService` **required**, and T05 relied on start-up failing (R-W12b). | R05 and D07: `addUpdateService` builds its struct only through the new `newUpdateDependencies`, which sets `LiveProbeService`. New unit test T14a in `app_wave_twelve_test.go` (D37) and E14. T05 rewritten. |
| F04 | major | D16, §8, §9 Q02 | Named `.forge/sim/<run>/runs/<fire>/inputs.jsonl` and kept S79 Q07 as an open README item. It is resolved in S79 (`.forge/judge/sim-inputs/<sim-run>/<fire>/inputs.jsonl`, judge-only). | D16, the §8 bullet and Q02 are rewritten as closed with the new path. Nothing is added to the README for it. |
| F05 | major | §4.5 | The root snippet listed `newDiffCommand`, `newUndeployCommand`, `newApproveCommand` and `newRejectCommand` next to "every command up to S73". Read literally, that registers them twice (item 6, R14). | Removed them from the added list. A comment now says their S45/S53 lines stay once and receive the decorated values. Replaced commands use only the new constructors. |
| F06 | minor | §9 Q01, Q06, Q07 | They were resolved upstream (S75 §8 revised; D37). | Marked closed with the source. The ids are kept because rows refer to them. |
| F07 | minor | §5 | T03a, T14a and the new `newUpdateDependencies` plus the wave 8 edit were missing from the build table. | Added. |
| F08 | minor | cross-spec | S77 §8 (lines 546–547) and S81 §8 still describe the chain without the S75 guard. | Not edited (other owners). S75 §8 step 9 and R-W12a are authoritative. cross-spec: S77 and S81 §8 should add the S75 guard to their chain text. |
| F09 | minor | cross-spec | S77 §8 passes `CurrentTime: time.Now` and S80 §8 passes `time.Now` as the clock. S85 passes `application.CurrentTime` (D07, Q04), which is correct for a candidate App. | Kept S85's choice. The S77 and S80 wording is stale but harmless. |
| F10 | minor | e2e coverage | All 28 handed rows are present (S74 T28–29, S75 T40–42, S76 T31–32, S77 T32–35, S78 T36–38, S79 T38–39, S80 T37–39, S81 T31–35, S82 T15, S83 T14–15, S84 T18). S75 T39a is a unit row owned by S75, not a handed e2e row. S85's T03a covers the guard's wiring. | None needed. |
| F11 | minor | T03a | S65's claim re-check runs before the guard (it is outer). On an ablated bench project with research claims, tokens may be spent before the guard refuses. | Accepted: this is the order S75 R37 asks for. T03a uses a project with no claims. |

check_spec.sh: ok · check_waves.py: 0 problem(s)

VERDICT: pass
