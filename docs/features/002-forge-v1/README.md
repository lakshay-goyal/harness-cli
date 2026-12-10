# 002 · Forge v1 — the whole PRD, in parallel waves

> Status: **built** (wave 10 wired by S73; branch review still open) · Created 2026-11-28 · Folder created by `feature-init`

Forge v1 turns an automation idea into a researched, verified, scheduled workflow, one command per step
(`forge new` runs the whole pipeline; each phase also has its own command) and `forge exec --json` runs it headless
for benchmarks and CI. Everything runs on fakes by default (`FORGE_CORE=scripted`, `FORGE_DEPLOYER=fake`).

## Commands

| command | arguments and flags | exit codes |
|---|---|---|
| `forge init <name>`, `forge status`, `forge version` | `init`: `--goal`; `status`: `--json` | 0, 1, 2 |
| `forge intake "<goal>"` | `--answers <file>`, `--use-defaults` | 0, 2, 3 |
| `forge intent show/validate/sign` | `show`: `--json` | 0, 2, 3 |
| `forge compile` | `--target typescript\|n8n\|agent-sdk`, `--out <dir>` | 0, 2, 3 |
| `forge spec show/validate/schema` | `show`: `--json`; `validate`: `--file` | 0, 2, 3 |
| `forge lint` | `--file`, `--json` | 0, 2, 6 |
| `forge gaps` (`decide`) | `--json`; `decide`: `--answers <file>` | 0, 5, 7 |
| `forge design` (`pick <a\|b\|c>`), `forge diff <a> <b>` | `design`: `--variants 2\|3` | 0, 5, 6, 7 |
| `forge simulate` | `--window 7d`, `--faults`, `--seed <n>` | 0, 7, 8 |
| `forge build`, `forge accept` | `accept`: `--answers <file>` | 0, 5, 7, 8 |
| `forge verify` | `--layer L0..L4`, `--node <id>`, `--k <n>`, `--json`, `--fix-budget` | 0, 6, 7 |
| `forge report` | `--file <report.json>`, `--out <file.html>` | 0, 2 |
| `forge deploy`, `forge undeploy` | `deploy`: `--target local-cron` | 0, 2, 5, 9 |
| `forge runs` (`start`), `forge logs <run-id>` | `start`: `--scheduled` | 0, 2, 9 |
| `forge approvals`, `forge approve <run-id>`, `forge reject <run-id>` | `reject`: `--reason` | 0, 2 |
| `forge monitor` | `--json` | 0, 6 |
| `forge history`, `forge rollback` | `rollback`: `--to vX.Y.Z` | 0, 2 |
| `forge recipes list/show <id>/promote` | `promote`: `--answers <file>` | 0, 2 |
| `forge update "<change>"`, `forge adopt <path>`, `forge claims recheck` | `recheck`: `--all` | 0, 2, 9 |
| `forge bench run` | `--tasks <dir>`, `--filter`, `--out <dir>` | 0, 6, 9 |
| `forge bench score <run-dir>` | `--tasks`, `--task` (repeatable), `--skip-citation-check` | 0, 7 |
| `forge bench ab` | `--baseline <binary>`, `--candidate <binary>`, `--filter`, `--out` | 0, 6, 9 |
| `forge new "<goal>"`, `forge resume`, `forge research` | `--answers <file>` | pipeline code (0, 5, 6, 7, 8, 9, 10, 1) |
| `forge exec` (S72, wired by S73) | `<goal>`, `--json` (required), `--answers`, `--persona`, `--output-schema`, `--stop-after <phase>` | pipeline code; 2 bad input; 3 input file missing; 6 schema mismatch |

Wave 12 commands (`forge metrics`, `forge probe`, `forge diagram`, `forge eval labels`, `forge bench contribute`) are in
`06-contracts.md` section 1.

## Files by layer

Each spec's note in `built/` lists its files. Layers: `internal/cli` (commands), `internal/requests`, `internal/services`
(+ `_guards`), `internal/repositories`, `internal/adapters`, `internal/assets`, `internal/app/app.go` (wiring).

