# Glossary

One meaning per term. If code or a doc uses a term differently, fix one of them.
The `domain-model` skill keeps this file up to date.

| Term | Meaning | Not to be confused with |
|---|---|---|
| **Forge project** | A folder that has a `.forge/` directory with `state.json`. Created by `forge init`. | a Git repo |
| **Phase** | intake → research → design → build → verify → simulate → deploy → monitor. Status is pending, running, passed, blocked or stale. | a Stage |
| **Intent Contract** | `intent.yaml`: what the user wants, signed off by the user. Every success criterion is testable. | the PRD of a Forge *feature* |
| **Fixed framework** | `framework` in `.forge/config.json`: the framework picked at the first login. Login and chat cannot change it; the user edits the file. | the product target, which is the signed copy |
| **Product target** | `target` in `intent.yaml`: what Forge hands over (framework, version, hosting). Forge writes it when the contract is signed; every later file copies it. | Compile target (code in `compile-target/`); the target of `forge deploy` |
| **Build strategy** | One of the six builders of a finished framework product (`BuildStrategy`): Node (typescript, agent-sdk), Python (python, crewai, langgraph) or n8n. A missing strategy is `framework_has_no_strategy`, never a fallback to TypeScript (ADR 0011). | TypeScript export, compile target, framework page |
| **Product program** | The one function `productProgram(target)` that names the program, folder and arguments verify, simulate and deploy use for a framework: `node src/main.ts` for Node, `<environment>/python main.py` for Python, n8n for n8n (S01 step 6). | the product environment, the scheduler entry |
| **Shared case** | A JSON file with inputs and expected output for one step, read by both the Node and Python runners so the two runtime families prove the same behaviour (ADR 0011). | a fixture stub filled by a person, a runtime conformance case |
| **Product environment** | `exports/<framework>/.venv`: the Python and the pinned packages a python, crewai or langgraph product runs on. Forge makes it after one recorded yes (ADR 0010). | the user's own Python; the `.env` file with secrets |
| **Built, not run** | `built_not_run`: the product was built and loads, but its Python cannot import the framework or a package at the pinned version, so it never ran. The build exits with 7 and stays open: no `build_compiled` gate. It is never reported as done. | a failed build |
| **Framework check** | The fixed check at the start and the end of every stage that config, design and product are for the signed framework. Saved as a `framework_check` event. | Lint rule; Guard |
| **Framework evidence** | What one file or folder says about its framework. No evidence is a failed check, never a pass. | the evidence of a lint rule |
| **Workflow Spec** | `spec.yaml`: a typed DAG of nodes, the source of truth for building a workflow. | a feature *spec* (`docs/features/*/specs/`) |
| **Gate** | A point where work stops until a human approves or a check passes. Named gates: `intent_signed`, `gaps_acknowledged`, `variant_picked`, `build_compiled`, `verify_thresholds`, `simulation_accepted`, `canary_slo`. | Guard; Tool-call gate; Effect gate |
| **Event** | One line of `.forge/events.jsonl`: one thing that happened, with its number (`seq`), phase and time. Only `EventLogService` writes it. | a log line on stderr; a line of `forge exec --json` |
| **Guard** | A service method that enforces one business rule, such as `guardProjectDoesNotExist`. | input validation |
| **Feature** | A unit of work on *this* repo, documented in `docs/features/<NNN>-<slug>/`. | a Forge workflow |
| **Feature spec (Sxx)** | One buildable task of a feature, with requirements, contracts and a test plan. | Workflow Spec |
| **Stage** | One step of the feature lifecycle, owned by one skill (explain, workflow, spec, tdd …). | a Phase |
| **Reference example** | The existing code to copy for a kind of change. Today that is the `project` domain. | — |
| **Tier** | How much review a spec gets: `light`, `standard` or `deep`. | — |
| **Stale** | A phase that passed before an earlier phase was re-run. It must run again. | blocked |
| **Success criterion** | `SC1…` in the Intent Contract; a testable statement checked by a named check type. | a lint rule |
| **Claim** | `C1…` in `research/claims.jsonl`: one cited `fact` with its source quote and optional project `meaning`. Status `verified`, `quote_checked` (non-load-bearing quote found without the judge), `single_source`, `rejected` or `unverified`. Only verified claims, plus non-load-bearing `quote_checked` claims as weaker evidence, shape the reference workflow. | an assumption |
| **Reference workflow** | `research/reference.json`: the good-practice version of the process built from verified claims. | Workflow Spec |
| **Gap** | `G1…` in `research/gaps.json`: a difference between the reference workflow and the request. The user adopts, rejects or defers it. | a lint finding |
| **Variant** | One of 2–3 alternative Workflow Specs `a`, `b`, `c` under `variants/<id>/`, each from a forked session. | an A/B comparison of Forge binaries |
| **Autonomy level** | `L0` draft only · `L1` approve each send · `L2` approve the first N runs · `L3` automatic with monitors. Set in the Intent Contract. | Ladder layer; lint rule id |
| **Ladder layer** | One of the verification layers `L0` spec lint · `L1` node contract tests and LLM-node evals · `L2` edge/integration · `L3` simulation · `L4` intent conformance · `L5` production canary. | Autonomy level |
| **Lint rule** | One L0 check with id `L0-01…`, one file in `internal/services/lintrules/`. | Ladder layer L0 |
| **Build check** | What a compile target says about a design before anything is built: `CheckSpec` lists every part it cannot build. Lint rule `L0-17` and the build both use it. | a build; the load check (`--check`) of a built project |
| **Traceability matrix** | `traceability.json`: every success criterion mapped to nodes and tests. | a test manifest |
| **Canary** | The first N production runs, at the contract's canary autonomy level, watched by monitors before the `canary_slo` gate. | Simulation |
| **Simulation** | A full run on a virtual clock where every `external_write` goes to the ledger. | Canary |
| **Ledger** | `sim/<run-id>/ledger.jsonl`: the writes a simulated run would have made, recorded instead of sent. | the audit log |
| **Effect gate** | Runtime code (`effect_gate.ts`) in front of every external write: live sends, simulate records to the ledger. | Tool-call gate |
| **Tool-call gate** | The Go service that allows or denies each agent tool call (`gate.decide_tool_call`). It fails closed. | Effect gate |
| **Fail closed** | Unknown, error or timeout counts as deny or not-passed, never as pass. | — |
| **Agent profile** | Tools, write allowlist, read denylist, mode and budget for one agent role (builder, judge …). | a recipe |
| **Recipe** | A versioned markdown package per domain or connector with checklists, known limits and fixtures. | Agent profile |
| **Sidecar** | A child process (`sidecars/typescript` or `sidecars/python`) that runs the agent core and speaks the sidecar protocol. | an adapter |
| **Capability** | A protocol method a sidecar announces in `sidecar.hello`, such as `agent.run` or `text.extract`. | a tool |
| **Adapter** | A Go interface in `internal/adapters` for something outside the process, with its implementations. | a sidecar |
| **Judge** | A model that grades output against a rubric, run by `JudgeAdapter` apart from builders. `fell_back: true` marks the Claude fallback. | the builder |
| **Wire-wave spec** | `wire-wave-N`, in wave N+1: the only spec that edits `app.go` and `root_command.go`, and adds wave N's e2e tests. | a feature spec |
| **Wave** | A set of specs built at the same time in separate worktrees; no shared files. | a Phase |
| **Pipeline** | The phases run in order by one command: `forge new` (pauses at each human gate), `forge resume`, or `forge exec` (headless). | a Wave; a Stage |
| **Headless exec** | `forge exec --json`: the pipeline with no person, printing JSON lines. Gates are answered from `--answers` or a Persona. | `forge new` |
| **Slot** | One item of the intake checklist (trigger, schedule, autonomy …) and how far the interview has filled it. The **slot engine** picks the next question. | a Success criterion |
| **Use policy** | The check that runs before intake and signing: rules plus a helper-model classifier decide `allow`, `allow_with_conditions` or `refuse` (exit 8). Regulated domains are capped at autonomy L1. | the Tool-call gate |
| **Fix loop** | After a failed verify, the builder repairs the failing node and verify runs again, until it passes or the **fix budget** (`FORGE_FIX_MAX_TRIES`, `FORGE_FIX_TOKEN_BUDGET`, `--fix-budget`) is spent; then a blocked report is written (exit 7). | a Retry inside the runtime |
| **error_infra** | A result that means "the infrastructure broke", not pass or fail: a bench task that could not run, a layer whose tool failed. Never scored, never a pass. | a Check failure (exit 6) |
| **Data-handling disclosure** | Where a spec sends the user's data (each node that leaves the machine and its destination), shown by `forge design` and saved to `data_handling.json` on pick. Undeclared egress blocks the pick. | Secrets redaction |
| **Approval (human node)** | A run that reaches a node needing a person waits in `approvals/<run-id>.json` until `forge approve` or `forge reject`. | a Gate (phase level) |
| **Approval policy** | `human.policy`: `every_run` or `first_runs`. Go fills a missing policy from the signed autonomy level (L0/L1 `every_run`, L2/L3 `first_runs`). Lint L0-04 requires `every_run` on every path at L1 and accepts either at L2; an old spec missing policy warns at L2 and errors at L1, with the fix in the text. | Approval (human node); Autonomy level |
| **Approval shows** | `human.shows`: the output fields the person sees before approving, such as `compose.out.email`. Lint L0-12 refuses an approval that shows nothing and a write that sends something not shown. | the approval file payload |
| **Spec patch** | A small design repair returned as `{"changes":[...]}` with operations `set`, `remove`, `add_node`, `remove_node`, `add_edge` and `remove_edge`. Go applies the patch all or none to a copy, runs every check including L0-17, and leaves the old spec unchanged if anything fails. | a written spec; `repair_spec` from the chat |
| **TriggerOutput** | The five fields every trigger step gives (`fired_at`, `run_id`, `run_date`, `window_start`, `window_end`), published as `schemas/trigger_output.schema.json`. Lint L0-15 refuses a trigger schema promising other fields. | a trigger block's settings |
| **Finding evidence** | The exact spec line a reviewer finding is about. Go drops a finding whose evidence is not in the spec, so an invented line never reaches the user. | a lint finding, which names a path instead |
| **Live probe** | `forge probe`: runs only the read nodes with real credentials to prove auth and scopes. Never writes. | Simulation; Canary |
| **Regression fixture** | `regressions/<run-id>.json`: the evidence of one failed production run, saved by `forge monitor`, written once. | a Golden file |
| **Failure notification** | A line in `notifications.jsonl` when a run hits the contract's failure policy (auth error, 3 consecutive failures). Shown once by `forge runs` and `forge monitor`; only recorded locally. | an Alert (monitor) |
| **Workflow version** | An immutable copy of a deployed workflow under `versions/<vX.Y.Z>/`. The **live pointer** `versions/live.json` names the one in use; rollback moves the pointer. | the Forge binary version |
| **Shadow run** | During `forge update`, the old and new spec run side by side in simulation and their ledgers are compared. | a Canary |
| **Adopt** | `forge adopt <path>`: import an n8n export or a script, infer an intent and a spec, and run L0. | Recipe promotion |
| **Recipe promotion** | `forge recipes promote`: claims that recur across projects become a proposed recipe update for a human to review. | Adopt |
| **ForgeBench** | Forge's own benchmark: embedded **bench tasks** (`internal/assets/bench/tasks/`), each a request, a Persona, a reference spec and oracle checks. `forge bench run` runs them. | a Feature spec test |
| **Persona** | A simulated user with hidden requirements, used by a bench task or `forge exec --persona`. Its `gates:` block may answer only the listed gates; overrides are always refused. | an Agent profile |
| **Scorecard** | `forge bench score`: the per-task results and the **headline** (averages over scored tasks). The headline is withheld (exit 7) if any task is error_infra. | an A/B result |
| **A/B run** | `forge bench ab`: the same tasks run with a baseline and a candidate Forge binary; the **ship rule** says `ship` or `must_not_ship` (exit 6). | a design Variant |
| **Ablation** | A named part of Forge switched off for a bench arm (`no-research`, `l1-only`). An ablated candidate is never shippable and never deploys. | a Variant; a skipped test |
| **North-star metric** | `forge metrics north-star`: the verified-and-kept rate. Of the project folders deployed at least 14 days ago, the share that pass five checks: verified, deployed spec unchanged, deployment live, still running, outputs accepted. | the Scorecard headline |
| **Bench contribution** | `forge bench contribute`: with `--consent`, turns a failed production run into a local, anonymized draft bench task for review. | a Regression fixture |
| **FORGE.md (project index)** | The short Markdown file at the project root that Forge and its builder-side agents read first. It names the goal and points to the files that hold the details (it never copies them). Written by `forge init` (and `forge new`); Forge adds index points to its Forge block when a phase passes. Aim for at most 100 lines (guidance, not enforced). | `.forge/` (Forge's private state folder); the Intent Contract |
| **Index point** | One line of FORGE.md that names one file or folder and says in a few words what it holds: ``- `<path>`: <what it holds>``. A path appears at most once. | a Claim; a recipe checklist item |
| **Forge block** | The part of FORGE.md between the markers `<!-- forge:index:start -->` and `<!-- forge:index:end -->`. Forge rewrites only this part; every line outside it belongs to the user and is kept byte for byte. | the whole FORGE.md file |
| **Project root** | The folder `forge init` runs in: `FORGE_PROJECT_DIR`, default `.`. FORGE.md and the compiled output live here. | the forge folder (`FORGE_DIR`, default `.forge`) |
| **Inside a git repository** | The project root is in a git work tree, its own or a parent folder's, as `git rev-parse --is-inside-work-tree` reports. Then `forge init` runs no git command that changes anything. | a Forge project |
| **Builder-side agent** | An agent run whose system prompt comes from an agent profile's prompt file: interviewer, researcher, architect and builder runs (intake, research, gap analysis, design, build, fix loop, update, claim recheck, adopt). These get FORGE.md inlined. | a Judge; the use-policy classifier and the golden-case generator, which build their own prompts and never get FORGE.md |
| **Research facet** | One of the six research topics (best practice, platform, legal, failure modes, prior art, benchmarks). Each facet is one researcher run; a finished facet is kept in `research/facets.json` and is never researched again unless research starts over. | a Claim; a Gap |
| **Quote check** | The research step that takes every claim not checked yet, finds each quote on its cited page and asks the judge whether the quote supports the claim. It sets the claim's status (`verified`, `single_source`, `rejected`, `unverified`). Also called the quote verifier. | the Gap analysis; the verify ladder |
| **Helper model** | The model for small helper calls: `FORGE_HELPER_MODEL`, else the model `forge login` saved, else `claude-haiku-5-5`. The use policy and the quote check's built-in judge use it. | the Judge model; the agent's chat model |
| **Judge model** | The model a judge is asked to use. Codex is never given one: it runs on its own default. The built-in (core) judge uses the model the caller asked for, else its profile's or fallback model. | the Helper model |
| **Judge error (claim)** | A claim the judge could not check: its status stays `unverified` and `unchecked_reason: judge_error` is saved on it, so "not checked" is told apart from "checked and not supported". The next research run checks it again. | a `rejected` claim; the per-source outcome `judge_error` |
| **Fail-soft quote check** | A judge failure leaves only that claim unchecked and the quote check goes on; after 3 judge failures in a row the judge is not asked again in that run. Each checked claim is saved at once. Only a cancel or a network that is down (5 failed fetches, none succeeded) still stop the run. | Fail closed (a judge error is never a pass) |
| **Start research over (`from_scratch`)** | Wipe every finished facet and every claim, then research again. The agent may ask for it only with the person's "yes" in the terminal; `forge research` does it on purpose. | a retry of `run_research`, which keeps finished facets and checks only unchecked claims |
| **Repeated tool failure stop** | When the same agent tool has failed twice in a row in one turn, Forge does not run a third call of it in that turn; the agent is told to stop and tell the person. The count starts over with the person's next message. | the step limit (80 model calls per turn) |
| **Run cost** | What one agent run cost on its own: the cost OpenRouter names in its answers and in its records of the helper calls, plus the list price of the tokens without such a cost and the search fees. Forge works it out itself (`RunCostService`); it never uses the Agent SDK's own figure. | Session cost |
| **Helper call** | A call to a model that the Agent SDK makes on its own, such as reading a web page or searching the web. Forge reads its real cost from OpenRouter's record. | a call of the main loop |
| **Session cost** | What all runs of one agent session cost so far. A resumed run adds to it. | Run cost |
| **Cost source** | Where a cost comes from: `openrouter_cost` (the real cost, named by OpenRouter), `openrouter_list_price`, `claude_list_price`, `unknown`, or `legacy_sdk`. | the judge source |
| **Search fee** | What OpenRouter charges for one web search, on top of the tokens: the price list's fee, or 0.007 USD for its own search. An estimate, except in the record of a helper call, which contains it. | the price of tokens |
| **Estimate (cost)** | A cost with a list price in it. The real price depends on the provider that served the call. Shown with "(estimate)". | a cost from `openrouter_cost` |
| **Unknown price** | No price list has the model, or the run reported no tokens. The cost counts as 0 in sums, is shown as "unknown (N tokens)" or "unknown", and never counts as free in a limit. | a free model, whose known price is 0 |
| **Legacy cost** | A cost an older Forge recorded from the SDK's figure (`legacy_sdk`). Shown on its own line, never added to new totals. | Run cost |
| **Model price list** | OpenRouter's public list, saved in `~/.forge/cache/model_prices.json`, then the Claude list inside Forge. Run costs and cost projections use the same lookup. | the cost projection |
| **Block** | A named workflow step in `spec.yaml` (`block` plus `settings`, for example `feed.read` or `email.send`). Its one model-visible description is `internal/assets/blocks/<block>/block.json`; the Node, Python and n8n writers turn the same block into their runtime. Blocks carry no framework parts, so one design works for all six frameworks. | a node kind (the engine that runs the block); a Recipe |
| **Block settings binding** | A setting value such as `{{ compose.out.subject }}` that reads an earlier node's output. The Go check allows only that shape; the writers turn it into each runtime's own form. Other `{{` text and values starting with `=` are refused. | `in` bindings, which only name node inputs |
| **Block writer** | One runtime's renderer for a block (`node`, `python` or `n8n`). It refuses empty settings, placeholders and secret values, gives the same bytes for the same input, and raises a typed error when the block or runtime is missing. | a compile target; a builder node body |
| **Framework page** | The short fixed page `internal/assets/frameworks/<name>.md` (at most 40 lines) with a framework's strengths, limits, step mapping and one correct example. Design and build prompts include the chosen framework's page and the `ProductLine` framework line. | the validator, which never trusts the prompt line |
| **Safe reading (n8n gap)** | Node and Python refuse non-http(s), private/DNS-resolved local addresses, oversized or slow responses and XML DOCTYPE. n8n native read nodes cannot enforce these yet, so `feed.read` and `http.read` are emitted as `needs_setup` with a clear note; block private networks at an egress proxy and check limits before enabling. | safe reading enforced by Node/Python |
| **Remove Duplicates difference (n8n)** | `list.new_only` in Node and Python marks items seen only after `email.send` succeeds, so a failed send loses nothing. n8n's `removeDuplicates` marks them when it runs, before the send; the mapping note says to retry the send and write titles and links to the failure log. | the shared Node/Python behaviour |
