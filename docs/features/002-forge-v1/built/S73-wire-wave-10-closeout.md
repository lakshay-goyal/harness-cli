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

## Result
- Green: T01, T02 (unit), T03, T05, T06, T10 (e2e), T07 (steps 1-4, 7, 8), T08 (Node-less skip, checked with the spec
  §10 command: `--- SKIP ... node >= 22.18 not available`), T09 (docs).
- Red: T04 (`TestExecWithPersonaNeverOverridesMustGap`, S72 T26). The scripted research yields only a `should` gap
  (G1), and S37's gap question recommends `adopt`, which the seed persona takes (S59 R11; no seed requirement lists
  `reject`). No must gap is rejected, so no `_override` question is asked and `overrides` is `[]`. The run's exit 7 is
  `simulation_rejected` (acceptance is not a listed gate), not the must-gap block. Reaching the row needs a scripted
  must gap and a persona that rejects it: a test fixture change outside the persona path. Reported blocked.

## Did not run
- `make lint`: golangci-lint is not installed (NOT RUN).
- Journey steps 5 and 6: NOT RUN (deployed run-once has no fixture mode; same open item as S53 T16).
- `make verify` stopped at `test-e2e` on T04, so the targets after it (`test-sidecars`, `test-runtime`, `cover`,
  `lint`) were run one by one: sidecars passed (TypeScript and Python, 243 pytest passed), runtime passed, coverage
  92.3%, lint NOT RUN.
