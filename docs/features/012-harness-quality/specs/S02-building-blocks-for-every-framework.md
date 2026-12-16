# S02 · Ready-made building blocks for every framework

> Status: draft · Depends on: S01 · Needed by: S04 (templates), S05 (design from blocks), S06 (proof)
> Covers: TypeScript, Python, n8n, CrewAI, LangGraph and Agent SDK
> Part A is the product description. Part B is how to build it.

## Part A: In simple words

### The problem

Most workflows need the same steps: read news, remove repeats, ask for approval, send an email. Forge has no ready
versions of these steps. The AI writes them again every time. This is hard for a cheap model, so it makes mistakes.

For n8n, Forge did not even fill in the steps. The news step has an **empty address**.

### The fix

Forge gets a box of **ready-made, tested building blocks**. The AI only chooses blocks and fills in a small form.

### How it works

1. Each block does one job, for example "read a news feed".
2. The AI picks blocks and fills in the form: `address = …`.
3. Normal code checks the form.
4. Forge turns each block into the right form for your framework.

So **one design works in all six frameworks**.

### Example: your news email

```
Every hour → Read news → Remove old and repeated items → Write the summary
           → Ask you for approval → Send the email
                 something fails → write it to the log
```

| Step | TypeScript, Python | CrewAI | LangGraph | n8n | Agent SDK |
|---|---|---|---|---|---|
| Read news | Ready code | Ready code | Ready code | RSS node | Ready code |
| Write summary | One AI call | **Agent "News editor"** | One graph step | AI node | **Agent run** |
| Approval | In Forge | In Forge | Graph waits for you | Approval email | In Forge |
| Send email | Ready code | Ready code | Ready code | Gmail node | Ready code |

Only steps that need thinking use AI. Reading and sending are normal code, because that is cheaper and safer.

### What you will see

- A finished workflow in your framework, with no empty steps.
- A short list of what only you can do, such as "Connect Gmail".
- A clear message when a block does not exist yet: "Waiting for a web form is not ready for CrewAI. Use n8n, or start it
  on a schedule."

### Good to know

- With n8n, approving every email means **two** emails each time: one to approve and the final one. Forge tells you this
  and can send directly, but only if you agree.
- Everything except n8n runs on your computer, so it works only while the computer is on.

### What does not change

- The first version has about 15 blocks, not every possible step.
- You create your own Gmail, OpenRouter and n8n accounts.

---

## Part B: How to implement it

### What the code does now

| Fact | Where |
|---|---|
| The spec has no place for settings such as a feed address | `SpecNode`, `internal/models/designmodels/workflow_spec.go:80` |
| For Node and Python, `check`, `transform`, `agent`, `branch` and `llm` steps need code from the model | `NodeKindHasBody` in `compile-target/definitions` |
| CrewAI: each AI step is one agent with the role "Forge workflow step"; used tokens are reported as 0 | `internal/assets/python/project/crewai/orchestrator.py` |
| LangGraph: nodes are chained in run order; branches stay inside the shared runtime | `build_graph` in `internal/assets/python/project/langgraph/orchestrator.py` |
| n8n: unknown connectors get `"url": ""`; checks become a Code node that throws; the prompt is a placeholder; only Anthropic models | `mapN8nAction`, `mapN8nCodeStub`, `mapN8nLLM` in `compile-target/n8n/target.go` |
| Agent SDK: one agent only | `findAgentRoot` in `compile-target/agent-sdk/guards.go` |

The first row is the deepest cause, and it affects every framework. Even a perfect design cannot say which feed to read.

### Step 1: Give each spec step a block and settings

```go
type SpecNode struct {
	// … existing fields …
	Block    string         `yaml:"block,omitempty" json:"block,omitempty"`       // e.g. "feed.read"
	Settings map[string]any `yaml:"settings,omitempty" json:"settings,omitempty"` // checked against the block's schema
}
```

