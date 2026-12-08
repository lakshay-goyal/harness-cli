# 02 · Requirement cards (program level)

These cards cover the **whole PRD**. Each spec lists the cards it covers in its header
(`Requirements covered: REQ-F05, REQ-NF01`). Inside a spec, section 2 uses its own local EARS ids (`R01…`).

Card ids (prefixed `REQ-` so they never clash with review findings `F01…` or spec-local requirements `R01…`): `REQ-F01–REQ-F16` = PRD §15 functional requirements · `REQ-NF01–REQ-NF04` = §15 non-functional ·
`REQ-SAFE01–REQ-SAFE09` = §14 safety and trust · `REQ-C01–REQ-C23` = components the PRD requires but §15 does not number.

Cards `REQ-SAFE08`, `REQ-SAFE09` and `REQ-C15`–`REQ-C23` were added on 2026-12-09 after a coverage audit found PRD statements that no spec covered (D27). They are covered by the wave 12 follow-up specs S74–S84. The same audit added S84 to `REQ-F05`.

The **Specs** column must match the Coverage table in `08-workflow.md`.

## Functional (§15)

| id | PRD | Card: what it means | What we build | How we keep it working | Specs |
|---|---|---|---|---|---|
| REQ-F01 | §7.1, §8 phase 0 | Interactive intake ends in a valid, user-signed `intent.yaml` in which every success criterion is testable | Intent model + schema; slot checklist + ambiguity score; typed interview; criterion tightening; sign gate | Schema validation tests; ambiguity-score unit tests; scripted-core interview tests | S04, S19, S25, S29 |
| REQ-F02 | §9.1–9.2 | Parallel faceted research produces cited `claims.jsonl`, and a separate verifier checks every quote | Six facet subagents with budgets; claim model; quote fetch + match + support judge; corroboration; recency | Claim-schema tests; quote-verifier tests on fixture pages; budget/abort tests | S06, S30, S31 |
| REQ-F03 | §9.3 | Gap analysis with adopt / reject / defer; a rejected *must* blocks unless overridden, and the override is logged | Reference workflow from verified claims; must/should/could gaps; decision gate; audit log | Guard tests: rejected must blocks; override writes audit entry | S03, S06, S37 |
| REQ-F04 | §7.2 | Workflow Spec schema: node contracts, effects, reliability policy, verify blocks; JSON Schema published | Spec model + YAML repo + structural validation + `workflow-spec.schema.json` + spec hash | Round-trip and schema tests; hash stability test | S05 |
| REQ-F05 | §10.1 | L0 lint implements every rule of §10.1 | Lint engine + rules L0-01…L0-09; after build, L0-07 checks real test ids, not only verify blocks | One test per rule (passing and failing spec); x-posting example passes and fails correctly (M0 exit) | S12, S22, S23, S84 |
| REQ-F06 | §8 phase 3 | TypeScript compile target with a runtime library (scheduler, retry, idempotency store, tracing) | TS runtime (embedded); deterministic template compiler; node-by-node build | `node --test` runtime suite; golden-file compiler tests | S26, S27, S34, S46 |
| REQ-F07 | §10.2–10.3 | L1 tests per node kind, L2 edge tests, L3 simulation with stub ledger and fake clock | Test generation from verify blocks; LLM/agent evals; L1 runner; L2 edges; TS sim harness; Go sim service | Generated-test golden files; ledger-assertion tests; fault-injection tests | S35, S39, S40, S41, S42, S43, S44 |
| REQ-F08 | §10.4 | L4: traceability matrix, holistic judge, user acceptance sample | Matrix (unknown ≠ pass); judge via JudgeAdapter; acceptance prompt → labels | Fail-closed matrix tests; judge-isolation tests; label persistence tests | S21, S47, S48, S49 |
| REQ-F09 | §8 phase 4 | Budgeted fix loop with an explicit blocked report | Fix loop over the ladder, tries + token cap, blocked report | Budget-exhaustion test produces blocked report naming node/assertion/attempts | S62 |
| REQ-F10 | §10.6 | Readable HTML verification report | Self-contained HTML from report JSON | Golden HTML test; escaping test | S50 |
| REQ-F11 | §8 phase 2 | 2–3 design variants in forked sessions with weighted scoring | Variant service over `Fork`; scoring rubric; diff; pick gate | Scoring unit tests; scripted-core variant tests | S32, S33, S38 |
| REQ-F12 | §8 phases 6–7 | Local-cron deploy adapter plus monitors (success rate, cost, auth expiry, judge drift) | cron/launchd deployer; canary approvals; monitors; regression capture | Deployer tests with fake crontab; monitor threshold tests | S51, S55 |
| REQ-F13 | §11 | ForgeBench with simulated-user personas and a paired A/B runner | Task + persona format; scorecard; runner over `forge exec`; A/B with ship rule | Scorecard math tests; fail-closed headline test; counterbalance test | S59, S66, S67, S70 |
| REQ-F14 | §8 phase 3 | n8n JSON and Agent SDK compile targets | Two more `CompileTarget`s | Golden-file tests per target | S57, S58 |
| REQ-F15 | §13 | `forge adopt` imports an existing n8n JSON or script, infers a spec, verifies it | Importer + inference + verify | Fixture n8n import test | S64 |
| REQ-F16 | §9.3 | Recipe promotion from recurring research claims, with human review | Recurrence detection + proposal files + review gate | Proposal tests; nothing promoted without approval | S60 |

