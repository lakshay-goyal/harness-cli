# S49 · Acceptance sample: what was built

`forge accept` shows the user 5 to 10 representative outputs and up to 2 edge cases from a finished simulation, asks
thumbs up or thumbs down with a reason for each, saves the answers as labels, and decides the `simulation_accepted` gate.

## Command
`forge accept [--answers <file>] [--run <run-id>]` (no arguments). It prints two lines:
`Simulation <id> accepted|rejected: <p> of <n> samples thumbs up (<r> representative, <e> edge).` and
`Labels saved to .forge/acceptance/labels.jsonl (session <n>).` A rejection also prints them, then exits 7.
The command is not registered in `root_command.go` yet; the wire-wave-6 spec does that (spec section 8).

## Files by layer
- model: `internal/models/acceptance.go`
- errors: `internal/apperrors/acceptance_errors.go` (nine errors, exit codes 1, 3, 6, 7, 10)
- repository: `internal/repositories/acceptance_repository.go` (strict JSONL read, one `AppendFile` per session)
- service: `internal/services/acceptance_service.go` (feature function `CollectAcceptance`),
  `acceptance_service_guards.go`, `acceptance_sample_selector.go` (pure `SelectAcceptanceSamples`)
- cli: `internal/cli/accept_command.go`

## Rules
- Run id: `--run`, else the L3 run of the latest verify report; checked with `requests.ValidateSimulationRunID`.
- Simulation files are read only through S44's `SimulationOutputReader`; the run must be `completed`.
- Representatives: strata by (node, connector, operation), target `min(pool, clamp(strata, 5, 10))`, quotas shared
  out and handed on, picks spread evenly with the seed offset (no random numbers).
- Edges: failed fire, duplicate key, missing key, faulted fire, largest, smallest payload; at most 2.
- Text is redacted with `RedactText` before it is shown, cut or saved; logs hold counts only.
- Labels are written once, after the final decision; a new session is one more than the run's highest.

## Data on disk
`.forge/acceptance/labels.jsonl`, one compact JSON label per line (spec section 4.2).

## How to try it
`go test ./internal/repositories/... ./internal/services/... ./internal/cli/... -run 'Acceptance|Accept'`

## Decisions followed from the test manifest
A blank reason, unknown verdict or unknown decision is `ErrInvalidInput` (fields `reason`, `verdict`, `decision`);
cancel is checked before every sample and before the decision; session counts only this run's sessions above 0.
