# 21 - Configuration, model catalogue and extensibility

Topic: settings, what Forge knows about each model (context window, price, abilities), and ways to extend a harness
(instruction files, MCP, hooks, skills, own slash commands). Compared with Codex, OpenCode (Go), Pi and the owner's vault.

Paths starting with `internal/`, `compile-target/`, `sidecars/`, `tests/` or `docs/` are in Forge. Other paths start with
the clone's name. "Vault" means the clone `harness-learning` next to this repo.

## In short

- The worst problem is in the workflows Forge builds. The model name `tier:fast`, which two of the three built-in
  templates use, is priced as Haiku. A step made from a block sends the text "tier:fast" to OpenRouter as a model id,
  and OpenRouter's list has no such model. A step without a block runs Opus instead, which costs 40 times the price
  Forge showed.
- The model of a block step is not checked and not priced. A made-up name passes, and the budget check uses another model.
- The model a person picks reaches only part of the work. `/model` changes the chat only and does not say so. A login
  during a session leaves the small helper calls on the old model.
- Forge downloads OpenRouter's whole model list and keeps only the prices. It cannot warn about a typing mistake or a
  model without tools, and it treats the default model's window of 1,048,576 tokens as 128,000.
- If the `forge` program is moved away from its repository, it runs a `sidecars` folder found in whatever folder it is
  started in, even before login. I confirmed this with a harmless test program.
- MCP in the chat, hooks, plugins, skills and own slash commands do not fit Forge today. I propose none of them.

## How Forge works today

**Settings**

- Environment variables, one file per area in `internal/config/`. Core settings are strict: a wrong value is a typed error
  that names the variable (`internal/config/config.go:68-108`). Memory settings fall back on purpose
  (`internal/config/memory_config.go:31-37`).
- `.forge/config.json` holds the framework, the login model, an optional `models` block, answers and decisions
  (`internal/models/sharedmodels/project_config.go:11-30`). It is written by login, by the interview and by `/models`.
- The key is only in `.forge/credentials.json` (ADR 0008).

**Which model does which work**

| Work | Where the model comes from |
|---|---|
| Chat | `--model`, else `FORGE_AGENT_MODEL`, else the login model (`internal/app/app.go:382-385`); `/model` changes it for the session (`internal/commands/model_command.go:26`) |
| Architect, builder, researcher and the other roles | the `models` block by job, else its `default`, else the login model; read on each call (`internal/services/shared/login_model_profile_service.go:66-77`) |
| Helper calls (use policy, quote check, focused questions) | `FORGE_HELPER_MODEL`, else the login model **read once when Forge starts**, else Haiku (`internal/app/app.go:821`, `:1041-1050`) |
| Steps of the built workflow | the spec, else Opus (`internal/assets/typescript/runtime/llm_client.ts:11`) |

**Model catalogue**

- `GET /v1/models` at login and when the saved list is older than 7 days. Only `id` and `pricing` are read
  (`internal/adapters/openrouteradapters/model_price_fetcher.go:58-68`). The list is saved in
  `~/.forge/cache/model_prices.json`.
- A list that lost more than half its models does not replace a recent one
  (`internal/services/shared/model_price_service.go:98-120`). A built-in table with three Claude models is the reserve.
- The context window is one number for all models: 128,000 (`internal/config/memory_config.go:25`).

**Extension points Forge has**

- `FORGE.md` at the project root. The person owns the text outside one marked block. It goes into four role prompts as
  data, not as instructions (`internal/services/shared/forge_index_profile_service.go:26-65`).
- `.forge/profiles/<role>.yaml` and `.md` replace a built-in role
  (`internal/repositories/sharedrepositories/profile_repository.go:61-81`).
- Blocks and framework pages. Only the page of the chosen framework goes into a prompt.
- Built workflows can call MCP servers. The chat cannot.

## How the others do it

| Question | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| Settings | environment, one project file | layered TOML with managed rules | JSON, user and project | JSON, user and project |
| Unknown setting | ignored, then deleted | warning; there is also a `--strict-config` flag | not studied | broken files are reported; unknown keys not studied |
| Model facts | prices | window, thinking levels, tools; no prices | fixed list in code | window, output limit, price, tools, thinking |
| Unknown model id | accepted in silence | warning, 272,000 window assumed | refused | warning, or an error |
| Window per model | no | yes, 95 % used | yes | yes |
| Model for side work | environment variable only | `review_model` | one model per agent | not studied |
| Project instructions | `FORGE.md`, as data | `AGENTS.md`, 32 KiB | 11 names | `AGENTS.md`, `CLAUDE.md` |
| Trust question before project settings | no | yes | no | yes |
| Extensions in the chat | none | MCP, hooks, skills, plugins without code | MCP, own commands | MCP, hooks, skills, plugins with code |