## Non-functional (§15)

| id | PRD | Card | What we build | How we keep it working | Specs |
|---|---|---|---|---|---|
| REQ-NF01 | §15, §6 | Resumability: every phase resumes after a crash from `.forge/state.json` | Phase state machine v2 with per-phase status; `forge resume`; durable facet progress | Crash-mid-phase tests (state reloaded, phase resumed) | S03, S30, S69 |
| REQ-NF02 | §15, §6 | Determinism where possible: templates write scaffolding; the LLM writes only what can't be templated | Template compiler; builder write allowlist limited to node bodies and prompts | Golden-file tests; allowlist denial tests | S34, S46 |
| REQ-NF03 | §15, §5.2 | Cost visibility: build cost shown live; projected run cost shown at the design gate | Usage accounting from core events; pricing table; projection from schedule | Pricing math tests; status shows cost | S07, S22, S38 |
| REQ-NF04 | §15 | Latency target: simple workflow intake→verified < 15 min wall time (excluding user think time) | Measured by ForgeBench cost-and-wall-time metric | Scorecard reports wall time per task | S66 |

## Safety and trust (§14)

| id | PRD | Card | What we build | How we keep it working | Specs |
|---|---|---|---|---|---|
| REQ-SAFE01 | §14 use policy | Refuse spam, platform manipulation, and ToS-forbidden scraping; offer permitted alternatives | Use-policy classifier at intake (deterministic rules + LLM), ToS gaps are *must* | Refusal test per category; exit 8 | S24, S29 |
| REQ-SAFE02 | §14 | Regulated domains (health, finance, legal) force autonomy L1 | Classifier flag + intent guard | Guard test | S24 |
| REQ-SAFE03 | §14 harness safety | Phase-scoped permissions: researcher can't write code; builder can't make live external writes | Agent profiles + tool-call gate, fail closed | Gate decision table tests | S08, S17 |
| REQ-SAFE04 | §14 | The tool-call gate intercepts every `external_write` outside deploy, and fails closed | Gate + runtime effect gate (simulate mode captures to ledger) | Policy-error → deny test; ledger capture test | S08, S27 |
| REQ-SAFE05 | §14, §5.2 secret-handling | Secrets are references only; logs and reports are redacted | Secret-ref parser, literal-secret detector, redacting log handler | Redaction tests; lint L0-05 | S13, S23 |
| REQ-SAFE06 | §9.3 research risk | Fetched web content is untrusted data, never instructions | Quote verifier treats pages as data; researcher write allowlist; single low-credibility source can't be load-bearing | Injection-fixture tests | S30, S31 |
| REQ-SAFE07 | §14 autonomy levels | Autonomy L0–L3; L3 not allowed for irreversible financial actions in v1 | Intent validation + lint L0-04 + deploy canary | Validation and lint tests | S04, S23, S51 |
| REQ-SAFE08 | §14 data handling | The user's data stays local unless a target needs otherwise, and Forge says so at design time; LLM nodes declare which fields leave the machine | A data-handling summary (which nodes send which fields where, and whether the target keeps data local) shown at the design gate and recorded with the picked variant | Summary unit tests per node kind; design command test shows it; a node with undeclared egress is called out | S80 |
| REQ-SAFE09 | §14 data handling, §11.3 | ForgeBench tasks taken from production are anonymized and need opt-in | Contribution only with explicit consent; secrets and personal data removed before anything is written; the user reviews the draft | Refusal without consent; anonymizer tests on seeded PII and secrets; nothing written on refusal | S76 |

## Components the PRD requires (not numbered in §15)

