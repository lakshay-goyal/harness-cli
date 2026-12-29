# Architecture overview

## The layers

```
┌────────────────────┐
│ cli (Cobra command)│  read args/flags → request → Validate() → call ONE service method → map → print
└─────────┬──────────┘
          ▼
┌────────────────────┐
│ services/<phase>   │  guards (business rules) → repository calls → log → typed errors
└─────────┬──────────┘
          ▼
┌────────────────────┐
│ repositories       │  model ⇄ bytes. Nothing else.   (beside it: adapters, see below)
└─────────┬──────────┘
          ▼
┌────────────────────┐
│ storage (FileStore)│  LocalFileStore (disk) | MemoryFileStore (tests)
└────────────────────┘

adapters:       services reach things outside the process (agent core, judge, node, git, web, scheduler)
                through interfaces in internal/adapters. Adapters return raw errors and never log.
sidecar:        internal/sidecar, below adapters: a generic JSON-RPC 2.0 stdio client that starts
                the TypeScript or Python sidecar host. See polyglot-sidecars.md.

lintrules:      internal/services/lintrules, called by the lint service: one L0 rule per file, each a
                lintrules.Rule. Pure functions, no I/O, no logging.
cron:           internal/cron, called by services (cost, simulate, deploy, test generation): parse schedules and compute
                fire times in a time zone. Pure functions, no I/O.
assets:         internal/assets, read by services and app.go: //go:embed files only (schemas,
                profiles, rubrics, recipes, bench tasks, the TypeScript runtime), one <area>_assets.go per area.
sidecar hosts:  sidecars/typescript and sidecars/python, started by internal/sidecar; sidecars/protocol
                holds the JSON Schemas and conformance transcripts both hosts must pass.

side packages:  requests · validators · models · dtos · mappers · types · apperrors · config · logger
wiring:         app.NewApp()   ← the only place objects are created
```

The sidecar hosts are explained in [`polyglot-sidecars.md`](polyglot-sidecars.md).

Builds use six `BuildStrategy` implementations over three runtime families (Node, Python, n8n), registered in
`internal/app/app.go`; a missing strategy is `framework_has_no_strategy` and never a fallback to TypeScript.
All six strategies build directly in the picked framework, with no legacy TypeScript intermediate and no legacy
n8n deploy branch. Verify, simulate and deploy get the product program from one `shared.ProductProgramFor(target)`,
which returns `tested` for all six frameworks. n8n simulate and proof use the pinned-container test copy; deploy runs
`exports/n8n/workflow.json` after the user activates it, never `node src/main.ts` (ADR 0011, ADR 0012).

A layer only calls the layer directly below it. A command never touches a repository, and a
repository never logs.

`internal/types` is the one home for every exported interface and plain data type shared across layers
(service, repository, adapter, storage, config, event and sidecar contracts). Its files mirror the layer
and phase folders (`services_<phase>.go`, `repositories_<phase>.go`, `adapters_<kind>_adapters.go`, …).
Execution stays in its layer: implementations and typed errors keep their methods where they live.


### Service phase folders

`internal/services/` has one folder (one Go package) per pipeline phase. The phases form a chain, and a
phase imports only the phases before it:

```
shared → intake → research → design → build → simulate → verify → deploy → monitor → pipeline → bench → adopt → execution
```

`shared` holds the project, the phase state machine, the event log, profiles, tool gates, costs and the small helpers
several phases need. `pipeline` runs the phases in order, so it comes after all of them. Because Go forbids import
cycles, a helper that an earlier phase needs must live in that earlier phase (or in `shared`), never in a later one.
`make lint` checks the order (depguard rules `services-<phase>-imports-only-earlier-phases`).

A test can use only the helpers of its own package. Where two phases' tests need the same fake, each phase keeps its
own copy in `<source package>_helpers_copied_test.go`.

## The flow of `forge init demo`