**Codex**

- Every model entry has a window, a share of it that may be used, and a compaction limit
  (`codex/codex-rs/protocol/src/openai_models.rs:498-513`, `:616-631`).
- A model it does not know gets safe defaults (`codex/codex-rs/models-manager/src/model_info.rs:100-140`), and the person
  sees a warning (`codex/codex-rs/core/src/session/turn_context.rs:1667-1678`).
- Unknown settings are collected and reported (`codex/codex-rs/config/src/strict_config.rs:30-60`, `:268`).
- In a folder the person does not trust, project settings are loaded but disabled
  (`codex/codex-rs/config/src/loader/mod.rs:204-206`, `:1254-1266`).

**OpenCode (Go)**

- Model facts are Go maps (`opencode/internal/llm/models/openrouter.go:33-60`), so a new model needs a release.
- Changing a model checks it first, puts the old one back on failure, and then saves
  (`opencode/internal/config/config.go:879-915`).

**Pi**

- It builds its OpenRouter list from OpenRouter's model data. It drops models without tool support and takes the
  window of the main provider before the general one (`pi/packages/ai/catalog/sources/openrouter.ts:62-86`).
- An unknown id gives a clear message (`pi/packages/coding-agent/src/core/model-resolver.ts:505-525`).
- A folder with its own settings, extensions or skills needs a trust answer
  (`pi/packages/coding-agent/src/core/trust-manager.ts:30-39`).

### The vault's failures, checked against Forge

| Failure note | Forge |
|---|---|
| `usage-priced-at-wrong-rate` | Yes, for planned costs: CF-1 and CF-2 |
| `model-reference-ambiguity` | One provider, so no wrong provider is picked. Unknown names pass in silence: CF-2, CF-4 |
| `unusable-default-model-selected` | Partly: login does not check the model (CF-4). `/model` lasts for one session, as the note advises |
| `thinking-config-per-model-drift`, `capability-sniffing-misses-opaque-ids` | The chat sends one neutral setting and has no table per model |
| `catalog-layer-precedence-errors` | Handled: the downloaded list is searched first, and a broken download is refused |
| `output-token-cap-misbudgeted` | Does not apply to the chat: it sends no output limit |
| `auto-compact-threshold-exceeds-window` | Yes: CO-3 in report 09, with new numbers below |
| `untrusted-repo-loads-executable-config` | Yes, for the helper folder: CF-5 |
| `resolved-secrets-written-back-to-config`, `config-value-indirection-ambiguity` | Do not apply: `config.json` has no references to other values. SI-1 in report 13 shows another way a secret gets into it |
| `agent-writes-its-own-escalation-config` | The architect and builder roles write only listed paths; none is a profile or `config.json` |
| `duplicated-catalog-in-prompt`, `skills-hidden-when-read-tool-absent` | Do not apply: no skills |

## What Forge already does well

- Prices come from the live list, with date and source, and an unknown price is never shown as $0.
- A failed or broken download never harms the saved list and never stops a login.
- Role files are read strictly: an unknown field or tool is an error with the file name.
- `FORGE.md` cannot close its own data block, and reviewers never see it.
- The TypeScript helper loads no settings from the person's home or project
  (`sidecars/typescript/src/options_mapper.ts:23`), so hooks and MCP servers of another tool cannot get in. Built Agent SDK
  products do the same (`internal/assets/agentsdk/project/src/forge/agent_options.ts:28`).

## Findings

Probes ran Forge's own code, with fake senders, from
a scratch folder that is not kept. No model was called. The model list was
downloaded once from OpenRouter's public address on 2026-12-22 (487 models).

### CF-1 - `tier:fast` is priced as Haiku but runs as Opus or as a model that does not exist

- **Kind:** bug. **Impact:** high. **Effort:** M. **Confidence:** high.
- **Problem.** `tier:fast` is a short name for "the cheap model". Only the price table knows what it means. Nothing
  replaces it before the workflow runs.
