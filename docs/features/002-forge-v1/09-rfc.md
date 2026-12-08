# RFC · Forge v1: a CLI harness that researches, builds and proves automation workflows

- **Feature:** 002-forge-v1 · **Status:** approved 2026-12-09 (D38) · **Date:** 2026-12-09 · **Base commit:** 004bb79
- **Scope:** the whole Forge PRD v0.2 (`architecture.html`; copied in `00-prd.md`): functional requirements F1–F16,
  the four non-functional requirements, §14 safety, and milestones M0–M4.
- **Plan size:** 85 specs in 14 waves (`08-workflow.md`), 55 requirement cards (`02-requirements.md`), decisions D01–D37 (`decisions.md`).
- **Owner skill:** `feature-rfc`. Approving this RFC starts the build: one worktree per spec, red tests first.

## Summary

Forge turns a plain-language automation request ("post my content calendar to X three times a day") into a
workflow that has been researched, built and proven before it touches a real account. It does not write its own
agent loop. It drives the Claude Agent SDK through a thin `CoreAdapter`, and spends its own code on what general
coding harnesses lack: a typed interview that ends in a signed **Intent Contract**, cited research with a gap
analysis, a typed **Workflow Spec** compiled to code, and a six-layer verification ladder (L0 lint → L4 intent
conformance, then L5 canary) whose report never counts "unknown" as a pass. Today the repo is a skeleton with three
commands (`init`, `status`, `version`). This RFC proposes how the whole PRD lands on it.

## Architecture

### System map

```mermaid
flowchart TB
  subgraph Interfaces
    CLI["forge … (internal/cli)"]
    EXEC["forge exec --json (S72)"]
    HTML["HTML verify report (S50)"]
  end
  subgraph ForgeLayer["Forge layer (Go, internal/services)"]
    PHASE["Phase state machine + gates (S03)"]
    INTAKE["Intake: slots, interview, use policy (S24–S29)"]
    RESEARCH["Research facets, quote verifier, gaps (S30, S31, S37)"]
    DESIGN["Design variants, scoring, reviewer, data handling (S32, S33, S38, S80)"]
    BUILD["Compiler + node-by-node build (S34, S46)"]
    VERIFY["Verify ladder L0–L4, fix loop (S54, S62)"]
    DEPLOY["Deploy, runs, monitors, versions, update (S51, S55, S56, S63)"]
    BENCH["ForgeBench, scorecard, A/B, ablations (S59, S66, S67, S70, S75)"]
  end
  subgraph Adapters["internal/adapters (only seam to the outside)"]
    CORE["CoreAdapter"]
    JUDGE["JudgeAdapter"]
    NODE["NodeRunner"]
    DEPLOYER["Deployer (crontab / launchd)"]
  end
  subgraph Outside["Child processes"]
    TS["sidecars/typescript (Claude Agent SDK)"]
    PY["sidecars/python (Claude Agent SDK, text.extract)"]
    CODEX["codex exec (judges)"]
    PROJ["Generated TS project (node --test, simulate, run)"]
  end
  CLI --> PHASE
  EXEC --> PHASE
  PHASE --> INTAKE --> RESEARCH --> DESIGN --> BUILD --> VERIFY --> DEPLOY
  BENCH --> EXEC
  INTAKE & RESEARCH & DESIGN & BUILD --> CORE
  VERIFY --> JUDGE
  VERIFY & BUILD & DEPLOY --> NODE
  DEPLOY --> DEPLOYER
  CORE -->|"JSON-RPC 2.0 over stdio (S09)"| TS
  CORE --> PY
  JUDGE --> CODEX
  JUDGE -.->|"codex missing: fresh Claude context, fell_back=true"| CORE
  NODE --> PROJ
  VERIFY --> HTML
```

Rules that hold everywhere (`05-architecture.md`):

- Go code never imports an SDK type; everything above `internal/adapters` speaks Forge's own types (PRD §5.1).
- Polyglot by design (answer Q02): one JSON-RPC 2.0 protocol, two sidecar hosts, chosen with `FORGE_CORE`. Go tests never need Node or Python.
- Judges run on a different model family (`codex exec --json --output-schema`, answer Q03) and never see builder sessions.
- Fail closed: unknown ≠ pass, a policy error denies, an infra error is `error_infra`, never pass or fail.
- No live external write before deploy: in simulate the runtime effect gate writes to a ledger instead.

