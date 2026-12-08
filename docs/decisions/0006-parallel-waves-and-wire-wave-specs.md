# 0006 · Parallel waves, wire-wave specs and command constructors

- **Status:** accepted
- **Date:** 2026-11-28
- **Sources:** `decisions.md D04, D05 · 05-architecture.md §3`

## Context
The 002 program has many specs. Built one at a time they take too long. Built together they conflict on
shared files such as `app.go` and `root_command.go`.

## Decision
One decision with three parts: exclusive file ownership per wave, `wire-wave-N` in wave N+1 as the only editor
of the hot spots, and command constructors that take service interfaces. The nine rules:

1. Within a wave, no two specs touch the same file.
2. Feature specs only add files in the shared hot spots. They never edit `internal/app/app.go`,
   `internal/cli/root_command.go`, `internal/cli/cli_test.go`, `tests/e2e/forge_e2e_test.go`,
   `docs/features/README.md`, `docs/glossary.md`, `go.mod`, `go.sum`, `Makefile`,
   `internal/apperrors/exit_codes.go`, `internal/config/config.go` or `internal/testutil/testutil.go`.
3. Wiring happens one wave later. `wire-wave-N` is the only spec that edits `app.go` and `root_command.go`.
   It registers wave N's services and commands and adds `tests/e2e/wave_<NN>_e2e_test.go`.
4. Commands take what they need, not the whole App: `newIntentShowCommand(intentService services.IntentService)`.
   Each command has `<name>_command_test.go` that runs it with `runCommandForTest`.
5. Settings live per domain in `internal/config/<domain>_config.go`.
6. Test fakes live per domain in `internal/testutil/<domain>_fakes.go`.
7. Lint rules and compile targets are registered by wiring, never by editing another spec's list.
8. Embedded TypeScript templates are discovered by directory, never by a hand-kept list.
9. New exit codes, glossary terms and error-table rows are added up front in wave 0.

## Options considered
| Option | Good | Bad |
|---|---|---|
| one spec at a time | no conflicts | 73 specs in sequence is far too slow |
| shared edits with merge fixes | fast to start | conflicts and broken builds |
| commands taking `*app.App` | one argument | every command test edits `app.go` |

## Consequences
- The hot-spot list above is the contract. A review checks each spec's file list against it.
- A spec in wave N relies only on `06-contracts.md` or an earlier spec's section 4.
- New exit codes and glossary terms come only from wave 0.
