# Decisions: 012 harness quality

Everything here is **proposed**. Nothing is approved until the owner confirms it. Append only.

- D01 · 2026-12-16 · Proposed: n8n is built directly, without a TypeScript build first. Replaces the order of feature 005 for n8n only. Needs an ADR. · source: S01 · by: gap report comparison
- D02 · 2026-12-16 · Proposed: Forge ships its own block files and templates. n8n's `nodes.json` is used only as a developer check, because of its licence. · source: S02, `LICENSE.md` of n8n-nodes-base 3.6.4 · by: gap report comparison
- D03 · 2026-12-16 · Proposed: a pinned n8n container is an optional check tool. Needs an ADR. · source: S02 · by: gap report comparison
- D04 · 2026-12-16 · Proposed: a reviewer finding of level `block` stops a design after one repair and one new review, unless the user overrides it with a reason. Reverses "Review, cost and score never block a pick" (D08, `internal/services/design/design_service_guards.go:35`). · source: S05 · by: gap report comparison
- D05 · 2026-12-16 · Proposed: one design by default instead of two or three. · source: S05 · by: gap report comparison
- D06 · 2026-12-16 · Proposed: compare tokens, calls and minutes until true OpenRouter cost is recorded. · source: S08 · by: gap report comparison
- D07 · 2026-12-17 · Owner request: every framework (typescript, python, n8n, crewai, langgraph, agent-sdk) is built properly when picked, and a deterministic check compares it with `intent.yaml`. · source: owner message · by: spec revision
- D08 · 2026-12-17 · Proposed: each framework is built directly, not exported from TypeScript. Replaces D01 above and reverses D1671 and D1673 of feature 005. Needs an ADR and the owner's yes. · source: S01 · by: spec revision
- D09 · 2026-12-17 · Proposed: three runtimes (Node, Python, n8n) and one shared set of test cases serve all six frameworks. Answers the cost concern of D1671. · source: S01, S06 · by: spec revision
- D10 · 2026-12-17 · Proposed: the signed `intent.yaml` is the only source of truth for the framework. The check reads evidence from product files, stops on a mismatch and never repairs or switches by itself. · source: S01 · by: spec revision
- D11 · 2026-12-17 · Proposed: pinned framework versions and one local environment per product, installed after one yes. Needs an ADR. · source: S01 · by: spec revision
- D12 · 2026-12-17 · Proposed: a thinking level per task, a short plan checked by code, and no request for longer written reasoning. · source: S09 · by: spec revision
- D13 · 2026-12-17 · Proposed: tool limits per task, counted in Go, with one last answer turn without tools. Normal research uses at most 12 web actions. · source: S10 · by: spec revision
- D14 · 2026-12-17 · Owner decision: the framework chosen in `forge login` is the source of truth. It wins over a framework named in the request, and no question is asked. · source: owner message · by: spec revision
- D15 · 2026-12-17 · Owner decision: the framework cannot be changed by a later login or in the chat. Login says so. The user changes it by editing `.forge` by hand. Refines D10: `config.json` holds the choice, the signed `intent.yaml` holds the copy that every stage is compared with. · source: owner message · by: spec revision
- D16 · 2026-12-17 · Owner request: fix the Python version problem of CrewAI. Proposed way: an allowed range per framework, a search for a fitting Python, and one environment inside the product folder. Extends D11. · source: owner message, S01 · by: spec revision
- D17 · 2026-12-17 · Owner decision: each request gets a number from 1 to 5, and only this number decides how much the model thinks. Proposed detail: a model collects facts, Go calculates the number, and simple form tasks never use thinking. Replaces the level per task in D12. · source: owner message, S09 · by: spec revision
- D18 · 2026-12-17 · Proposed: a setup check runs at login and before the first request, and shows every missing part with its fix. · source: setup audit point 1, S11 · by: spec revision
- D19 · 2026-12-17 · Proposed: lint and builder use one shared check per framework (L0-17). Go corrects schema names without a model. · source: setup audit point 3, S05 · by: spec revision
- D20 · 2026-12-17 · Proposed: the chat gets `repair_spec`, limited to design changes, with checks, a shown difference and a yes. No general file writing. · source: setup audit point 2, S05 · by: spec revision
- D21 · 2026-12-17 · Proposed: one instruction in `FORGE.md`, prompts and errors. By hand, users edit only `framework` in `config.json` (D15) and `.env`. · source: setup audit point 4, S05 · by: spec revision
- D22 · 2026-12-17 · Proposed: Node stays a requirement for Forge's helper. A Python-only or Go-only Forge is not a goal now. · source: setup audit point 5, S11 · by: spec revision
- D23 · 2026-12-17 · Approved: the suggested answer to every open question in the README and in specs S01 to S11, and D01 to D22 as proposed (D08 replaces D01). · source: owner, goal prompt · by: coordinator
- D24 · 2026-12-17 · `Usage.CostUSD` stays a number and gets `cost_source`; the event fields `run_cost_usd` and `session_cost_usd` are null when the price is unknown. A pointer would touch 13 production readers. · source: S08 section 1, fallback named there · by: coordinator
- D25 · 2026-12-17 · Token counts come from the SDK field `modelUsage`, because `usage` covers the main loop only. This is the cause of the 2.4 to 3.4 times gap of research runs. · source: sdk.d.ts:6400 of claude-agent-sdk 0.3.332 · by: coordinator
- D26 · 2026-12-17 · S08-010 (Codex calls on their own line) is built in slice 2, where the judge gets its event sink. · source: S08 section 2 · by: coordinator
- D27 · 2026-12-17 · Slices that change different files run in parallel worktrees (1 with 3, 4 and 8; 6 later). Slice 2 waits for 1, 5 for 4, 7 for 6. · source: runbook section 5 · by: coordinator
- D28 · 2026-12-17 · `FindPythonFor` and the Node check reach the setup check through interfaces in `internal/types`, because `services/shared` may not import `build` or `compile-target`. · source: AGENTS.md section 3 · by: coordinator
- D29 · 2026-12-17 · An answers file (`--answers`, bench) cannot override the saved framework: the login value wins with a visible notice. With no saved framework, the file's value is saved as the first choice. Reverses `TestRunIntakeFromAnAnswersFileIgnoresTheConfig` for the slot `framework` only. · source: S01 step 1, "This choice always wins" · by: coordinator
- D30 · 2026-12-17 · The OpenRouter key check uses `FORGE_AGENT_API_BASE_URL` too, so that e2e tests of login need no network. The variable exists already and already decides where the chat sends the key. · source: `internal/config/agent_config.go:12` · by: coordinator