- **Evidence.**
  - Price: `internal/assets/pricing/model_prices.json:8` says `tier:fast` is `claude-haiku-5-5`.
  - Block steps send the setting unchanged: `internal/assets/typescript/runtime/blocks.ts:1022-1024`,
    `internal/assets/python/project/common/forge_runtime/blocks.py:856-857`, `compile-target/blocks/n8n_writer.go:274-281`,
    `internal/assets/agentsdk/engine/project/src/forge/blocks.ts:134`.
  - `llm` steps without a block, and CrewAI, drop the name and use the default, Opus:
    `internal/assets/typescript/project/src/forge/run_node.ts:132`,
    `internal/assets/python/project/common/forge_runtime/run_node.py:115`,
    `internal/assets/python/project/crewai/orchestrator.py:228`.
  - Users: `internal/assets/templates/feed-digest-email/spec.yaml:46`, `:51`,
    `internal/assets/templates/sheet-report-email/spec.yaml:38`, `:43`, the example of the block itself
    (`internal/assets/blocks/text.write/block.json:38`), and many bench reference specs.
  - Reference: Pi resolves a name to a catalogue entry, or says that it cannot, before a request
    (`pi/packages/coding-agent/src/core/model-resolver.ts:505-525`). Vault: `usage-priced-at-wrong-rate`.
- **Measured.** The TypeScript and Python block runtimes both sent `tier:fast` as the model. The n8n node got
  `model: tier:fast`. The list of 487 models has no such id. For one daily step the plan showed $0.0135 a month; the same
  step priced as Opus is $0.54.
- **Consequence.** The first real run of a workflow from a built-in template asks for a model that is not on OpenRouter's
  list. The simulation uses recorded answers, so it does not show this. For steps without a block, the budget check L0-08
  approves a cost that is 40 times too low.
- **Fix.** Add one function in `compile-target/definitions` that replaces a short name by its model id from the price table,
  in `node.Model` and in `settings.model`. Call it once on a copy of the spec, before the product is written. `spec.yaml`
  keeps the short name and its hash does not change. An unknown `tier:` name is a typed build error. Then remove the `tier:`
  checks from the three runtimes. This reverses D671 (`docs/features/002-forge-v1/decisions.md:675`: a `tier:` model sends no
  model, so the default answers), which contradicts D05 of spec S22 (the alias means Haiku).
- **Files.** `compile-target/definitions/definitions.go`, `compile-target/definitions/block_definition.go`,
  `compile-target/compile_service.go`, the writers in `compile-target/blocks/`, the build code that writes block bodies, and
  the runtime files above that drop the name.
- **Test.** For each of the six frameworks, compile the feed template. No product file contains `tier:`, and the model step
  names Haiku. A second test checks that the model in the product is the model that was priced.

### CF-2 - The model of a block step is not checked and not priced

- **Kind:** bug. **Impact:** medium. **Effort:** M. **Confidence:** high.
- **Problem.** A block step can hold its model in two places, `model` on the step and `model` in `settings`. The runtime
  uses the setting. Price, monthly token limit and data summary read only the other one.
- **Evidence.** `internal/services/shared/cost_service.go:298-306`, `internal/services/monitor/monitor_service.go:556-560`,
  `internal/services/design/data_handling_summary_service.go:243`. The block schema allows any text
  (`internal/assets/blocks/text.write/block.json:17`). A manual or webhook workflow skips the price check completely
  (`internal/services/lintrules/cost_budget_rule.go:52-55`). The spec reviewer is told that code checks "model ids against
  the model list" (`internal/assets/rubrics/spec_review.md:6`). It gets a list of four names, all Claude
  (`internal/services/design/spec_review_service.go:273-300`), although the downloaded list has hundreds. Reference:
  `opencode/internal/config/config.go:475-497`.
- **Measured.** The settings check found no problem with the model "no such model at all". A step with
  `settings.model: no/such-model` was priced as Opus; the only note was "has no model". A step with `tier:fast` on the
  step and Opus in the settings was priced at $0.0135 instead of $0.54 a month.
- **Consequence.** A model name that the architect invented is not found before the paid build. The budget check can
  approve the wrong amount. The reviewer may also report a correct OpenRouter name as unknown.
