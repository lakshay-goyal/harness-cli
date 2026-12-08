# S01 · Foundation docs and ADRs

- **Feature:** 002-forge-v1 · **Tier:** standard · **Wave:** 0 · **Depends on:** none
- **Requirements covered:** REQ-X01
- **Implementation style:** beginner-first (D39). Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action that a first-year student can follow top to bottom; validation, guards, error handling and file I/O live in their own homes and are one-line calls; a feature's service code is `<domain>_service.go` + `<domain>_service_guards.go`. That rule wins over the file split in section 5; names, signatures, behaviour and tests in this spec do not change.

## 1. Problem
The repo's written rules describe a single-domain skeleton. They forbid every dependency except Cobra
(`AGENTS.md:25`, ADR 0002) and every goroutine (`AGENTS.md:26`). They say that a new command is added
to `root_command.go` and a new domain is wired in `app.go` (`.claude/rules/go-layers.md:24-25`), and the
exit-code table stops at 4 (`docs/architecture/errors-and-validation.md:28-38`). The 002 program
needs yaml.v3, two sidecar hosts in TypeScript and Python, bounded fan-out, codex judges, exit codes 5–10
and parallel waves whose specs never share a file (`05-architecture.md` §2–§8, `decisions.md` D01–D12).
If those rules are not written down before wave 1, eight parallel builders each invent their own answer,
and reviewers have no rule to check against. This spec changes only docs. It records the five decisions
as ADRs and brings every convention document in line with `05-architecture.md` and `06-contracts.md`.
The PRD parts it documents are §5.1 (the CoreAdapter rule), §10 (the verification ladder L0–L5), §10.5
(judge isolation) and §14 (safety).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | THE SYSTEM SHALL have five ADR files `docs/decisions/0003-…` to `0007-…` with the file names in §4.1. Each SHALL have the `_template.md` headings, `Status: accepted`, `Date: 2026-11-28` and a `Sources:` line naming the answer and decision ids it records. |
| R02 | THE SYSTEM SHALL list ADRs 0003–0007 in `docs/decisions/README.md`, each row linking to its file with status `accepted`. |
| R03 | THE SYSTEM SHALL list every path of `05-architecture.md` §2 in the `AGENTS.md` §3 repo map, with its "What lives there" and "Must NOT contain" cells. |
| R04 | THE SYSTEM SHALL state in `AGENTS.md` §2 that `gopkg.in/yaml.v3` is allowed only in `internal/repositories` (ADR 0003) and that goroutines are allowed only where ADR 0005 says. |
| R05 | THE SYSTEM SHALL describe in `AGENTS.md` §4–§5 and `.claude/rules/go-layers.md` the command-constructor shape (a command receives the service interfaces it calls) and the wire-wave rule (only `wire-wave-N` edits `app.go` and `root_command.go`). |
| R06 | THE SYSTEM SHALL add rows to `.claude/rules/go-layers.md` for `adapters`, `sidecar`, `assets`, `cron` and `lintrules`, each with its allowed and forbidden content from `05-architecture.md` §2. |
| R07 | THE SYSTEM SHALL add rules to `.claude/rules/testing.md` for per-command test files via `runCommandForTest`, per-domain fakes, TypeScript tests (`node --test`), Python tests (`pytest`), `NOT RUN` reporting and the e2e hand-off to the wire-wave spec. |
| R08 | THE SYSTEM SHALL define every term of §4.5 in `docs/glossary.md` exactly once, and SHALL update the existing `Phase` and `Gate` rows instead of adding duplicates. |
| R09 | THE SYSTEM SHALL show exit codes 0–10 in `docs/architecture/errors-and-validation.md` with the same code, constant, meaning and example error as `06-contracts.md` §3. |
| R10 | THE SYSTEM SHALL have `docs/architecture/polyglot-sidecars.md` with the sections of §4.6, naming every method and every error code of `06-contracts.md` §6. |
| R11 | THE SYSTEM SHALL describe in `docs/testing/testing-strategy.md` the TypeScript and Python suites, how `make test-sidecars` and `make test-runtime` run them, and the `NOT RUN (<reason>)` line when a toolchain is missing. |
| R12 | THE SYSTEM SHALL describe in `docs/architecture/overview.md` the adapters and sidecar layers, the two file stores (`FORGE_DIR`, `FORGE_PROJECT_DIR`), JSONL appends, the safety rules of `05-architecture.md` §8 and every environment variable of `06-contracts.md` §4 with its owner. |
| R13 | THE SYSTEM SHALL add rows to `docs/architecture/naming.md` for the new file shapes of §4.7. |
| R14 | IF any owned doc contains an unfinished-work marker (the three marker words that `.claude/scripts/check_spec.sh` rejects), or a relative link that does not resolve from that doc's folder, THEN the doc check SHALL fail and name the file and the link. |
| R15 | WHEN the docs are changed THE SYSTEM SHALL still pass `make verify` (this spec changes no code). |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | ADR 0003: allow `gopkg.in/yaml.v3` v3.0.1, imported only by `internal/repositories`. Models carry `yaml` and `json` tags. | 03-answers.json Q01; decisions.md D01; 05-architecture.md §7 |
| D02 | ADR 0003 records the upstream archive (2025-04-01) and the maintained fork `go.yaml.in/yaml/v3` as a risk to watch. The module path does not change. | research.md #1 (https://github.com/yaml/go-yaml); 03-answers.json Q01 |
| D03 | ADR 0004: two in-repo sidecar hosts (`sidecars/typescript`, `sidecars/python`) speak one JSON-RPC 2.0 protocol over stdio. Go starts them as child processes. `FORGE_CORE` picks the host. A capability that only one host has is announced in `sidecar.hello` and routed there. | 03-answers.json Q02; decisions.md D02; 05-architecture.md §4 |
| D04 | Framing rules come from the MCP stdio transport: one message per line, no embedded newline, stdout only for messages, stderr for logs. Shutdown order is `sidecar.shutdown`, then close stdin, then kill. | research.md #4 (https://modelcontextprotocol.io/specification/2025-06-18/basic/transports) |
| D05 | `agent.event` is a JSON-RPC notification (no `id`, never answered). Forge's error codes -32001…-32004 sit in the implementation-defined server range. A parse error answer has `id: null`. | research.md #3 (https://www.jsonrpc.org/specification); 06-contracts.md §6 |
| D06 | ADR 0005: goroutines, channels and `sync` only in `internal/sidecar` (one reader goroutine per process, one write mutex, one pending-call-map mutex, one buffered channel per pending call), `internal/adapters` (process pipes; the scripted adapters' use-counter `sync.Mutex`; the sidecar core adapter's `startMutex` and `stateMutex`, no extra goroutine) and `services.RunBounded` (goroutines, a buffered slot channel, a `sync.WaitGroup`). Each goroutine is cancelled through `context.Context`. The `MemoryFileStore` mutex stays. The ADR lists each of these by name, so a reviewer can reject any other. It also says in one line that it governs Go code only: the sidecar hosts' own concurrency (the Node event loop in S15, Python `asyncio` in S16) is outside its scope. | decisions.md D06; 05-architecture.md §6; S09 D07; S07 D20 (Q06); S17 D13; S02 D09 |
| D07 | ADR 0006 records one decision with three parts: exclusive file ownership per wave, `wire-wave-N` in wave N+1 as the only editor of the hot spots, and command constructors that take service interfaces. | decisions.md D04, D05; 05-architecture.md §3; research.md #6 (https://adr.github.io/) |
| D08 | ADR 0007: `JudgeAdapter` runs `codex exec` (`--json`, `--output-schema`, `-s read-only`, `--ephemeral`). When codex is missing it falls back to a fresh-context Claude judge on `claude-sonnet-5-5`, and every result carries `fell_back: true`. Exact argv belongs to S18. | 03-answers.json Q03; decisions.md D03, D08, D12; research.md #5 (`codex exec --help`, codex-cli 0.172.0) |
| D09 | Default models are written in ADR 0004 and 0007 Consequences: builder, architect, researcher and interviewer `claude-opus-5-5`; helper `claude-haiku-5-5`; judge fallback `claude-sonnet-5-5`; all overridable. | decisions.md D08; 05-architecture.md §4 |
| D10 | TS rules in testing docs: Node ≥ 22.18, `node --test`, type stripping, zero npm packages in tests, erasable syntax only (no `enum`, no runtime `namespace`, `import type` for types, file extensions in imports). | decisions.md D07; research.md #2 (https://nodejs.org/api/typescript.html) |
| D11 | The exit-code table in docs gets four columns (code, constant, meaning, example error), copied from 06-contracts. | 06-contracts.md §3; decisions.md D10 |
| D12 | Each ADR adds a `- **Sources:**` line under `Date`. The template itself is not changed. | research.md #6 ("reject a new template"); docs/decisions/_template.md:1-17 |
| D13 | Docs may name S02's seams (`AppendFile`, `ListFiles`, `DeleteFile`, `RunBounded`, `runCommandForTest`, `ProjectFileStore`, `make test-sidecars`, `make test-runtime`) before S02 merges, but only with the shape in 06-contracts §5 S02. They add no extra signature detail. | 06-contracts.md §5 S02 (binding); WRITER-BRIEF §4 |
| D14 | `L0` has two meanings: lint layer and autonomy level. The glossary keeps them apart as "Ladder layer" and "Autonomy level", each naming the other in "Not to be confused with". | 00-prd.md §10 (L0–L5); PRD §7.1 (`autonomy: L1 # L0 draft-only …`) |
| D15 | The doc checks in §10 are run by the builder and pasted into the built note. They are not committed as a script, because no script path is in S01's Owns. | 08-workflow.md S01 Owns cell |
| D16 | `.claude/rules/testing.md` frontmatter adds `"**/*.test.ts"`, `"sidecars/**"` and `"internal/assets/typescript/**"`, so the rule loads for TS and Python test work too. | 05-architecture.md §2 (sidecars), 06-contracts.md §7 (runtime tests) |