The spec names blocks and never framework parts. So one design works for all six, and a change of framework keeps the
design.

Go checks `Settings` against the block schema before saving. Values may contain a binding such as
`{{ compose.out.subject }}`, which each writer turns into its own form. Refuse any other `{{` and any value that starts
with `=`, so feed content or model text cannot add code.

### Step 2: One description per block, several writers

`internal/assets/blocks/<block>/block.json` is the only part the model sees:

```json
{
  "block": "feed.read",
  "kind": "action",
  "effects": "read",
  "says": "Read items from an RSS or Atom feed.",
  "settings": {"type": "object", "required": ["url"], "properties": {"url": {"type": "string", "format": "uri"}}},
  "out": {"type": "object", "required": ["items"], "properties": {"items": {"type": "array"}}},
  "example_settings": {"url": "https://news.google.com/rss/search?q=%22AI+agents%22"},
  "example_out": {"items": [{"title": "Example", "link": "https://example.com/a", "published_at": "2026-12-16"}]},
  "writers": ["node", "python", "n8n"]
}
```

Next to it: `node.ts`, `python.py`, the n8n mapping in Go, and `cases.json` with shared test cases.

**Most blocks need three writers, not six**, because of the three runtimes of S01:

| Block | Node (TypeScript, Agent SDK) | Python (Python, CrewAI, LangGraph) | n8n |
|---|---|---|---|
| `trigger.schedule` | scheduler, existing cron code | same | `scheduleTrigger` |
| `trigger.webhook` | not yet | not yet | `webhook` |
| `feed.read`, `http.read` | `fetch` with limits | standard library with limits | `rssFeedRead`, `httpRequest` |
| `list.filter`, `list.limit`, `list.combine`, `fields.set` | ready code | ready code | `filter`, `limit`, `aggregate`, `set` |
| `list.new_only` | saved list of seen items | same | `removeDuplicates` |
| `flow.condition` | engine branch | engine branch; a real edge in LangGraph | `if` |
| `email.send` | Gmail connector (MCP) | Gmail connector (MCP) | `gmail`, operation `send` |
| `approval.ask` | existing approval file | same | `gmail`, operation `sendAndWait` |
| `log.write` | failure log file | same | `dataTable` |

Three kinds of block depend on the exact framework:

| Block | TypeScript | Python | CrewAI | LangGraph | n8n | Agent SDK |
|---|---|---|---|---|---|---|
| `text.write` (one AI answer, no tools) | model call | model call | agent and task | graph node with model call | `chainLlm` with `lmChatOpenRouter` | agent run without tools |
| `agent.task` (AI uses tools) | not yet | not yet | agent with listed tools | graph node with a limited tool loop | not yet | agent run with listed tools |
| `code.custom` (last resort) | model writes TypeScript | model writes Python | same | same | `code` node | model writes TypeScript |

"Not yet" is a checked answer. S05 rule L0-11 reads it and stops the design with the block name and the frameworks that
do support it.

### Step 3: The writer contract

```go
// BlockWriter turns one checked spec step into files or nodes of one runtime.
type BlockWriter interface {
	Runtime() string // node | python | n8n
	Write(step BlockStep, output *ProductOutput) error
}
```

Rules for all writers: no empty settings, no placeholder, no secret values, and the same input gives the same bytes. A
missing writer is a typed error. Keep today's stubs only for old specs without `block`.

**Same behaviour everywhere.** Each `cases.json` runs against the Node and the Python writer in `make test-runtime`. The
n8n writer runs the same cases in the optional n8n check (step 7). Cases must cover links with capital letters, empty
lists, missing dates, time zones and non-Latin text. These details differ most between languages.

**Safe reading.** For feeds and pages: only `http` and `https`, a time limit, a size limit and no local addresses. Refuse
XML with a `DOCTYPE`.

**Skipping repeats.** In the Node and Python versions, mark items as seen **after** the email was sent, so a failed send
loses nothing. n8n's node marks them when it runs, before sending. There, retry the send and write the titles and links
to the failure log. Show this difference in the result.

