# 00 · PRD (as given)

Source: [`architecture.html`](../../reference/architecture.html), Forge PRD v0.2, 2026-11-27. The text below is the PRD extracted from that file, unchanged. Section numbers (§1–§19) match the original.

Scope of this feature: **the whole PRD** (F1–F16, the non-functional requirements, §14 safety, and milestones M0–M4), split into independent specs that are built in waves (see `08-workflow.md`).

```text

Forge Workflow Harness PRD
Theme
 Forge
 Workflow-generation harness · PRD v0.2
 Summary
 Problem & users
 Goals & non-goals
 Landscape
 Building on existing harnesses
 Architecture
 Core artifacts
 The pipeline
 Deep research engine
 Verification framework
 Evaluating the harness
 Worked examples
 CLI experience
 Safety & trust
 Requirements
 Success metrics
 Roadmap
 Risks & open questions
 Evidence & sources
 Product requirements · Draft
 Forge: a CLI harness that researches, builds, and proves AI workflows
 A coding-agent-style harness (like Claude Code, opencode, or Codex) with one job: turn a person's automation need into a researched, verified, deployable workflow or agent. Examples include scheduled email outreach, a posting calendar for X, or a job-search agent. "Forge" is a working name.
 Status Draft for review
 Date 2026-11-27
 Scope v1 CLI + verification + meta-eval
 Evidence base this vault (pi, opencode, codex studies) + web sources §19
 01Summary
 General coding harnesses can already write automation code, but they don't specialize in it. They don't ask the questions that matter for automation, they don't research what a good version of the process looks like, and they declare the job done once the code compiles. No-code builders such as Zapier Copilot and n8n's AI builder generate graphs from a prompt, but they mostly reproduce what the user literally typed. Neither kind proves the result does what the person actually wanted.
 Forge closes that gap with four bets:
 1. Don't rebuild the agent loop
 Wrap an existing harness core: Claude Agent SDK, pi's createAgentSession(), opencode's server, or codex exec. Forge's value sits above the loop, in the workflow-specific phases, artifacts, and verifiers. A CoreAdapter interface keeps the core swappable.
 2. A typed Workflow Spec is the source of truth
 The agent does not write code directly. It writes an Intent Contract (what the user wants) and a Workflow Spec (a typed DAG of nodes with contracts). Code, n8n JSON, or an Agent SDK agent is compiled from the spec, so verification has something precise to check against.
 3. Research before design
 Before designing anything, parallel research subagents find the ideal version of the process: domain best practice, platform and API limits, legal constraints, and known failure modes. Forge then shows the user a gap analysis: "you asked for X; good practice also needs Y."
 4. Verification is the product
 A six-layer ladder runs on every workflow: spec lint, then per-node contract tests and LLM-node evals, then integration, then simulated end-to-end runs with intercepted side effects, then intent conformance, then production canary. A traceability matrix links each user success criterion to the tests that cover it.
 North-star metric
 Verified-and-kept rate: the share of generated workflows that pass verification, get deployed, and are still running after 14 days with outputs the user accepted. It measures everything at once: elicitation, research, design, build, and verification.
 02Problem & users
 People know the outcome they want, such as "post 3 times a day" or "apply to jobs that fit me." They rarely know the process details that make an automation succeed or fail: deliverability rules, API rate limits, platform terms, retry semantics, and where a human must stay in the loop.
 Personas
 Solo creator / marketer
Wants scheduled posts across X and LinkedIn from a content calendar, in their own voice, without accidental duplicates or rule violations.
Pain: tools post blindly; drafts don't sound like them; nothing catches a broken link before it goes out.
 Job seeker
Wants an agent that finds matching roles, tailors the resume, drafts cover letters, tracks applications, and reminds them to follow up.
Pain: auto-apply bots get accounts flagged and send low-quality applications; matching is keyword-shallow.
 SMB operator
Wants email workflows such as lead follow-ups, invoice reminders, and weekly reports, connected to Gmail, Sheets, and a CRM.
Pain: emails land in spam; there's no idempotency, so a retry sends twice; failures go unnoticed.
 Developer / automation consultant
Builds automations for clients and wants a runnable, version-controlled project with tests, not a black-box canvas.
Pain: every client job starts from scratch; there's no repeatable way to show the client "this works."
 Jobs to be done
 Clarify: "Help me say what I actually want, including the parts I haven't thought about."
 Advise: "Tell me how this should be done, with evidence, before building what I asked for."
 Build: "Produce something that runs on infrastructure I already use or can easily get."
 Prove: "Show me it works before it emails my customers or posts in my name."
 Maintain: "Tell me when it breaks or drifts, and fix it the same way it was built."
 03Goals & non-goals
 Goals (v1)
 Natural-language intake that ends in a signed-off Intent Contract.
 A cited research brief and reference workflow for every request.
 A typed Workflow Spec with 2–3 design variants and their tradeoffs.
 Compile to at least one runnable target with generated tests.
 Automated per-node and end-to-end verification, with a report the user can read.
 A meta-eval suite that measures Forge itself and gates every harness change.
 Non-goals (v1)
 A general-purpose coding agent. Forge refuses or redirects unrelated coding work.
 A hosted workflow runtime. v1 deploys to the user's own target (local cron, n8n, a cloud function).
 Writing integrations from scratch. Forge uses MCP servers and existing connectors first.
 A visual canvas editor. The spec is text; a diagram is rendered for review only.
 Spam, scraping against terms of service, or platform manipulation (see §14).
 04Landscape
 Two existing categories each solve half the problem. Forge's position: harness-grade agent depth plus workflow-grade structure, with verification as the differentiator.
 | | Category | Examples | What they do well | Gap Forge targets
 | Deterministic automation with an AI copilot | Zapier (AI Copilot builds Zaps from plain language), n8n (AI Workflow Builder, AI Agent node), Make, Activepieces | Huge connector catalogs, reliable trigger→action runtime, self-hosting (n8n) | The copilot translates the literal request. There's no domain research, no intent contract, and testing is left to the user.
 | AI-native agent builders | Lindy, Gumloop, Relay, Voiceflow | Conversational agent creation, LLM steps as first-class nodes | LLM outputs vary from run to run, and their quality is rarely measured. Verification and acceptance criteria are thin.
 | General coding harnesses | Claude Code, opencode, Codex, pi | Deep agent loop, tools, subagents, MCP, sessions, permissions | Not specialized: no workflow IR, no automation-specific elicitation, research, or verification, so "done" means "it compiles."
 | Agent frameworks | LangGraph, Temporal, Claude Agent SDK, OpenAI Agents SDK | Durable execution, graph orchestration, a clean runtime | They are runtimes and libraries. Someone still has to design and verify the workflow, and Forge can target them as compile outputs.
 Category descriptions come from 2026 comparison articles (§19), several of them written by vendors. No independent head-to-head benchmark of natural-language workflow-generation quality was found. That absence is itself an opening: the meta-eval in §11 could become that benchmark.
 05Building on existing harnesses
 This vault's studies of pi, opencode, and codex found 121 must-have concepts that every serious harness converges on: the turn loop, retries, abort propagation, tool error-as-result, compaction, prompt caching, MCP, and more. Re-implementing these is months of work, and the failure notes in Failures/ show each one is a source of subtle bugs. Forge should inherit them and spend its effort on the workflow layer.
 5.1 Choosing the core
 | | Option | Embedding surface | Strengths for Forge | Costs
 | Claude Agent SDK
Recommended for v0 | Python / TypeScript library running the same loop as Claude Code | Subagents, skills, hooks, MCP (custom tools as in-process MCP servers), permissions, and compaction all built in, so it's the fewest lines to a working harness | Claude-only models. The Python SDK drives a bundled CLI binary through a protocol that isn't publicly documented. Billing: from 2026-06-15, SDK and claude -p use on subscription plans draws from a separate monthly credit (Anthropic docs, §19).
 | pi SDK
Recommended if you need full control | createAgentSession() → AgentSession; every boundary injectable (models, settings, session store, resources, tools) | Multi-provider; minimal core you own; RPC mode with 33 typed commands; the vault's only harness with an eval package (harness-evals), whose patterns you can copy | More assembly: the SDK leaves out codemode, tool_search, and MCP by default. No plan mode (an absence). Smaller ecosystem.
 | opencode server | @opencode-ai/sdk client + spawned opencode serve; v2 runs the router in memory | Client/server split (any UI can be a client); agent profiles with permission rulesets; plan agent enforced by permissions | Two runtimes (legacy and v2) mid-migration; HTTP boundary overhead for a CLI
 | codex exec / app-server | codex exec --json --output-schema one-shot, or JSON-RPC app-server | Strongest sandbox and approval-policy story; schema-constrained final output fits verifier subagents | Rust core; subprocess-only from TS/Python; OpenAI-centric model set
 Recommendation
 Start on the Claude Agent SDK behind a thin CoreAdapter interface (run(prompt, agentProfile) → events, registerTool, onToolCall gate, fork, abort). Write every Forge feature against the adapter, never against SDK types. If multi-provider support becomes a requirement (for example, letting users pay for cheaper models), add a pi adapter. The verification layer should already use a different model family from the builder (§10.5), so the adapter has to support two providers either way.
 5.2 What to borrow, concept by concept
 Concept slugs refer to notes in this vault (Concepts/<group>/<slug>.md). The Forge use for each is a design proposal.
 | | Vault concept | What the harnesses do | Forge use
 | ask-user-tool | A blocking tool asks structured questions mid-turn and returns the answers as its result (opencode, codex) | Phase 0 interview. Questions come as typed options so the answers fill Intent Contract fields directly.
 | plan-mode | opencode denies edits except to a plan file (edit: {"*": deny, ".opencode/plans/*.md": allow}); codex emits <proposed_plan> | Research and Design phases run read-only with write access only to .forge/research/ and spec.yaml. Approval switches to the Build profile.
 | agent-profiles | Named bundles of prompt, model, permissions, step cap, and mode | One profile per phase (interviewer, researcher, architect, builder, verifier, judge), each with its own tools and permissions
 | task-owned-subagent | A child conversation owned by the spawning tool task; abort flows down; the owner waits for children to drain | Parallel research facets and per-node verifiers. Cancelling a phase cancels all its children.
 | review-subagent | A locked-down one-shot child with its instructions replaced by a rubric and a strict JSON findings schema (codex) | The intent-conformance judge and spec reviewer. Its verdict is parsed and folded back as a tagged record.
 | skill-progressive-disclosure | Only skill names and descriptions sit in the prompt; the body is read on demand | "Recipe" skills per domain and integration (cold-email, x-posting, job-boards, gmail, sheets) that load only when the request matches
 | mcp-integration + deferred-tool-loading | MCP servers surfaced to the model; tools discovered through search instead of all being declared up front | Connector catalog. Hundreds of integration tools stay deferred until the spec references them.
 | tool-call-gate + permission-ruleset | One pre-execution seam that can rewrite or block a call and fails closed if the policy errors | Side-effect interception during simulation. Every external_write is recorded and stubbed instead of executed.
 | structured-tool-output + constrained-tool-sampling | Schema'd structured values; provider-enforced JSON schemas | Spec emission and verifier verdicts are always schema-valid, never parsed out of prose
 | durable-execution + crash-safe-tool-replay | Commit intent before an effect and the outcome after; replay only tools marked replay-safe | Both a harness feature (long research runs survive a crash) and a generated-workflow requirement: every write node declares replay: safe|unsafe and an idempotency key
 | session-fork + git-worktree-isolation | Copy a session path into a new linked session; one worktree per stream | Design variants A, B, and C each get a forked session and their own build directory, and are compared side by side
 | headless-rpc-mode | codex exec: approvals forced to never, JSONL events, --output-schema; pi RPC | forge exec for CI and for the meta-eval runner
 | harness-evals | pi: paired A/B arms, Docker isolation, deterministic state-oracle grading, fail-closed reports | The model for Forge's meta-eval (§11), including the documented contamination failures to avoid
 | spec-driven-agentic-development | Normative spec, then an ordered package handoff, with a stop for review after each package (pi Pico5, opencode v2) | Build phase compiles the spec node by node and runs that node's tests before moving to the next
 | persistent-goal-continuation | A persisted objective with a token budget; the harness re-prompts until the goal is complete or blocked (codex) | "Fix until green" loop in Verify, with a hard budget and an explicit blocked exit that hands the problem to the user
 | usage-cost-accounting | Normalized usage partitions priced per model | Two costs per workflow: build cost (Forge) and projected run cost (LLM nodes × schedule), shown at design approval
 | secret-handling | Config holds references ($ENV, !command), not literals; redaction in diagnostics | Specs reference secrets by name only. The lint rejects inlined secrets.
 06Architecture
 Three layers. The bottom layer is borrowed. The middle layer is Forge itself. The top layer is the set of interfaces, which all consume one event stream (vault concept agent-event-stream).
 INTERFACES
 TUI (forge)interactive sessions
 forge exec --jsonCI · meta-eval runner
 Report viewerHTML verify report
 SDK / RPCembed in other tools
 event stream
 FORGE WORKFLOW LAYER (what you build)
 Phase orchestratorstate machine + gates
 Agent profilesinterviewer … judge
 Artifacts storeintent · brief · spec
 Recipe skillsdomain + connector
 Spec compilercode · n8n · agent
 Verifier suiteL0–L5 ladder
 Simulatorfake clock · stubs
 Deploy adapterscron · n8n · cloud fn
 CoreAdapter
 BORROWED HARNESS CORE (Claude Agent SDK · or pi / opencode / codex)
 turn-loop · auto-retry-backoff · abort-propagation · tool-error-as-result · auto-compaction · cache-stable-prompt-prefix
 mcp-integration · deferred-tool-loading · task-owned-subagent · tool-call-gate · session-fork · usage-cost-accounting · web-tools
 Forge-specific code lives only in the middle band. Every arrow into the core goes through CoreAdapter, which keeps the core swappable (§5.1).
 Key components
 Phase orchestrator
An explicit state machine: intake → research → design → build → verify → simulate → deploy → monitor. Each transition has a gate: either a user approval or a verifier threshold. State is persisted to .forge/state.json, so forge resume picks up after a crash.
 Spec compiler
Deterministic where possible. Templates generate the scaffolding, retries, idempotency wrappers, and logging. The LLM writes only node bodies that can't be templated, such as prompt text or data transforms. The less the LLM writes, the less there is to verify.
 Verifier suite
Deterministic checks, generated tests, LLM judges, and a simulator, all run in a sandbox. Judges run on a different model family from the builder and can't read the builder's session (§10.5).
 Recipe skills
Versioned markdown packages per domain and per connector, holding checklists, known limits, and test fixtures. They load on demand (progressive disclosure). Research output that proves useful can be promoted into a recipe after human review.
 07Core artifacts
 Everything Forge produces is a file in .forge/. Files are diffable, reviewable, and the single input to every verifier.
my-x-scheduler/
├─ .forge/
│ ├─ intent.yaml # Intent Contract (user-signed)
│ ├─ research/
│ │ ├─ brief.md # findings + reference workflow + gap analysis
│ │ └─ claims.jsonl # one cited claim per line
│ ├─ spec.yaml # Workflow Spec (source of truth)
│ ├─ variants/{a,b,c}/ # alternative specs from forked sessions
│ ├─ reports/verify-2026-11-27T10-04.json
│ ├─ traceability.json # success criterion → tests
│ └─ state.json # phase machine
├─ src/ # compiled target (generated; do not hand-edit)
├─ tests/ # generated node + e2e tests, fixtures
└─ forge.lock # pinned recipe/connector versions
 7.1 Intent Contract
 The interview fills this in, and the user signs off on it. Every success_criteria item must be testable: either a deterministic check or a judge rubric. Vague items like "high quality" get rewritten during the interview into a form that can be checked.
goal: "Apply to remote senior backend roles that fit me, with tailored materials"
owner_timezone: ${user.timezone}
trigger: { type: schedule, every: "weekday 08:00" }
inputs:
 - resume: file://resume.pdf
 - preferences: { roles: [backend, platform], seniority: senior, remote: required, min_salary: ask }
outputs:
 - tracker: google_sheets://Job Search/Applications
 - drafts: per-job tailored resume + cover letter (markdown)
autonomy: L1 # L0 draft-only · L1 approve each send · L2 approve first N · L3 auto + monitors
constraints:
 - never submit an application without my approval
 - max 10 new matches per day
 - only use sources whose terms allow automated access
success_criteria:
 - id: SC1 text: "≥80% of surfaced jobs match all hard preferences" check: deterministic
 - id: SC2 text: "no job is surfaced twice" check: deterministic
 - id: SC3 text: "cover letters cite 2+ specifics from the posting" check: judge(rubric/cover-letter.md)
 - id: SC4 text: "daily digest arrives by 08:30 local" check: simulated-clock
budget: { llm_usd_per_month: 15 }
failure_policy: { notify: email, on: [auth_error, 3_consecutive_failures] }
 7.2 Workflow Spec
 A typed DAG. Each node declares a contract (input and output schemas), a side-effect class, reliability policy, and its own verify block. The verify block is what makes per-node verification possible.
version: 1
id: x-scheduled-posts
intent: .forge/intent.yaml
trigger: { type: schedule, cron: "0 9,13,18 * * 1-5", tz: ${user.timezone} }
nodes:
 - id: next_post
 kind: action # connector call
 uses: mcp:google-sheets/read_rows
 effects: read
 out: { schema: PostRow }
 verify:
 fixtures: [tests/fixtures/calendar.csv]
 assert: ["out.status == 'queued'", "out.scheduled_for 
 Node kinds (v1)
 | | Kind | Purpose | Mandatory verification
 | trigger | schedule, webhook, poll, manual | Fires correctly under a fake clock, including timezone and DST edges; dedupes polls
 | action | Connector or MCP tool call | Schema contract; error-path tests (401, 429, 5xx, timeout); idempotency for writes
 | llm | One-shot generation, extraction, or classification with an output schema | Eval set, rubric pass rate, schema validity, k-sample consistency
 | agent | A bounded sub-agent with a tool allowlist and step cap | Trajectory eval: tool-use correctness, step budget, no out-of-allowlist calls
 | transform | Deterministic code (map, filter, join) | Unit and property-based tests
 | check | A guard or policy rule | Mutation tests: a known-bad input must be caught
 | branch / map / wait | Control flow, fan-out, delays | Path coverage; fan-out bounded; waits honored in simulation
 | human | Approval or input gate | Timeout behavior; a reject path exists; the payload shows what will happen
 | store | State and dedupe memory | Survives restart; key uniqueness
 08The pipeline
 Seven phases, each with a gate. Gates are where Forge differs from "prompt → code." Each phase below has its own diagram, using the X-posting example all the way through, plus a side-by-side of how general harnesses handle that step today and what Forge changes. After the phases, §8.1–8.3 show how a deployed version runs and how updates to it ship.
 artifact / user input
 agent at work
 done / verified
 gate / human decision
 failure / rollback
 0 Intakeintent.yaml
 1 Researchbrief.md
 2 Designspec.yaml ×3
 3 Buildsrc/ tests/
 4 VerifyL0–L4
 5 Simulatefake clock
 6 Deploycanary · L5
 ◆ user signs
 ◆ gap ack
 ◆ user picks
 ◆ compiles
 ◆ thresholds
 ◆ user accepts
 ◆ canary SLO
 fix loop (budgeted)
 7 Monitor: drift / failures → regression test → redesign
 Diamonds mark gates. Dashed lines are feedback loops. Verify can send the work back to Build, but only within a budget, and it ends in an explicit "blocked" handoff rather than looping forever.
 0
 Intake & elicitation
 0 Intake1 Research2 Design3 Build4 Verify5 Simulate6 Deploy
 Request
 “post my calendar
 to X 3× a day”
 Recipe match
 social/x-posting
 adds domain slots
 Slot checklist
 goal
 trigger
 account tier
 approvals
 calendar source
 timezone (assumed)
 typed question → answer fills a slot ↺
 Ambiguity
 5
 2
 0
 q1
 q4
 q7
 intent.yaml
 ◆ user signs
 1 assumed
 Green dots are filled slots, hollow dots are open, and amber means a default was assumed. Each answer fills one slot, so the ambiguity count falls toward zero.
 General harness todayThe prompt goes straight into the loop. The model either starts building at once or asks free-form questions in prose, and the answers stay buried in chat history. The vault's plan-mode note records models treating "just do it" as permission to start editing (mode-state-confusion).
 ForgeA recipe adds domain-specific slots. Each question is typed and fills exactly one slot. Questioning stops when ambiguity reaches 0, and the output is a signed file that every later phase reads instead of the chat.
 The interviewer profile runs a structured interview with the ask-user tool and typed options. It follows a slot checklist drawn from the Intent Contract schema plus the matched recipe's domain questions. For cold email, it asks about list source and consent; for X posting, account tier and approval needs.
 Ambiguity score: the number of required slots still unfilled or low-confidence. Stop asking when the score reaches 0 or when the user says "use defaults." Defaults are stated explicitly and recorded as assumed: true.
 Question budget: at most about 8 questions in round one. Ask the high-leverage ones first: autonomy, irreversible actions, accounts.
 Tightening criteria: every success criterion is rewritten until it can be tested.
 InFree-text request, optional files
Outintent.yaml
GateUser signs the contract
 1
 Deep research
 0 Intake1 Research2 Design3 Build4 Verify5 Simulate6 Deploy
 intent
 best practice
 platform limits
 legal / compliance
 failure modes
 prior art
 benchmarks
 claims.jsonl
 31 claims
 quote + url + date
 Quote verifier
 ✔ 24 verified
 ⚠ 5 single-source
 ✖ 2 rejected
 Reference
 ideal workflow
 Your request
 as typed
 Gap list
 must 1
 should 2
 ◆ decide
 Six subagents run in parallel, one per facet. Only verified claims can shape the reference workflow, and the difference between the reference and your request becomes the gap list you decide on.
 General harness todayThe model searches the web only if it decides to, and the findings come back as uncited prose in the transcript. Nothing compares the request against how experts actually do the job.
 ForgeSix facets are researched in parallel, every claim is quoted and independently checked, and a gap list ("you asked X; good practice also needs Y") must be answered before design starts.
 Finds what the ideal workflow looks like for this goal. Details in §9.
 InIntent Contract
Outbrief.md, claims.jsonl, reference workflow, gap analysis
GateUser acknowledges each gap: adopt, reject, or defer
 2
 Design
 0 Intake1 Research2 Design3 Build4 Verify5 Simulate6 Deploy
 intent
 + brief + gaps
 Architect
 plan mode
 writes spec only
 A conservative
 draft-only
 B balanced
 approve first 10
 C autonomous
 fully automatic
 L0 lint ✔reviewer ✔
 L0 lint ✔reviewer ✔
 L0 lint ✔reviewer ✔
 0.81
 $1.20/mo · 15 appr/wk
 0.88
 $2.10/mo · 10 then 0
 0.74
 $2.10/mo · 0 appr
 ◆ pick
 user: B
 Each variant lives in its own forked session. Bars show the weighted design score from the table below, with projected run cost and weekly approvals underneath.
 General harness todayPlan mode in opencode or codex produces one prose plan: opencode writes it to a markdown file, codex to a <proposed_plan> block. There are no alternatives, no scores, and no machine checks.
 ForgeThree typed spec variants come from forked sessions. Each is linted and reviewed before you see it, and each is scored on a weighted rubric with projected cost.
 The architect profile works in plan mode, with writes allowed only to the spec. It proposes 2–3 variants in forked sessions. For example: A conservative (draft-only, human sends), B balanced (auto-send after N approved runs), C aggressive (full auto with monitors). Each variant is scored on the weighted design rubric below. Before the user sees the spec, a spec reviewer (a review subagent with a JSON verdict) and the L0 lint both run on it.
 | | Design criterion | Default weight | Measured by
 | Intent coverage | 30% | Fraction of success criteria with at least one covering node and test
 | Reliability | 20% | Retries, idempotency, failure notifications, no single points of silent failure
 | Best-practice alignment | 15% | Fraction of research "must" claims the design implements
 | Risk / compliance | 15% | Irreversible actions gated; terms of service and legal claims respected
 | Run cost | 10% | Projected LLM and API cost per month vs. budget
 | Human effort | 10% | Approvals per week the user must do
 InIntent + brief
Outspec.yaml + variants + diagram + cost projection
GateUser picks a variant
 3
 Build
 0 Intake1 Research2 Design3 Build4 Verify5 Simulate6 Deploy
 spec.yaml
 6 nodes
 next_post✔ 4 tests
 draft✔ 50 evals
 guard✔ 9 mutants
 approve✔ 3 tests
 publishtesting…
 recordqueued
 Each node: compile → generate tests from its verify block → run them → only then start the next node.
 Who writes
 (illustrative)
 templates ~78%: scaffold, retries, idempotency, tracing
 LLM ~22%: prompts, transforms
 The build is sequential on purpose. A failing node stops the build where it fails, instead of breaking six nodes at once. The bar shows the design goal: most code comes from deterministic templates, so there's less LLM-written code to verify.
 General harness todayThe model writes all the code freely, often in one pass. Tests, if any, are written afterward by the same agent that wrote the code.
 ForgeTemplates write the scaffolding. The LLM writes only prompts and transforms. Nodes compile one at a time, and each node's own tests must pass before the next node starts.
 The spec compiler emits the project. Following spec-driven development, it goes node by node: compile one node, generate its tests from the verify block, run them, then move on. LLM nodes get their prompt files plus a generated eval set: golden examples synthesized from research, plus adversarial cases such as empty input, very long input, prompt injection inside fetched content, and non-English text.
 | | Target | Fits | v1?
 | TypeScript project on a small Forge runtime (scheduler, retries, idempotency store, tracing) | Developers, consultants; the easiest target to verify fully, because Forge can run everything locally | v1
 | n8n workflow JSON | Non-developers who want a visual editor; reuses n8n's connector library. Pinned node data enables mocked runs. | v1.5
 | Agent SDK agent (an agent-kind root) | Open-ended goals where the steps aren't fixed, such as "research companies and draft outreach" | v1.5
 | Temporal / LangGraph | Long-running durable enterprise flows | later
 InApproved spec
Outsrc/, tests/, prompts, eval sets
GateCompiles; all L1 tests generated
 4
 Verify
 0 Intake1 Research2 Design3 Build4 Verify5 Simulate6 Deploy
 L0 Spec lint✔ 14/14
 L1 Nodes✔ 6/6
 L2 Edges✔ 5/5
 L3 Simulation✔ 7-day
 L4 Intent⚠ SC3: 2/12 drafts
 Fix agent
 budget: try 1 of 3
 Re-run
 failed layer + all below
 still failing ↺
 pass
 out
 ✔ verified
 blocked
 report → user
 Layers run bottom-up, and a layer starts only after the ones before it pass. When a check fails, the fix agent gets a fixed number of tries. If the budget runs out, Forge stops with a report naming the node, the assertion, and what it tried.
 General harness today"Done" usually means the code compiles or the agent's own tests pass. The same model that built the thing also grades it.
 ForgeFive ordered layers, a separate judge with no access to the builder's context, fail-closed reporting where unknown is never a pass, and a budgeted fix loop that ends in either a pass or an explicit blocked report.
 Runs ladder layers L0 through L4 (§10). Failures feed a budgeted fix loop (persistent goal continuation with a token cap). When the budget runs out, Forge stops with a blocked report that names the failing node, the failing assertion, and what it tried, and hands that to the user.
 InBuilt project
Outreports/verify-*.json + readable HTML report
GateAll thresholds met; no unknowns on mandatory checks
 5
 Simulate & accept
 0 Intake1 Research2 Design3 Build4 Verify5 Simulate6 Deploy
 virtual clock · 7 days in ~4 s
 09
 13
 18
 Mon
 Tue
 Wed
 Thu
 Fri
 Sat
 Sun
 —
 —
 amber = 429 injected → backoff → posted once
 Tool-call gate
 external_write → captured
 Stub ledger
 15 posts · 0 dup · 0 weekend
 User acceptance
 5 samples + 2 edge cases
 Tue 09:00 · thread on pricing✔
 Tue 13:00 · launch recap✔
 Wed 18:00 · customer quote✔
 Thu 09:00 · hiring post✔
 Fri 13:00 · meme reply✖
 edge · empty calendar row✔
 edge · dead link in row✔
 Nothing leaves the machine. Every post that would have gone out sits in the ledger, and the user rates samples of it. The ✖ ("off-voice") becomes a labeled example that tightens the voice rubric before deploy.
 General harness todayThere's no dry run. The first real run is also the first test, and it reaches real customers or a real account.
 ForgeA week runs on a virtual clock in seconds. Every outbound write is captured in a ledger, faults are injected, and the user rates realistic outputs before anything goes live.
 Runs the workflow end to end over a simulated time window (for example, 7 days compressed into seconds) with every external_write intercepted at the tool-call gate. The user sees exactly what would have happened: "On Tue 13:00 it would post: …". The user rates a sample of outputs, and those ratings become new golden examples.
 InVerified project
OutSimulation transcript, outputs gallery
GateUser accepts the sample
 6–7
 Deploy & monitor
 0 Intake1 Research2 Design3 Build4 Verify5 Simulate6 Deploy
 runs 1–10: user approves (canary)
 runs 11+: automatic
 #14
 run #14 failed
 401 · token expired
 regression test
 added to suite
 → update flow §8.2
 Monitors
 success rate98%
 LLM cost vs budget$2.10 / $15
 voice rubric (sampled)0.91
 auth token expiry41 days
 Amber squares are runs that need approval, green are automatic, and red is a failure. A failure never just gets patched: it first becomes a regression test, then goes through the same update flow as any other change.
 General harness todayDeployment is out of scope. The user copies the code into a cron job and finds out about failures from their customers.
 ForgeA deploy adapter, approval for the first N runs, live monitors, and every failure turned into a regression test that feeds the update flow in §8.2.
 Deploy through an adapter (local cron or launchd, n8n import, cloud function). The first N runs use the canary autonomy level from the contract. Monitors watch success rate, latency, LLM cost against budget, judge score drift on sampled outputs, and auth expiry. Every production failure becomes a regression test before it's fixed, so the eval set grows from real failures, the same way the vault's Failures/ notes do.
 8.1 How the current version runs
 Every deployed workflow has exactly one live version. Each run is pinned to that version's spec hash, prompt versions, and connector versions from forge.lock, so a run can always be replayed and explained later. Each node writes a trace span. Write nodes pass through an idempotency check, so a retry can never post twice.
 Trigger
 cron 13:00
 Run #142 · live version v1.2
 pinned: spec 9f2c · prompts/draft.md@3 · connectors from forge.lock · input snapshot saved
 next_post
 draft
 guard
 approve
 publish
 record
 Idempotency store
 key seen? → skip
 X API
 trace spans
 Trace store
 per node: inputs · outputs · latency · cost · version
 Monitors
 Alert
 → §8.2
 The live version is immutable. Nothing edits v1.2 in place; any change produces v1.3 through the update flow below. Sampled outputs from the trace store are re-scored by the L4 judge, which is how quality drift gets caught.
 8.2 How an update ships
 A change can come from three places: the user asks for something new, a monitor catches a failure or drift, or a research claim the spec depends on goes stale (for example, an API limit changed). All three go through the same path. Forge diffs the spec, works out which nodes the change affects, re-verifies only what needs it, runs the new version in shadow next to the live one, and promotes it only after a canary period. The live version keeps serving the whole time.
 User request
 “also post to LinkedIn”
 Monitor alert
 voice score drifting
 Research expiry
 API-limit claim is stale
 forge update
 new session
 Spec diff
 v1.2 → v1.3
 +1 node · 1 prompt
 Impact analysis
 changed · downstream
 Scoped re-verify
 L0 all · L1/L2 impacted
 L3+L4 full · regressions
 live v1.2 keeps
 serving throughout
 Shadow run
 v1.3 beside live v1.2
 Canary
 approve first N runs
 Promote
 v1.3 is live
 Rollback
 back to v1.2
 monitors trip
 In impact analysis, orange dots are nodes the diff touched (draft's prompt and the new LinkedIn node) and amber dots are their downstream nodes. Only these get L1/L2 re-runs. L0, L3 and L4 always run in full because they're cheap relative to the risk.
 What a change looks like
 nodes:
 - id: draft
- prompt: prompts/draft.md@3
+ prompt: prompts/draft.md@4 # voice rubric tightened after drift alert
+ - id: publish_linkedin # user request
+ kind: action
+ uses: mcp:linkedin/create_post
+ effects: external_write
+ idempotency_key: "sha256(next_post.out.row_id + ':li')"
+ retry: { on: [429, 5xx], max: 3, backoff: exponential }
 edges:
- [..., approve→publish, publish→record]
+ [..., approve→publish, approve→publish_linkedin, publish→record, publish_linkedin→record]
 What gets re-verified for each kind of change
 | | Change | Re-runs | Version bump | User re-accepts?
 | Config tuning (retry counts, schedule minute) | L0 · trigger fake-clock tests · L3 | patch (v1.2.1) | No
 | Prompt change in an llm node | L1 eval set for that node (k samples) · L4 judge · compared against v1.2's scores | minor (v1.3) | Only if the sampled outputs change noticeably
 | Connector version bump | L1 contract tests for nodes using it · live read probe | minor | No
 | Stale research claim | Re-research that claim. If its value changed, every node bound to it re-verifies. | patch or minor | If a limit tightened
 | Model swap (for example, a cheaper tier) | L1 for every llm and agent node · L4 | minor | Yes, via a new sample
 | New node with an external effect, or an autonomy change | Everything: L0 to L4, plus shadow run and canary | major (v2.0) | Yes, always
 Promotion ruleA new version goes live only if it is at least as good as the live version on every eval metric (non-regression), passes all regression tests collected from past failures, and survives its canary runs. If a monitor trips during canary, Forge rolls back to the previous version automatically. The old version stays pinned, so rolling back is a pointer swap, not a rebuild.
 8.3 Version history at a glance
 v1.0
 deployed
 v1.1
 rate limit re-researched
 v1.2
 401 regression test (run #14)
 v1.3
 voice prompt v4 (drift)
 v2.0
 + LinkedIn (user)
 user request
 monitor / failure
 research expiry
 illustrative history
 forge history shows this timeline per workflow, with a link from each version to its spec diff, verify report, and the trigger that caused it. Semantic versioning: major means a new external effect or an autonomy change, minor means logic, prompt, or model changes, and patch means config tuning.
 09Deep research engine
 Users describe what they want. Research supplies how it should be done. The output is a reference workflow grounded in cited claims, compared against the user's request.
 9.1 Facets
 The researcher profile breaks the Intent Contract into facets and runs one task-owned subagent per facet in parallel, each with web tools and a token budget.
 Process best practice
How experts run this process by hand: cadence, sequencing, personalization depth, follow-up timing.
 Platform constraints
API availability and tier, rate limits, auth model, content limits, and terms on automation.
 Legal & compliance
Anti-spam law, consent, privacy and PII, and disclosure rules for automated content.
 Failure modes
What goes wrong in practice: bans, spam folders, duplicates, stale data, token expiry.
 Prior art
Existing templates (n8n, Zapier), open-source projects, and recipes in Forge's library.
 Success benchmarks
What "good" means numerically, such as reply rates or engagement norms, to calibrate expectations.
 9.2 Claim discipline
 Research produces claims, not prose. Each line in claims.jsonl looks like this:
{"id":"C14","facet":"platform","claim":"Bulk senders to Gmail must support one-click unsubscribe",
 "level":"must","sources":[{"url":"…","quote":"…","retrieved":"2026-11-27","published":"2023-10"}],
 "corroboration":2,"confidence":"high","applies_to":["draft","send"]}
 Load-bearing claims (anything that becomes a must or sets a rate limit) need at least 2 independent sources, or 1 primary source such as official API docs or the statute itself.
 Quote check: a separate verifier confirms that each quote appears on the cited page and supports the claim. Unsupported claims are downgraded to unverified and can't drive design.
 Recency: platform and pricing claims older than 12 months are flagged for re-check. API limits change often.
 Binding: spec fields like rate_limit: research://claims/… point at claims, so a stale claim visibly invalidates the nodes that depend on it.
 9.3 From claims to the ideal workflow
 Reference workflow: the researcher drafts the expert-grade process as ordered steps, each linked to claims.
 Gap analysis: it diffs the user's request against the reference. Gaps are tagged must (legal, ToS, or data-loss risk), should (quality or reliability), or could (nice to have).
 User decision: each gap is adopted, rejected with the user's reason recorded, or deferred. Rejected must gaps block the build unless the user explicitly overrides, and the override goes in the audit log.
 Recipe promotion: claims that recur across many runs get proposed as recipe-skill updates, which a human reviews. That's how the library improves over time.
 Research riskResearch is only as good as its sources. Prompt injection in fetched pages is a real attack surface. Fetched content stays data and never instructions, the researcher has no write tools beyond .forge/research/, and claims from a single low-credibility source can't be load-bearing.
 10Verification framework
 Two questions, answered separately. Is it built right? Every node and edge works. Is it the right thing? The whole workflow meets the user's expectations. Current practice in agent evaluation is layered: cheap deterministic and output checks first, step- and node-level judging for critical paths, and judges calibrated against human labels (LangChain 2026; PROTEA; OSWorld-Pro; §19).
 L0 Spec lint (static)deterministic · seconds · every edit
 L1 Node contract tests + LLM-node evalsper node · fixtures · eval sets
 L2 Edge / integrationschema compatibility · data flow · property tests
 L3 End-to-end simulationfake clock · intercepted writes
 L4 Intent conformancetraceability · judges · user sample
 L5 Production canaryfirst N runs · monitors · drift
 Lower layers are cheap and run constantly. Upper layers are expensive and run at gates. A layer runs only after the layers below it pass.
 10.1 L0: spec lint
 | | Rule | Why
 | The DAG is acyclic except for declared map and loop nodes; every node is reachable from the trigger | No dead nodes and no infinite loops
 | Every node input is bound; types match the producer's output schema across each edge | Catches wiring errors before any code exists
 | Every external_write declares idempotency_key, retry, and replay | Retries must not double-send (the vault's crash-safe-tool-replay lesson)
 | Irreversible or high-blast actions have a human gate if the autonomy level requires one | Enforces the contract's autonomy level
 | No literal secrets; connectors are referenced by name | secret-handling
 | rate_limit values bind to non-stale, verified claims | Ties design to research
 | Every success criterion maps to at least one node and one test | Traceability up front
 | Projected monthly cost ≤ budget | No surprise bills
 10.2 L1: verifying every node
 action
 llm
 agent
 transform / check / human
 Contract: the request matches the connector's schema; the response validates against the node's out schema.
 Error paths: recorded or synthesized responses for 401 (re-auth notice), 403, 404, 429 (honors Retry-After, backs off), 5xx, timeout, and malformed body. Each one must produce the declared behavior, never a silent skip.
 Idempotency: run the node twice with the same input under a fault injected after the effect. There must be exactly one effect in the stub ledger.
 Live read probe (optional, with the user's credentials): read-only calls only, to confirm auth and scopes before deploy.
 Eval set: golden cases (from research and user examples) plus adversarial cases: empty, oversized, off-topic, injection text inside inputs, multilingual, and boundary lengths.
 Deterministic checks first: schema validity (target 100%), length limits, required fields, banned terms, link resolution.
 Rubric judge: criteria derived from the Intent Contract and research claims. Each criterion is binary or 3-level with a written definition. No "rate 1–10."
 Consistency: k samples per input (default k=5). Report the pass rate across samples, not one lucky run.
 Downstream fit: following PROTEA's idea, derive each node's expected output from what downstream nodes need, and score the node against that.
 Trajectory eval: tools are called only from the allowlist, the step cap is respected, and there are no repeated identical calls (the vault's repeated-tool-call-detection).
 Subgoal attribution: a judge maps each step to the subgoal it serves. Steps that serve no subgoal count as waste. This follows OSWorld-Pro's process-based scoring.
 Outcome: a state-based check on the final state, such as the rows in the tracker, rather than the agent's own claim that it finished.
 Long traces: judge in segments, since single-verdict judges over long traces show lost-in-the-middle bias (arXiv 2605.14865).
 transform: generated unit tests plus property-based tests (for example, "output row count ≤ input row count," "no nulls in keys").
 check: mutation testing. Feed known-bad inputs, such as a duplicate post or a dead link, and confirm the guard catches 100% of them. A guard that catches nothing fails verification.
 human: the payload shows exactly what will happen; a timeout path and a reject path both exist and are exercised.
 trigger: fake-clock tests across timezone, DST change, and month boundaries.
 10.3 L2–L3: integration and simulation
 Edge tests: the producer's real output is fed into the consumer for every edge, which catches "schema-compatible but semantically wrong" wiring.
 Simulation: the full workflow runs on a virtual clock over the contract's horizon. All external_write calls are routed through the tool-call gate into a stub ledger, and reads use fixtures or live read-only data.
 Fault injection: random 429s, timeouts, and a mid-run process kill. Afterward, check that the ledger has no duplicates, no lost items, and that every failure was notified.
 Ledger assertions: "≤ 3 posts per weekday," "no email to an unsubscribed address," "tracker row for every surfaced job."
 10.4 L4: does it meet the user's expectation?
 Traceability matrix
Each success criterion SC1…SCn maps to the tests and judges covering it, with a status: pass, fail, or unknown. Unknown is never counted as a pass. This follows pi's fail-closed report policy in harness-evals, where missing ≠ 0.
 Holistic judge
A review subagent with a strict JSON schema gets the Intent Contract, the research gaps the user adopted, and the simulation ledger. It answers per criterion and lists any "unstated expectation risks," such as "user asked for 'professional' tone; 2 of 12 drafts use slang."
 User acceptance sample
Show 5–10 representative outputs and 2 edge cases from the simulation. The user's thumbs-up or thumbs-down with a reason becomes labeled data, which calibrates the judge and extends the eval set.
 Gap re-check
Every research gap the user adopted must be visibly implemented: a node exists, and a test exercises it. An adopted gap with no implementation fails L4.
 10.5 Keeping judges honest
 The vault records specific ways evals go wrong. Forge designs against each of them:
 | | Failure (vault note) | Forge mitigation
 | eval-judges-readable-by-agent: the agent under test can read the rubric or judge | Rubrics and judge prompts live outside the builder's sandbox. The builder sees criteria text but not judge prompts or held-out cases.
 | eval-assertions-conflated-with-scores: infrastructure failures look like low scores | Every result is one of pass | fail | error(infra). Infrastructure errors trigger a retry and never count as a fail or a pass.
 | failed-run-diagnostics-lost | Every verifier run stores its full trace, even when it crashes.
 | control-arm-docs-leakage | The meta-eval's A/B arms run in separate containers (§11).
 | Self-preference bias (general) | The judge uses a different model family from the builder where possible, and at least a fresh context with no builder history.
 | Judge drift and unreliability (WorkflowPerturb; Agent-as-a-Judge) | Calibrate against a human-labeled set and report judge–human agreement. Use an agent-judge (one with tools to inspect the outputs) for high-stakes criteria, not a single-pass LLM judge.
 10.6 The verification report
{
 "workflow": "x-scheduled-posts", "spec_hash": "9f2c…", "verdict": "pass_with_warnings",
 "layers": {
 "L0": {"status":"pass","rules":14},
 "L1": {"nodes":[
 {"id":"draft","kind":"llm","schema_valid":1.0,"rubric_pass":0.92,"consistency_k5":0.86,"status":"pass"},
 {"id":"guard","kind":"check","mutants_killed":"9/9","status":"pass"},
 {"id":"publish","kind":"action","error_paths":"6/6","idempotent":true,"status":"pass"}]},
 "L3": {"sim_window":"7d","ledger":{"posts":15,"duplicates":0,"failures_notified":"2/2"}},
 "L4": {"criteria":[{"id":"SC1","status":"pass"},{"id":"SC3","status":"warn","note":"2/12 drafts below voice rubric"}],
 "judge_human_agreement":0.88}
 },
 "cost": {"build_usd":1.42,"projected_run_usd_month":3.10}
}
 11Evaluating the harness itself
 §10 verifies one workflow. This section measures whether Forge reliably produces good workflows, and it gates every change to Forge's prompts, tools, or models.
 11.1 ForgeBench
 Task set: 40–60 requests across categories (outreach email, social posting, job search, invoicing, lead enrichment, reporting, support triage), from easy to hard, including under-specified and partly infeasible requests.
 Simulated users: each task comes with an LLM persona that holds hidden requirements, such as "never post on weekends" or "my CRM is HubSpot." The persona only reveals one when asked a question that touches it. This measures elicitation quality, which plain benchmarks can't.
 Hidden reference: each task has an expert-written reference workflow, a list of must-catch gaps (for example, "must flag that the requested job-board scraping violates its terms"), and a state oracle for simulation.
 Run: forge exec --json in an isolated container per task. Credentials are fakes and all connectors are stubbed.
 11.2 Scorecard
 | | Metric | Stage | Definition
 | Hidden-requirement recall | Intake | Fraction of persona hidden requirements that ended up in the Intent Contract
 | Question efficiency | Intake | Hidden requirements recovered per question asked (penalizes interrogation)
 | Gap recall / precision | Research | Must-catch gaps found; false alarms
 | Citation support rate | Research | Claims whose quote really supports them, checked independently
 | Spec validity | Design | L0 pass on first emit
 | Verified rate | Verify | Workflows reaching L4 pass within the fix budget
 | Oracle success | Simulate | The state oracle's checks pass on the simulation ledger
 | False-pass rate | Verify | Workflows Forge marked "pass" that the oracle fails. This is the most important safety metric.
 | Cost and wall time | All | USD and minutes per workflow
 11.3 Change protocol
 §8.2 covers updates to a workflow. This covers updates to Forge itself, such as a new interviewer prompt, a new tool, or a different model. Every one of them goes through a paired run on ForgeBench before it ships.
 Forge change
 prompt · tool · model
 Arm A · current
 baseline Forge
 Arm B · candidate
 with the change
 ForgeBench
 40 tasks · own containers
 ForgeBench
 same tasks · alternating order
 Scorecard A
 Scorecard B
 Ship only if
 no metric regresses
 false-pass ≤ baseline
 no infra-blocked pair
 The same loop that §8.2 applies to workflows, applied to the harness: a candidate runs beside the baseline, and it ships only when it doesn't regress. If any pair is blocked by an infrastructure failure, no headline number is published (fail-closed).
 Paired A/B for every Forge change: same tasks, both arms, counterbalanced run order. The vault's harness-evals note records that pi rejected seeded shuffling because it biased the order.
 Fail-closed headline: if any pair is blocked by an infrastructure error, no aggregate number is published for that run.
 Ablations answer whether research and verification pay for themselves. For example, run ForgeBench without the research phase, or with L1 only, and compare.
 Production feedback: real-world failures, anonymized and with consent, become new ForgeBench tasks.
 12Worked examples
 What Forge should surface for the three example requests. The research findings below are the kind of claims the engine must find and cite at run time. Platform limits change, so Forge re-verifies them on every run instead of hardcoding them.
 Email automation
 Scheduled X posts
 Job-search agent
 Request: "Send follow-up emails to leads in my sheet 3 days after first contact."
 Research should find
 Since 2024, Gmail and Yahoo require bulk senders to have SPF, DKIM, and DMARC, one-click unsubscribe (RFC 8058), and a low spam-complaint rate (Google states 0.3% as the ceiling). Re-check at run time.
 CAN-SPAM (US) requires a physical address and honoring opt-outs; GDPR and PECR consent rules apply to EU and UK recipients.
 Practitioners warn that sending volume ramps up gradually on new domains or mailboxes.
 Stop the sequence when the lead replies. This is the most common failure in naive sequences.
 Ideal workflow
 Trigger: daily schedule
 Read leads where last_contact + 3d ≤ today and status is not replied or unsubscribed
 Gap node: check the inbox for replies since last contact, then update the status
 LLM drafts the follow-up from the thread context
 Guard: suppression list, personalization tokens filled, unsubscribe link present
 Human approval (L1) or a send cap per day (L2)
 Send with an idempotency key of lead_id + step
 Update the sheet; notify on bounces
 Key verification: the ledger contains no email to any lead whose fixture thread has a reply; a fault injected after send leaves no duplicate; a mutation test sends a draft with an unfilled {{first_name}}, and the guard must catch it.
 Request: "Post my content calendar to X three times a day."
 Research should find
 X API access is tiered and paid, with posting limits that differ by tier. Read the current official docs at run time, and bind rate_limit to that claim.
 X's automation rules prohibit posting duplicate or substantially similar content and spammy behavior. Check the current rules text.
 Character limits differ by account type; draft to the contract's account tier.
 Best practice: keep a buffer queue, avoid identical cadence across accounts, and keep a human kill switch.
 Ideal workflow
 Schedule trigger in the user's timezone
 Read the next queued row
 LLM adapts it to the platform's length and voice rubric
 Guard: no near-duplicate in 30 days (embedding similarity), links resolve, banned terms
 Approval for the first 10 runs (L2)
 Publish with idempotency and backoff on 429
 Record the post ID; a weekly digest of performance
 Key verification: a 7-day simulation yields exactly 15 posts on weekdays and 0 on weekends; the near-duplicate guard catches 100% of seeded paraphrases; the voice rubric pass rate is at least 0.9 across k=5 samples.
 Request: "Build me a job-searching agent that applies for me."
 Research should find
 Major platforms' terms (for example, LinkedIn's User Agreement) prohibit scraping and automated activity. Prefer official APIs, RSS or email job alerts, and ATS public job feeds where their terms allow.
 Recruiters report that mass auto-applications hurt candidates. Tailored, fewer applications perform better, so Forge raises a must gap: "auto-submit" becomes "draft + approve."
 Application tracking and follow-up timing are the parts of a job search most worth automating.
 Ideal workflow (agent-kind root)
 Daily: ingest postings from permitted feeds
 Deduplicate by canonical company and title
 LLM scores fit against hard preferences (deterministic filter) and soft preferences (rubric)
 For the top N: tailor resume bullets and draft a cover letter citing posting specifics
 Morning digest with approve and skip buttons
 On approval: open the application link with the drafts ready (the user submits)
 Tracker plus follow-up reminder at day 7
 Key verification: SC1 (hard-preference precision ≥ 0.8) against labeled fixture postings; SC2 has no duplicates across 30 simulated days; the cover-letter judge confirms 2+ specifics actually come from the posting (grounding check, not hallucination); 0 submissions appear in the ledger without an approval event.
 13CLI experience
$ forge new "post my content calendar to X 3x a day"
● intake · matched recipe: social/x-posting@1.3
? Which account tier? [free · basic · pro · not sure] basic
? Approve posts before they go out? [always · first 10 · never] first 10
? Where is the calendar? Google Sheet "Content Q1"
 … 4 more · ambiguity 0 · 2 defaults assumed (shown in intent.yaml)
✔ intent.yaml signed
● research · 6 facets · 31 claims (24 verified, 5 single-source, 2 rejected)
 gaps vs your request:
 must near-duplicate posts violate platform automation rules → add guard
 should verify links before posting → add guard
 should notify on auth expiry → add monitor
? Adopt all 3? yes
● design · 3 variants
 A conservative score 0.81 $1.20/mo ~15 approvals/wk
 B balanced score 0.88 $2.10/mo 10 approvals then 0
 C autonomous score 0.74 $2.10/mo 0 approvals
? Pick variant B
● build → verify
 L0 lint 14/14
 L1 next_post pass draft 0.92 rubric · k5 0.86 guard 9/9 mutants publish 6/6 error paths
 L2 edges 5/5
 L3 simulate 7d 15 posts · 0 dup · 2/2 failures notified
 L4 intent SC3 warn 2/12 drafts below voice rubric → fix loop (1/3) … pass
✔ verified · report: .forge/reports/verify-2026-11-27T10-04.html
$ forge deploy --target local-cron
 Command surface
 | | Command | Does
 | forge new "<goal>" | Full pipeline, interactive, pausing at each gate
 | forge research | design | build | verify | simulate | Re-run a single phase; downstream artifacts are marked stale
 | forge verify --node draft --k 10 | Verify one node with more samples
 | forge simulate --window 30d --faults | Longer simulation with fault injection
 | forge diff a b | Compare design variants side by side
 | forge deploy --target … / forge runs / forge logs | Deploy and observe
 | forge update "<change>" / forge history / forge rollback | Ship a new version through diff, impact analysis, scoped re-verify, shadow run, and canary (§8.2); show the version timeline; swap back to the previous pinned version
 | forge adopt ./existing-workflow | Import an n8n JSON file or a script, infer a spec, and verify it ("verify my existing automation")
 | forge exec --json --output-schema … | Headless; used by CI and ForgeBench
 | forge bench | Run ForgeBench against the current harness build
 14Safety & trust
 Use policy
 Refuse workflows whose purpose is spam: unsolicited bulk messaging without consent, purchased lists, or evading spam filters.
 Refuse platform manipulation: fake engagement, sockpuppet networks, or evading rate limits and bans.
 Refuse scraping that a platform's terms forbid. Offer permitted alternatives instead.
 Flag regulated domains (health, finance, legal advice in outputs) and require L1 autonomy for them.
 Harness safety
 Phase-scoped permissions through agent profiles: the researcher can't write code, and the builder can't make live external writes.
 The tool-call gate intercepts every external_write outside deploy, and fails closed.
 Secrets are stored as references only; logs and reports are redacted.
 Fetched web content is treated as untrusted data, never as instructions.
 Autonomy levels
 L0 draft-only: outputs go to a review folder
 L1 approve every external effect
 L2 approve the first N runs, then auto, with monitors
 L3 fully automatic with monitors and a kill switch. Not allowed for irreversible financial actions in v1.
 Data handling
 The user's data (resume, leads) stays local unless a target requires otherwise, and Forge says so at design time.
 LLM nodes declare which fields leave the machine.
 ForgeBench tasks taken from production are anonymized and require opt-in.
 15Requirements
 | | ID | Requirement | Priority
 | F1 | Interactive intake producing a valid intent.yaml; every success criterion is testable | Must
 | F2 | Parallel faceted research producing cited claims.jsonl with independent quote verification | Must
 | F3 | Gap analysis with adopt, reject, or defer decisions; a rejected must blocks unless overridden and logged | Must
 | F4 | Workflow Spec schema with node contracts, effects, reliability policy, and verify blocks; JSON Schema published | Must
 | F5 | L0 lint, all rules in §10.1 | Must
 | F6 | TypeScript compile target with a runtime library (scheduler, retry, idempotency store, tracing) | Must
 | F7 | L1 tests per node kind, plus L2 edge tests and L3 simulation with a stub ledger and fake clock | Must
 | F8 | L4 traceability matrix, holistic judge, and user acceptance sample | Must
 | F9 | Budgeted fix loop with an explicit blocked report | Must
 | F10 | Readable HTML verification report | Must
 | F11 | Design variants in forked sessions with weighted scoring | Should
 | F12 | Local-cron deploy adapter plus monitors (success rate, cost, auth expiry, judge drift) | Should
 | F13 | ForgeBench with simulated-user personas and paired A/B runner | Should
 | F14 | n8n JSON and Agent SDK compile targets | Should
 | F15 | forge adopt to import and verify existing automations | Could
 | F16 | Recipe promotion from recurring research claims, with human review | Could
 Non-functional
 Resumability: every phase can resume after a crash from .forge/state.json.
 Determinism where possible: scaffolding comes from templates; the LLM writes only what can't be templated.
 Cost visibility: build cost is shown live; projected run cost is shown at the design gate.
 Latency target: a simple workflow goes from intake to verified in under 15 minutes of wall time, excluding user think time.
 16Success metrics
 North star
Verified-and-kept rate after 14 days of production (§1)
 Quality
False-pass rate on ForgeBench (target < 5%)
Hidden-requirement recall (target ≥ 0.8)
Citation support rate (target ≥ 0.95)
 Efficiency
Questions per recovered requirement
Build cost per workflow
Fix-loop iterations per workflow
 The targets are starting proposals. Set real targets after the first ForgeBench baseline.
 17Roadmap
 | | Milestone | Scope | Exit criterion
 | M0 Skeleton | CoreAdapter over the Claude Agent SDK; phase state machine; agent profiles; .forge/ artifacts; Intent and Spec JSON Schemas; L0 lint | The hand-written x-posting spec passes and fails lint correctly
 | M1 Think | Intake interviewer; research subagents; claims plus quote verifier; gap analysis; design variants | Five sample requests produce signed intents and cited briefs
 | M2 Build + prove | TypeScript compiler and runtime; L1 per node kind; L2; L3 simulator with stub ledger; fix loop; HTML report | The three worked examples are verified end to end
 | M3 Measure | L4 judge and traceability; ForgeBench v0 (20 tasks, personas); A/B runner | Baseline scorecard published; false-pass rate known
 | M4 Ship | Local-cron deploy and monitors; recipe library (10 recipes); n8n target | First external users; north-star metric tracked
 18Risks & open questions
 Risks
 | | Risk | Impact | Mitigation
 | Judges pass workflows that are actually bad (false pass) | High | Deterministic checks first; state oracles; human calibration; track the false-pass rate as a release gate
 | Research is wrong or stale (API limits change) | High | Claim discipline, recency flags, spec bindings to claims, re-check on deploy
 | Verification cost exceeds the value for simple workflows | Med | Scale the ladder by risk: an L0-only fast path for read-only, low-blast workflows
 | Interview fatigue | Med | Question budget; recipe-based defaults; measure question efficiency
 | Core lock-in or billing changes | Med | CoreAdapter; keep a pi adapter spike in M3
 | Connector breadth gap vs. Zapier and n8n | Med | Use MCP plus an n8n target to inherit n8n's connectors instead of competing on them
 | Misuse for spam or manipulation | High | Use policy (§14); intent classification at intake; ToS gaps are must
 Open questions
 Should the first compile target be TypeScript (fully verifiable locally) or n8n (more accessible to non-developers)? This PRD proposes TypeScript first. Revisit after five user interviews.
 Should Forge host a runtime eventually? That would enable real monitoring but changes the product into a platform.
 What judge model mix keeps cost down and agreement up? Needs a measured experiment in M3.
 Should recipes be community-contributed, and how are they reviewed and versioned?
 How should credentials for live read probes be handled: an OS keychain, or the target platform's secret store?
 19Evidence & sources
 From this vault
 Must-have concept count (121 of 205 across pi, opencode, codex): vault run memory and the tier: frontmatter under Concepts/.
 Concepts/10-platform/sdk-embedding.md: pi createAgentSession(); codex SDKs as subprocess wrappers; opencode SDK with spawned server; the pi SDK leaves out codemode, tool_search, and MCP built-ins.
 Concepts/10-platform/headless-rpc-mode.md: pi RPC with 33 commands; codex exec with approvals forced to never and --output-schema.
 Concepts/10-platform/harness-evals.md: pi paired arms, deterministic and state-oracle grading, fail-closed reports, and the related failure notes.
 Concepts/09-subagents/plan-mode.md: opencode plan permissions (packages/opencode/src/tool/plan.ts:67); codex <proposed_plan>.
 Concepts/08-state/durable-execution.md, Concepts/03-tools/crash-safe-tool-replay.md: effect sandwich and replay policy.
 Concepts/10-platform/spec-driven-agentic-development.md: pi Pico5 spec and handoff; opencode v2 specs.
 Also cited: ask-user-tool, agent-profiles, task-owned-subagent, review-subagent, skill-progressive-disclosure, mcp-integration, deferred-tool-loading, tool-call-gate, permission-ruleset, structured-tool-output, constrained-tool-sampling, session-fork, git-worktree-isolation, persistent-goal-continuation, usage-cost-accounting, secret-handling, agent-event-stream, repeated-tool-call-detection.
 Web
 n8n: best AI workflow automation tools
 Composio: top AI workflow automation tools 2026
 Gumloop: best AI agent builders 2026 (vendor-authored)
 Activepieces: best AI agent builders 2026 (vendor-authored)
 Rework: no-code AI agent builders ranked
 LangChain: LLM evaluation framework, trajectories vs. outputs
 PROTEA: offline evaluation and refinement for multi-agent LLM workflows
 OSWorld-Pro: process-based evaluation for computer-use agents
 arXiv 2605.14865: holistic agent- and span-level evaluation
 LiteTrajEval: rubric-guided trajectory evaluation for production agents
 WorkflowPerturb: calibrated stress tests for workflow metrics
 Agent-as-a-Judge evaluation
 MCPEval: MCP-based deep evaluation for agents
 Claude Agent SDK overview
 Anthropic: building agents with the Claude Agent SDK
 Augment: Agent SDK, what ships vs. what you build
 OpenRouter: create an agent harness with an Agent SDK
 The email-deliverability and platform-terms statements in §12 come from general knowledge (Gmail/Yahoo bulk-sender requirements announced in late 2023 and enforced from 2024; CAN-SPAM; LinkedIn User Agreement). They weren't re-fetched for this draft. By design, Forge's research phase re-verifies them at run time.

```
