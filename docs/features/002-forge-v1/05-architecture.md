# 05 · Architecture (binding for every spec of 002-forge-v1)

Every spec follows this file. A spec that must break it stops and records a decision. Exact
signatures, file formats and exit codes live in `06-contracts.md`, the only place they are defined
besides each spec's own section 4.

## 1. The three layers of the PRD mapped onto this repo

```
 INTERFACES      internal/cli (terminal: forge …)   ·   forge exec --json (S72)   ·   HTML report (S50)
                         │ one event stream: adapters.Event → .forge/events.jsonl
 FORGE LAYER     internal/services/*  (phase machine, intake, research, design, build, verify, simulate, deploy, bench)
 (Go)            internal/services/lintrules/*  · internal/cron · internal/models · internal/repositories
                         │ only through interfaces in internal/adapters
 ADAPTERS        internal/adapters:  CoreAdapter · JudgeAdapter · NodeRunner · WebFetcher · Deployer · Prompter(answer file)
                         │ child processes (os/exec), JSON-RPC 2.0 over stdio  (internal/sidecar)
 POLYGLOT        sidecars/typescript  (Claude Agent SDK, TS)      sidecars/python (Claude Agent SDK, Python; text.extract)
 BORROWED CORE   Claude Agent SDK loop (turns, retries, compaction, MCP, subagents, hooks)   ·   codex exec (judges)
 GENERATED       internal/assets/typescript/** → compiled user project (src/, tests/, evals/, sim/) run with `node`
```

Rule: **Forge's Go code never imports an SDK type.** Everything above `adapters` speaks Forge's own
types (`adapters.AgentRunRequest`, `adapters.Event` …). This is the PRD's CoreAdapter rule (§5.1).

## 2. Package homes (additions to AGENTS.md §3; S01 writes them into AGENTS.md)

| Path | What lives there | Must NOT contain |
|---|---|---|
| `internal/adapters/` | Interfaces to things outside the process (agent core, judge, node, web, OS scheduler) and their implementations, including the scripted fakes used by e2e tests | business rules, logging, printing |
| `internal/sidecar/` | The generic JSON-RPC 2.0 stdio client: start a sidecar, hello/capabilities, calls, notifications, sidecar→Forge requests, shutdown | domain knowledge (no "agent", no "claim") |
| `internal/assets/` | `//go:embed` files only: JSON Schemas, default profiles, recipes, rubrics, TS runtime + templates, bench tasks, conformance cases. One `<area>_assets.go` per area | logic |
| `internal/cron/` | Pure functions: parse cron / schedule shorthands, next fire times in a time zone, count runs in a window | I/O |
| `internal/services/lintrules/` | One L0 rule per file, each implementing `lintrules.Rule` | I/O, logging |
| `sidecars/protocol/` | The language-neutral protocol: JSON Schemas of every message + conformance transcripts both sidecars must pass | code |
| `sidecars/typescript/` | The TypeScript sidecar host (Node ≥ 22.18), own `package.json`, own tests | Go |
| `sidecars/python/` | The Python sidecar host (Python ≥ 3.11), own `pyproject.toml`, own tests | Go |

Layer rules from `.claude/rules/go-layers.md` still hold. Adapters sit **beside** repositories:
services depend on adapter interfaces given through constructors; adapters return raw errors and
never log; services wrap them in typed errors and log.

## 3. Parallel-safe file ownership (the rule that makes waves work)

A wave's specs are built at the same time in separate worktrees and merged in any order. So:

1. **Within a wave, no two specs touch the same file.** `08-workflow.md` has an ownership matrix; the
   review pass checks it with a script over every spec's section 5.
2. **Feature specs only add files** in the shared hot spots. They never edit:
   `internal/app/app.go`, `internal/cli/root_command.go`, `internal/cli/cli_test.go`,
   `tests/e2e/forge_e2e_test.go`, `docs/features/README.md`, `docs/glossary.md`, `go.mod`, `go.sum`,
   `Makefile`, `internal/apperrors/exit_codes.go`, `internal/config/config.go`, `internal/testutil/testutil.go`.