### Key flow: `forge new "<goal>"` (S69)

```mermaid
sequenceDiagram
  actor U as User
  participant P as Pipeline (S69)
  participant S as PhaseService (S03)
  participant C as CoreAdapter → sidecar
  participant J as JudgeAdapter → codex
  participant N as Generated project (node)
  U->>P: forge new "post my calendar to X 3x a day"
  P->>C: intake interview (typed questions, recipe slots)
  P->>U: ◆ sign intent.yaml
  P->>C: 6 research facets in parallel → claims.jsonl
  P->>J: quote verifier (does each quote support its claim?)
  P->>U: ◆ adopt / reject / defer each gap (rejected must = blocked, exit 7)
  P->>C: 2–3 design variants in forked sessions; lint + reviewer + score + data-handling summary
  P->>U: ◆ pick a variant
  P->>N: compile templates; builder writes node bodies only; node tests run node by node
  P->>N: verify L0 → L1 → L2 → L3 (simulate on a fake clock, writes go to the ledger)
  P->>J: L4 holistic judge + traceability (unknown never passes)
  P->>U: ◆ accept a sample of simulated outputs (labels feed the eval set, S79)
  P->>S: each step: StartPhase → work → RecordGate → CompletePhase / BlockPhase
  Note over P,S: state.json after every step, so forge resume continues after a crash
```

Production (after `forge deploy --target local-cron`): every run is pinned to one immutable version; monitors run
after each finished run (S81); failures become regression fixtures (S55); changes go through
`forge update` (diff → impact → scoped re-verify → shadow → canary → promote, with automatic rollback; S52, S56, S63).

## Data & files

