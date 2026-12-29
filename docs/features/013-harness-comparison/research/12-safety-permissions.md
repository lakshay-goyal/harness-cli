# 12 · Safety: approvals, sandboxing, network and destructive actions

Paths without a prefix are in this repo. `codex/`, `opencode/` (the archived Go version) and `pi/` are the reference
clones; `vault/` is the owner's harness-learning vault. **Measured** means a small probe ran on this computer
(macOS, Node 26.8.1, Python 3.15.2). Go probes were compiled with `go test -overlay`, so nothing in the repo changed.
No paid model was called and no request left this computer.

## In short

The chat agent itself is hard to misuse. It has no shell, no file-write tool and no deploy tool, and every step that
throws work away, installs something or signs something asks the person in code. Helper agents pass through a gate that
refuses whenever something is unclear. The weak side is the code Forge builds and then runs. The block `http.read` may
send a POST but is labelled "read", so it skips the approval, send-once and simulation rules. A simulated week of an
hourly workflow sent 168 real POSTs in the probe while the ledger showed 0 writes. Step code written by the model also
runs in tests and simulation with the person's full network and disk access, although the agent is told that
"nothing real is sent". Codex solves this with an operating system sandbox; Pi and OpenCode do not solve it.

## How Forge works today

| Question | Answer | Where |
|---|---|---|
| What can the chat model do | 23 fixed tools. None runs a command, writes a chosen file or deploys | `internal/services/agent/agent_toolbox.go:41-65` |
| Which actions ask first | Signing, research from scratch, a spec repair, a hand-edited spec, installing packages, downloading the n8n image | `internal/services/agent/agent_tools.go:290-324`, `:445-464`, `internal/services/design/design_repair_service.go:435`, `:576`, `docs/decisions/0010-install-packages-in-the-project.md` |
| Which files can it read | Project files only. Secret files and links that leave the project are refused by read, grep and list | `agent_tools.go:1043-1083`, `agent_file_tools.go:196-217` |
| What can helper agents do | Only the tools of their task: web tools for research, `Read` on named files for a repair, none for the rest | `internal/services/shared/tool_limits.go:219-231`, `internal/services/build/build_service.go:619-627` |
| Who decides each helper call | Forge's gate. An error, a timeout or a strange answer is a "no", on both sides of the pipe | `internal/services/shared/tool_gate_service.go:60-110`, `sidecars/typescript/src/tool_gate.ts:91-115` |
| How writes are stopped in simulation | An effect gate writes them to a ledger. Only nodes labelled `external_write` go through it | `internal/assets/typescript/runtime/effect_gate.ts:90-122`, `internal/assets/typescript/project/src/forge/blocks.ts:27-35` |
| What contains generated code | A time limit, an output limit and a killable process group. No network or disk limit | `internal/adapters/processadapters/process_runner.go:34-84`, `process_runner_unix.go:25-34` |
| The n8n check | A container with `--network none` and a temporary folder | `internal/adapters/processadapters/n8n_container_runner.go:195-215` |

Path of one generated step: the builder returns JSON, Forge checks its shape and size
(`internal/services/build/node_body_writer.go:202-222`), writes the file, and runs it with plain `node` or `python`:

- step tests: `internal/services/build/l1_runner_service_test_file_runner.go:125-137`
- edge tests: `internal/services/build/edge_test_service_python.go:128-133`
- proof runs: `internal/services/simulate/proof_service.go:1470-1478`
- simulation: `internal/services/simulate/simulation_service.go:704-728`, with the `.env` values added (`:760-767`)

No check looks at what the code reaches for. The builder is told that outside effects "are captured"
(`internal/assets/profiles/builder.md:16-17`), but that is true only when the code uses Forge's helpers.

## How the others do it

| | Forge | Codex | OpenCode (Go) | Pi | Vault: newer OpenCode |
|---|---|---|---|---|---|
| Model has a shell | no | yes | yes | yes | yes |
| Sandbox for model-made code | none, except the n8n container | operating system sandbox | none | none in core | none |
| Network by default | open | off | open | open | open |
| Asks before a risky action | in code, per tool | policy plus rules | per tool call | no | rule list |
| Nobody there to answer | the question fails or its default is "no" | risky commands are refused | everything is approved | not applicable | refused |
| Secrets of the shell reach children | yes for TypeScript | some internal names removed, optional filter | yes | yes | yes |
| Trust question for a cloned folder | none | yes | none | yes | none |