### Step 4: CrewAI, LangGraph and Agent SDK done properly

**CrewAI**

- Each AI step becomes a named agent. `role`, `goal` and `backstory` come from new optional fields of the step, with a
  block default such as "News editor". Each has one task with an expected output and the output schema.
- Neighbouring AI steps that pass on only their result form one crew with several tasks. An approval, a check or a send
  ends the crew.
- No delegation between agents by default. With small models it adds cost and loops.
- Read used tokens from the CrewAI result instead of writing 0. Confirm the field with the pinned version.

**LangGraph**

- Build edges from `spec.edges`. `flow.condition`, checks and failure routes become conditional edges. A drawing of the
  graph then equals the design.
- Each graph node still calls the shared engine step, so approval, retry and "send only once" keep one implementation.
- Approval: save the state, end the graph, and continue from the saved state later (S06). Use Forge's approval file, so
  all frameworks have the same approval screen.

**Agent SDK**

- Use the Node engine for the whole flow. Move `run_agent.ts` into a step runner that the engine calls for `text.write`
  and `agent.task`.
- Keep the tool guard, the step limit and the time limit of today's target for each agent step.
- **An agent never gets a send or write tool.** It returns data, and the engine sends it after the checks and the
  approval. An agent with its own send tool could bypass the approval.
- The Agent SDK already works through OpenRouter in Forge. A cheap model must support tools for `agent.task`. Test this
  once per model with the bench (S08) and say so during design if it does not.

### Step 5: n8n details

Versions and settings marked ✓ were read from the published packages `n8n-nodes-base` 3.6.4 and
`@n8n/n8n-nodes-langchain` 3.6.5 on 16 Dec 2026.

| Node | Versions ✓ | Main settings ✓ |
|---|---|---|
| `scheduleTrigger` | 1 – 1.4 | cron rule (already written today) |
| `rssFeedRead` | 1 – 1.2 | `url` (required) |
| `httpRequest` | up to 4.5 | method, url |
| `filter`, `if` | 2 – 2.4 | `conditions`; `if` has two outputs |
| `removeDuplicates` | 2 | `operation: removeItemsSeenInPreviousExecutions`, `logic: removeItemsWithAlreadySeenKeyValues`, `dedupeValue` |
| `limit`, `aggregate` | 1 | `maxItems`, `keep`; `aggregate: aggregateAllItemData` |
| `chainLlm`, `lmChatOpenRouter` | up to 1.9; 1 | prompt; `model`, credential `openRouterApi` |
| `gmail` | 2 – 2.2 | `send`: `sendTo`, `subject`, `emailType`, `message`; `sendAndWait`: `responseType: approval`, `options.limitWaitTime` |
| `dataTable` | 1 – 1.1 | confirm settings when building |

- The versions in today's catalogue, such as `gmail` 2.1, still exist. They are older, not wrong.
- A failure route uses the node's error output. The setting names (`onError`, `retryOnFail`) come from general n8n
  knowledge. Confirm them with one import test.
- **Licence.** n8n's packages use the Sustainable Use License, which restricts commercial distribution. Do not copy
  `nodes.json`, or a file generated from it, into Forge. Write our own block files. Use n8n's file only in a developer
  script, `scripts/check_n8n_catalogue`, that checks names, versions and required settings. Have someone with legal
  responsibility confirm this before release.

### Step 6: Templates that work in every framework

Add `internal/assets/templates/<name>/` with `spec.yaml` (blocks only), `tags.yaml`, sample data and the expected
result. Start with `feed-digest-email`, `sheet-report-email` and `webhook-to-message`. The last one is for n8n only until
the webhook block has other writers.

One template serves all frameworks, because it contains blocks. The expected files are stored per framework for tests.
Write the templates ourselves. Templates on public sites belong to their authors.

