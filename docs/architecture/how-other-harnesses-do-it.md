# How other harnesses structure their code (and what we borrowed)

Checked on 2026-11-28 from the public repo listings. Some AGENTS.md files could not be loaded, so
this covers layout only.

| Harness | Language | Shape | What we borrowed |
|---|---|---|---|
| **crush** (charmbracelet, the Go successor of the first opencode) | Go | root `main.go`; a **flat `internal/`** with one package per concern (`agent`, `app`, `config`, `db`, `permission`, `session`, `skills`, `ui` …); `docs/`; `AGENTS.md`; `Taskfile.yaml`, `.golangci.yml`, `.goreleaser.yml` | flat `internal/` with one package per concern; an `app` package that wires everything; repo-root `AGENTS.md`; golangci config |
| **opencode** (TS monorepo) | TypeScript | `packages/` split by role: `core`, `cli`, `server`, `sdk`, `tui`, `plugin`, `schema`, `protocol` …; `specs/` folder; `.opencode/` agent config | a `specs/` habit (our `docs/features/*/specs/`); agent config checked into the repo (`.claude/`) |
| **pi** (pi-mono) | TypeScript | `packages/`: `ai` (providers), `agent` (runtime), `coding-agent` (CLI), `tui`, `evals`, `mcp`; root `AGENTS.md`, `test.sh` | each package has **one job, named for it**; an `evals` package (the future ForgeBench); one test entry point (our `make verify`) |
| **codex** (openai) | Rust | `codex-rs/` workspace with ~100 small crates: `core`, `cli`, `exec`, `protocol`, `config`, `login`, `mcp`, `hooks` …; `docs/` | very small units, each named for what it does; a separate `exec` (headless) entry point, which later becomes our `forge exec` |

## What all of them do (and so do we)

1. **The entry point is tiny.** `main.go` / `cli` only parses input and hands off.
2. **One folder = one concern**, named so you can guess what's inside.
3. **The agent contract lives in the repo** (`AGENTS.md` + an agent config folder).
4. **One command runs every check** (`make verify` here).
5. **Config, logging and providers are their own packages**, never mixed into business logic.

## Where we chose to be simpler

- **Layer packages, not feature packages.** crush groups by feature (`internal/session`), and we group by
  layer (`internal/services`). A newcomer learns the layers once and then always knows where to look.
  If the repo grows past ~15 domains, revisit this in an ADR.
- **One Go module**, not a monorepo of packages.
- **Standard library + Cobra only**: no DI container, no ORM, no generics-heavy helpers.
