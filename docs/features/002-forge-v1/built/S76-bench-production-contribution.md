# S76 · ForgeBench task from a production failure (`forge bench contribute`): what was built

S76 turns one failed production run into a **local, anonymized draft** ForgeBench task folder for the user to review
(PRD :706, :815; REQ-C17, REQ-SAFE09). The command refuses without `--consent` before it reads a single file. It
reads the S51 run index (the last line of the run wins), the S55 regression fixture, `intent.yaml` and `spec.yaml`. The
spec's hash must equal the fixture's `spec_hash`. From these it builds a task, a persona, a reference spec and a state
oracle in S59's format. Every copied text goes through the anonymizer. The draft is checked with S59's rules before
anything is written. It is written to `contributions/bench/<task-id>/` under FORGE_DIR, loaded back through S59's own
`FindTask` and checked again, and only then is `contribution.json` written last. Nothing is sent anywhere, no model,
sidecar, network or process runner is called, and nothing is written into `internal/assets/bench`.

`newBenchContributeCommand` exists but is **not wired yet**. `internal/app/app.go` and `internal/cli/root_command.go`
are unchanged. S85 (wire-wave-13) builds the service and the repository, adds `contribute` under S67's `bench`
command, writes the e2e rows T31 and T32, and adds the §1/§2 rows to `06-contracts.md` (spec §8).

## Commands
| command | args | flags | exit codes |
|---|---|---|---|
| `forge bench contribute` | `<run-id>` (count checked by `Validate`) | `--consent` (off), `--category` (required), `--difficulty` (required), `--feasibility` (`feasible`), `--redact <term>` (repeatable, a comma stays inside one term) | 0 draft written · 1 unreadable input, anonymizer or save failure · 2 bad input, bad flag, run not failed · 3 run, fixture, intent or spec missing · 4 spec changed since the run, draft already exists · 5 no consent · 6 draft fails the task checks |

Input errors are checked first, so a bad input without `--consent` exits 2, not 5. A flag Cobra cannot parse
(`--consent=maybe`, an unknown flag, a missing value) exits 2. On success it prints, to stdout:
```
Draft ForgeBench task prod-157f0f67e47d written for your review (nothing was sent anywhere):
  /home/user/project/.forge/contributions/bench/prod-157f0f67e47d/
  files: task.yaml, persona.yaml, reference_spec.yaml, contribution.json
Anonymized: secret 2, known_term 2, url 1, email 1, phone 1
Before you use or share it:
  - <the four review notes of models.BenchContributionReviewNotes()>
```

## Files by layer
| layer | files |
|---|---|
| model | `internal/models/bench_contribution.go`: constants, `AnonymizationCount`, `BenchContribution`, `BenchContributionDraft`, `BenchContributionResult`, `BenchContributionReviewNotes()` (a new slice on every call) |
| errors | `internal/apperrors/bench_contribution_errors.go`: the 11 errors of §4.9 |
| request | `internal/requests/bench_contribute_request.go` (`BenchContributeRequest.Validate`) |
| repository | `internal/repositories/bench_contribution_repository.go` (`BenchContributionRepository`, `BenchContributionFilePath`, `BenchContributionsDirectory`, `BenchContributionRecordFileName`) |
| service | `internal/services/bench_contribution_service.go` (the `ContributeProductionFailure` story, its load/save plumbing, and the §4.5 draft mapping `ContributionTaskID`, `BuildContributionTask`, `BuildContributionOracle`, `BuildContributionPersona`, `AnonymizeReferenceSpec`), `bench_contribution_service_guards.go` (consent, run failed, spec unchanged, draft is new, and `CheckContributionDraft` §4.6 rules 1–10), `anonymizer.go` (`Anonymizer`, `NewAnonymizer`, `CollectKnownTerms`) |
| dto / mapper | `internal/dtos/bench_contribution_dto.go`, `internal/mappers/bench_contribution_mapper.go` (`ToBenchContributionDTO`) |
| cli | `internal/cli/bench_contribute_command.go` (`newBenchContributeCommand`) |

The spec's `anonymizer_rules.go`, `bench_contribution_service_mapping.go` and `bench_contribution_service_checks.go` are
merged into `anonymizer.go`, `bench_contribution_service.go` and `bench_contribution_service_guards.go`, as the
beginner-first rule (D39) requires. Every §4 name and signature is kept.

## Rules
- Order: consent (the first statement; one `Info` line `bench contribution refused: no consent`, no reads) → run index
  (none → exit 3; last status not `failed` → exit 2 naming it) → fixture (missing → exit 3) → intent (missing → exit 3)
  → spec + hash (changed, blank or prefixed fixture hash → exit 4) → draft is new (`contribution.json` exists → exit 4)
  → anonymizer → draft → `CheckContributionDraft` → three YAML writes → reload and re-check → `contribution.json`.
- A load error that has an exit code is returned unchanged. Any other error is logged once and returned as
  `ErrLoadingBenchContributionInput` (exit 1) naming the FORGE_DIR-relative artifact.
- Anonymizer rules in order: `secret` (S13), `known_term` (signer, intent input/output values, home directory,
  `--redact`; only outside markers, so `Sonal` never breaks `[PERSONAL]`), `url` (scheme and host kept, the rest
  `/[URL]`), `email`, `phone` (7–15 digits; run ids, dates and digits glued to letters are kept). It is idempotent.
- The oracle uses only `mcp:<connector>/<operation>` write nodes (the failed node first): `ledger:` asserts and
  covering `simulated-clock` criteria that `ParseLedgerRules` accepts, de-duplicated, window `7d`.
- Any failure after the first write deletes the draft files (a failed delete is logged with `Warn`, and the first error
  is still returned). A folder without `contribution.json` is a crashed attempt and is rewritten on the next call.
- Logs hold ids, hashes, statuses, error codes and counts only, never a text from the intent, fixture or spec.
  Error messages are built from those values too. The one exception is `ErrLoadingBenchContributionInput`, which
  ends with its cause's text as spec §4.9 says (`… for the contribution: <err>`). For a malformed `intent.yaml`, that
  is S04's decode reason, and it may quote a short piece of the bad value, exactly as S04's own intent errors do. It
  is printed only to the local terminal and never logged or written to the draft.

## Data on disk
`.forge/contributions/bench/prod-<12 hex of sha256(run id)>/`: `task.yaml`, `persona.yaml`, `reference_spec.yaml`
(S59 format, yaml.v3) and `contribution.json` (status `draft`, source `production_failure`, consent method and time,
files, the five rule counts, `review_required: true`, the four review notes). The run id is not stored.

## How to try it
Until S85 wires the command, use the tests:
```bash
go test ./internal/services/... -run 'Anonymiz|KnownTerms|Contribut' -v
go test ./internal/cli/... -run 'BenchContribute' -v
```
`TestBenchContributeCommandPrintsTheDraftFolderAndReviewNotes` runs the real service on a memory store with a seeded
failed run and prints the text above. After S85: `forge bench contribute <run-id> --consent --category social_posting
--difficulty medium`.

## Checks
Rows T01–T30 and T33–T44 are green. T31 and T32 (e2e) are handed to the wiring spec S85 and are NOT RUN here. The
results of `make verify` are in the feature's `progress.md` line for this stage.