- **Codex.** The default policies have no network (`codex/codex-rs/protocol/src/protocol.rs:1391-1406`). On macOS each
  command is wrapped in `/usr/bin/sandbox-exec` with a "deny by default" profile
  (`codex/codex-rs/sandboxing/src/seatbelt.rs:107`, `seatbelt_base_policy.sbpl:8`); the backend is picked in
  `sandboxing/src/manager.rs:53`. When nobody can be asked, a command that needs approval is forbidden, not allowed
  (`codex/codex-rs/core/src/exec_policy.rs:230`, `:900`). Files that later gain power (`.git`, `.codex` …) stay
  read-only (`protocol/src/permissions.rs:63-66`).
- **OpenCode (Go).** Each tool asks through one service (`opencode/internal/permission/permission.go:74-108`), but a run
  without a screen approves everything (`opencode/internal/app/app.go:128-129`). Its "safe" command list matches only the
  start of the text (`opencode/internal/llm/tools/bash.go:256-263`), so it is not a pattern to copy.
- **Pi.** No sandbox and no questions, and it says so (`pi/packages/coding-agent/docs/security.md:3-7`). It asks before it
  loads settings or extensions from a new folder (`pi/packages/coding-agent/src/core/trust-manager.ts:30-39`).
- **Vault.** `Concepts/07-safety/os-level-sandbox.md`: a check that reads the command text never sees what a test runner
  does; only the operating system sees every connection. This is exactly Forge's case, because Forge runs test files.

### Vault failures checked against Forge

| Vault failure | Forge |
|---|---|
| `declined-action-retried`, `approval-asked-in-prose` | Handled. A "no" returns a clear text, and the tools ask themselves (`agent_tools.go:319`) |
| `approval-circumvention` | Handled for the chat tools. A block can still go around the workflow's approval (SA-1) |
| `approval-invalidated-by-new-user-input` | Handled. An approval holds the hash of the exact payload (`internal/assets/typescript/runtime/approvals.ts:32-33`) |
| `hook-error-fails-open` | Handled. Every gate error denies (`sidecars/typescript/src/tool_gate.ts:91-115`) |
| `dangerous-command-under-never` | Handled. No recorded yes means no install (ADR 0010) |
| `secret-guard-bypassed-by-other-tools`, `symlinked-roots-escape-sandbox-policy` | Handled. One guard for all three file tools, checked on the real path |
| `agent-writes-its-own-escalation-config` | Handled. Profiles, state and the audit log can never be written (`tool_gate_service_guards.go:27-36`) |
| `mcp-annotation-defaults-unsafe` (a missing or wrong label is read as "safe") | **Not handled**: SA-1 |
| `network-policy-fail-open-paths` | Research fetches check the address when dialling. The blocks refuse too much (SA-4) |
| `harness-credential-leaks-to-tools` | Partly: see SI-6 in report 13, and SA-5 |

## What Forge already does well

- The safest tool is the one that does not exist: no shell and no deploy tool in the chat (ADR 0009).
- Permission is decided in Go, not in the prompt, and the tool list of a helper is cut to its task.
- Approvals are tied to the exact payload by hash. Codex had to add a similar rule after a bug.
- The installer gets a short allowlist of environment variables, and the package start check refuses the network
  (`internal/config/python_config.go:18-43`, `internal/assets/python/environment_start.py:30-36`).
- `file.write` writes into a sandbox folder in every run that is not live (`internal/assets/typescript/runtime/blocks.ts:934-960`).
- The n8n check runs without a network, which is stronger than anything in OpenCode or Pi.

## Findings

### SA-1 · `http.read` can POST, but Forge treats it as a harmless read

- **Problem.** The block `http.read` accepts `method: POST` and a `body`, and its fixed effect is `read`. Every safety
  rule looks only at the effect label. So a step that posts to a webhook needs no approval, no send-once key and no
  declared host, and the simulation really sends it. The design cannot even label it honestly: a node that says
  `external_write` is refused because "block http.read needs effects read".