1. `main.go` calls `cli.Execute(os.Args[1:])`.
2. `Execute` loads `config`, builds the services with `app.NewApp` (the factory), passes each command the service interfaces it calls, and runs Cobra.
3. `init_command.go` builds `requests.InitProjectRequest{Name: "demo"}` and calls `Validate()`.
4. It then calls `projectService.InitProject(command.Context(), request)` (the service given to `NewInitCommand`).
5. The service runs `guardProjectDoesNotExist()`, then puts the project folder under git through `GitRunner`
   (`git init` unless it is already inside a repository; a git problem is only a warning). A Ctrl-C during the git
   step stops here with `ErrProjectInitCancelled` (exit 10).
6. It writes FORGE.md into the project folder through `ForgeIndexService.CreateForgeIndex` (a FORGE.md the user
   already has is kept), then builds the model with `sharedmappers.ToNewProjectState` and saves it through
   `ProjectRepository` last, because `state.json` marks the project initialized.
7. The repository turns the model into JSON and calls `FileStore.WriteFile("state.json", …)`.
8. On success, the command maps the outcome to `shareddtos.ProjectInitDTO` and prints three lines: the project,
   what happened to git, and what happened to FORGE.md.
9. On failure, the typed error goes back up to `Execute`. `Execute` prints it once and exits with `err.ExitCode()`.

## Dependency injection, by hand

There is no DI framework. `internal/app/app.go` builds everything in order:

```go
projectRepository := sharedrepositories.NewProjectRepository(fileStore)
projectService    := shared.NewProjectService(projectRepository, forgeIndexService, gitRunner,
	projectDirectory, appLogger, time.Now)
```

Services receive **interfaces** (`types.ProjectRepository`), never concrete structs. Tests
can therefore pass an in-memory store and a fixed clock: see `tests/internal/services/shared/project_service_test.go`.

## Adding a new domain (for example `intent`)

Use the `new-service` skill. It creates these files, in this order:

1. `internal/models/intakemodels/intent_contract.go`
2. `internal/apperrors/intakeerrors/intent_errors.go`
3. `internal/repositories/intakerepositories/intent_repository.go` (+ test)
4. `internal/requests/<action>_intent_request.go` (+ test)
5. `internal/services/intake/intent_service.go` + `intent_service_guards.go` (+ test)
6. `internal/dtos/intakedtos/intent_<view>_dto.go`, `internal/mappers/intakemappers/intent_mapper.go` (+ test)
7. `internal/cli/<phase>commands/<action>_command.go`: the constructor takes the service interfaces it calls
8. command test `tests/internal/cli/<phase>commands/<name>_command_test.go`, run with `clitest.RunCommand`
9. wiring in `internal/app/app.go` and `root_command.go`, done by the wire-wave spec of that wave (ADR 0006), which also adds the e2e test in `tests/e2e/`
10. `docs/features/<NNN>-<slug>/README.md`

## Two file stores

Forge writes to two places. `FORGE_DIR` (default `.forge`) is Forge's own state folder, reached through
`FileStore`. `FORGE_PROJECT_DIR` (default `.`) is the folder of the generated workflow project, reached
through `ProjectFileStore`. Logs and events are added with `AppendFile`, one JSON object per line (JSONL),
so a crash never rewrites old lines. Events live in `runs/<run-id>/events.jsonl`. The last ten runs keep all their
`work/` files. Of an older run cleanup deletes a work file only when a newer run has the same file, because a later run
still reads the newest copy (feature 013, SE-1). `cache/` can be deleted at any time (feature 012, slice 31).
FORGE.md (through `ForgeIndexRepository`) and the git repository also live in `FORGE_PROJECT_DIR`, and `git init` runs in its absolute path.

## Safety rules

Every spec inherits these five rules (`05-architecture.md` section 8).

1. Fail closed: unknown is never a pass; a policy error denies; an infrastructure error is `error_infra`, never pass or fail.
2. Fetched or model-produced text is data. It never becomes a prompt instruction without being quoted
   inside a clearly delimited data block, and it never selects tools.