### Step 7: Check the product in three levels

| Level | Node and Python frameworks | n8n |
|---|---|---|
| 1. Rules | Settings, bindings, no secrets, framework detector (S01) | Same, and no `needs_setup` step |
| 2. Loads | Pinned packages installed; `--check` passes with `framework_available: true` | A temporary n8n imports the file |
| 3. Runs | `--proof` with sample data (S06) | A test copy runs with sample data |

Today level 2 passes for CrewAI and LangGraph when the package is **not** installed. That must become "not checked".

**Test stand-ins.** For Node and Python, a small local server answers feed requests and model requests, and a fake
connector records each send. The real CrewAI, LangGraph or Agent SDK package must run against this server. Replacing the
framework with a fake would prove nothing.

**n8n.** Start a container with a pinned version, a temporary folder and no internet. Import the file. Make a test copy
that replaces only the feed address, the AI answer, the approval and the send. Run it twice. Forge already writes
`workflow.mock.json` with fixed sample data, so start from that. Find out early whether Remove Duplicates keeps its
memory in this kind of run. The container needs an ADR. Docker is installed on your computer; n8n is not.

When a level cannot run, the result says "not checked" with the reason. It never says "passed".

### Step 8: What the user receives

| Framework | Folder | Start with |
|---|---|---|
| TypeScript | project root | `SETUP.md`, `npm start` |
| Python, CrewAI, LangGraph | `exports/<framework>/` | `SETUP.md`, `main.py --run-once` in the local environment |
| n8n | `exports/n8n/` (today one level deeper, in `exports/n8n/n8n/`) | `SETUP.md`, import `workflow.json` |
| Agent SDK | `exports/agent-sdk/` | `SETUP.md`, `npm start` |

`SETUP.md` is written from block data, not by a model: accounts to connect, in order, and how to switch the workflow on.
Keep the folder names, because deploy and existing projects use them.

### Errors

Add to `internal/apperrors/builderrors`: `ErrBlockUnknown`, `ErrBlockNotForFramework` (with the frameworks that support
it), `ErrBlockSettingsInvalid` (with the setting and the reason), `ErrN8nImportFailed` and `ErrProductCheckUnavailable`
(result "not checked", not a failure).

### Tests

- Every block has a writer or an explicit "not yet" for each framework. A loop over blocks × frameworks proves it.
- Shared cases give the same result in Node and Python.
- One expected product per template and framework.
- No product contains an empty setting, a placeholder or code that only throws.
- CrewAI: two AI steps give two named agents. LangGraph: a design with a branch gives a graph with that branch.
- Agent SDK: the news email with checks and approval builds, and no agent has a send tool.
- A setting with `{{ $env.SECRET }}` or starting with `=` is refused.
- n8n: reading the file back with the existing `ImportN8nWorkflow` gives the same steps.

### Done when

- [ ] The news email works in all six frameworks from **one** design.
- [ ] The only manual work is connecting accounts and switching it on.
- [ ] The second run with the same news sends nothing, in each framework.
- [ ] `qwen/qwen4-35b-a3b` succeeds in at least 8 of 10 tries per framework (measured with S08).

### Order, risk and decisions

1. Steps 1–3 with the blocks of the news email: Node and Python writers together, so the shared cases prove them.
2. CrewAI and LangGraph on the Python writers, Agent SDK on the Node writers.
3. n8n writers and the n8n check. They can be built in parallel with 2.
4. The other blocks and templates.

- **Risk:** a block behaves differently in two languages. Shared cases are the protection, so no block is accepted
  without them.
- **Risk:** frameworks change quickly. Pin versions, and update them only when all shared cases pass.
- **Not verified:** CrewAI and LangGraph are not installed here, so their current features were not tried. The same is
  true for n8n's import and run commands. Try each with the first block.
- **Open question for you:** which framework first after the shared part? Suggested answer: n8n, because you asked for it
  first, and CrewAI next.