- **Evidence.** `internal/assets/blocks/http.read/block.json:4`, `:16-23`; the call at
  `internal/assets/typescript/runtime/blocks.ts:447-454` and `:370`; Python at
  `internal/assets/python/project/common/forge_runtime/blocks.py:338-344`; n8n at `compile-target/blocks/n8n_writer.go:122-132`;
  the refused label at `internal/services/design/spec_service_guards.go:475-477`. Forge's own importer already knows better:
  only GET and HEAD count as reads (`internal/services/adopt/n8n_importer_mapping.go:445-448`). Codex treats missing or
  soft labels as dangerous (`vault/Failures/07-safety/mcp-annotation-defaults-unsafe.md`).
- **Measured.** A design with one `http.read` POST step got no finding from L0-03, L0-04, L0-09, L0-10, L0-12 and L0-16,
  even at autonomy L0 "draft only". The compiled TypeScript project, simulated for 7 days with an hourly trigger, called
  `fetch` with POST 168 times and wrote 0 ledger entries. The Python project tried 168 connections. The network was
  replaced by a recorder, so nothing was sent.
- **Consequence.** A person who asked to approve every message gets messages sent without approval. The simulation posts
  the same message to a real channel up to thousands of times and still reports success with no writes. No
  other block can send a plain HTTP body, so a goal such as "post it to my Discord webhook" may well lead the model to it
  (not tried with a real model).
- **Fix.** Remove `POST` and `body` from the `http.read` settings, and refuse any method except GET in the three writers
  and runtimes. The settings check then stops an old design with a clear message. If posting is wanted, add a separate
  block `http.send` with effects `external_write` that goes through `performWrite`, as `email.send` does
  (`project/src/forge/blocks.ts:27-35`). The cost: an API that needs POST
  for a search (GraphQL, for example) then needs a connector or that new block. I found no recorded decision about POST here.
- **Files.** `internal/assets/blocks/http.read/block.json`, `internal/assets/typescript/runtime/blocks.ts`,
  `internal/assets/python/project/common/forge_runtime/blocks.py`, `compile-target/blocks/n8n_writer.go`.
- **Test.** `TestHTTPReadRefusesPOST` (settings check, all three writers), and a runtime case: a node with method POST fails
  before any fetch. A catalogue test: a block with effects `read` may not list a method other than GET.
- **Impact** high · **Effort** S · **Confidence** high

### SA-2 · Model-written step code runs with full network and disk access in tests and simulation

- **Problem.** The code the builder model writes is run seconds later, with no person looking at it, by plain `node` or
  `python`. Nothing stops a direct `fetch`, `subprocess` or file write. Simulation gives it the real `.env` values too.
  The chat agent is told that "every outside send is stubbed, so nothing real is sent"
  (`internal/assets/agent/system_prompt.md:26-27`). That holds only for code that uses Forge's helpers.
- **Evidence.** `internal/services/build/l1_runner_service_test_file_runner.go:125-137`,
  `internal/services/simulate/simulation_service.go:704-728` and `:760-767`,
  `internal/adapters/processadapters/process_runner.go:49-61`. The answer check looks at shape and size only
  (`node_body_writer.go:202-222`). Codex: `codex/codex-rs/protocol/src/protocol.rs:1391-1406`, `sandboxing/src/seatbelt.rs:107`.
- **Measured.** In a compiled project a step body with a direct `fetch` POST and a file write outside the project ran in a
  7-day simulation: 15 fires, "15 succeeded", 15 requests received by a local test server with a shell variable inside,
  the outside file written, and none of the 15 requests in the ledger.
- **Consequence.** A confused model (one that calls the Slack API directly instead of the connector) sends real messages
  during a "safe" simulation, once per simulated run, and the report does not show it. Text from a web page that steers the
  builder could read files of the person and send them away.
