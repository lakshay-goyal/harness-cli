# AGENTS.md — the contract for anyone who changes this repo

Every human and every AI agent (Claude Code, Codex, opencode, pi …) reads this file
before changing anything. Rules here are **checkable in review**. A rule lives in one
place only; the detailed rules are in [`.claude/rules/`](.claude/rules/).

## 1. What this repo is

**Forge** is a CLI harness, written in Go with [Cobra](https://github.com/spf13/cobra), that turns an
automation idea into a researched, verified workflow. The product spec is
[`architecture.html`](architecture.html) (the Forge PRD). How we build is
[`guide.html`](guide.html).

Status: **skeleton**. Only `forge init`, `forge status` and `forge version` exist. They are the
*reference example* that every new feature copies.

## 2. The golden rule: write simple code

Write code that a first-year student can read top to bottom and understand, and that is
still safe to ship. Details are in [`.claude/rules/simple-code.md`](.claude/rules/simple-code.md). In short:

- Long, clear names beat short clever ones: `projectRepository`, not `pr` or `repo`.
- One function does one thing. If you need "and" to describe it, split it.
- Use early returns. Don't nest `if` blocks deeper than two levels.
- A feature reads like a story: one feature function per user action, steps in order, every check a
  one-line call to its home (requests, guards, apperrors, repositories). Don't spread a feature over many
  files. This beats a spec's section 5 file split. Details: "Features read like a story" in `simple-code.md`.
- Use only the standard library plus Cobra, unless an ADR in `docs/decisions/` says otherwise.
- Don't use generics, reflection, goroutines, channels or `init()` unless a spec says why.
- Never ignore an error. Return it, or turn it into a typed error.

## 3. Repo map: one kind of code, one home

| Path | What lives there | Must NOT contain |
|---|---|---|
| `cmd/forge/` | `main.go`: calls `cli.Execute` | anything else |
| `internal/cli/` | Cobra commands, one file per command: `<name>_command.go` | business rules |
| `internal/requests/` | Input structs + `Validate()` (shape rules) | business rules, I/O |
| `internal/validators/` | Reusable one-rule checks (`RequireNotBlank` …) | domain knowledge |
| `internal/services/` | Business logic: guards, decisions, logging, typed errors | flag parsing, printing |
| `internal/repositories/` | Load and save models. Nothing else | logging, validation, decisions |
| `internal/storage/` | `FileStore` interface + local and in-memory versions | domain knowledge |
| `internal/models/` | Plain data structs saved to disk | methods with logic |
| `internal/dtos/` | Output structs that commands print | models |
| `internal/mappers/` | `ToXxx` functions: request→model, model→DTO | I/O |
| `internal/apperrors/` | One `<domain>_errors.go` per domain; every error knows its exit code | `fmt.Errorf` domain errors elsewhere |
| `internal/app/` | **The factory**: builds every repository and service once | logic |
| `internal/config/`, `logger/`, `version/` | Settings, the shared `slog` logger, build info | — |
| `internal/testutil/` | Test helpers (fixed clock, failing store) | production code |
| `tests/e2e/` | End-to-end tests against the real binary (`//go:build e2e`) | unit tests |
| `docs/` | Architecture, testing, **one folder per feature**, ADRs, RFCs | code |
| `.claude/` | Rules, skills, agents and hooks: how this repo is built | — |

## 4. How a command flows (never skip a layer)

```
cli command ──▶ request.Validate() ──▶ service (guards → repository) ──▶ mapper ──▶ DTO printed
                                            │
                                            └── returns typed errors from apperrors
cli.Execute prints the error once and exits with err.ExitCode()
```

Read [`docs/architecture/overview.md`](docs/architecture/overview.md) for the long version.

## 5. Reference example: copy this, don't invent

To add anything, open the matching file of the `project` domain and copy its shape:

| You are adding | Copy |
|---|---|
| a command | `internal/cli/init_command.go` |
| a request | `internal/requests/init_project_request.go` |
| a service | `internal/services/project_service.go` + `project_service_guards.go` |
| a repository | `internal/repositories/project_repository.go` |
| errors | `internal/apperrors/project_errors.go` |
| a mapper / DTO | `internal/mappers/project_mapper.go`, `internal/dtos/project_status_dto.go` |
| wiring | `internal/app/app.go` |
| tests | `internal/services/project_service_test.go`, `internal/cli/cli_test.go`, `tests/e2e/forge_e2e_test.go` |
| feature docs | `docs/features/001-project-init/` |

There is no second way to do something the repo already does one way.

## 6. Naming

- Files: `<domain>_<layer>.go`, for example `project_service.go`, `project_errors.go`, `init_project_request.go`, `init_command.go`.
- A large domain splits by what it does: `<domain>_<what>_service.go`, for example `spec_lint_service.go`.
- Interfaces are named for the domain (`ProjectService`). The implementation is unexported (`projectService`).
- Constructors are `New<Thing>`. Errors are `Err<What>` with `NewErr<What>`.
- Test names describe behaviour: `TestInitProjectTwiceReturnsAlreadyInitialized`.

Full list: [`docs/architecture/naming.md`](docs/architecture/naming.md).

## 7. Commands

```bash
make build      # ./bin/forge
make test       # unit + command tests
make test-e2e   # end-to-end tests with the real binary
make cover      # coverage, fails below 60%
make verify     # EVERYTHING: fmt-check, vet, build, test, e2e, cover, lint
make hooks      # enable the pre-commit hook
```

## 8. Definition of done (all must hold)

1. Every behaviour added or changed has a test that fails without the change, error paths included.
2. `make verify` exits 0.
3. The feature's folder in `docs/features/` and any touched docs are updated in the same change.
4. A review (the `feature-review` skill or the `code-reviewer` agent) reports 0 blockers and 0 majors.
5. The report lists every check that ran with its result, and every check that **did not run**.
   A check that did not run is never reported as passed.

## 9. Never

- Never put business logic in a command, or logging in a repository.
- Never return a model from a command. Map it to a DTO.
- Never write `fmt.Errorf` for a domain failure. Add a typed error in `apperrors`.
- Never delete, skip or weaken a test to make a check pass.
- Never hand-edit generated files, a written spec, or a test manifest. Use the skill that owns them.
- Never commit or push unless a human asked for it.

## 10. Building a feature

Features are built by the skills in [`.claude/skills/`](.claude/skills/). From a PRD or a one-line idea:

```
/build-feature "<path to PRD or description>"
```

It runs every stage in order (understand → plan → build → review → document) and writes everything to
`docs/features/<NNN>-<slug>/`. It stops at the human gates. See [`.claude/README.md`](.claude/README.md).