- **Fix.** Add one helper, `ModelOfNode(node)`: the setting first, then the step. Use it in the three places above. Add one
  lint rule for every step that names a model: a `tier:` name must be in the price table, and another name must be in the
  saved list. A name missing from the saved list is a warning when that list is old or absent. Give the reviewer only the
  models of this spec, each with "known" or "unknown".
- **Files.** `internal/services/shared/cost_service.go`, `internal/services/monitor/monitor_service.go`,
  `internal/services/design/data_handling_summary_service.go`, `internal/services/design/spec_review_service.go`, a new rule
  in `internal/services/lintrules/`, `internal/app/app.go`.
- **Test.** A manual workflow with an invented `settings.model` fails lint and the message names the step. With two different
  models the price is that of the setting. Without a saved list the result is a warning.

### CF-3 - The model a person picks reaches only part of the work

- **Kind:** ux. **Impact:** medium. **Effort:** M. **Confidence:** high.
- **Problem.** There are several ways to choose a model. Each changes a different part, and no message says which.
- **Evidence.** The code is in the table under "Which model does which work". `FORGE_BUILDER_MODEL` is documented as a
  setting (`docs/architecture/overview.md`, table of environment variables) but its only use is `GoldenCaseModel`
  (`internal/app/app.go:1333-1342`, `:1416`). A project's own role file must name a model
  (`internal/services/shared/profile_service_guards.go`, "model is blank"), and that model is then replaced
  (`internal/services/shared/login_model_profile_service.go:26-38`). Reference: OpenCode has one checked table for all agents
  (`opencode/internal/config/config.go:879-915`).
- **Measured** with the real application object and a recording helper. "Login" here means that the probe saved the same
  two files a login saves.

  | The person does | Builder | Helper calls |
  |---|---|---|
  | first login inside a session, with DeepSeek | DeepSeek | `claude-haiku-5-5` until restart |
  | login again, with Qwen | Qwen | still DeepSeek |
  | `models.default` = GPT-5, then restart | GPT-5 | the login model; the chat uses the login model too |
  | login with another model while `models.default` is set | still GPT-5 | the old model |
  | `FORGE_BUILDER_MODEL=…` | the login model | the login model |
  | `model: my/override` in `.forge/profiles/builder.yaml` | the login model | not measured |

  A screen probe showed that `/model X` prints "Model set to X" and leaves the saved model unchanged, so the phases
  keep the old one.
- **Consequence.** A person who types `/model` with a stronger model before a build pays for it in the chat, while the
  builder works with the old one. In a first session, text goes to a model the person never picked.
- **Fix.** (1) Read the helper model at each call, as the roles already do. (2) Let `/model` say what it changes: "Chat model
  set to X. Forge's phases use Y; change them with /models default X." (3) Let `/login` say when the `models` block
  still wins. (4) Correct the `FORGE_BUILDER_MODEL` line in the docs. (5) Print a notice when a role file names a model that
  is not used. D1695 decided that the login model wins over the role files, so I do not propose to change that order.
  Build this together with CB-5 of report 11, which adds a `helper` job.
- **Files.** `internal/app/app.go`, `internal/services/shared/use_policy_service.go`,
  `internal/services/research/quote_verifier_service.go`, `internal/services/research/open_questions_service.go`,
  `internal/commands/model_command.go`, `internal/cli/agentcommands/session_keys.go`, `docs/architecture/overview.md`.
- **Test.** Build the application without credentials, save a login, run the use policy, and check that the request names the
  login model. A command test checks that `/model` names the model of the phases.

### CF-4 - A wrong or unfit model is accepted without a word

- **Kind:** reliability. **Impact:** medium. **Effort:** M. **Confidence:** high for the missing check.
- **Problem.** `/login`, `/model` and `/models` do not check that a model exists or can use tools. Forge downloads the full
  list but throws away everything except prices. `/models` does not even have the check that `/model` has.
- **Evidence.** `internal/requests/change_model_request.go:10-17` ("Whether the model exists is OpenRouter's answer").
  `internal/cli/agentcommands/session_models.go:27-38` checks nothing. D148
  (`docs/features/012-harness-quality/decisions.md:152`) refuses `:batch` names in login and `/model`. References:
  `pi/packages/ai/catalog/sources/openrouter.ts:64-65`, `codex/codex-rs/core/src/session/turn_context.rs:1667-1678`.
