# S33 review (fresh-context, stage 6)

Checked against: 05 §3/§6/§8; 08-workflow S33 row (Owns `models/design_score.go`, `services/design_scoring_service*`, deps S04 S05 S06 S22, wave 4; S38 in wave 5 consumes it); 06-contracts §5 `ScoreVariant`; §4 of S04 (`Autonomy`, `CanaryRuns`, `Budget.LLMUSDPerMonth`, `SuccessCriterion.ID`), S05 (`SpecNode` fields, `NodeVerify` incl. `Evals` = yaml `eval_set`, `RetryPolicy.Max`, `Edges [][2]string`, `OnError *SpecErrorPolicy`), S06 (`Claim`, status/level/facet consts), S22 (`CostProjection{RunsPerMonth, TotalUSDPerMonth, PricesStale}`); REFINEMENTS ## S33 (no REVIEW FLAG); CROSS-SPEC.md (no line for S33).

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | minor | §4.2, D05 | `10000 − 5000 × ratio` is a float multiply-add that Go may fuse on arm64, which breaks D05's "same on amd64 and arm64" at a `.5` rounding edge. | §4.2 now asks for `float64(5000 * ratio)` (explicit conversion prevents fusion). |
| F02 | minor | §8 wiring | Said wire-wave-4 passes the service to S38's `DesignService`, but S38 is wave 5. | Now: wire-wave-4 builds it and keeps it on `App`; wire-wave-5 (S45) passes it to S38. |
| F03 | minor | R07/R09 | `Stale` claims (S31) count the same as fresh ones. | Left; staleness is S31/S65's flag, and the PRD weights don't mention it. |

Worked example re-computed by hand: 3333 / 7500 / 5000 / 7500 / 7900 / 6500 → 581490 / 1 000 000 = 0.58149, approvals 7.00/week, one-time 0. It matches §4.3.

Checks that hold: the function is pure, with no I/O, logging, clock or concurrency. Bad weights reuse `apperrors.ErrInvalidInput` (no typed error in services). Unknowns score 0 or count as ungated (05 §8.1 fail closed). Every field it reads exists in S04/S05/S06/S22 §4 with the same name and type. §5 stays inside the Owns cell. No dependency is in wave 4. The e2e scenario goes to S38.

`check_spec.sh`: ok after fixes.

VERDICT: pass
