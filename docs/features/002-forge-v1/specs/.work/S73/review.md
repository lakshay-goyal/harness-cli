# S73 review (fresh context, RW pass)

Checked against owners' §4: S72 `ExecDependencies` (8 fields), `NewExecService`, `NewExecInputOpener`, `newExecCommand`; S20 `scannerEventRedactor`; S67 child line (R14) and layout (D02, D18); S66 R04; S69 R27 (`phase_changed`). Handed rows exist: S72 T25–T26, S59 T22. §5 = Owns + D19.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | major | T06, §4.4 | CROSS-SPEC: bench child `FORGE_DIR` is `<run-dir>/<task-id>/workspace/.forge`; T06 did not run the child in S67's layout, so it did not prove the S67→S72 hand-over. | New D10 and `prepareBenchChildLayout`; T06 runs in `workspace/` with that `FORGE_DIR`, persona beside it, and checks `workspace/.forge/state.json`. |
| F02 | major | R10, D09, T04–T06, §4.4 | Human decision D25 (Q04): persona `gates:` block; S72 approves only listed gates. Persona rows had no gates, so T06 could not reach simulate and T05 could not sign intake. | New R10, D09, Q05, `writeJourneyPersona`; T04 (`intent_signed`, `gaps_acknowledged`), T05 (`intent_signed`), T06 (four simulate gates). Field shape taken from S59 §4 (being edited by another fixer; no new field invented). The journey (T07) uses `--answers`, not a persona, so it is unchanged. |
| F03 | major | R05, T10 | S70 T31 success half handed on by S71 D09 (its children need `forge exec`). | Added T10 `TestBenchABWithTwoScriptedBuildsShips` in `wave_10_e2e_test.go`; R05 lists it. |
| F04 | major | §4.1, R02 | `CurrentTime: time.Now`; S68 D04 makes `App.CurrentTime` every service clock. | `application.CurrentTime`. |
| F05 | — | §4.3 | CROSS-SPEC: S69 now emits `phase_changed`. | Checked: `forge new` ignores it in its printed lines (S69 §4), so the journey's "no `"kind":` line" check still holds; nothing to wire. |
| F06 | minor | T06, T10 | Both run generated TypeScript in simulate. | Added the S53 Node skip rule to both rows. |
| F07 | minor | Q01 | `docs/README.md` row outside Owns. | Left as REVIEW FLAG (D08). |

check_spec.sh: ok

VERDICT: pass

## Late cross-spec fixes
| item | section | change |
|---|---|---|
| D25 gate ids must match S59 R18 | R10, T04, T05 | `intent_signed/gaps_acknowledged/variant_picked/simulation_accepted` → S59 ids `sign_intent`, `design_pick`, `accept`; gaps follow hidden requirements |

VERDICT: pass