Everything Forge writes lives under `.forge/` (a `FileStore` rooted at `FORGE_DIR`); the compiled project lives in the
project root (a second store rooted at `FORGE_PROJECT_DIR`, added by S02). Every stored format carries
`schema_version`. YAML is read and written only in repositories with `gopkg.in/yaml.v3` (ADR 0003, D01). JSONL files
are appended; every other write is atomic (temp file + rename, as today's `LocalFileStore` does).

| Area | Files (under `.forge/` unless marked root) | Writer specs |
|---|---|---|
| Project state | `state.json` (schema v2), `audit.jsonl`, `events.jsonl`, `sessions/*.json` | S03, S07 |
| Intake | `intent.yaml` | S04, S29 |
| Research | `research/{claims.jsonl, facets.json, reference.json, gaps.json, brief.md, pages/*}` | S06, S30, S31, S37 |
| Design | `spec.yaml`, `variants/<a\|b\|c>/…`, `data_handling.json` | S05, S38, S80 |
| Build output | `src/`, `tests/`, `evals/`, `prompts/`, `package.json`, `forge.lock` *(root)* | S14, S34, S39, S40, S43 |
| Verification | `reports/verify-*.json\|html`, `reports/blocked-*.json`, `traceability.json`, `evals/<node>/…`, `judge/**` (judge-only), `sim/<run>/…`, `acceptance/labels.jsonl` | S21, S40, S44, S47–S50, S54, S62, S79 |
| Production | `deploy/…`, `runs/<run>/…`, `approvals/*.json`, `regressions/*.json`, `alerts.jsonl`, `notifications*.json(l)`, `probes/*.json`, `versions/…`, `updates/…` | S51, S55, S56, S63, S77, S81 |
| Library & bench | `proposals/recipes/*.md`, `contributions/bench/<task>/…`; bench runs outside `.forge/` | S60, S67, S70, S76 |

**The one migration.** `state.json` moves from schema 1 (a single `phase` string, today's
`internal/models/project_state.go`) to schema 2 (per-phase status, gates, stale marks). S03 upgrades a v1 file in
memory on load (every phase before the v1 phase becomes `passed`; the v1 phase and later become `pending`) and writes
v2 on the next save. A malformed or unknown-version file fails with a typed error, never a guess. Every other file
is new, so there is nothing else to migrate.

The exact path, format, writer and readers of every file are in `06-contracts.md` §2.

## Contracts

**Commands** (full table with flags in `06-contracts.md` §1): `init`, `status`, `version` (exist) · `intent show|validate|sign`
· `spec show|validate|schema` · `lint` · `recipes list|show|promote` · `intake` · `gaps`, `gaps decide` · `design`,
`design pick`, `design data-handling` · `diff` · `diagram` · `compile` · `build` · `simulate` · `accept` · `verify`
(`--layer --node --k --fix-budget`) · `report` · `deploy` (`--probe`), `undeploy`, `runs`, `approve`, `reject`, `logs` ·
`monitor` · `history`, `rollback` · `update` · `adopt` · `claims recheck` · `probe` · `eval labels` · `metrics north-star`
· `bench run|score|ab|contribute` · `new`, `resume`, `research` · `exec --json` (headless, `--ablation` for bench only).

**Exit codes** (all added up front by S02 in wave 0; today only 0–4 exist):

| code | meaning | code | meaning |
|---|---|---|---|
| 0 | success | 6 | a check ran and failed (lint, verify, monitor, ship rule, probe) |
| 1 | internal error, disk failure | 7 | blocked, needs a human (fix budget spent, rejected must gap) |
| 2 | bad input | 8 | refused by the use policy (§14) |
| 3 | not found | 9 | dependency unavailable (node, sidecar, codex, crontab) |
| 4 | conflict / already decided | 10 | cancelled |
| 5 | gate not passed / phase out of order | | |

**Configuration** (`06-contracts.md` §4): `FORGE_DIR`, `FORGE_LOG_LEVEL` (exist), plus `FORGE_PROJECT_DIR`,
`FORGE_CORE` (`sidecar-ts` default, `sidecar-py`, `scripted`), `FORGE_JUDGE` (`codex` default, `core`, `scripted`),
model overrides (`claude-opus-5-5` builder, `claude-haiku-5-5` helper, `claude-sonnet-5-5` judge fallback),
`FORGE_DEPLOYER`, fix budget (`3` tries, `200000` tokens) and tool paths. Each domain loads its own config file.

**Go seams** (`06-contracts.md` §5, each spec's §4): `CoreAdapter` (run, fork, abort, tool-call gate),
`JudgeAdapter`, `NodeRunner`, `Deployer`, `Prompter`, `lintrules.Rule`, `CompileTarget` (TypeScript, n8n, Agent SDK).
Command constructors take the service interfaces they call, not the whole `App` (today's `newInitCommand` takes
`*app.App`; S02 changes it). `DeployService` is extended only by decorators, built in this order by S85:
S51 → S75 ablation guard → S65 claim re-check → S81 post-run monitors → S77 live probe (outermost).

**Sidecar protocol** (`06-contracts.md` §6): JSON-RPC 2.0, one JSON object per line on stdin/stdout, stderr for logs
only; `sidecar.hello` announces capabilities; a sidecar-to-Forge `gate.decide_tool_call` with no answer is a deny.

## Build flow

Specs are built in **waves**. Inside a wave no spec depends on another and no two specs touch the same file
(checked by `specs/.work/check_waves.py`: 85 of 85 specs, 0 problems). A wave starts only after every spec of the
earlier waves is merged into the integration branch `feature/002-forge-v1`. Shared files (`app.go`,
`root_command.go`, e2e files, docs index) are edited only by the `wire-wave-N` spec, which runs one wave later.

| Wave | Specs | What lands | Milestone |
|---|---|---|---|
| W0 | S01–S02 | ADRs 0003–0007, exit codes 5–10, FileStore append/list/delete, project-root store, assets package, bounded runner | M0 |
| W1 | S03–S10 | state machine, intent and spec models + schemas, research artifacts, CoreAdapter contract, profiles + tool gate, sidecar protocol, cron | M0 |
| W2 | S11–S19 | L0 engine, secrets redaction, recipes, TS and Python sidecars, sidecar core adapter, codex judge, prompters | M0 |
| W3 | S20–S27 | report model, cost, L0 policy rules, use policy, slot engine, TS runtime | M0 exit: x-posting spec passes and fails lint |
| W4 | S28–S35 | intake interviewer, research facets, quote verifier, spec reviewer, scoring, compiler, simulation harness | M1 |
| W5 | S36–S44 | gaps, design variants, node test generation, LLM and agent evals, L1, L2, L3 | M1–M2 |
| W6 | S45–S52 | build, L4 traceability, holistic judge, acceptance, HTML report, deploy, spec diff | M2 |
| W7 | S53–S60 | verify ladder, monitors, version store, n8n and Agent SDK targets, ForgeBench tasks, recipe promotion | M2–M4 |
| W8 | S61–S67 | fix loop, update flow, adopt, research staleness, scorecard, bench runner | M2–M3 |
| W9 | S68–S70 | `forge new` / `resume`, A/B runner | M3 |
| W10 | S71–S72 | `forge exec --json` | M3 |
| W11 | S73 | wiring + full-journey e2e test (idea → scheduled run) | M2 exit |
| W12 | S74–S84 | coverage follow-ups: north-star metric, ablations, production → bench tasks, live probe, diagram, labels → evals, data-handling disclosure, post-run monitors, 10 recipes, 20 bench tasks, L0-07 test index | M3–M4 |
| W13 | S85 | wiring of wave 12 + its e2e tests | M4 |

**Longest chain:** S02 → S10 → S26 → S34 → S39 → S46 → S62 → S69 → S72 → S75 → S85 (11 specs).

**Implementation style (D39, added after approval at the owner's request):** every feature is built beginner-first. One feature function per user action reads top to bottom, checks are one-line calls into requests, guards, apperrors and repositories, and a feature's service code is one file plus its guards file (`.claude/rules/simple-code.md`, "Features read like a story"). This changes file layout only, not behaviour or tests.

**Per spec:** `feature-worktree` → `feature-tdd` (red tests from the spec's test plan) → `feature-execute` (green) →
`feature-review` (0 blockers, 0 majors) → merge. **Release gate:** `make verify` exits 0 on the integration branch
after every wave, then `feature-review-branch` on the whole branch before it goes to `main`. Checks that cannot run
(no Node, no Python, no golangci-lint) are reported `NOT RUN`, never passed (`Makefile` already does this for lint).

## Rollout

- **Branching:** all work lands on `feature/002-forge-v1`; `main` keeps today's three working commands until the
  branch review passes. Each spec is one branch and one revertable merge.
- **Compatibility:** `init`, `status` and `version` keep working in every wave. An existing `.forge/state.json`
  (schema 1) is upgraded on load (S03). No other file exists today, so no other migration is needed.
- **Switches, not flags:** behaviour that touches the outside is opt-in by configuration or command:
  `FORGE_CORE=scripted` and `FORGE_JUDGE=scripted` run everything offline (all e2e tests use them);
  `FORGE_DEPLOYER=fake` deploys without touching the real crontab; the live probe runs only on `forge probe`,
  `forge deploy --probe`, or an update that changes a connector; ablations are refused outside a bench workspace.
- **Toolchains:** Node ≥ 22.18 for the generated project and the TS sidecar, Python ≥ 3.11 for the Python sidecar,
  `codex` for judges (falls back to Claude, marked `fell_back`). None is needed to build or unit-test the Go binary.
- **Undo:** revert the wave's merges on the integration branch. A deployed workflow is undone with
  `forge undeploy` (removes Forge's managed crontab block or LaunchAgent; the user's whole crontab from before the
  last change is kept in `deploy/crontab.backup`, mode 0600) or `forge rollback` (swaps back to the previous pinned version).

## Risks & blast radius

| Risk | Impact | Mitigation in the plan |
|---|---|---|
| False pass: judges approve a bad workflow | High | deterministic checks first; unknown ≠ pass (S21); judge on another model family (S18); judge–human agreement (S48); false-pass rate is ForgeBench's headline safety metric (S66) |
| Live side effects with the user's accounts | High | tool-call gate and runtime effect gate fail closed (S08, S27); no live write before deploy; canary approvals (S51); probe refuses every write (S77) |
| Spam or platform-manipulation requests | High | use-policy classifier at intake, exit 8 (S24); ToS gaps are *must* gaps (S37) |
| Secrets or personal data leaking into logs, reports, bench tasks | High | secret references only, redacting log handler (S13); contribution needs `--consent` and anonymizes before writing, names still need the mandatory human review (S76) |
| Builder sees held-out eval cases | Med | `.forge/judge/**` is judge-only (S08); recorded sim inputs go there (S79) |
| Mislabelled `effects: read` node gets one live call during a probe | Med | read-operation allowlist plus effect gate in probe mode (S77) |
| Research wrong or stale | High | quote verifier, corroboration and recency (S31), spec bindings to claims (L0-06), re-check before deploy (S65) |
| Ablation results mistaken for a shippable candidate | Med | verdict `ablated` never ships (exit 6); ablated gates cannot deploy (S75 guard, exit 5) |
| Order-sensitive wiring of decorators and replaced commands | Med | one wiring spec per wave; S85 tests the chain and that no command is registered twice |
| Token cost of a judge call after every production run | Low–Med | S81 reuses S55's drift check; cost is reported per run (S22); worth tuning after the first deployments |
| n8n node type ids not verified against a current n8n | Med | goldens for S57 are checked against a real n8n before they are accepted |
| Size of the build (85 specs) | Med | waves of independent specs; each spec ≤ one reviewable change; resumable from disk |

**Blast radius.** The binary runs on the user's machine against their own project folder. It edits only `.forge/`,
the project root it compiled, and, on deploy, one managed block in the user's crontab or one LaunchAgent plist
(backed up first). It never hosts a runtime and never sends data anywhere except the model provider and the
connectors the user's spec declares (shown at the design gate, S80).

## Decisions the approver should know

Product answers from the human gate (`03-answers.json`): Q01 YAML via yaml.v3 behind an ADR · Q02 polyglot TS +
Python sidecars · Q03 codex judges with Claude fallback · Q04 bench personas approve only gates listed in their
`gates:` block · Q05 the Agent SDK target produces agent-eval runs.

Open questions where a spec chose a **safe default** that you may want to change (each is in that spec's §9):

1. **North-star "still running"** (S74 Q01): latest run succeeded, ≥ 1 success in 14 days, success-rate monitor not tripped. **"Outputs accepted"** (Q03): the simulation acceptance gate plus a non-empty label session. Neither is defined by the PRD.
2. **Notifications stay local** (S81 Q02): `failure_policy: notify: email` is recorded in `notifications.jsonl` and shown on `forge runs` / `forge monitor`; Forge sends no email by itself.
3. **Ablations** (S75): only `no-research` and `l1-only`; `forge bench score` does not print the ablation fields yet (Q02); skipped layers are recorded in the gate note and audit, not as `skipped` rows in the verify report (Q03).
4. **Undeclared data egress blocks the design pick** (S80 Q02), consistent with lint rule L0-09.
5. **Labelled eval cases** attach to the nearest upstream `llm` node (S79 Q01), one in four held out.
6. **Bench content**: 10 recipes (S82) and 20 seed tasks (S83) meet M3/M4; the PRD's 40–60 tasks remain future content.
7. **Minor follow-ups** listed in `specs/.work/CROSS-SPEC.md` (for example S40 should export its eval-set path rule, a same-minute report-name race in S21, no spec wires the Python text extractor). All fail closed today.

## Requirement coverage

Every requirement card has at least one spec; `check_waves.py` confirms every card is named in a written spec header.

| requirement | PRD | specs |
|---|---|---|
| REQ-F01 interactive intake → signed intent | §7.1, §8 | S04, S19, S25, S29 |
| REQ-F02 faceted research + quote verification | §9.1–9.2 | S06, S30, S31 |
| REQ-F03 gap analysis, rejected must blocks | §9.3 | S03, S06, S37 |
| REQ-F04 Workflow Spec schema | §7.2 | S05 |
| REQ-F05 L0 lint, every §10.1 rule | §10.1 | S12, S22, S23, S84 |
| REQ-F06 TypeScript target + runtime | §8 phase 3 | S26, S27, S34, S46 |
| REQ-F07 L1 per node kind, L2 edges, L3 simulation | §10.2–10.3 | S35, S39, S40, S41, S42, S43, S44, S54 |
| REQ-F08 L4 traceability, judge, acceptance | §10.4 | S21, S40, S47, S48, S49, S54 |
| REQ-F09 budgeted fix loop + blocked report | §8 phase 4 | S62 |
| REQ-F10 HTML report | §10.6 | S50 |
| REQ-F11 design variants + scoring | §8 phase 2 | S32, S33, S38 |
| REQ-F12 local-cron deploy + monitors | §8 phases 6–7 | S51, S55 |
| REQ-F13 ForgeBench + A/B | §11 | S59, S66, S67, S70 |
| REQ-F14 n8n and Agent SDK targets | §8 phase 3 | S57, S58 |
| REQ-F15 `forge adopt` | §13 | S64 |
| REQ-F16 recipe promotion | §9.3 | S60 |
| REQ-NF01 resumability | §15, §6 | S03, S30, S69 |
| REQ-NF02 determinism (templates first) | §15, §6 | S34, S46 |
| REQ-NF03 cost visibility | §15, §5.2 | S07, S22, S38 |
| REQ-NF04 latency target measured | §15 | S66 |
| REQ-SAFE01 refuse spam / manipulation / ToS scraping | §14 | S24, S29 |
| REQ-SAFE02 regulated domains force L1 | §14 | S24 |
| REQ-SAFE03 phase-scoped permissions | §14 | S08, S17 |
| REQ-SAFE04 gate intercepts every external write | §14 | S08, S27 |
| REQ-SAFE05 secrets as references, redaction | §14, §5.2 | S13, S23 |
| REQ-SAFE06 web content is data | §9.3 | S30, S31 |
| REQ-SAFE07 autonomy levels, no L3 for irreversible financial | §14 | S04, S23, S51 |
| REQ-SAFE08 data handling disclosed at design time | §14 | S80 |
| REQ-SAFE09 production bench tasks anonymized, opt-in | §14, §11.3 | S76 |
| REQ-C01 phase state machine with gates | §6 | S03 |
| REQ-C02 swappable CoreAdapter | §5.1 | S07, S17 |
| REQ-C03 polyglot sidecars, one protocol | Q02 | S09, S15, S16, S17 |
| REQ-C04 one profile per phase | §5.2 | S08 |
| REQ-C05 judges on another model family, isolated | §10.5, Q03 | S18, S48 |
| REQ-C06 versioned recipes + forge.lock | §6 | S14 |
| REQ-C07 immutable versions, diff, impact, update, rollback | §8.1–8.3 | S52, S56, S63 |
| REQ-C08 stale claims trigger re-check | §9.2, §8.2 | S65 |
| REQ-C09 `forge new` full pipeline | §13 | S03, S69 |
| REQ-C10 `forge exec --json` | §13, §5.2 | S19, S72 |
| REQ-C11 shared cron semantics Go/TS | §10.1, §6 | S10, S26 |
| REQ-C12 one fail-closed report model | §10.5–10.6 | S21 |
| REQ-C13 ladder runs bottom-up | §8 phase 4 | S54 |
| REQ-C14 typed questions, answer files | §13 | S19 |
| REQ-C15 north-star metric tracked | §1, §16, §17 | S74 |
| REQ-C16 ablations | §11.3 | S75 |
| REQ-C17 production failures → bench tasks | §11.3 | S76 |
| REQ-C18 optional live read probe | §10.2, §8.2 | S77 |
| REQ-C19 spec diagram for review | §8 phase 2, §3 | S78 |
| REQ-C20 acceptance labels extend the eval set | §10.4 | S79 |
| REQ-C21 monitors after every run, failures notified | §8 phase 6, §7.1 | S81 |
| REQ-C22 10 recipes | §17 M4 | S82 |
| REQ-C23 20 ForgeBench tasks | §17 M3, §11.1 | S83 |
| REQ-X01 conventions and ADRs | — | S01 |
| REQ-X02 code seams | — | S02 |
| REQ-X03 per-wave wiring | — | S11, S20, S28, S36, S45, S53, S61, S68, S71, S73, S85 |

**How the plan reached full coverage.** A coverage audit on 2026-12-09 found ten PRD statements no spec covered.
They became cards REQ-SAFE08–09 and REQ-C15–C23 and specs S74–S85 (D27). The 73 earlier specs were not reopened.

## Verified claims

Each claim about today's code was checked by the `claim-verifier` agent on 2026-12-09 at HEAD 004bb79. All 22 were
confirmed; none needed correction.

| id | claim | evidence |
|---|---|---|
| C01 | The binary calls `cli.Execute(os.Args[1:])` and exits with its code | `cmd/forge/main.go:14-15` |
| C02 | `Execute` loads config, builds `app.NewApp`, calls `RunWithApp`; `printErrorAndGetExitCode` is the one place errors print | `internal/cli/execute.go:23-31`, `:35`, `:47-51` |
| C03 | `NewRootCommand(*app.App)` registers exactly `version`, `init`, `status` | `internal/cli/root_command.go:11`, `:20-24` |
| C04 | `App` has only `Config`, `Logger`, `ProjectService`; the service is built with `time.Now` | `internal/app/app.go:20-24`, `:35-40` |
| C05 | `newInitCommand` takes the whole `*app.App` | `internal/cli/init_command.go:16` |
| C06 | Exit codes 0–4 only; `ExitCodeFor` uses `errors.As` on `ExitCoder` | `internal/apperrors/exit_codes.go:7-11`, `:21-22`; `error_interfaces.go:10` |
| C07 | `FileStore` has only `ReadFile`, `WriteFile`, `FileExists`, `RootDirectory` | `internal/storage/file_store.go:15-20` |
| C08 | Local writes are atomic (temp file + rename) | `internal/storage/local_file_store.go:37-52` |
| C09 | The memory store is guarded by a mutex | `internal/storage/memory_file_store.go:8-13` |
| C10 | `state.json` schema version is 1 and there is no `monitor` phase | `internal/models/project_state.go:10`, `:16-24` |
| C11 | Config reads `FORGE_DIR` (`.forge`) and `FORGE_LOG_LEVEL` (`warn`); no `FORGE_PROJECT_DIR` yet | `internal/config/config.go:15-16`, `:21-22` |
| C12 | Logs go to stderr as text | `internal/logger/logger.go:14-15`, `:21` |
| C13 | Go 1.24; Cobra v1.10.2 is the only direct dependency; no yaml.v3 | `go.mod:3`, `:5` |
| C14 | `make verify` runs fmt-check, vet, build, test, test-e2e, cover (60%), lint; lint prints NOT RUN without golangci-lint | `Makefile:12`, `:31-33`, `:45-49` |
| C15 | e2e tests use build tag `e2e`, build the binary once, and run it via `runForgeBinary` with `FORGE_DIR` | `tests/e2e/forge_e2e_test.go:1`, `:22-38`, `:41`, `:46` |
| C16 | Only ADRs 0001 and 0002 exist; a new dependency needs an ADR | `docs/decisions/0001-layered-packages-and-factory.md:1`, `0002-cobra-and-standard-library-only.md:11` |
| C17 | No `internal/adapters`, `internal/sidecar`, `internal/assets`, `internal/cron` or `sidecars/` yet | directory check at repo root |
| C18 | `.gitignore` ignores `/.forge/`, `/bin/`, `/.worktrees/` | `.gitignore:2`, `:6`, `:9` |
| C19 | Test helpers `FixedTime`, `FixedClock`, `DiscardLogger`, `FailingFileStore` exist | `internal/testutil/testutil.go:14`, `:17`, `:22`, `:31` |
| C20 | `ErrInvalidInput{Field, Reason}` maps to exit 2 | `internal/apperrors/validation_errors.go:6-9`, `:20` |
| C21 | The only service today is the project service | `internal/services/` (3 files) |
| C22 | The glossary defines Forge project, Phase, Intent Contract, Workflow Spec, Gate, Guard | `docs/glossary.md:8-13` |