3. Secrets are references (`$ENV_NAME`, `!command`) and are redacted from logs, events and reports.
4. No live `external_write` before deploy. In simulate, the effect gate writes to the ledger.
5. Judges never see builder sessions, and builders never see judge prompts or held-out cases.

### What keeps step code in check

A model writes the code of a step, and Forge runs it on this computer. Three things keep mistakes in that code harmless.
**They stop mistakes, not an attacker.** Code that wants to can get around them. There is no sandbox of the operating
system yet.

| what | where | when |
|---|---|---|
| The offline guard refuses a connection that the step opens itself. The error says to use `context.connectors` for reading and a connector step, which goes through `performWrite`, for sending | `src/forge/offline_guard.ts` and `forge_runtime/offline_guard.py` in the product | step tests, edge tests and simulations of the TypeScript, Agent SDK and Python products. Not in proof runs, model evals and live runs |
| Step code does not see the variables of the user's shell, only `PATH`, `HOME`, `LANG`, `TMPDIR`, the Windows folders and, except in the compile check, step tests and sample runs of Python, `FORGE_DIR` | `CheckEnvironment` in `internal/config/node_config.go` and `python_config.go` | step tests, sample runs, check examples, the compile check and proof runs. Edge tests, model evals, simulations and live runs keep Forge's whole environment |
| Every value a run gets for a name in `.env` is removed from shown text, and from the failure messages a simulation saves (not from the ledger, the trace and saved step outputs) | `internal/services/build/secret_env_file_service.go` | simulations and live runs |

The guard lets the calls of Forge's own runtime through: the reading blocks, and the model call of an edge test. In a
simulation the reading blocks ask each address once. All virtual runs share that answer, also when the read failed. The
guard does not cover files, other programs, or datagrams in TypeScript.

## Environment variables

Each is loaded by the owning spec's `internal/config/<domain>_config.go`.

| variable | default | owner |
|---|---|---|
| `FORGE_DIR` | `.forge` | exists |
| `FORGE_PROJECT_DIR` | `.` | S02 (`config.go`, the last change to it) |
| `FORGE_LOG_LEVEL` | `warn` | exists |
| `FORGE_CORE` | `sidecar-ts` (`sidecar-py`, `scripted`) | S07 |
| `FORGE_CORE_SCRIPT` | — (required when `scripted`) | S07 |
| `FORGE_BUILDER_MODEL` | the login model, then `claude-opus-5-5`; sets only the model of the golden cases in the evals of LLM nodes. The builder's own model comes from `/models build` | S07 |
| `FORGE_HELPER_MODEL` | the login model, then `claude-haiku-5-5`; read at each helper call | S07 |
| `FORGE_SIDECAR_HOME` | `<dir of forge binary>/../sidecars`, else `./sidecars` | S09 |
| `FORGE_SIDECAR_TIMEOUT` | `30s` handshake, per-call from request | S09 |
| `FORGE_JUDGE` | `codex` (`core`, `scripted`) | S18 |
| `FORGE_CODEX_COMMAND` | `codex` | S18 |
| `FORGE_JUDGE_FALLBACK_MODEL` | `claude-sonnet-5-5` | S18 |
| `FORGE_NODE_COMMAND` | `node` | S34 |
| `FORGE_PYTHON_COMMAND` | `python3` | 005 (D1674), 012: runs python, crewai and langgraph exports. An export with its own `.venv` runs on that one. When the variable is set, Forge makes a new `.venv` from this Python and no other, and it must fit the framework (ADR 0010) |
| `FORGE_EVAL_LLM_FIXTURE` | — (test/e2e only: replay LLM outputs in eval runs) | S40 |
| `FORGE_FIX_MAX_TRIES` · `FORGE_FIX_TOKEN_BUDGET` | `3` · `200000` | S62 |
| `FORGE_CRONTAB_COMMAND` · `FORGE_LAUNCHCTL_COMMAND` · `FORGE_LAUNCH_AGENTS_DIR` · `FORGE_DEPLOY_RUN_TIMEOUT` | `crontab` · `launchctl` · `~/Library/LaunchAgents` · per spec | S51 |
| `FORGE_DEPLOYER` | `auto` (`crontab`, `launchd`, `fake`) | S51 |
| `FORGE_MODEL_PRICES_API_BASE_URL` | OpenRouter's API | 012: where the model price list is downloaded from; `off` turns downloads off |

