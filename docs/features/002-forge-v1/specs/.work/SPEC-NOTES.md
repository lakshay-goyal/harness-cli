# Per-spec guidance (grep your id: `grep -n -A6 '^## S07' SPEC-NOTES.md`)

## S01
Docs only. ADRs 0003 yaml.v3 (repositories only), 0004 polyglot sidecars JSON-RPC stdio, 0005 bounded concurrency, 0006 parallel waves + wire-wave specs + command-constructor shape, 0007 judges on codex with fallback. Update AGENTS.md repo map (05-architecture §2), go-layers.md/testing.md rows, glossary (Claim, Gap, Variant, Ledger, Effect gate, Sidecar, Capability, Wire-wave spec, Ladder layer, Traceability matrix, Autonomy level, Canary…), exit-code table 0–10, new docs/architecture/polyglot-sidecars.md, testing strategy for TS/Python suites + NOT RUN. Test plan = concrete doc checks (script/grep, e.g. every code in 06-contracts §3 is in the docs table).

## S02
Exit codes 5–10; FileStore AppendFile/ListFiles/DeleteFile in all stores incl. FailingFileStore + contract tests; init/status/root constructor refactor (services, not App); runCommandForTest helper; FORGE_PROJECT_DIR + App.ProjectFileStore; services.RunBounded; repositories yaml codec (strict known fields) so yaml.v3 stays in go.mod; internal/assets doc file; Makefile test-runtime + test-sidecars via scripts/run_or_not_run.sh printing NOT RUN when node/python missing, part of verify; .gitignore node_modules/.venv/__pycache__.

## S04
IntentContract (PRD §7.1 job-search example round-trips), YAML repo, JSON Schema asset, semantic validation (criteria testable: known check type, judge needs rubric, unique SC ids; autonomy L0–L3; L3 forbidden with irreversible financial outputs §14; canary_runs required for L2), canonical content hash used for signing (signing itself is S29), `forge intent show|validate`.

## S05
WorkflowSpec with all §7.2 fields/kinds, YAML repo, structural validation (unique ids, known kinds/effects, edges reference nodes, per-kind required fields), published JSON Schema (`forge spec schema`), canonical sha256 hash stable across key order/format, `forge spec show|validate`. Ship the x-posting example (§7.2 + §8.2 nodes) under internal/testutil/testdata/specs/ valid + broken variants for later lint specs. Own SpecValidationProblem type (S04 same wave).

## S06
Claim/ClaimSource/ReferenceWorkflow/Gap/GapList (§9.2 line round-trips); ResearchRepository: claims.jsonl append+replace, reference.json, gaps.json, brief.md; corrupt JSONL line → error with line number, never skip.

## S07
CoreAdapter/JudgeAdapter/Event (06-contracts §5 S07); scripted adapters from a JSON script file (match profile + prompt substring; emit events; result/structured output/usage; unmatched = clear error) with a format example; core config (FORGE_CORE, FORGE_CORE_SCRIPT, models); EventLogService → events.jsonl; session records; usage accumulation for live build cost. Never import SDK types.