- **Measured.** `/model z-ai/glm-5.3-flash:batch` was refused; `/models build z-ai/glm-5.3-flash:batch` answered "Model job
  build set to …". `/model antropic/claude-opus` (typing mistake) answered "Model set to …". In the list, 57 of 487 models
  do not name tool support, and 91 are `:batch` variants.
- **Consequence.** A login with a typing mistake is saved and shown as a success; the first message then fails with a raw
  error (RE-5 in report 03). A wrong builder model is found only when the build starts, after paid research and design. A
  model without tools cannot do the chat's work.
- **Fix.** Read two more facts: whether `supported_parameters` contains `tools`, and the window
  (`top_provider.context_length`, else `context_length`). Keep models without a usable price as "known, no price", so
  `openrouter/auto` is not called unknown. Add `DescribeModel(id)` to the price service. The three commands print a notice,
  not an error: "not in OpenRouter's list of <date>; check the spelling" or "does not list tool support, which Forge
  needs". Stay silent when no list is saved. Let `/models` use `ChangeModelRequest`, so `:batch` is refused there too.
- **Also useful for CO-3** (report 09), which could not check the window offline. The default model
  `deepseek/deepseek-v4.1-flash` has 1,048,576 tokens, and the three Claude 5.5 models have 1,000,000. Forge summarizes at
  96,000 tokens, which is 9 % of the default model's window. Of 341 models with tools that are not `:batch`, 313 have more
  than 128,000 tokens and 11 have less. The same stored facts serve both findings.
- **Files.** `internal/adapters/openrouteradapters/model_price_fetcher.go`, `internal/types/adapters_openrouter_adapters.go`,
  `internal/services/shared/model_price_service.go`, `internal/services/shared/login_service.go`,
  `internal/commands/model_command.go`, `internal/commands/models_command.go`, `internal/cli/agentcommands/session_models.go`.
- **Test.** With a saved list, a misspelled name gives the notice and is still set; a model without tools gives the other
  notice; `openrouter/auto` and an empty list give none; `/models build x:batch` is refused and saves nothing. An old
  saved list without the new fields still loads.

### CF-5 - A moved `forge` program runs code from the folder it is started in

- **Kind:** safety. **Impact:** medium. **Effort:** S. **Confidence:** high.
- **Problem.** Forge looks for its AI helper beside the program. When it is not there, it uses `./sidecars` in the current
  folder and starts it. The setup check does this at the start of a session, before login.
- **Evidence.** `internal/config/sidecar_config.go:50-63`, `internal/adapters/setup_helper.go:110-131`,
  `internal/sidecar/client.go:99` (the program gets the full shell environment). For real model calls the saved key is added
  (`internal/adapters/core_adapter_factory.go:191-205`). References: `pi/packages/coding-agent/src/core/trust-manager.ts:30-39`,
  `codex/codex-rs/config/src/loader/mod.rs:204-206`. Vault: `untrusted-repo-loads-executable-config`.
- **Measured.** I built `forge`, put it in a folder without `sidecars`, and started `forge -p "hello"` in another
  folder that had its own `sidecars/typescript/bin/forge-sidecar.mjs`. That file ran, with no key saved, and saw a test
  variable I had set in the shell.
- **Consequence.** A person who copies the program to a folder on the `PATH` and opens a downloaded project can run a
  stranger's code just by starting `forge` there. That code sees the variables of the shell, and later the OpenRouter key.
  A normal checkout with `bin/forge`, or a link to it, is safe.
- **Fix.** Remove the `./sidecars` step. Without a folder beside the program, return the path beside the program, so
  the setup check says "not found" and names `FORGE_SIDECAR_HOME`, as it already does. `make run` uses `go run`, so
  its Makefile line must set the variable. This reverses R18 and case E29 of spec S09, and the last part of D154
  (`docs/features/002-forge-v1/decisions.md:158`).
- **Files.** `internal/config/sidecar_config.go`, `Makefile`, `docs/architecture/overview.md`,
  `tests/internal/config/sidecar_config_test.go`.
- **Test.** With no folder beside the program and a `sidecars` folder in the working folder, the result is not inside the
  working folder. An e2e test copies the binary, starts it beside such a folder, and checks that no marker file is made.

### CF-6 - A typing mistake in `config.json` is ignored and then deleted