There is no environment variable for a model API key. Every model call goes to OpenRouter with the key the user
saved with `forge login` in `<FORGE_DIR>/credentials.json` ([ADR 0008](../decisions/0008-openrouter-with-per-user-keys.md)).

## The framework check

The signed contract names one framework. Fixed code, never a model, checks at the start and the end of every stage that
everything the stage works with is for that framework (feature 012, slice 5). No setting or flag switches it off.

1. `GuardFrameworkMatches` (`internal/services/intake/framework_change_service_guards.go`) is the one check. It asks a
   person once when `config.json` names another framework, compares `spec.yaml`, and then compares the evidence.
2. The evidence comes in through `intake.FrameworkEvidenceSource`, because `intake` may not import `compile-target`.
   `compile-target/framework_evidence_source.go` reads it: research files, the build check of the design, the name of the
   compile target, the product itself and `deployment.json`.
3. `DetectFramework` (`compile-target/detect_framework.go`) reads the product folder. Every condition of a framework must
   hold: its label, the hash of the current spec, and the files and imports only that framework has.

| Who calls it | Stages |
|---|---|
| `NewFrameworkCheckedPhaseService`, around the phase service | every phase that starts, goes on or completes |
| the services of research, design, verify, acceptance and deploy | the steps that do not start or complete a phase themselves |
| `DeployService` | each deploy and each run of the live workflow |
| the tool `render_report` | the report, which also prints the saved checks of all stages |

- **A failed check stops the stage** with exit code 6. Nothing is repaired and no product file changes.
- **Missing proof is a failure** (`framework_not_proven`). Only a run of a product that was deployed before this check
  existed goes on without a label or a hash, with a warning; it stops when the product is for another framework.
- **A check that cannot be saved** stops the stage too (exit code 1), so the event log has every check that passed.
- **Every framework is tested directly.** Verify and simulate run the product in the framework the user picked. An
  n8n product reports `tested` only when its level-3 pinned-container check passed; otherwise the tested folder is
  empty and the result says `not checked` with the reason, never a pass.

## The event log

`.forge/runs/<run-id>/events.jsonl` is the record of what happened in a run: one JSON line per event, written while the
work goes on. An older top-level `.forge/events.jsonl` is still read and merged by `seq`. Every event goes through
`EventLogService`, the only writer (feature 012, slice 2).

| Field | Meaning |
|---|---|
| `at`, `run_id`, `type`, `data` | when, in which run, what, and its details |
| `schema_version` | 2. Forge still reads version 1, which has none of the three fields below. |
| `seq` | 1, 2, 3 … in the order of the lines. A log that began in version 1 starts at 1 with its first new event. |
| `phase` | the phase that was running; left out outside a phase |
| `elapsed_ms` | time since the first event of the same `run_id` |