## NOT RUN

- S31 T34 (Python quote extractor): no lazy Python sidecar client yet (S71 Q01).
- `TestUserJourneyFromIdeaToScheduledRun` (journey): NOT RUN on a host without Node >= 22.18 (skips with `node >= 22.18 not available`).
- Journey steps 5 (`forge runs start`) and 6 (`forge runs`): NOT RUN (subtests skip). A deployed run-once executes
  live connectors (exit 9 `connector_not_configured` with fakes) and there is no fixture mode for deployed runs yet;
  step 6 lists step 5's run id. Same open item as S53 T16. Steps 1-4, 7 and 8 run and pass.
- Wave-10 rows T03 to T06 and T10 (`forge exec`, `forge bench ab`): NOT RUN on a host without Node >= 22.18 (skip with S53's reason).
- Python sidecar suite: NOT RUN without pytest.
- `make lint`: golangci-lint is not installed.

## Open review items

- Deployed run-once has no fixture mode (journey steps 5-6, S53 T16). Decision I: the two steps stay NOT RUN until a fixture mode exists.
- `docs/README.md` has no index row for `polyglot-sidecars.md` (S01 Q01).
- `06-contracts.md` `ValidateSpec` row (CROSS-SPEC R1).
- Two profile decode-error patterns: repositories vs apperrors (CROSS-SPEC R2, S08).

Every `REVIEW FLAG` in `specs/.work/REFINEMENTS.md` was handed to the spec it names. The closeout did not re-check each one
against the code, so each is open unless the line says it was resolved. The branch review should confirm them.

Safety flags, still open:

- S51: the crontab backup is written 0644 and holds the whole crontab (should be 0600); the stale-lock takeover can race; scheduled runs have no secrets path (Q05).
- S51/S56/S63: S56 says the runner reads `versions/live.json` but S51 does not write it; S63 keeps the project folder as the deployed version. The S56 section 8 text must be reconciled. No store lock exists for concurrent processes.
- S57/S58: n8n node type ids, `typeVersion`s, parameter shapes, the `ai_languageModel` connection and `settings.timezone` were written from memory and are not verified against docs.n8n.io.
- S55: the auth monitor needs the runtime to emit `unauthorized` on a 401; S27/S34 emit `connector_call_failed`.
- S62: the deploy gate compares audit times with the latest verify report, so any verify clears it; a re-confirmed claim can still fail L0-06 by date.

Contract and wiring flags, still open:

- Hash format differs: S04/S05 bare hex vs S14 `sha256:<hex>`. The `logger` package imports `services` (scanner), a cycle risk.
- S02/S07/S09: private duplicate env readers or S14 using `yaml.v3` directly instead of `decodeYAMLStrict`; JSON tag vs `_json` wire name mismatches (S17 maps); `NumTurns` is lost; S09 should expose `error.data`; ADR 0005 must list the scripted adapters' mutex and S17's two mutexes.
- S22/S23: cost errors sit in `services/cost_service_errors.go`; S23 testutil fixtures live in one file.
- S35/S44/S48/S49: three readers of the S35 output files; S39/S46 signatures and the `"inputs": null` fixture stubs; the `--eval-node` I/O contract with S34 and S40; the label to eval-case mapping is unresolved.
- S37/S38/S53/S54: re-run of a running or blocked design phase, S54 maps simulate preconditions to `error_infra`; agent nodes cannot pass until something writes `agent-eval-` runs; S36 must confirm the S34 workflow matches the S35 seam.
- S64/S68: `CandidateServicesFactory` wiring and moving the workspace store to repositories (D21); outcome types go to `models/adopt.go`.
- S12/S13/S18/S20: spec.yaml location (S12 vs contracts), `EventRedactor` bridged in `app.go`, a bad `FORGE_JUDGE` (S18 vs S07 Q03), a bad `FORGE_DEPLOYER` failing start-up (S20 stand-in pattern).
- S66/S72: bench isolation is folder plus an env allowlist only; S72 event content is not checked.

Resolved: S67's child command line (`--persona`, `--stop-after simulate`) is accepted by `forge exec`, proven by
`TestExecAcceptsTheBenchRunnerChildCommandLine` (S73 T06, D10).

## Wiring status

| wave | wired by | commands added | services added |
|---|---|---|---|
| 1 | S11 | `forge intent show`, `forge intent validate`, `forge spec show`, `forge spec validate`, `forge spec schema` | PhaseService, IntentService, SpecService, EventLogService, ProfileService, ToolGateService |
| 2 | S20 (wire-wave-2) | `forge lint`, `forge recipes list`, `forge recipes show` | SpecLintService, RecipeService, SecretScanner, ProcessRunner, CoreAdapter, JudgeAdapter |
| 3 | S28 (wire-wave-3) | none (`forge lint` now runs all nine L0 rules) | CostService, SlotEngine, UsePolicyService |
| 7 | S61 (wire-wave-7) | `forge verify`, `forge monitor`, `forge history`, `forge rollback`, `forge recipes promote` | VerifyService, MonitorService, VersionService, RecipePromotionService |
| 8 | S68 (wire-wave-8) | `forge update`, `forge adopt`, `forge claims recheck`, `forge bench run`, `forge bench score`; `forge verify` now runs the fix loop (`--fix-budget`) | FixLoopService, ClaimRecheckService, AdoptService, BenchRunnerService, BenchScorecardService, UpdateService, CandidateServicesFactory; `forge deploy` re-checks claims first |
| 9 | S71 (wire-wave-9) | `forge new`, `forge resume`, `forge research`, `forge bench ab` | PipelineService, BenchABService |
| 10 | S73 (wire-wave-10) | `forge exec` | ExecService |
| 12 | S85 (wire-wave-12) | `forge probe`, `forge diagram`, `forge metrics north-star`, `forge eval labels`, `forge bench contribute`, `forge design data-handling`; `forge deploy --probe`, `forge exec --ablation`, `forge bench ab --ablation` | NorthStarService, LiveProbeService, SpecDiagramService, LabelEvalCaseService, BenchContributionService, DisclosingDesignService, FailureNotificationService, FailureNotificationQueryService, the no-research lint service, the ablated pipelines and bench runner |

### Handed-on rows

Rows wire-wave-2 cannot reach yet go to the wire spec that first registers a command that runs an agent or judges (S36 or later):

- S17 T37 second part: the first command that runs an agent exits 9.
- S18 T25 second part: a judging command reports `fell_back: true`; with `FORGE_JUDGE=gpt` the first judging command exits 2 naming `FORGE_JUDGE`.
- S07 T33 second part (from S11).
- S19 T31-T32 (already addressed to S36).

Rows wire-wave-3 hands on (S28 D08): S21 T24 goes to S61, S26 T43 to S36, S27 T50 to S45, and S24 T28-T29 and S25 T30 to S36 (they need `forge intake`).

Wave 4 is wired (S36): `forge intake`, `forge intent sign` and `forge compile` are available. The App also holds the research, quote-verifier, spec-review and design-scoring services for later waves.

Wave 5 is wired (S45): `forge gaps` (with `decide`), `forge design` (with `pick`), `forge diff` and `forge simulate` are available. The App also holds the test-generation, LLM-eval, trajectory-eval, L1 runner and edge-test services for `forge build` and `forge verify`.

Wave 6 is wired (S53): `forge build`, `forge accept`, `forge report`, `forge deploy`, `forge undeploy`, `forge runs` (with `start`), `forge logs`, `forge approvals`, `forge approve` and `forge reject` are available. The App also holds the traceability, holistic judge and spec diff services for `forge verify`. T16 (deployed run) is NOT RUN, see `built/S53-wire-wave-6.md`.

Wave 7 is wired (S61): `forge verify`, `forge monitor`, `forge history`, `forge rollback` and `forge recipes promote` are available. `forge compile` now has three targets (`typescript`, `n8n`, `agent-sdk`), the L1 trajectory eval reads recorded agent events, and verify is real, so S53's seeded verify phase is retired in the new e2e rows. Handed on: S68 passes `VerifyService`, `MonitorService` and `VersionService` to S62 to S64; nothing records the first version after a deploy yet (S61 Q02), so `forge history` is empty after a plain deploy.

Wave 9 is wired (S71): `forge new`, `forge resume`, `forge research` and `forge bench ab` are available. The quote verifier stays on the Go text extractor. S31 T34 (Python extractor): NOT RUN, no lazy Python sidecar client is specified (S71 Q01). S70 T31 success half is handed to S73 (needs `forge exec`).

Wave 12 is wired (S85, see `built/S85-wire-wave-12.md`): the lint service is S84's test-indexed one for design, verify and `forge lint`; the design service is wrapped by S80's data-handling disclosure; the report page holds the workflow diagram (S78); `forge design`, `forge deploy`, `forge runs` and `forge monitor` are replaced by their wave 12 versions (never registered twice); the deploy chain is S51, S75 ablation guard, S65 claim check, S81 monitors, S77 probe (outermost); `forge runs` and `forge monitor` print `Notifications (n new):` once per notification.

Wave 12 open review items (for the RFC and the branch review):
- S83 Q07: two seed tasks have no `by HH:MM` oracle check (S44 approval timing is undefined).
- S75 Q13: `--ablation` is refused outside a ForgeBench task workspace; S75 Q02/Q03: scorecard fields are not printed and L2 to L4 are not listed in the verify report.
- S85 review: the first build left 3 old rows, 6 command rows and 12 e2e rows red; all were test mistakes and are fixed (see `built/S85-wire-wave-12.md`, "Review fixes"). No wave 12 row is red.

Wave 12 NOT RUN: Node rows (T17, T18, T19, T21, T24, T25, T29, T30, T34 to T38, T40 to T42) skip with `node >= 22.18 not available` on a host without Node >= 22.18; they ran on the build host (Node 24) and passed after the review fixes. `make lint`: NOT RUN (golangci-lint not installed).

`make test-runtime` (changed by wire-wave-3) now runs every `*.test.ts` under `internal/assets/typescript`, not only `runtime/`.

## Stages

Run `.claude/scripts/stage_status.sh docs/features/002-forge-v1` for live status.

| # | Stage | Skill | Output |
|---|---|---|---|
| 1 | Explain | prd-explain | 01-explain.md |
| 2 | Requirements | prd-requirements | 02-requirements.md |
| 3 | Product decisions (GATE) | prd-grill-me | 03-questions.md, 03-answers.json |
| 4 | Domain language | domain-model | docs/glossary.md |
| 5 | Diagrams | prd-diagram | 04-diagrams.md |
| 6 | Architecture | prd-architecture | 05-architecture.md |
| 7 | Cartography | feature-exploration | 06-context.md, 06-contracts.md |
| 8 | Technical insight | prd-insight | 07-insight.html |
| 9 | Build order | feature-workflow | 08-workflow.md |
| 10 | Specs | spec-orchestrator → feature-spec | specs/Sxx-*.md |
| 11 | RFC (GATE) | feature-rfc | 09-rfc.md |
| 12 | Per spec: worktree → red tests → green → review → insight | feature-worktree, feature-tdd, feature-execute, feature-review, feature-insight | specs/*.tests.md, reviews/, insight/ |
| 13 | Whole-feature review | feature-review-branch | reviews/branch-review.md |
| 14 | Final docs | docs-writing | this README |

Wave 8 is wired (S68): see `built/S68-wire-wave-8.md`. `forge new`, `forge resume` and `forge research` (S69) are wired by S71, and `forge bench ab` (S70) is added to the same `bench` command by S71.