## 4. Contracts
This spec has no Go code. Its contract is the content of each doc. The builder writes the text in plain
English (short sentences); the tables below fix what must be there.

### 4.1 ADR files
| file | title | Decision (what the ADR says) | Options considered (at least) | Consequences (at least) | Sources line |
|---|---|---|---|---|---|
| `docs/decisions/0003-yaml-v3-in-repositories-only.md` | YAML with gopkg.in/yaml.v3, in repositories only | D01. Repositories decode YAML with known fields only (S02's codec). | stdlib JSON for everything (bad: PRD §7 files are YAML); yaml.v3 everywhere (bad: leaks format into services); a hand-written parser (bad: risk); `go.yaml.in/yaml/v3` (good: maintained; bad: not the answered choice) | adds one module to `go.mod` (by S02); upstream archived 2025-04-01, watch for security fixes, switching is an import-path change (D02) | `03-answers.json Q01 · decisions.md D01` |
| `docs/decisions/0004-polyglot-sidecars-json-rpc-stdio.md` | Polyglot sidecars over JSON-RPC 2.0 stdio | D03, D04, D05. Go never imports an SDK type (PRD §5.1). SDK names come from official docs (D12 of decisions.md). | Go-only with HTTP to the API (bad: rebuilds the agent loop); one TS host only (bad: no Python capabilities); gRPC or HTTP between processes (bad: extra deps, ports); MCP as the transport (good: prior art; bad: wrong roles) | Go tests never need Node or Python; toolchain suites print `NOT RUN`; new capability = schema + transcripts + host code; default models (D09) | `03-answers.json Q02 · decisions.md D02, D07, D08, D12` |
| `docs/decisions/0005-bounded-concurrency.md` | Concurrency only in three places | D06, with a table `| place | goroutines | channels | sync | owner spec |` naming: `internal/sidecar` client (S09), scripted core/judge adapters' mutex (S07), sidecar core adapter `startMutex` + `stateMutex` (S17), `services.RunBounded` (S02), `MemoryFileStore` mutex (existing); plus a scope line: sidecar hosts' Node/`asyncio` concurrency is outside the ADR (Go only) | sequential everywhere (bad: research facets and per-node L1 runs too slow); free goroutines (bad: races, unreadable) | `go test -race` must pass in `internal/sidecar`, `internal/adapters`, `internal/services`; reviewers reject goroutines elsewhere | `decisions.md D06` |
| `docs/decisions/0006-parallel-waves-and-wire-wave-specs.md` | Parallel waves, wire-wave specs and command constructors | D07: the nine rules of `05-architecture.md` §3, written in full | one spec at a time (bad: 73 specs in sequence); shared edits with merge fixes (bad: conflicts, broken builds); commands taking `*app.App` (bad: every command test edits `app.go`) | the hot-spot list; a spec in wave N relies only on 06-contracts or an earlier spec's §4; new exit codes and glossary terms only from wave 0 | `decisions.md D04, D05 · 05-architecture.md §3` |
| `docs/decisions/0007-judges-on-codex-with-fallback.md` | Judges on codex exec, with a Claude fallback | D08. Judges never see builder sessions or `.forge/sessions/`. Builders never see `.forge/judge/` or rubrics (PRD §10.5). | same Claude model as the builder (bad: self-grading); only codex (bad: hard dependency); scripted judges only (bad: no real check) | `FORGE_JUDGE=codex|core|scripted`; reports show `fell_back`; codex flags are re-checked at S18 time | `03-answers.json Q03 · decisions.md D03, D08, D12` |

Each file: `# 000N · <ADR title from the table>`, `- **Status:** accepted`, `- **Date:** 2026-11-28`, `- **Sources:** …`,
then `## Context`, `## Decision`, `## Options considered` (table `| Option | Good | Bad |`), `## Consequences`.
The README index adds the rows `| 0003 | [<ADR title>](0003-yaml-v3-in-repositories-only.md) | accepted |` and so on.

### 4.2 `AGENTS.md` changes
- §2: the dependency bullet becomes "Use only the standard library, Cobra and `gopkg.in/yaml.v3` (repositories only, ADR 0003), unless an ADR in `docs/decisions/` says otherwise." The goroutine bullet becomes "Don't use generics, reflection or `init()` unless a spec says why. Goroutines, channels and `sync` only where ADR 0005 allows."
- §3 repo map: the eight rows of `05-architecture.md` §2, copied cell for cell. The `internal/cli/` row adds "each command's constructor takes the service interfaces it calls"; the `internal/testutil/` row adds "per-domain fakes in `<domain>_fakes.go`"; the `internal/config/` row adds "one `<domain>_config.go` per domain".
- §4: under the flow, one paragraph: commands are `new<Action>Command(<domain>Service services.<Domain>Service) *cobra.Command`; `app.go` builds services; `root_command.go` registers commands; in a wave program only `wire-wave-N` edits those two files (ADR 0006).
- §5 table: the "tests" row adds `internal/cli/<name>_command_test.go` (via `runCommandForTest`). New row "a sidecar capability | `docs/architecture/polyglot-sidecars.md`".
- §7: adds `make test-race` ("Go tests with the race detector, ADR 0005"), `make test-sidecars` and `make test-runtime` ("prints NOT RUN when node or python is missing"). The names come from S02 §4.9, written together with this spec.

### 4.3 `.claude/rules/go-layers.md` rows
| Package | Allowed | Forbidden |
|---|---|---|
| `adapters` | interfaces to outside things (core, judge, node, web, scheduler) + implementations incl. scripted fakes; raw errors | business rules, logging, printing, SDK types above this package |
| `sidecar` | generic JSON-RPC 2.0 stdio client; the reader goroutine, write mutex, pending-call mutex and per-call channels of ADR 0005 | domain knowledge |
| `assets` | `//go:embed` files, one `<area>_assets.go` per area | logic |
| `cron` | pure schedule functions | I/O |
| `lintrules` | one L0 rule per file implementing `lintrules.Rule` | I/O, logging |

Bullets 2–3 become: "A new domain's services are built in `internal/app/app.go` and its commands registered in `internal/cli/root_command.go`. In a wave program only the `wire-wave-N` spec edits those files (ADR 0006)." New bullet: "Services depend on adapter interfaces through constructors. Adapters return raw errors; the service wraps and logs them."

### 4.4 `.claude/rules/testing.md` new bullets
1. Each command has `internal/cli/<name>_command_test.go`. It builds the real service on `storage.NewMemoryFileStore()` and runs the command with `runCommandForTest(t, command, standardInput, arguments...)`.
2. Fakes shared by several test files live in `internal/testutil/<domain>_fakes.go`. `testutil.go` is not edited after wave 0.
3. TypeScript tests run with `node --test` on Node ≥ 22.18, type stripping, zero npm packages, erasable syntax only (D10).
4. Python tests run with `pytest` on Python ≥ 3.11.
5. A suite whose toolchain is missing prints `NOT RUN (<reason>)`. That is never reported as passed.
6. Feature specs do not write e2e tests. Their §7 hands rows marked `e2e (handed to wire-wave-N)` to the wiring spec, which adds `tests/e2e/wave_<NN>_e2e_test.go`.
7. Go tests never need Node, Python, codex or the network.

### 4.5 Glossary rows (`| **Term** | Meaning | Not to be confused with |`)
| Term | Meaning (the builder may reword, not change) | Not to be confused with |
|---|---|---|
| Phase (updated) | intake → research → design → build → verify → simulate → deploy → monitor. Status is pending, running, passed, blocked or stale. | a Stage |
| Gate (updated) | A point where work stops until a human approves or a check passes. Named gates: `intent_signed`, `gaps_acknowledged`, `variant_picked`, `build_compiled`, `verify_thresholds`, `simulation_accepted`, `canary_slo`. | Guard; Tool-call gate; Effect gate |
| Stale | A phase that passed before an earlier phase was re-run. It must run again. | blocked |
| Success criterion | `SC1…` in the Intent Contract; a testable statement checked by a named check type. | a lint rule |
| Claim | `C1…` in `research/claims.jsonl`: one cited fact with its source quote. Only verified claims shape the reference workflow. | an assumption |
| Reference workflow | `research/reference.json`: the good-practice version of the process built from verified claims. | Workflow Spec |
| Gap | `G1…` in `research/gaps.json`: a difference between the reference workflow and the request. The user adopts, rejects or defers it. | a lint finding |
| Variant | One of 2–3 alternative Workflow Specs `a`, `b`, `c` under `variants/<id>/`, each from a forked session. | an A/B comparison of Forge binaries |
| Autonomy level | `L0` draft only · `L1` approve each send · `L2` approve the first N runs · `L3` automatic with monitors. Set in the Intent Contract. | Ladder layer; lint rule id |
| Ladder layer | One of the verification layers `L0` spec lint · `L1` node contract tests and LLM-node evals · `L2` edge/integration · `L3` simulation · `L4` intent conformance · `L5` production canary. | Autonomy level |
| Lint rule | One L0 check with id `L0-01…`, one file in `internal/services/lintrules/`. | Ladder layer L0 |
| Traceability matrix | `traceability.json`: every success criterion mapped to nodes and tests. | a test manifest |
| Canary | The first N production runs, at the contract's canary autonomy level, watched by monitors before the `canary_slo` gate. | Simulation |
| Simulation | A full run on a virtual clock where every `external_write` goes to the ledger. | Canary |
| Ledger | `sim/<run-id>/ledger.jsonl`: the writes a simulated run would have made, recorded instead of sent. | the audit log |
| Effect gate | Runtime code (`effect_gate.ts`) in front of every external write: live sends, simulate records to the ledger. | Tool-call gate |
| Tool-call gate | The Go service that allows or denies each agent tool call (`gate.decide_tool_call`). It fails closed. | Effect gate |
| Fail closed | Unknown, error or timeout counts as deny or not-passed, never as pass. | — |
| Agent profile | Tools, write allowlist, read denylist, mode and budget for one agent role (builder, judge …). | a recipe |
| Recipe | A versioned markdown package per domain or connector with checklists, known limits and fixtures. | Agent profile |
| Sidecar | A child process (`sidecars/typescript` or `sidecars/python`) that runs the agent core and speaks the sidecar protocol. | an adapter |
| Capability | A protocol method a sidecar announces in `sidecar.hello`, such as `agent.run` or `text.extract`. | a tool |
| Adapter | A Go interface in `internal/adapters` for something outside the process, with its implementations. | a sidecar |
| Judge | A model that grades output against a rubric, run by `JudgeAdapter` apart from builders. `fell_back: true` marks the Claude fallback. | the builder |
| Wire-wave spec | `wire-wave-N`, in wave N+1: the only spec that edits `app.go` and `root_command.go`, and adds wave N's e2e tests. | a feature spec |
| Wave | A set of specs built at the same time in separate worktrees; no shared files. | a Phase |

### 4.6 `docs/architecture/polyglot-sidecars.md` sections
1. Why sidecars (PRD §5.1, ADR 0004). 2. Picture: Go ⇄ host, stdin/stdout/stderr. 3. Framing (D04).
4. Directions: requests, the `agent.event` notification, the `gate.decide_tool_call` request with 5 s timeout ⇒ deny (D05).
5. Method table copied from 06-contracts §6 (all eight methods). 6. Error codes -32001 to -32004 plus standard -32700 and -32600 to -32603.
7. Capability routing via `FORGE_CORE` and `sidecar.hello`. 8. Toolchains (Node ≥ 22.18, Python ≥ 3.11) and `NOT RUN`.
9. Conformance transcripts in `sidecars/protocol/conformance/` (S09 is the normative owner; this page is a summary).
10. How to add a capability: schema, transcripts, host code in one or both hosts, Go caller, tests.

### 4.7 `docs/architecture/naming.md` new file rows
| Kind | Shape | Example |
|---|---|---|
| Command test | `<action>_command_test.go` | `intent_command_test.go` |
| Domain config | `internal/config/<domain>_config.go` | `core_config.go` |
| Test fakes | `internal/testutil/<domain>_fakes.go` | `intent_fakes.go` |
| Embedded assets | `internal/assets/<area>_assets.go` | `profile_assets.go` |
| Lint rule | `internal/services/lintrules/<rule>.go` | from S12's §4 |
| Wave e2e test | `tests/e2e/wave_<NN>_e2e_test.go` | `wave_01_e2e_test.go` |
And one code row: `| Command constructor | new + action + Command, takes service interfaces | newIntentShowCommand(intentService) | newIntentShowCommand(application) |`.

### 4.8 Exit-code table (`docs/architecture/errors-and-validation.md`)
Header `| Code | Constant | Meaning | Example error |`; rows 0–10 copied from 06-contracts.md §3 (constant in backticks).
Line 38 becomes: "Codes 0–10 were all added in wave 0 of 002 (ADR 0006). A spec that needs a new code records an open question."

### 4.9 Commands
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| none (docs only) | — | — | — | — |

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | `docs/decisions/0003-yaml-v3-in-repositories-only.md` | new | docs | §4.1 row 1 | `docs/decisions/_template.md`, `0002-cobra-and-standard-library-only.md` |
| 2 | `docs/decisions/0004-polyglot-sidecars-json-rpc-stdio.md` | new | docs | §4.1 row 2 | same |
| 3 | `docs/decisions/0005-bounded-concurrency.md` | new | docs | §4.1 row 3 | same |
| 4 | `docs/decisions/0006-parallel-waves-and-wire-wave-specs.md` | new | docs | §4.1 row 4 | same |
| 5 | `docs/decisions/0007-judges-on-codex-with-fallback.md` | new | docs | §4.1 row 5 | same |
| 6 | `docs/decisions/README.md` | changed | docs | five index rows | its own rows `:10-11` |
| 7 | `docs/architecture/errors-and-validation.md` | changed | docs | §4.8 | its own table |
| 8 | `docs/architecture/polyglot-sidecars.md` | new | docs | §4.6 | `docs/architecture/overview.md` style |
| 9 | `docs/architecture/overview.md` | changed | docs | layer picture gains `adapters` beside repositories and `sidecar` below it; "Adding a new domain" steps 7–9 use constructors, `<name>_command_test.go` and wiring by the wire-wave spec; new sections "Two file stores", "Safety rules" (05 §8, five rules), "Environment variables" (06-contracts §4, variable/default/owner); the "future pieces" table points at 05-architecture §2; link to `polyglot-sidecars.md` | its own sections |
| 10 | `docs/architecture/naming.md` | changed | docs | §4.7 | its own tables |
| 11 | `docs/testing/testing-strategy.md` | changed | docs | level table: Command row → `internal/cli/<name>_command_test.go`; new rows "Sidecar (TS / Python)" (`sidecars/*/`, `make test-sidecars`) and "Runtime (TS)" (`internal/assets/typescript/**`, `make test-runtime`), "Conformance" (transcripts); new section "Toolchains and NOT RUN" with D10 rules | its own table |
| 12 | `.claude/rules/go-layers.md` | changed | rules | §4.3 | its own table |
| 13 | `.claude/rules/testing.md` | changed | rules | §4.4 + frontmatter D16 | its own bullets |
| 14 | `docs/glossary.md` | changed | docs | §4.5 (update Phase, Gate; add the rest) | its own rows |
| 15 | `AGENTS.md` | changed | contract | §4.2 | its own tables |
| 16 | `docs/features/002-forge-v1/built/S01-foundation-docs-adrs.md` | new | docs | what changed, plus the output of every §10 doc check | — |

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | the docs exit-code table drifts from 06-contracts §3 (a code, constant or example differs) | DC01 prints `MISSING exit code row: | 5 | \`ExitCodeGateNotPassed\`` and exits 1 |
| E02 | an ADR file name does not match its README link | DC02/DC12 print the broken link and exit 1 |
| E03 | a glossary term appears twice (for example a second `Phase` row) | DC07 prints `term Phase: 2 rows` and exits 1 |
| E04 | `L0` used without saying which meaning | the Autonomy level and Ladder layer rows each name the other (D14); DC07 checks both rows exist |
| E05 | a doc names an S02 seam with a signature that differs from 06-contracts §5 S02 | the reviewer blocks it (D13); names only, no new parameters |
| E06 | a relative link from `AGENTS.md` (repo root) versus from `docs/architecture/` (two levels down) | DC12 resolves every link from its own file's folder |
| E07 | `docs/README.md` and `.claude/README.md` are not owned | not edited; `polyglot-sidecars.md` is reachable from `AGENTS.md` and `overview.md` (Q01, Q02) |
| E08 | a doc mentions `go.yaml.in/yaml/v3` as if it were used | only ADR 0003 names it, as an option and a risk; DC04 checks `gopkg.in/yaml.v3` is the named module |
| E09 | `simple-code.md` still says "no goroutines" | it already allows them when "a spec or ADR explains why"; ADR 0005 is that ADR (Q03) |
| E10 | a doc copies the normative protocol schema | `polyglot-sidecars.md` says S09's `sidecars/protocol/` is normative and gives a summary only |

## 7. Test plan (TDD order)
Every row is a doc check from §10. Run it on today's docs first; it must fail (red). Then write the docs until it passes.

| id | requirement | level | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R09 | doc check DC01 | CheckExitCodeTableMatchesContracts | `docs/architecture/errors-and-validation.md` | rows 0–10 match 06-contracts §3 (E01) |
| T02 | R01, R02 | doc check DC02 | CheckEachAdrExistsWithTemplateHeadingsAndIsIndexed | `docs/decisions/0003…0007-*.md`, `docs/decisions/README.md` | file, status, date, sources, four headings, index link (E02); ADR 0005 names `RunBounded`, `startMutex`, `stateMutex`, the scripted adapters' mutex and the pending-call mutex, and has the `asyncio` scope line (D06) |
| T03 | R03 | doc check DC03 | CheckRepoMapListsEveryNewPackageHome | `AGENTS.md` | eight `05 §2` rows present |
| T04 | R04, R05 | doc check DC04 | CheckAgentsNamesYamlAdrGoroutineAdrAndWireWaveRule | `AGENTS.md` | `ADR 0003`, `gopkg.in/yaml.v3`, `ADR 0005`, `wire-wave`, `runCommandForTest`, `make test-sidecars`, `make test-runtime` (E08) |
| T05 | R05, R06 | doc check DC05 | CheckGoLayersHasNewPackageRowsAndWireWaveRule | `.claude/rules/go-layers.md` | five rows + `wire-wave` + `ADR 0006` |
| T06 | R07 | doc check DC06 | CheckTestingRuleCoversCommandTestsToolchainsAndHandOff | `.claude/rules/testing.md` | `runCommandForTest`, `_fakes.go`, `node --test`, `pytest`, `NOT RUN`, `handed to wire-wave`, frontmatter `**/*.test.ts` |
| T07 | R08 | doc check DC07 | CheckGlossaryDefinesEachTermExactlyOnce | `docs/glossary.md` | every §4.5 term has exactly one row (E03, E04) |
| T08 | R10 | doc check DC08 | CheckPolyglotPageNamesEveryMethodAndErrorCode | `docs/architecture/polyglot-sidecars.md` | eight methods, -32001…-32004, -32700, `id: null`, `NOT RUN` |
| T09 | R11 | doc check DC09 | CheckTestingStrategyDescribesSidecarAndRuntimeSuites | `docs/testing/testing-strategy.md` | `make test-sidecars`, `make test-runtime`, `NOT RUN (`, `node --test`, `pytest`, `22.18`, `3.11`, `_command_test.go` |
| T10 | R12, R13 | doc check DC10 | CheckOverviewAndNamingCoverSeamsEnvAndFileShapes | `docs/architecture/overview.md`, `docs/architecture/naming.md` | every 06-contracts §4 variable, `ProjectFileStore`, `AppendFile`, `polyglot-sidecars.md`; naming rows of §4.7 |
| T11 | R14 | doc check DC11 | CheckOwnedDocsHaveNoTodoMarkers | all owned docs | no unfinished-work marker words |
| T12 | R14 | doc check DC12 | CheckEveryRelativeLinkResolves | all owned docs | each `](path)` exists from its file's folder (E02, E06) |
| T13 | R15 | repo check | VerifyStillPassesAfterDocsChange | — | `make verify` exits 0 |

## 8. Out of scope
- Any Go, TS, Python, `Makefile` or `go.mod` change (S02 owns them, same wave).
- `docs/README.md`, `.claude/README.md`, `.claude/rules/simple-code.md`, `docs/onboarding.md`, `docs/features/README.md` (not owned).
- The normative sidecar protocol schemas and transcripts (S09).
- Wiring: none. This spec adds no command or service, so the wire-wave spec registers nothing from it.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| Q01 | Should `docs/README.md` list `polyglot-sidecars.md`? | Not edited (not owned). The page is linked from `AGENTS.md` §5 and `overview.md`. The closeout spec (S73) or a docs-writing pass adds the index row. |
| Q02 | Should `.claude/README.md` show the wider `testing.md` paths? | Left unchanged; noted in the built note for the closeout spec. |
| Q03 | Should `.claude/rules/simple-code.md` name ADR 0003 and ADR 0005 explicitly? | Not edited (not owned). Its "unless a spec or ADR explains why" already covers both ADRs. |
| Q04 | Switch the YAML module to the maintained fork `go.yaml.in/yaml/v3`? | Keep `gopkg.in/yaml.v3` as answered in Q01; ADR 0003 records the risk. |
| Q05 | Commit the doc checks as a script under `.claude/scripts/`? | Not committed (no path in Owns); the checks live in §10 and their output in the built note. |
| Q06 | `make test-race` is not in 06-contracts; it comes from S02 §4.9 (same wave). Document it? | Yes in `AGENTS.md` §7, because both specs were written together. If S02 is built without it, the S01 builder drops that one line. |

## 10. Verification
Run from the repo root. Each check prints `MISSING …` lines and the block ends with `exit 1` when anything is missing.
```bash
set -u; problems=0; miss() { echo "MISSING $*"; problems=$((problems+1)); }
contracts=docs/features/002-forge-v1/06-contracts.md
# DC01 exit codes
awk '/^## 3\. Exit codes/,/^## 4\./' "$contracts" | grep -E '^\| [0-9]+ \|' | while IFS='|' read -r _ code constant meaning example _; do
  row="|$code|$constant|$meaning|$example|"; grep -qF "$row" docs/architecture/errors-and-validation.md || echo "MISSING exit code row: $row"; done
# DC02 ADRs
for n in 0003 0004 0005 0006 0007; do f=$(ls docs/decisions/$n-*.md 2>/dev/null | head -1); [ -n "$f" ] || { miss "ADR $n"; continue; }
  for h in '- **Status:** accepted' '- **Date:** 2026-11-28' '- **Sources:**' '## Context' '## Decision' '## Options considered' '## Consequences'; do grep -qF -- "$h" "$f" || miss "$f: $h"; done
  grep -qF "($(basename "$f"))" docs/decisions/README.md || miss "README link $f"; done
for s in RunBounded startMutex stateMutex 'scripted' 'pending-call' 'MemoryFileStore' 'asyncio'; do grep -qF "$s" docs/decisions/0005-*.md 2>/dev/null || miss "ADR 0005: $s"; done
# DC03 repo map
for p in internal/adapters/ internal/sidecar/ internal/assets/ internal/cron/ internal/services/lintrules/ sidecars/protocol/ sidecars/typescript/ sidecars/python/; do grep -qF "| \`$p\` |" AGENTS.md || miss "AGENTS.md row $p"; done
# DC04 AGENTS rules
for s in 'ADR 0003' 'gopkg.in/yaml.v3' 'ADR 0005' 'ADR 0006' 'wire-wave' 'runCommandForTest' 'make test-sidecars' 'make test-runtime' 'polyglot-sidecars.md'; do grep -qF "$s" AGENTS.md || miss "AGENTS.md: $s"; done
# DC05 go-layers
for s in '| `adapters` |' '| `sidecar` |' '| `assets` |' '| `cron` |' '| `lintrules` |' 'wire-wave' 'ADR 0006'; do grep -qF "$s" .claude/rules/go-layers.md || miss "go-layers.md: $s"; done
# DC06 testing rule
for s in 'runCommandForTest' '_fakes.go' 'node --test' 'pytest' 'NOT RUN' 'handed to wire-wave' '**/*.test.ts'; do grep -qF "$s" .claude/rules/testing.md || miss "testing.md: $s"; done
# DC07 glossary, each term exactly once
for t in 'Phase' 'Gate' 'Stale' 'Success criterion' 'Claim' 'Reference workflow' 'Gap' 'Variant' 'Autonomy level' 'Ladder layer' 'Lint rule' 'Traceability matrix' 'Canary' 'Simulation' 'Ledger' 'Effect gate' 'Tool-call gate' 'Fail closed' 'Agent profile' 'Recipe' 'Sidecar' 'Capability' 'Adapter' 'Judge' 'Wire-wave spec' 'Wave'; do
  c=$(grep -cF "| **$t** |" docs/glossary.md); [ "$c" = 1 ] || miss "term $t: $c rows"; done
# DC08 polyglot page
for s in sidecar.hello agent.run agent.fork agent.abort text.extract sidecar.shutdown agent.event gate.decide_tool_call -32001 -32002 -32003 -32004 -32700 'id: null' 'NOT RUN'; do grep -qF -- "$s" docs/architecture/polyglot-sidecars.md 2>/dev/null || miss "polyglot-sidecars.md: $s"; done
# DC09 testing strategy
for s in 'make test-sidecars' 'make test-runtime' 'NOT RUN (' 'node --test' 'pytest' '22.18' '3.11' '_command_test.go'; do grep -qF "$s" docs/testing/testing-strategy.md || miss "testing-strategy.md: $s"; done
# DC10 overview + naming
for v in $(awk '/^## 4\. Environment/,/^## 5\./' "$contracts" | grep -oE '`FORGE_[A-Z_]+`' | tr -d '`' | sort -u) ProjectFileStore AppendFile polyglot-sidecars.md; do grep -qF "$v" docs/architecture/overview.md || miss "overview.md: $v"; done
for s in '_command_test.go' '_config.go' '_fakes.go' '_assets.go' 'wave_<NN>_e2e_test.go' 'newIntentShowCommand'; do grep -qF "$s" docs/architecture/naming.md || miss "naming.md: $s"; done
owned="AGENTS.md .claude/rules/go-layers.md .claude/rules/testing.md docs/glossary.md docs/decisions/README.md docs/decisions/000[3-7]-*.md docs/architecture/overview.md docs/architecture/errors-and-validation.md docs/architecture/naming.md docs/architecture/polyglot-sidecars.md docs/testing/testing-strategy.md"
# DC11 markers
grep -nE 'TO''DO|T''BD|PLACE''HOLDER' $owned && miss "marker found"
# DC12 relative links
for f in $owned; do for l in $(grep -oE '\]\([^)#]+' "$f" | sed 's/^](//' | grep -vE '^(https?:|mailto:)'); do [ -e "$(dirname "$f")/$l" ] || miss "$f: link $l"; done; done
[ "$problems" -eq 0 ] || exit 1
```
DC01 counts its misses inside a pipe, so its lines are read from the output: any `MISSING exit code row` line fails the run.
```bash
make verify   # DC13: must exit 0; a docs-only change must not break it
```

## 11. Research notes
See `.work/S01/research.md`. Adopted: yaml.v3 archive risk in ADR 0003 (D02); Node type-stripping limits as TS rules (D10);
JSON-RPC notification and error-range rules (D05); MCP stdio framing and shutdown order (D04); only existing codex flags in ADR 0007 (D08);
one decision per ADR, existing template kept (D07, D12).