| Type | Sent by | Says |
|---|---|---|
| `phase_started`, `phase_finished` | `NewEventEmittingPhaseService`, around the phase service | the phase; at the end also the time and `passed`, `failed` or `cancelled` |
| `progress` | research after each topic; build after each node; verify after each layer; simulation before and after its harness | how many parts are done |
| `model_call` | `NewEventEmittingJudgeAdapter`, around every judge; `RunHelperModel`, for every helper call of the core; `streamChatWithEvent`, for the chat's main calls and its own helper calls | role, provider, model, tokens, time, result and cost; `cost_usd` is null when nobody knows the cost; optional `error` (secrets removed, at most 500 characters), `finish_reason` and `generation_id` |
| `chat_tool` | the agent service, after every tool call of the chat, refused ones too | the tool, its arguments and a failure's text, both without secrets; of a good result only its length |
| `repair` | the fix loop, design, update and adopt | what is wrong, at most 200 characters, and which repair this is |
| `waiting_for_user` | `NewWaitingEventPrompter`, around the agent session's prompter; the agent service, for the time between two prompts (id `agent.prompt`) | the question, when the wait starts and when it ends |
| `framework_check` | `GuardFrameworkMatches`, at the start and the end of every stage | `stage`, `moment` (`start` or `end`), `expected`, `found`, `source` (the files that were compared) and `result`: `ok`, `warning`, `mismatch` or `not_proven` |
| `tool_limit` | tool budget of every agent role (S10) | role, tool, count, reason |

- **A lost event.** A failed write of a `progress`, `phase_…`, `repair`, `model_call` or `waiting_for_user` event stops
  nothing. A failed write of a run's own events, such as `run_finished` with its cost, still stops the phase.
- **Every phase ends.** A phase that a command or a tool call of the chat leaves open gets its `phase_finished` when that
  call ends (`PhaseRunReporter.EndRun`): `cancelled` after Ctrl-C or Esc, `failed` after another error. Only the event is
  added; `state.json` still says "running", so `forge resume` goes on with the phase. A phase that waits for the user at a
  gate is not over.
- **A phase can go on in a later process.** Which phase is open, and since when, is read from this file and not from
  memory. So a phase that waited at a gate, or whose process was killed, keeps its one `phase_started`, gets one
  `phase_finished` with the time since that start, and every event in between carries the phase. A service that finds its
  phase already running calls `PhaseService.ContinuePhase`: after a cancel that sends a new `phase_started`. When an
  earlier phase starts again, a later phase that is still open ends as `cancelled`.
- **The repairs of verify belong to verify.** The fix loop calls `PhaseRunReporter.KeepPhaseOpen`, so a failed try blocks
  the phase in `state.json` as always but does not end it here. The phase ends once, after the last try.
- **Secrets go first.** The event log removes secrets from a text before it shortens the text.
- **A half-written last line** (a process was killed while it wrote) costs only that line. The next event starts on its
  own line, and the numbers go on from the last readable event. The search for the open phases proves nothing, so
  it skips such a line and logs how many lines it skipped (`ListReadableEvents`). Readers that prove something are strict
  (`ListEvents`): the agent evals of verify and the bench scorecard. They stop with an error that names the line, because
  the lost event could be the one that fails the check. The error itself says to remove that line from `events.jsonl` and run the command again.
- **Two processes in one phase.** When two processes run the same phase and one of them is cancelled, the log ends the
  phase for both; `state.json` stays right.
- **A helper call is counted once.** A helper call of the core has a `run_finished` and a `model_call` event. Only
  `run_finished` adds to the cost.
- **A chat call has only its `model_call`** (provider `openrouter`), so that event adds its cost to the project, or its
  tokens when the cost is unknown. The footer and `/cost` hold the cost of the phases as well.
- **Codex has no price.** The event log counts the calls and tokens of Codex in `state.json`. `forge status` and `/cost`
  show them on their own line, and the phase lines of `forge new` next to the dollars, never as "$0.00". A scripted judge
  is free, so it adds nothing. A Codex call counts also when its event could not be written. Every change of `state.json`
  holds a lock on the `.forge` folder (`NewLockedPhaseService`), so parallel Forge processes lose no count and no cost.
- **The wait for the lock ends after 10 seconds** with `ErrProjectBusy` (exit code 4), which says what to do. A cost or a
  Codex call that cannot be saved then is not an error, because the model call is already paid: it waits in memory, and
  the next change of `state.json` in the same process saves it. A process that ends before that has it only in
  `events.jsonl`.