| id | PRD | Card | What we build | Specs |
|---|---|---|---|---|
| REQ-C01 | §6 phase orchestrator | Explicit phase state machine with a gate on every transition | `ProjectState` v2, PhaseService, gates, stale marking, audit log | S03 |
| REQ-C02 | §5.1 | `CoreAdapter` keeps the agent core swappable; Forge never codes against SDK types | Adapter interface + event model + scripted adapter | S07 |
| REQ-C03 | Q02 answer | Polyglot: Go talks to in-repo TypeScript and Python sidecars over one protocol | Sidecar protocol, Go client, TS host, Python host, sidecar core adapter | S09, S15, S16, S17 |
| REQ-C04 | §5.2 agent-profiles, plan-mode | One profile per phase (interviewer, researcher, architect, builder, verifier, judge) | Profile model + embedded defaults | S08 |
| REQ-C05 | §10.5, Q03 | Judges run on a different model family and can't read the builder's session | Codex judge adapter + fallback + `fell_back` flag | S18, S48 |
| REQ-C06 | §6 recipe skills | Versioned recipe packages per domain/connector, loaded on demand; `forge.lock` pins them | Recipe format, embedded library, matcher, lock file | S14 |
| REQ-C07 | §8.1–8.3 | One immutable live version; spec diff, impact analysis, scoped re-verify, shadow, canary, promote, rollback, history | Diff/impact, version store, update flow | S52, S56, S63 |
| REQ-C08 | §9.2 recency, §8.2 | Stale research claims trigger re-check and re-verification of bound nodes | Staleness re-check | S65 |
| REQ-C09 | §13 | `forge new` runs the full pipeline, pausing at each gate; single-phase re-runs mark downstream stale | Pipeline orchestrator | S03, S69 |
| REQ-C10 | §13, §5.2 headless-rpc-mode | `forge exec --json --output-schema` for CI and ForgeBench | Headless command + non-interactive prompter | S19, S72 |
| REQ-C11 | §10.1 L0-02, §6 | Shared cron/schedule semantics (timezone, DST, month edges) in Go and TS | Go cron package + shared conformance cases | S10, S26 |
| REQ-C12 | §10.6, §10.5 | One verification report model, fail closed: pass / fail / warn / error(infra) / unknown | Report + traceability models and verdict aggregation | S21 |
| REQ-C13 | §8 phase 4 | Ladder runs bottom-up; a layer starts only after the ones below pass | Verify ladder orchestrator | S54 |
| REQ-C14 | §13 prompts | Typed questions in the terminal (and from answer files when headless) | Prompter port + terminal and answer-file implementations | S19 |
| REQ-C15 | §1 north star, §16, §17 M4 exit | The north-star metric, "verified-and-kept rate", is tracked: verified, deployed, still running after 14 days, with outputs the user accepted | Per-workflow kept status from local reports, deployments, runs, versions and acceptance; an aggregate over several project folders | Status rule unit tests (each condition fails alone); aggregate math tests; command test | S74 |
| REQ-C16 | §11.3 ablations | Ablations show whether research and verification pay for themselves (for example ForgeBench without research, or with L1 only) | A named ablation applied to one arm of the paired A/B run, passed down to `forge exec` and the pipeline | Each ablation changes only what it names; unknown ablation refused; A/B report names the ablation | S75 |
| REQ-C17 | §11.3 production feedback | Real-world failures, anonymized and with consent, become new ForgeBench tasks | Draft task, persona and oracle built from a failed run and its regression fixture, written for human review | Draft passes the bench task checks; fixture-to-oracle mapping tests | S76 |
| REQ-C18 | §10.2 live read probe, §8.2 connector bump | Optional live read probe with the user's credentials: read-only calls only, to confirm auth and scopes before deploy and after a connector version bump | Probe run of read nodes in a mode where every write is refused; used by deploy (opt-in) and by the update flow's `live_read_probe` check | A write attempt in probe mode is refused and fails the probe; read node results recorded; update flow runs the probe for a connector change | S77 |
| REQ-C19 | §8 phase 2 "Out: diagram", §3 non-goals | The spec is text; a diagram is rendered for review only | Deterministic Mermaid diagram of a spec or variant, shown on demand and in the HTML report | Golden diagram tests; escaping test; report contains it | S78 |
| REQ-C20 | §10.4 user acceptance sample, §8 phase 5 | The user's acceptance labels extend the eval set (thumbs-down with a reason becomes a labelled example) | Labels mapped to eval cases of the node that produced the output, marked as user-labelled, never duplicated | Mapping tests; idempotent re-run; held-out cases stay hidden from the builder | S79 |
| REQ-C21 | §8 phase 6, §7.1 failure_policy | Monitors watch every production run, and failures are notified as the contract's failure policy says | Monitor check after each finished production run; notification per `failure_policy` | Run-end hook tests; consecutive-failure and auth-error notification tests; a monitor error never fails the run record | S81 |
| REQ-C22 | §17 M4 scope | The recipe library has 10 recipes at M4 | Seven more embedded recipes across the PRD's domains and connectors | Every recipe passes the recipe content rules; each matches its sample request | S82 |
| REQ-C23 | §17 M3 scope, §11.1 | ForgeBench v0 has 20 tasks with personas across the §11.1 categories, easy to hard, including under-specified and partly infeasible requests | Fifteen more embedded seed tasks | Every task loads and passes the bench checks; category and difficulty spread tests | S83 |

## Foundations and wiring (enablers, no PRD card of their own)

| id | Card | Specs |
|---|---|---|
| REQ-X01 | Conventions, ADRs and docs that make parallel waves safe | S01 |
| REQ-X02 | Code seams: exit codes, command constructors, FileStore additions, project-root store, assets package, bounded runner | S02 |
| REQ-X03 | Per-wave wiring: register the previous wave's services and commands, add its e2e tests | S11, S20, S28, S36, S45, S53, S61, S68, S71, S73, S85 |