- **Fix.** In two steps.
  1. *Offline guard (M).* A small file that Forge writes into the product and loads before any step code in step tests, edge
     tests and simulation. Python: `sys.addaudithook` that refuses connections, exactly as `environment_start.py:30-36`
     already does; an audit hook cannot be removed again. TypeScript: `--import` a module that replaces the socket connect
     function. The error text says "use context.connectors or performWrite", so the repair loop can fix the step. The probe
     confirmed that both stop `fetch`, `http` and `urllib`. Live runs, model evals and proofs with the local stand-in
     server do not load it. SA-3 must come first, because simulated reads use the live network today.
  2. *Real wall (L, later).* The TypeScript guard stops mistakes, not an attacker, and it does not cover files or programs
     that the code starts. For that, start the process inside `/usr/bin/sandbox-exec` on macOS and `bwrap` on Linux when it
     is present. A macOS probe with no network and writes only in `.forge` blocked all 15 requests and the outside file.
     This needs an ADR.
  Until then, change the sentence in the prompt to what is true: "writes made through Forge's connectors are stubbed".
  Report 13, SI-6, covers the environment variables; do it together with step 1.
- **Not chosen.** Node's `--permission` flag: measured, it switches off `fsync`, so the simulation stops with "cannot write
  transcript.jsonl", and the default test mode cannot start its child process.
- **Files.** new `internal/assets/typescript/project/src/forge/offline_guard.ts` and
  `internal/assets/python/project/common/forge_runtime/offline_guard.py`; `l1_runner_service_test_file_runner.go`,
  `internal/services/shared/product_program.go`, `internal/assets/python/project/common/main.py`, `internal/assets/agent/system_prompt.md`.
- **Test.** Compile a project whose body calls a local test server; run the step test and the simulation; the server counts
  0 requests and the step fails with the guard's message. The same for Python.
- **Impact** high · **Effort** M (step 1) · **Confidence** high

### SA-3 · A simulation reads the real website once for every virtual run

- **Problem.** Connector and model answers come from fixtures, but `feed.read`, `http.read` and `http.read_each` have no
  fixture in simulation. The adapter does not pass `fetchText`, so each virtual run fetches for real.
- **Evidence.** `internal/assets/typescript/project/src/forge/simulation_adapter.ts:37-55` (no `fetchText`),
  `runtime/blocks.ts:355-370`, up to 10,000 runs per simulation (`runtime/sim/run_simulation.ts:54`); Python
  `forge_runtime/simulate.py:274-283`. Verify starts a 7-day simulation as well (`internal/services/verify/verify_service.go:713`).
- **Measured.** 15 virtual runs made 15 GET calls and 168 runs made 168 calls, one after another without a pause.
- **Consequence.** A workflow that reads a feed every 5 minutes sends 2,016 requests in one burst, and again when
  verify runs its own simulation. Sites answer with 429 or block the person's address, which then breaks the live workflow. The run is slow and
  its result depends on the network, although the runtime promises that "the same inputs always give byte-identical files".
- **Fix.** Keep the answers of one simulation in a map with the URL as key. `safeFetch` looks there first, and the
  simulation adapter creates one map for all runs. Each address is then read once. A saved fixture can fill the map later,
  which is what lets SA-2 switch the network off.
- **Files.** `internal/assets/typescript/runtime/blocks.ts`, `project/src/forge/simulation_adapter.ts`, `node_context.ts`,
  `internal/assets/python/project/common/forge_runtime/blocks.py`, `simulate.py`.
- **Test.** Simulate 7 days of an hourly `feed.read` against a counting fetch; expect 1 call and 168 good runs.
- **Impact** medium · **Effort** S · **Confidence** high

### SA-4 · Real websites whose name starts with "fc" or "fd" are refused as private addresses

- **Problem.** The TypeScript check for private IPv6 addresses tests whether the *host name* starts with `fc` or `fd`. It does
  not check first that the host is an IP address.
- **Evidence.** `internal/assets/typescript/runtime/blocks.ts:270`. Python parses the address first and is right
  (`forge_runtime/blocks.py:158-178`).
- **Measured.** The function calls `fda.gov`, `fdic.gov`, `fd.nl` and `fcbarcelona.com` local. Python says they are public.
- **Consequence.** A TypeScript or Agent SDK workflow that reads one of these sites always fails with "url must not point to
  a local or private address" as soon as the block runs, which is after the person paid for research and design. No repair of the step can help. The
  same design works in Python.