- **An update keeps every cost.** `forge update` installs an older copy of `state.json`, also when it goes back to the
  version before. It takes the costs and calls from the live file first, under the lock; the phases and gates are those
  of the installed version. A model call of the candidate counts in the live project at once (`NewCandidateCostRecorder`),
  so an update that fails or is aborted still shows what it cost. During an update, about 3 seconds have nothing
  deployed; after a kill in that window, `forge update --abort` restores the old version. Gates and phases changed by
  another process during an update are lost (only costs and calls are preserved).
- **One Forge window works at a time.** Starting or continuing a phase also takes a second lock, on `.forge/phase.lock`,
  and `EndRun` gives it back when the command or the tool call ends. A second window that starts a phase meanwhile gets
  `ErrProjectInUse` (exit code 4) at once and changes nothing; reading and chatting go on. The system frees the lock of a
  killed process. Phase deploy never needs this lock. `forge update` undeploys the live workflow and deploys again, also
  when it goes back to the old version, and a refusal in between would leave nothing deployed. The phase order still
  refuses a deploy while an earlier phase runs. The lock also does not cover the other steps of `forge update` (it builds
  in a candidate folder, and its install replaces the live files also while another window works) and steps that only
  record a decision or an end without starting or continuing a phase (feature 013, SE-3).
- **One Forge window has a chat open at a time.** The agent service saves the chat after each step through `ChatService`
  (`.forge/chats/<session id>.json`), which holds a lock on `<session id>.lock` until the chat is closed. A second window that
  goes on with the same chat gets `ErrChatInUse` (exit code 4). A failed save is logged once and never stops a turn
  (ADR 0009, amendment 2026-12-23).
- **The locks are Unix-only.** `state.json` uses an OS `flock` on `.forge`; on Windows there is **no lock** for
  `state.json`, for a phase or for a chat. A process refused with exit 5 may leave its phase open in the log until a later process continues or
  ends it. A person's own `uv`/`pip` configuration stays in force (D115); when packages land elsewhere, readiness says
  "not run" and names what is missing. `echo yes | forge -p` counts as a person (D114).
- **A `seq` can repeat** when two Forge processes write at the same moment. No reader sorts or filters by it.
- **Thinking text is never in the log**, only the number of thinking tokens. A text field named `thinking`,
  `thinking_text` or `reasoning` is removed before an event is stored or shown.
- **A long text is saved once.** An `assistant_text` or `tool_result` event keeps its cut `text` (8 192 characters plus
  `…[truncated]`) and a `text_hash`; the cleaned full text is saved at `.forge/runs/<run-id>/texts/<hash>.txt` by the
  event text repository. The sidecar sends the full text once as `full_text` when it was cut, up to 256 KiB; above
  that limit it sends `text_too_long: true` and no `full_text`. A text above the limit is not saved, and a failed
  save never stops the run. The hash is always the one Forge computed. A secret is removed before the text is cut and
  before the hash is taken, so it is in neither the event nor the file.
- **Heartbeat and status line.** After 15 silent seconds the chat screen, `forge -p` and a long internal command show
  the current label and elapsed time, then every 15 seconds. No heartbeat is shown while a question waits for the
  user: a terminal prompt pauses the command heartbeat until the answer, and `forge login` prints no heartbeat. The
  status line shows the phase, label, elapsed seconds and total cost (`Design      planning (12 s)      total
  $0.11`); an unknown cost says `unknown`, never `$0.00`.

### `forge exec --json`

Each line of its output has its own `seq`: the number of the line in this output. The event inside such a line has no
`seq`, `phase` or `elapsed_ms`, because the event log adds these when it writes `events.jsonl`. The two numbers count
different things, so do not compare them.

## How a cost is worked out

OpenRouter names the real cost of a call in its answer. Forge uses that cost, and a list price only for the tokens no
answer named a cost for. There is one lookup, one price calculation (`CostService.PriceUsage`)
and one pricer (feature 012, slices 1 and 1b).

