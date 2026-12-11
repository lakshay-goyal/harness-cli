# S06 D91 amendment · spec-reviewer (fresh context), 1 round

Verdict: fix (0 block, 2 major, 9 minor). The design itself was confirmed against app.go, update_service.go and
update_workspace_repository.go: candidate prompts read the live FORGE.md; no candidate phase can write it.

| id | sev | finding | resolution |
|---|---|---|---|
| F01 | major | §4 still showed the PhaseService wrap in addProjectServices ("two construction lines, no new function") | fixed: first block now ProfileService only; addProjectServices keeps S04's unwrapped PhaseService; D98 records the move |
| F02 | major | T10/T12 would pass with the candidate PhaseService wrapped (no candidate FORGE.md present) | fixed: both plant `CANDIDATE-FOLDER-MARKER` FORGE.md in the candidate folder and assert its bytes unchanged |
| F03 | minor | T11 passes without touching the live link | fixed: asserts exactly one `profileDecoratorReadFailedLog` warn |
| F04 | minor | R08.3 vs D96 nil case | fixed: R08.3 limited to adapters carrying the live service; D96 states the nil case reads the candidate folder |
| F05 | minor | decisions.md lacks D94–D97 and D80's place | fixed: D94–D99 appended, D98 replaces D80's place for the PhaseService wrap |
| F06 | minor | Owns widening incomplete | fixed: D95 names the app.go additions and the new test file; feature-workflow to update the S06 row |
| F07 | minor | candidate App holds a writable live service | fixed: App.ForgeIndexService doc comment required in §4; work notes corrected |
| F08 | minor | live forge-folder points vs candidate layout | fixed: OQ8 + D99 default (accept) |
| F09 | minor | E09 untested | fixed: T08 sub-case with the live FORGE.md deleted |
| F10 | minor | non-EARS rows | fixed: split into R08.4, R08.5, R12.3, R12.5; THE SYSTEM throughout |
| F11 | minor | one function with two jobs | fixed: useLiveForgeIndex + wrapPhaseServiceToGrowForgeIndex |

No second review round was run (caller asked for one launch). check_spec.sh re-run after fixes: ok.