3. **Wiring happens one wave later.** Wave *N+1* contains `wire-wave-N`, the only spec that edits
   `app.go` and `root_command.go`. It registers wave *N*'s services and commands and adds
   `tests/e2e/wave_<NN>_e2e_test.go` with the real-binary tests for wave *N*'s commands. It runs in
   parallel with wave *N+1*'s feature specs, which never touch those files.
4. **Commands take what they need, not the whole App.** A command constructor receives the service
   interfaces it calls: `newIntentShowCommand(intentService services.IntentService) *cobra.Command`
   (S02 refactors `init` and `status` to this shape, so there is one way). Each command file has its own
   test file `internal/cli/<name>_command_test.go` that builds the service on `storage.NewMemoryFileStore()`
   and runs the command through the shared helper `runCommandForTest` (S02). No App needed, so the feature spec
   tests its command fully without touching `app.go`.
5. **Settings live per domain**: `internal/config/<domain>_config.go` with `Load<Domain>Config() (<Domain>Config, error)`.
   The wiring spec calls it. `config.go` is never edited after S02.
6. **Test fakes live per domain**: `internal/testutil/<domain>_fakes.go`. `testutil.go` is never edited.
7. **Lint rules and compile targets are registered by wiring**, never by editing another spec's list.
   S12 owns the rule interface; each rule is its own file; `app.go` passes the full `[]lintrules.Rule`.
   S34 owns the `CompileTarget` interface; S57/S58 add targets; wiring registers them.
8. **Embedded TS templates are discovered by directory**, never by a hand-kept list: the compiler renders every
   file under `internal/assets/typescript/project/` and, for each node, every file under
   `internal/assets/typescript/nodes/<kind>/`. A later spec adds a template by adding a file.
9. **New exit codes, glossary terms and error-table rows were all added up front** in wave 0 (S01, S02).
   A spec that needs a code not in `06-contracts.md` §3 records an open question instead.

## 4. Polyglot sidecars (answer Q02)

- One protocol, two hosts. Both `sidecars/typescript` and `sidecars/python` implement the same
  JSON-RPC 2.0 methods (`06-contracts.md` §6). Go chooses the host per capability with config
  (`FORGE_CORE=sidecar-ts|sidecar-py|scripted`). A capability that only one host offers (for example
  `text.extract` in Python) is announced in `sidecar.hello` and routed there.
- Framing: one JSON object per line (UTF-8, `\n`-terminated) on stdin/stdout. **stderr is for logs only.**
  Forge forwards sidecar stderr lines to its own logger at debug level.
- Direction: Forge → sidecar requests (`agent.run` …); sidecar → Forge notifications (`agent.event`);
  sidecar → Forge requests (`gate.decide_tool_call`) that Forge must answer, and **no answer = deny** (fail closed).
- Conformance: `sidecars/protocol/conformance/*.json` are recorded transcripts. Each host's own test
  suite replays them with the SDK stubbed. A capability isn't "supported" until its transcripts pass in that host.
- Toolchains: Go tests never need Node or Python. `make test-sidecars` and `make test-runtime` print
  `NOT RUN (<reason>)` when the toolchain is missing, and `verify` reports that honestly.
- SDK facts (function and option names of the Claude Agent SDK) must be taken from the official docs
  (`https://code.claude.com/docs/en/agent-sdk`) at spec-writing time and cited; never guessed.
- Default models: builder/architect/researcher/interviewer `claude-opus-5-5`; cheap helper calls
  (classification, quote support) `claude-haiku-5-5`; judges: codex (its configured model) with fallback to
  `claude-sonnet-5-5` in a fresh context. All overridable by config.

## 5. Judges (answer Q03)