```
sidecar usage (session_models = totals of the whole session, per model; reported_cost = what the answers named;
               helper_calls = ids of the calls the SDK made on its own, such as reading a page)
  → SidecarCoreAdapter → RunUsagePricer: run tokens = session totals − totals saved with the resumed session
  → GenerationCostReader: the real cost of every helper call, from OpenRouter's record of that id
  → run cost = reported cost + costs of the helper calls
               + list price of the other tokens × (reported cost / its list price, same model)
               + one fee per web search of a model that has other tokens
  → ModelPriceService: OpenRouter list, then the Claude list inside Forge
  → Usage{cost_usd, cost_source, session_cost_usd, session_cost_source} → run_finished event → build cost in state.json
```

- **The SDK's `total_cost_usd` is not used.** It has Claude prices only and adds up over a resumed session.
- **Real or estimate.** `openrouter_cost` is a run whose every token has a real cost. `openrouter_list_price` and
  `claude_list_price` are estimates, for example when the cost of a helper call could not be read. Every
  sum with one estimate in it is shown with "(estimate)".
- **A page read and a web search have a real cost too** (D50). The Agent SDK makes these calls on its own and shows them
  only in its telemetry. For one run, the sidecar is the receiver of that telemetry: a small server on 127.0.0.1 with a
  free port and a secret path. It keeps the generation id and the model of each helper call, and drops everything else.
  Forge then asks `GET /v1/generation?id=…`, at the address of the chat calls, what each one cost.
- **This waits at most 15 seconds**, and only after a run with helper calls: OpenRouter's record appears 6 to 11 seconds
  late. Forge says once that it waits, and Ctrl-C ends the wait at once. It asks for all missing records in turn, so one
  that never comes does not take the time of the others. After a lookup that ran out of time, the next ones wait at most
  2 seconds, until one succeeds again.
- **The run stays an estimate**, with its mark, when the cost of a helper call that was seen is not in the sum (no record
  in time, OpenRouter refuses, the record does not fit the tokens, the sidecar could not read the call), when Forge may
  not listen, and when the main answers name no cost. Such an estimate was mostly up to 6 percent too low, once 39.5 percent (D49).
- **Telemetry of the user or an administrator comes first** (D98). Forge starts no receiver when a telemetry variable or a
  proxy is set in one of the places the SDK's child process reads: the environment, managed settings (the file and the
  drop-in folder) and the user's global config (`~/.claude.json`). It also starts none when there are settings it cannot
  read for sure: a device policy, a broken or unreadable file, Windows and WSL. The saved copy of settings from a server is
  read in the same way (D100). With or without such a copy, Forge listens only when the child process has Forge's own
  address and key, because then the settings of a server do not reach it. So Forge never switches such telemetry on, sends it elsewhere or takes it
  away. The exact list is in
  [`sidecars/protocol/README.md`](../../sidecars/protocol/README.md).
- **A web search has a fee** on top of its tokens: the fee of the price list, or 0.007 USD for a model that uses
  OpenRouter's own search (D46). This fee is an estimate. A real cost contains the fee already.
- **The session has its own source**, the weakest one of its runs. One unknown run makes the session total unknown; a
  later run still has its own cost (D47).
- **A cost of 0** is "not reported", unless the model's list price is 0.
- **An early end keeps its cost.** A run stopped by its budget, a time-out or an abort sends the tokens and the cost
  counted so far. It is an estimate, because a call that was still running is missing.
- **Unknown is not free.** Without a price, without any token, or when the saved record of a resumed session is missing,
  `cost_source` is `unknown` and the cost is 0 in sums. `unknown_cost_tokens_known` marks a counted number, so a 0 then
  means that no token lacks a price; an older record without it counts all its tokens. The tokens are kept apart (`unknown_cost_tokens`) and shown as
  "unknown (N tokens)", or "unknown" when none were counted. The ship rule refuses a candidate whose cost is not known
  when the baseline's is.
