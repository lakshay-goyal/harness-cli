# S73 · Wire wave 10 and close out: what was built

## Wired
- `internal/app/app.go`: `App.ExecService` and `addWaveTenServices(application)` (called after wave nine); builds `services.NewExecService` with the pipeline, phase, event log, input opener, `scannerEventRedactor`, `rand.Reader`, logger and clock.
- `internal/cli/root_command.go`: registers `newExecCommand(application.ExecService)`.
- Docs: `docs/features/002-forge-v1/README.md` (final state) and `docs/features/README.md` (002 marked built).

## Persona prompter fix (orchestrator decision H, Owns extension)
`internal/adapters/persona_prompter.go`: S25's typed intake slots get a neutral VALID value when nothing the persona
hides answers them, not the neutral free-text sentence S29 rejects: `budget` → `$20 per month`, `owner_timezone` →
`UTC`. The question's own default and recommendation still come first (S59 R11). For these two slots only a hidden
requirement that names the slot may answer; a keyword hit (the intake time zone question says "time zone", a keyword of
the job-search persona's H1) no longer puts prose there. Every other question behaves as before. Tests:
`TestPersonaAnswersUntouchedTypedSlotsWithValidValues`, `TestPersonaKeywordHitDoesNotFillTypedSlot`,
`TestPersonaRequirementNamingTypedSlotStillAnswersIt` in `internal/adapters/persona_prompter_test.go`.

## Test changes (orchestrator decisions G and I)
- T03, T04, T05 read the result fields through the `result` object of the result line (S72 §4.3 envelope), via the
  new helper `waveTenResultBody`. Assertions are otherwise unchanged.
- T07: journey steps 5 (`forge runs start`) and 6 (`forge runs`, which lists step 5's run id) are subtests that skip
  with `NOT RUN: a deployed run-once executes live connectors; there is no fixture mode for deployed runs yet (open item)`.
  Steps 1-4, 7 and 8 stay fully asserted and pass.

## How to try it
`FORGE_CORE=scripted ... forge exec --json --answers answers.json --stop-after research -- "<goal>"`; JSONL on stdout, logs on stderr.

## T04 fixtures (orchestrator decision J)
T04 (`TestExecWithPersonaNeverOverridesMustGap`, S72 T26) has its own fixtures in `tests/e2e/wave_10_e2e_test.go`;
the shared scripted research (only a `should` gap) and the embedded seed persona are not changed:
- `waveTenMustGapScript`: the merged pipeline script with its gap analysis entry (`Task: draft_reference_and_gaps.`)
  changed to yield one `must` gap G1 that mentions `posting retention`.
- `waveTenWriteMustGapRejectingPersona`: the journey persona copy (in the test's `t.TempDir()`, never in
  `internal/assets`) plus a hidden requirement H4 whose keyword is `posting retention` and whose choice is `reject`.
The persona rejects G1, gives the default free-text reason, and the pipeline asks `G1_override`. Headless exec answers
it `no` without asking the persona (`never_override_must_gap`), so research is blocked: exit 7, `error_code`
`must_gap_rejected`, `last_phase` `research`. The row's assertions are unchanged. No production code changed.

## Result
- Green: T01, T02 (unit), T03, T04, T05, T06, T10 (e2e), T07 (steps 1-4, 7, 8), T08 (Node-less skip, checked with the
  spec §10 command: `--- SKIP ... node >= 22.18 not available`), T09 (docs).
- Red: none.

## Did not run
- `make lint`: golangci-lint is not installed (NOT RUN).
- Journey steps 5 and 6: NOT RUN (deployed run-once has no fixture mode; same open item as S53 T16).
- `make verify` (with the pytest virtualenv on `PATH`) exits 0: fmt-check, vet, build, test, test-race, test-e2e,
  test-sidecars (TypeScript passed; Python 243 passed, 1 skipped), test-runtime passed, coverage 92.3%; lint NOT RUN.