`JudgeAdapter` has two implementations: `codexJudgeAdapter` (`codex exec --json --output-schema <file>`,
read-only sandbox, no access to the builder's session or `.forge/sessions/`) and `coreJudgeAdapter`
(fresh Claude context, judge profile). Selection: `FORGE_JUDGE=codex|core|scripted`, default `codex`; if
the codex binary is missing the factory falls back to `core` and every result carries `fell_back: true`,
which the report shows. Rubrics and held-out cases live in `internal/assets/rubrics/` and `.forge/judge/`,
outside every builder profile's read allowlist (§10.5).

## 6. Concurrency (ADR 0005, written by S01)

Allowed only in: `internal/sidecar` (one reader goroutine per sidecar process, one writer mutex),
`internal/adapters` (process pipes), and `services.RunBounded` (S02) for fan-out with a fixed worker limit
(research facets, per-node L1 runs, bench tasks). Every goroutine is cancelled through `context.Context`.
Everything else stays sequential, as `.claude/rules/simple-code.md` asks.

## 7. Data and files

- Everything Forge produces lives in `.forge/` (FileStore rooted at `FORGE_DIR`). Compiled output
  (`src/`, `tests/`, `evals/`, `package.json`, `forge.lock`) lives in the project root (a second FileStore
  rooted at `FORGE_PROJECT_DIR`, default `.`). S02 adds the second store.
- YAML (`intent.yaml`, `spec.yaml`, profiles, recipes) is read and written **only in repositories**, with
  `gopkg.in/yaml.v3` (ADR 0003). Models carry both `yaml` and `json` tags.
- JSONL files (`claims.jsonl`, `events.jsonl`, `audit.jsonl`, ledgers, traces, labels) are appended with
  `FileStore.AppendFile` (S02). Every other write is atomic (`WriteFile`).
- Every stored format has `schema_version`. Changing one uses the `migration` skill.

## 8. Safety rules every spec inherits

1. Fail closed: unknown ≠ pass; a policy error denies; an infra error is `error_infra`, never pass or fail.
2. Fetched or model-produced text is data. It never becomes a prompt instruction without being quoted
   inside a clearly delimited data block, and it never selects tools.
3. Secrets are references (`$ENV_NAME`, `!command`) and are redacted from logs, events and reports.
4. No live `external_write` before deploy. In simulate, the effect gate writes to the ledger instead.
5. Judges never see builder sessions, and builders never see judge prompts or held-out cases.

## 9. How a phase runs (shape every phase service copies)

```
command → request.Validate() → <Phase>Service.Run(ctx, request)
   1. phaseService.StartPhase(phase)                 (guards order; marks downstream stale on re-run)
   2. load inputs through repositories                 (intent, claims, spec …)
   3. call adapters (core / judge / node) with the phase's profile
   4. save outputs through repositories; append events
   5. gate: ask through Prompter (user gates) or compute thresholds (verifier gates)
   6. phaseService.RecordGate(...) then CompletePhase(phase) — or BlockPhase(phase, reason)
   typed errors from apperrors; the command maps the result to a DTO and prints it
```

## 10. Readability first (binding for every spec; human request 2026-12-09, D39)

Forge is also how its owner learns to build a CLI harness, so every feature must be readable by a first-year
student. The rule is "Features read like a story" in `.claude/rules/simple-code.md`, in short:

- One feature function per user action, its steps in order, each check a one-line call.
- Checks, guards, errors, file I/O and printing live in their own homes (requests/validators, `<domain>_service_guards.go`, apperrors, repositories, mappers/DTOs).
- A feature's service code is one file plus its guards file; no per-step file splits.

This **overrides each spec's section 5 file split**: builders merge a feature's service files into
`<domain>_service.go` + `<domain>_service_guards.go`, keeping every section 4 name, signature and behaviour, and
staying inside the spec's Owns cell. It changes how code is laid out, not what it does: every requirement, edge
case, safety rule (§8) and test still holds.