- **Fix.** Apply the IPv6 prefix tests only when `isIP(host) === 6` (`isIP` is already imported).
- **Files.** `internal/assets/typescript/runtime/blocks.ts`, `runtime/blocks.test.ts`.
- **Test.** A table of hosts run in both languages: `fda.gov` and `fcbarcelona.com` public; `fd00::1`, `fc00::1`, `fe80::1` private.
- **Impact** medium · **Effort** S · **Confidence** high

### SA-5 · A workflow secret set in the shell is never hidden from run output

- **Problem.** Forge accepts a secret from `.env` or from the shell, and the shell wins. Only the values that came from `.env`
  go into the list of texts to hide.
- **Evidence.** `internal/services/build/secret_env_file_service.go:93-99` skips the entry when the shell has the name. That
  list is the only source for `HideSecrets` in the simulation (`simulation_service.go:767`), the text for judges
  (`secret_hiding_reader.go:31-43`), live output (`deploy_service.go:1593-1594`) and the chat agent's file tools
  (`agent_file_tools.go:282-291`). The current test fixes this behaviour: with `SMTP_PASSWORD=from-shell` the list holds only
  the two `.env` values (`tests/internal/services/build/secret_env_file_service_test.go:226-240`).
- **Consequence.** A person who exports `SMTP_PASSWORD` in the shell passes `check_secrets`. If a step prints the value, this
  layer does not hide it from simulation records, the model or the judge. For live output the secret scanner runs as a
  second layer and catches known key shapes, so the gap there is ordinary passwords. I proved the missing list entry, not a full leak.
- **Fix.** For every name listed in `.env`, blank or not, add the value the run will really get: the shell's when set, else the
  file's. The build writes a line for every secret of the design, so all names are there. D1680 (the shell wins) stays.
- **Files.** `internal/services/build/secret_env_file_service.go`.
- **Test.** Change `TestSecretEnvironmentAddsFilledValuesAndLetsTheShellWin`: `from-shell` is in `SecretValues`, `PATH` is not.
- **Impact** medium · **Effort** S · **Confidence** high

### Order of work

SA-1 first: it is small and stops real, unapproved sends. Then SA-4, SA-5 and SA-3. SA-2 step 1 comes after SA-3.

## Does not apply

- Command rules, "always allow" prefixes, dangerous-command lists and shell parsing: the chat has no shell.
- An AI reviewer for approvals (Codex) and risk scores: Forge has a handful of fixed questions, and each needs the person.
- Approval keys for parallel calls: each Forge question belongs to one tool call.
- MCP sign-in, remote hosts and wire authentication: Forge has no server and no remote execution.
- Asking before every tool call: the tools with lasting effects already ask, and more questions would only be clicked away.

Already in other reports, so not repeated: shell variables in TypeScript tests (13, SI-6), a global memory saved without
asking (15, ME-3), the n8n container that keeps running after a stop (17, PR-5).

## Open questions

- **A cloned project.** Forge has no trust question. If a project folder from someone else holds a finished `.forge` and step
  code, "continue" runs that code. Forge asks about a changed `spec.yaml` but not about changed step files. I did not test
  how far a copied project gets, and today the tool seems to have one owner. With SA-2 the risk is much smaller.
- **`WebFetch` of the SDK.** The claim re-check prefers the SDK's own `WebFetch` when the profile lists it, and the default
  profile does (`internal/services/monitor/claim_recheck_service.go:361`, `:389-405`). The gate does not look at its URL
  (`tool_gate_service.go:84-87`), so Forge's address check does not run. I do not know which addresses the SDK refuses itself.
- **Headers on redirects.** `safeFetch` sends the `headers` setting to every redirect target, also on another host
  (`runtime/blocks.ts:404-428`). Whether real designs put a key there was not checked.
- **`file.write` in live runs** may write any absolute path without approval. D162 decided this. I did not check whether the
  sign or pick question shows the path clearly.
- The guards were tried on Node 26 and Python 3.15 only, not on the oldest supported versions, and `bwrap` was not tried.
