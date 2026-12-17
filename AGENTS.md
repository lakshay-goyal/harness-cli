# AGENTS.md — the contract for anyone who changes this repo

Every human and every AI agent (Claude Code, Codex, opencode, pi …) reads this file
before changing anything. Rules here are **checkable in review**. A rule lives in one
place only; the detailed rules are in [`.claude/rules/`](.claude/rules/).

## 1. What this repo is

**Forge** is a CLI harness, written in Go with [Cobra](https://github.com/spf13/cobra), that turns an
automation idea into a researched, verified workflow. The product spec is
[`docs/reference/architecture.html`](docs/reference/architecture.html) (the Forge PRD). How we build is
[`docs/reference/guide.html`](docs/reference/guide.html).

Status: **v1** (feature 002). The full pipeline exists: init, intake, research, design, build, verify,
simulate, deploy, monitor, update, adopt, bench and exec. Since feature 007 (ADR 0009) the user-facing entry point
is bare `forge`: an agent chat session that calls those phases as tools. Since D1697 the user-facing CLI has only
bare `forge` (plus `forge -p`) and `forge login`; the phase and scripting commands are registered only for
harness-started processes (`FORGE_INTERNAL_COMMANDS=1`, set by the scheduler and bench children), and a user typing
one gets an unknown-command exit 2. The internal command list is in
[`docs/features/002-forge-v1/README.md`](docs/features/002-forge-v1/README.md). `forge init`, `forge status`
and `forge version` stay the *reference example* that every new feature copies.

## 2. The golden rule: write simple code

Write code that a first-year student can read top to bottom and understand, and that is
still safe to ship. Details are in [`.claude/rules/simple-code.md`](.claude/rules/simple-code.md). In short:

- Long, clear names beat short clever ones: `projectRepository`, not `pr` or `repo`.
- One function does one thing. If you need "and" to describe it, split it.
- Use early returns. Don't nest `if` blocks deeper than two levels.
- A feature reads like a story: one feature function per user action, steps in order, every check a
  one-line call to its home (requests, guards, apperrors, repositories). Don't spread a feature over many
  files. This beats a spec's section 5 file split. Details: "Features read like a story" in `simple-code.md`.
- Use only the standard library, Cobra and `gopkg.in/yaml.v3` (repositories only, ADR 0003), unless an ADR in `docs/decisions/` says otherwise (Bubble Tea, Bubbles and Lip Gloss in `internal/cli/agentcommands` only, ADR 0009).
- Don't use generics, reflection or `init()` unless a spec says why. Goroutines, channels and `sync` only where ADR 0005 (amended by ADR 0009) allows.
- Never ignore an error. Return it, or turn it into a typed error.

## 3. Repo map: one kind of code, one home

| Path | What lives there | Must NOT contain |
|---|---|---|
| `cmd/forge/` | `main.go`: calls `cli.Execute` | anything else |
| `internal/cli/` | `execute.go` and `root_command.go`, which registers every command. The commands live in `internal/cli/<phase>commands/`, one file per command: `<name>_command.go`, in the folder of the latest service phase it calls; each command's constructor takes the service interfaces it calls | business rules |
| `internal/commands/` | Every slash command of the `forge` agent session, one file per command, with the `All`/`Lookup` registry and `/help` text in `command.go` | screen state, rendering, Bubble Tea |
| `internal/requests/` | Input structs + `Validate()` (shape rules) | business rules, I/O |
| `internal/validators/` | Reusable one-rule checks (`RequireNotBlank` …) | domain knowledge |
| `internal/services/<phase>/` | Business logic: guards, decisions, logging, typed errors. One folder per pipeline phase, in this order: `shared`, `intake`, `research`, `design`, `build`, `simulate`, `verify`, `deploy`, `monitor`, `pipeline`, `bench`, `adopt`, `execution`, `agent` (the forge agent, ADR 0009; nothing imports it). A phase may import only phases **before** it, never one after it (no import cycles; `make lint` enforces it). A helper two phases need goes in the earlier one. One exception: `design` and the compile targets share the build rules (on_fail form, node id rules, repeated ids) in `compile-target/definitions`, so `design` imports that package and it must never import `design` back | flag parsing, printing; an import of a later phase |
| `compile-target/` | All compile-target code: `compile_service.go` (the `CompileTarget` interface and `CompileService`), shared template rendering and output helpers, shared spec-to-definition mapping (`definitions/`), and one folder per target: `typescript/`, `n8n/`, `agent-sdk/`, `python/` (python, crewai, langgraph). `internal/services/build/` calls it | build orchestration, node body writing, test generation or framework export logic |
| `internal/repositories/<phase>repositories/` | Load and save models. Nothing else. One folder per phase, same phases as `services` (`sharedrepositories`, `designrepositories` …) | logging, validation, decisions |
| `internal/storage/` | `FileStore` interface + local and in-memory versions | domain knowledge |
| `internal/models/<phase>models/` | Plain data structs saved to disk, one folder per phase (`sharedmodels`, `designmodels` …) | methods with logic; imports of other layers |
| `internal/dtos/<phase>dtos/` | Output structs that commands print, one folder per phase (`shareddtos`, `designdtos` …) | models |
| `internal/types/` | Every exported interface and plain data type shared by layers (service, repository, adapter, storage, config, event and sidecar contracts), split into files named after the layer/phase it came from (`services_<phase>.go`, `repositories_<phase>.go`, `adapters_<kind>_adapters.go` …) | implementation structs, methods with behaviour, imports of services, repositories, adapters, storage or apperrors |
| `internal/mappers/<phase>mappers/` | `ToXxx` functions: request→model, model→DTO, one folder per phase (`sharedmappers`, `designmappers` …) | I/O |
| `internal/apperrors/<phase>errors/` | One `<domain>_errors.go` per domain, in the folder of its phase (`sharederrors`, `designerrors`, `deployerrors` …, same phases as `services`); exit codes live in `sharederrors` and the `ExitCoder`/`ErrorCoder` interfaces live in `internal/types`; every error knows its exit code | `fmt.Errorf` domain errors elsewhere |
| `internal/app/` | **The factory**: builds every repository and service once | logic |
| `internal/config/`, `logger/`, `version/`, `program/` | Settings (one `<domain>_config.go` per domain), the shared `slog` logger, build info, the full path of the running forge program for user-facing commands | — |
| `internal/testutil/` | Test helpers (fixed clock, failing store; per-domain fakes in `<domain>_fakes.go`) | production code |
| `internal/adapters/<kind>adapters/` | Interfaces to things outside the process and their implementations, one folder per kind: `coreadapters` (agent core), `judgeadapters`, `scriptedadapters` (the scripted fakes used by e2e tests), `deployadapters` (OS scheduler), `prompteradapters`, `processadapters` (node and other programs), `webadapters`, `eventadapters`, `openrouteradapters` (key check, model ids, sidecar environment, the agent's streaming chat client; ADR 0008, 0009); the factories that pick one stay in `internal/adapters` | business rules, logging, printing |
| `internal/sidecar/` | The generic JSON-RPC 2.0 stdio client: start a sidecar, hello/capabilities, calls, notifications, sidecar→Forge requests, shutdown | domain knowledge (no "agent", no "claim") |
| `internal/assets/` | `//go:embed` files only: JSON Schemas, default profiles, recipes, rubrics, the FORGE.md template, TS runtime + templates, the Python export runtime, the pinned framework versions (`frameworks/versions.json`), bench tasks, conformance cases. One `<area>_assets.go` per area | logic |
| `internal/cron/` | Pure functions: parse cron / schedule shorthands, next fire times in a time zone, count runs in a window | I/O |
| `internal/services/lintrules/` | One L0 rule per file, each implementing `lintrules.Rule` | I/O, logging |
| `sidecars/protocol/` | The language-neutral protocol: JSON Schemas of every message + conformance transcripts both sidecars must pass | code |
| `sidecars/typescript/` | The TypeScript sidecar host (Node ≥ 22.18), own `package.json`, own tests | Go |
| `sidecars/python/` | The Python sidecar host (Python ≥ 3.11), own `pyproject.toml`, own tests | Go |
| `tests/internal/` | Every Go unit, service, repository, mapper, contract and command test, mirroring `internal/` folder structure (`tests/internal/services/<phase>/`, `tests/internal/cli/<phase>commands/`, …) | production code |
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

Commands are `New<Action>Command(<domain>Service <phase>.<Domain>Service) *cobra.Command` in `internal/cli/<phase>commands/` (exported, because `root_command.go` in `internal/cli` registers them): a command
receives the service interfaces it calls, not the whole app. `app.go` builds the services and
`root_command.go` registers the commands. In a wave program only the `wire-wave-N` spec edits those two
files (ADR 0006).

Read [`docs/architecture/overview.md`](docs/architecture/overview.md) for the long version.

## 5. Reference example: copy this, don't invent

To add anything, open the matching file of the `project` domain and copy its shape:

| You are adding | Copy |
|---|---|
| a command | `internal/cli/sharedcommands/init_command.go` |
| a request | `internal/requests/init_project_request.go` |
| a service | `internal/services/shared/project_service.go` + `project_service_guards.go` |
| a repository | `internal/repositories/sharedrepositories/project_repository.go` |
| errors | `internal/apperrors/sharederrors/project_errors.go` |
| a mapper / DTO | `internal/mappers/sharedmappers/project_mapper.go`, `internal/dtos/shareddtos/project_status_dto.go` |
| wiring | `internal/app/app.go` |
| tests | `tests/internal/services/shared/project_service_test.go`, `tests/internal/cli/cli_test.go`, `tests/internal/cli/<phase>commands/<name>_command_test.go` (via `clitest.RunCommand` from `internal/cli/clitest`), `tests/e2e/forge_e2e_test.go` |
| feature docs | `docs/features/001-project-init/` |
| a sidecar capability | `docs/architecture/polyglot-sidecars.md` |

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
make test-race  # Go tests with the race detector (ADR 0005)
make test-sidecars  # TypeScript and Python sidecar suites; prints NOT RUN when node or python is missing
make test-runtime   # tests of the embedded TypeScript and Python runtimes; prints NOT RUN when node, python or pytest is missing
make cover      # coverage, fails below 60%
make lint       # strict golangci-lint (.golangci.yml, pinned version); rules: docs/testing/testing-strategy.md#linting
make verify     # EVERYTHING: fmt-check, vet, build, test, test-race, e2e, test-sidecars, test-runtime, cover, lint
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