## S08
AgentProfile; seven embedded YAML profiles + system prompts (interviewer, researcher, architect, builder, verifier, judge, spec_reviewer): tools, write allowlists (researcher .forge/research/**; architect spec.yaml, variants/**; builder src/nodes/*/body.ts, prompts/**), read denylists (builders can't read .forge/judge/**, rubrics), modes, budgets; overrides in .forge/profiles/; ToolGateService.DecideToolCall fails closed (unknown tool, outside allowlist, traversal/symlink, external_write outside deploy → capture, internal error → deny) with a decision-table test.

## S09
sidecars/protocol/: JSON Schemas for every 06-contracts §6 method, error codes, protocol_version 1, conformance transcript format + set (hello, agent.run with events, gate deny, abort, capability-not-supported, malformed line). internal/sidecar: spawn, newline framing with max line size, hello + version check, id correlation, notifications, sidecar→Forge requests (deny on timeout via handler), stderr forwarding, ctx cancel, graceful shutdown then kill, crash → exit 9. Fake sidecar via TestHelperProcess re-exec; one reader goroutine + write mutex; -race.

## S10
internal/cron: 5-field cron (ranges, steps, lists, names), shorthands daily/weekday HH:MM, every N minutes|hours; NextFireTimes/CountFireTimes in IANA zones with explicit DST rules (gap skipped/shifted, repeat fired once), month/leap edges; internal/assets/conformance/cron_cases.json shared with S26 (define format).

## S12
LintFinding/LintReport, lintrules.Rule, SpecLintService (spec+intent+claims, rules from constructor, deterministic sorted output), L0-01 (acyclic except map/loop, all reachable from trigger, exactly one trigger), L0-02 (inputs bound to producer fields, types match across edges); `forge lint [--file] [--json]` exit 6. Use S05 testdata by path; extra fixtures in lint_fakes.go.

## S13
Secret refs ($NAME, !command); literal scanner (key prefixes, PEM, high-entropy with low false positives); redacting slog handler; RedactText.

## S14
RECIPE.md with YAML front matter (id, version, title, description, keywords, slots with leverage/defaults/intent field, checklist, known limits); three embedded recipes with §12 content (social/x-posting, email/lead-follow-up, jobs/job-search); summaries only until loaded; keyword match goal→recipe; forge.lock (YAML); `forge recipes list|show`.

## S15
sidecars/typescript, Node ≥ 22.18, Claude Agent SDK (@anthropic-ai/claude-agent-sdk): agent.run → query options (system prompt, model, tools, max turns, structured output, resume/fork, abort), SDK messages → agent.event, result (session, text, structured output, usage+cost), every permission check → gate.decide_tool_call (deny on error/timeout), fork, abort; package.json exact deps; node --test replaying conformance transcripts with an injected fake SDK. SDK names from official docs only, cited. Keep stdout protocol-only.

## S16
sidecars/python, same protocol with the Python claude-agent-sdk, asyncio framing, pyproject, pytest replaying transcripts with fake SDK; create forge_sidecar/capabilities.py registry (S31 adds text.extract with one entry). SDK names from docs, cited. stdout protocol-only.

## S17
sidecarCoreAdapter over sidecar.Client: map request/result, events → sink, gate.decide_tool_call via ToolCallDecider (S08 service), fail closed, Fork, abort on ctx, token-budget stop, typed errors (9, 10); core_adapter_factory choosing scripted/sidecar-ts/sidecar-py from FORGE_CORE and building ProcessSpec. Fake client in tests.

## S18
ProcessRunner (os/exec wrapper, reused by node runner/deployer); codexJudgeAdapter (`codex exec` non-interactive, JSON output, output schema file, read-only sandbox, temp dir with only materials; flags from `codex exec --help`, cited); coreJudgeAdapter (fresh context); factory falls back to core with FellBack=true, exit 9 only if both missing.

## S19
Question/Answer, services.Prompter port, terminal prompter (numbered options, Enter = default, re-ask ≤ 3, EOF → typed error, non-TTY), answer-file prompter (YAML/JSON by question id or slot; missing → default else typed error).

## S21
VerifyReport/LayerResult/NodeResult/CheckStatus/TraceabilityMatrix (§10.6 round-trips); AggregateVerdict fail-closed (unknown/error_infra on mandatory never pass; error_infra never fail either); ReportRepository reports/verify-<UTC>.json + latest.

## S22
Embedded pricing table (D08 models, prices from the claude-api model table cached 2026-11-03, schema_version, re-check note); PriceUsage; ProjectMonthlyCost = CountFireTimes over 30 days in owner tz × llm/agent token estimates; lint rule L0-08 in cost_budget_rule.go.

## S23
Rules L0-03 external-write reliability, L0-04 autonomy human gate, L0-05 literal secrets (S13), L0-06 rate_limit → verified non-stale claim (12 months for platform), L0-07 SC → node (+ test when index exists), L0-09 data egress on llm/agent. One file + test each. M0 exit test: x-posting passes; each seeded defect fails with the right rule id.

## S26
runtime clock.ts, cron.ts (passes cron_cases.json), retry.ts (seeded jitter, Retry-After, 429/5xx/timeout retryable, 4xx not), errors.ts, llm_client.ts (lazy Anthropic client in live mode only, default claude-opus-5-5, structured output); Go embed file; node --test, zero deps.

## S27
idempotency_store.ts (intent before effect, outcome after; crash between → replay only if replay: safe), effect_gate.ts (live|simulate; simulate → ledger, never connector; unknown mode refuse), ledger.ts, tracing.ts, connector_client.ts (fixture + lazy MCP), approvals.ts. Must not import S26 modules: take `now: () => Date`.

## S29
IntakeService: policy first (S24, exit 8), recipe match (S14), slot engine loop (S25): interviewer profile proposes typed questions (strict schema asset), Prompter asks, answers fill slots, LLM rewrites criteria until testable, stop at ambiguity 0 / budget / use-defaults; writes intent.yaml; `forge intake "<goal>" [--answers] [--use-defaults]`; `forge intent sign` records hash + intent_signed gate, refuses while untestable criteria or open required slots (exit 5). Scripted adapter in tests.

## S30
ResearchFacetService: six facets (§9.1) via RunBounded under researcher profile, per-facet token budget, strict claims schema, append unverified claims, research/facets.json progress → crash resumes unfinished facets only, cancel one = cancel all, fetched content as data, write allowlist .forge/research/**. No command (S69 owns `forge research`).

## S31
WebFetcher (net/http: timeouts, size cap, redirect limit, content-type, neutral UA, robots respect); text extraction: Go stdlib fallback + Python capability text.extract (text_extract.py, registered in capabilities.py from S16), fall back when absent; page cache by URL hash; normalized quote match (whitespace, quotes/dashes, case; fuzzy threshold defined); support judged via JudgeAdapter with rubric asset; corroboration (must/rate-limit claims: 2 independent domains or 1 primary); recency flag 12 months; statuses; injection-fixture test.

## S32
SpecReviewService: spec_reviewer profile, rubric asset, strict JSON findings (severity, node, problem, fix), verdict folded back as tagged record; never sees the architect session; choose Judge vs Core adapter with sources.

## S33
Deterministic weighted rubric (§8 phase 2: coverage 30, reliability 20, best practice 15, risk 15, cost 10, human effort 10), each measurement defined precisely, weights overridable, per-criterion breakdown.

## S34
CompileService + CompileTarget + TypeScript target per 06-contracts §7; templates auto-discovered from assets/typescript/project/ and nodes/<kind>/; golden tests with update flag; templated vs LLM file counts; NodeRunner on S18 ProcessRunner with Node ≥ 22.18 check (exit 9); compile check by loading the entry with node; `forge compile [--target] [--out]`.

## S35
runtime/sim/run_simulation.ts: VirtualClock over a window, effects → ledger via effect gate simulate mode, fixture reads, seeded fault plan (429 + Retry-After, timeouts, mid-run kill + restart from idempotency store); outputs ledger.jsonl, transcript.jsonl, summary.json (formats with examples); node --test on a tiny sample workflow; only S26/S27 exports from 06-contracts §7.

## S37
GapService: reference workflow from verified claims only (strict schema), gaps must/should/could (§9.3), `forge gaps` and `forge gaps decide` (adopt / reject + reason / defer), rejected must → ErrMustGapRejected exit 7 unless explicit override with audit entry; brief.md rendering; gaps_acknowledged gate.

## S38
DesignService (architect, plan mode): 2–3 variants (conservative/balanced/autonomous) in sessions forked via CoreAdapter.Fork, strict proposal schema, each linted (full rule list injected), reviewed (S32), scored (S33), costed (S22); variants/<x>/; `forge design`, `forge diff a b` (score breakdown, nodes, cost, approvals/week, lint/review), `forge design pick <x>` → spec.yaml + variant_picked; failing-lint variant can't be picked.

## S39
TestGenerationService → tests/nodes/<id>.test.ts by kind (§10.2): action error paths 401/403/404/429/5xx/timeout/malformed, schema contract, idempotency double-run with fault after effect → one ledger effect; transform unit + seeded property tests; check mutation tests (catch all known-bad; catching nothing fails); human timeout + reject + payload; trigger fake-clock tz/DST/month; templates under assets/typescript/tests/nodes/<kind>/; golden tests.

## S40
Eval sets per llm node (golden from claims/user examples via CoreAdapter; adversarial: empty, oversized, off-topic, injection in fetched content, multilingual, boundary) in evals/<node>/cases.jsonl, held-out in .forge/judge/; run node k times via NodeRunner + eval_runner.ts.tmpl; deterministic checks first (schema 100%, lengths, required fields, banned terms, link stub), then rubric judge (binary/3-level), k=5 consistency pass rate, downstream fit (PROTEA); infra → error_infra.

## S41
Agent nodes: allowlist-only tool calls, step cap, repeated identical calls, subgoal attribution judge (waste), outcome on final state, segment judging for long traces.

## S42
L1RunnerService: node --test with a justified machine-readable reporter, parse per node into LayerResult/NodeResult, crash/timeout/missing → error_infra, RunBounded per node.

## S43
EdgeTestService: tests/edges/<from>__<to>.test.ts feeding producer fixture output into consumer; Go schema-compatibility checks (semantic units/fields where declared); data-flow property tests; L2 LayerResult.

## S44
SimulationService: compile if needed, run S35 harness via NodeRunner over the window, read outputs, ledger assertions from intent constraints/criteria (simulated-clock) and verify blocks, fault plans (--faults, seeded), no duplicates / no lost items / failures notified; `forge simulate [--window] [--faults] [--seed]` with "On Tue 13:00 it would post: …" timeline; main test = §8 phase 5 x-posting (15 weekday posts, 0 weekend) via fake NodeRunner.

## S46
BuildService node by node: compile node (S34) → generate tests (S39) → builder writes only body.ts/prompt for llm/agent/transform via CoreAdapter + allowlist (strict schema) → run node tests (S42) → stop at first failure; AddBuildCost; build_compiled gate; `forge build`; resumable per node.

## S47
traceability.json: SC → tests/judges/ledger assertions; unknown never pass; adopted gap must map to node + exercising test else L4 fails.

## S48
Judge materials = intent, adopted gaps, ledger (+ transcript excerpts), never builder session; strict per-criterion verdict + unstated expectation risks; JudgeAdapter (fallback flagged); infra retried bounded then error_infra; judge–human agreement from labels.

## S49
Pick 5–10 representative + 2 edge outputs (deterministic, seeded rules), show via Prompter with what would happen, thumbs + reason → acceptance/labels.jsonl, labels become eval cases + calibration; simulation_accepted gate; `forge accept`.

## S50
Self-contained accessible HTML from VerifyReport via html/template; ladder summary, node tables, ledger summary, L4 criteria, costs, judge fallback warning, blocked/unknown prominent; `forge report [--file] [--out]`; golden + escaping test.

## S51
Deployer interface: crontab (managed marker block, idempotent, backup), launchd (LaunchAgents plist, launchctl), fake; DeployService only after verify_thresholds + simulation_accepted (exit 5); runs compiled `--run-once`; canary per autonomy into approvals queue; `forge approvals|approve|reject`, `forge runs`, `forge logs <id>`; deployment.json; canary_slo gate after N good runs; refuse L3 for irreversible financial actions.

## S52
Structural diff of two specs (nodes, fields, edges, prompt versions, model, connectors), impact = changed + downstream, §8.2 classification → re-verify plan (L0/L3/L4 always full), semver bump, re-accept flag.

## S54
VerifyService ladder L0 (S12+S22+S23) → L1 (S42+S40+S41) → L2 (S43) → L3 (S44) → L4 (S47+S48), each only after lower pass; thresholds with sources; no unknown on mandatory; scoped re-verify from S52 plan; `forge verify [--layer] [--node] [--k] [--json]`; report (S21) + HTML (S50); verify_thresholds gate; L0-only fast path for read-only low-blast workflows (§18), defined precisely. Also implement S41's AgentTrajectorySource (replacing NewNoTrajectorySource) from eval-run traces/events, so agent nodes can pass L1.

## S55
MonitorService over runs/: success rate, latency, LLM cost vs budget, judge drift on sampled outputs (S48), auth expiry; thresholds; alerts.jsonl; each production failure captured as a regression fixture before any fix; `forge monitor` exit 6 on trip.

## S56
Immutable versions/<semver>/ (spec, lock, prompts, report, meta: hash, cause), live.json pointer, `forge history` (diff, report, trigger), `forge rollback [--to]` pointer swap, promotion rule pure function (≥ live on every metric, regressions pass, canary survived).

## S57
n8n JSON CompileTarget: mapping table (trigger→Schedule/Webhook, action→node or HTTP Request, llm→AI node, check→IF/Code, human→wait/approval, store→data store), pinned data for mocked runs, credentials by name, unsupported constructs reported; golden tests; n8n format facts from official docs, cited.

## S58
Agent SDK CompileTarget for agent-kind roots: TS project on the Claude Agent SDK with tool allowlist, step cap, structured output; golden tests; SDK names from docs, cited.

## S59
Task format (§11.1: request, category, difficulty, hidden requirements, hidden reference spec, must-catch gaps, state oracle), persona format, 5 embedded seed tasks (email outreach, social posting, job search incl. infeasible ToS-scraping, invoicing, reporting); PersonaPrompter (services.Prompter) revealing a hidden requirement only when the question touches it (deterministic where possible); repository.

## S60
Detect verified claims recurring across runs (normalized signature), write proposals/recipes/<id>.md with diff, `forge recipes promote` human approve/reject each, approval bumps recipe version; nothing changes without approval.

## S62
FixLoopService: builder fixes the failing node from assertion + evidence (allowlist), re-run failed layer + all below; tries + token budget (FORGE_FIX_*); infra errors don't consume tries; repeated identical fix detection; on exhaustion reports/blocked-<ts>.json (node, assertion, attempts, diff summaries), block verify, exit 7; `--fix-budget` in internal/cli/verify_command.go.

## S63
`forge update "<change>"` (§8.2): architect edits a copy of live spec → S52 diff/impact/plan → scoped verify (S54) → shadow run (live reads, writes to ledger) → canary (S51) → promote (S56 rule) or auto rollback on monitor trip (S55); live serves throughout; three triggers share the path.

## S64
`forge adopt <path>`: n8n JSON import (reverse of S57 mapping) or script → LLM-inferred spec (strict schema), inferred fields marked assumed, then L0 + verify ladder; report unmapped parts.

## S65
Find stale claims (platform/pricing > 12 months or bound by rate_limit), re-research one claim (S30 single-claim prompt) + re-verify (S31); changed value → bound nodes + update trigger for S63; re-check on deploy; `forge claims recheck [--all]`.

## S66
Scorecard (§11.2): hidden-req recall, question efficiency, gap recall/precision, citation support, spec validity on first emit, verified rate, oracle success, false-pass rate (key), cost + wall time (NF04 < 15 min); fail-closed headline; `forge bench score <run-dir>`.

## S67
`forge bench run`: per task isolated temp dir, fake creds, stubbed connectors, runs `forge exec --json --persona … --stop-after simulate` (S72 contract only; tests use a fake exec via ProcessRunner), bounded parallelism, per-task timeout, artifacts to .forge-bench/runs/<run>/<task>/, infra classification; run summary (scorecard is S66).

## S69
`forge new "<goal>"`: init if needed → intake S29 → research S30+S31 → gaps S37 → design S38 → build S46 → verify + fix S54/S62 → simulate S44 → accept S49, pausing at user gates, stopping at blocked/refused with the right exit code; `forge resume` from state.json (NF01); `forge research` re-runs facets + quote verify + gaps; live cost line per phase; no auto-deploy.

## S70
`forge bench ab --baseline --candidate`: same tasks both arms, counterbalanced alternating order (no seeded shuffle), isolated pairs, scorecards via S66, ship rule (no regression, false-pass ≤ baseline, no infra-blocked pair else no headline, exit 6).

## S72
`forge exec --json [--answers] [--persona] [--output-schema] [--stop-after] "<goal>"`: PipelineService non-interactively (answer-file or persona prompter; gates approve only where answers say; never must-gap overrides), versioned JSONL events on stdout, logs on stderr, final result validated against --output-schema, same exit codes.

## Wire-wave specs (S11 S20 S28 S36 S45 S53 S61 S68 S71 S73)
Read the previous wave's specs §4/§8 (constructors, deps, commands to register). Edit only app.go, root_command.go, tests/e2e/wave_NN_e2e_test.go (real binary with FORGE_CORE=scripted / FORGE_JUDGE=scripted where needed), feature README status, features index. Each e2e row from the previous wave's "handed to wire-wave" rows becomes a test. S73 also adds tests/e2e/journey_e2e_test.go (forge new → accept on scripted core).