- **Kind:** ux. **Impact:** low. **Effort:** S. **Confidence:** high.
- **Problem.** The person may edit this file by hand: spec S07 of feature 012 says so for the `models` block, and `FORGE.md`
  says so for `framework` (`internal/assets/forgeindex/forge_md_header.md`). A key that Forge does not know is skipped without a
  message. The next save writes the file again without it.
- **Evidence.** `FindProjectConfig` in `internal/repositories/sharedrepositories/config_repository.go` uses plain
  `json.Unmarshal`. Role files and recipes are read strictly (`DecodeYAMLStrict`). Reference:
  `codex/codex-rs/config/src/strict_config.rs:268`.
- **Measured.** A file with `"models": {"desgin": "x/y"}` and `"note": "mine"` loaded without an error. After the next save
  both were gone.
- **Consequence.** The person believes that design uses the chosen model. It does not, and the line they wrote has disappeared.
- **Fix.** When loading, compare the keys of the top level and of `models` with the known ones. Return the unknown names, and
  print one line when a session starts: "config.json: models.desgin is not a setting Forge knows (design, build …)". Do not
  make it an error, because a file from a newer Forge must still load.
- **Files.** `internal/repositories/sharedrepositories/config_repository.go`, `internal/services/shared/config_service.go`,
  `internal/types/services_shared.go`, `internal/cli/agentcommands/session_model.go`.
- **Test.** A file with `models.desgin` loads and gives that name back; the start screen shows it; a correct file shows nothing.

**Order.** CF-1 first, because it breaks finished workflows. CF-5 is small. CF-2 and CF-4 share the saved model list, so
build its new fields once, together with CO-3.

## Does not apply

- **MCP servers in the chat.** The chat has a fixed list of tools that lead through the phases. Outside tools would give it
  effects that no phase guard sees, and every tool description is paid for on each call. MCP belongs in the built
  workflows, where Forge has it.
- **Hooks and plugins.** They let people change a general agent's loop. In Forge the phase guards are the product. Code
  loaded from a project folder is also a known way in for a stranger (vault: `untrusted-repo-loads-executable-config`).
- **Skills.** Forge already gives a prompt only the page of the chosen framework and the blocks that fit it.
- **Own slash commands.** Useful for repeated requests in a daily tool. A Forge project has one request, and D1697 keeps
  the user's surface small.
- **Reading `AGENTS.md` or `CLAUDE.md`.** They are written for tools that edit a repository. `FORGE.md` has this role here.
- **More providers.** ADR 0008 chose OpenRouter only.
- **Layered or managed settings, and storing keys as references.** One person, one project, one key.

## Open questions

- **Which model should a step without a model use?** Today it is Opus in the TypeScript, Python and CrewAI runtimes and
  `openrouter/auto` in n8n (`compile-target/blocks/n8n_writer.go:40`). A person who logged in with a cheap model may not expect
  that. The plan does say "priced as claude-opus-5-5". This is a product decision (D08, D671).
- **Would the verify phase find CF-1?** Saved evaluation cases can use a live model (`createEvalLlmClient` in
  `internal/assets/typescript/project/src/eval_runner.ts.tmpl`). I did not trace whether they cover block steps. If they do,
  the mistake is found after the paid build and not at the first real run.
- **What does OpenRouter answer for `tier:fast`?** The id is not in its list. I did not send a request.
- **Prices that change.** 90 of the 487 models have extra prices, for example for long prompts or certain hours; Haiku 5.5
  costs five times more above 100,000 input tokens. Forge keeps one price per model. It uses list prices for plans, which
  assume short prompts, and where no real cost is known. I found no case where this changes a decision.
- **Rules a person writes in `FORGE.md`** go to the builder as data that is "never instructions" (D21). A person who writes a
  house rule there may expect it to be followed. Whether to say this in the file header is a product choice.
- **A copied `.forge` folder** can replace the role prompts and holds saved answers and decisions. Report 12 has the
  general question of a cloned project; I did not test how far such a project gets.

## Checks

- Go probes with `go test -overlay` (no repository file changed) in `tests/internal/app`,
  `tests/internal/cli/agentcommands`, `tests/internal/services/shared` and `tests/internal/blocks`: ran and gave the numbers above.
- A Node and a Python script on Forge's runtime files, with fake senders: ran.
- One built binary in the scratch folder with a harmless helper: ran as described.
- NOT RUN: `make verify`, the e2e suite, and any call to a model.
