# S33 self-review (spec-reviewer checklist + 05/06/08)
| id | severity | section | problem | fix |
|---|---|---|---|---|
| F01 | major | §2 R06 / §3 | Reliability sub-checks are an interpretation of PRD words, not sourced | added Q09 with the default used |
| F02 | minor | §4.2 | `sharePoints` total 0 → max vs coverage total 0 → 0 could confuse a builder | R05 states coverage is the one exception; kept |
| F03 | minor | §2 | Constructor returns error without logging (rule: services log on failure) | service has no logger by design (D11, pure); constructor errors are wiring-time bugs |
Checks: Owns respected (models/design_score.go, services/design_scoring_service* incl. tests, built/ note); no hot spots; depends only on wave ≤3 specs (S04, S05, S06, S22) via their §4; 06-contracts §5 ScoreVariant name/args kept, cost typed as *models.CostProjection (refinement); no new exit code/env/file; no SDK facts needed; every R in §7; worked example arithmetic re-done by hand (0.58149).
VERDICT: pass (after F01 fix)