- **The price list** is OpenRouter's public `GET /api/v1/models`: no key and no project data are sent. It is saved in
  `<FORGE_HOME or ~/.forge>/cache/model_prices.json`, downloaded at `forge login`, and again on the first turn of a
  session when it is older than 7 days. It also holds the context window and tool support of each model, and models without
  a price. A failed download is a warning and the old list stays.
- **Old costs** (`legacy_sdk`) stay in their own field and on their own line.
- **Generated workflows** have no price list: a span of a node that called a model has `cost_source: "unknown"`, `tokens`
  and `model_calls` (the tokens per model). Forge prices them when `forge monitor` and `forge logs` read the span, and
  when `forge verify` reads the events of an Agent SDK product. `forge monitor` limits the tokens of a model without a
  price to the budget divided by the price of the dearest model the workflow names, else of the login's model, else of
  the whole list.

## Where the main PRD components live

Unless noted, files are under `internal/`. Compile targets live in `compile-target/`.

| PRD component | Package(s) and files |
|---|---|
| Phase orchestrator (state machine) | `services/shared/phase_service.go`, `models/sharedmodels/project_state.go` |
| Pipeline (`forge new`, `resume`, `exec`) | `services/pipeline/pipeline_service.go`, `services/execution/exec_service.go` |
| Intent Contract / Workflow Spec | `models/intakemodels/intent_contract.go`, `models/designmodels/workflow_spec.go` |
| Intake and use policy | `services/intake/intake_service.go`, `services/intake/slot_engine.go`, `services/shared/use_policy_service.go` |
| Research, claims and gaps | `services/research/research_facet_service.go`, `services/research/quote_verifier_service.go`, `services/research/gap_service.go`, `services/monitor/claim_recheck_service.go` |
| L0 spec lint | `services/design/spec_lint_service.go`, one rule per file in `services/lintrules/` |
| CoreAdapter (agent SDK sidecars, scripted fake) | `types/adapters_core_adapters.go` (interface), `adapters/coreadapters/sidecar_core_adapter.go`, `adapters/scriptedadapters/scripted_core_adapter.go` |
| Compile targets | `compile-target/compile_service.go` (service + registry), `compile-target/template_renderer.go`, `compile-target/rendered_files.go`, `compile-target/definitions/`, `compile-target/typescript/target.go`, `compile-target/n8n/target.go`, `compile-target/agent-sdk/target.go`, `compile-target/python/target.go` |
| Verifier ladder L0–L4 | `services/verify/verify_service.go` (the ladder), `services/build/l1_runner_service.go` (L1), `services/build/edge_test_service.go` (L2), `services/simulate/simulation_service.go` (L3), `services/design/traceability_service.go` and `services/verify/holistic_judge_service.go` (L4), `services/verify/fix_loop_service.go` |
| Deploy and scheduler | `services/deploy/deploy_service.go`, `adapters/deployadapters/crontab_deployer.go`, `adapters/deployadapters/launchd_deployer.go`, `adapters/deployadapters/fake_deployer.go` |
| Monitors, versions, update | `services/monitor/monitor_service.go`, `services/deploy/version_service.go`, `services/monitor/update_service.go` |
| ForgeBench | `services/bench/bench_runner_service.go`, `services/bench/bench_scorecard_service.go`, `services/bench/bench_ab_service.go`, tasks in `assets/bench/tasks/` |
| Recipes | `repositories/intakerepositories/recipe_repository.go`, `services/intake/recipe_service.go`, `assets/recipes/` |
| Model provider and `forge login` (ADR 0008) | `services/shared/login_service.go`, `adapters/openrouteradapters/`, `repositories/sharedrepositories/credentials_repository.go`, `assets/typescript/runtime/openrouter.ts` |

The package homes are listed in `AGENTS.md` section 3 and in `05-architecture.md` section 2 of feature 002. The `plan` skill confirms them per feature.
