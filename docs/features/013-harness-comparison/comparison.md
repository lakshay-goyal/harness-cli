# 013 · Forge compared with Codex, OpenCode and Pi

> The list of changes is in [`backlog.md`](backlog.md). The evidence, with file and line, is in [`research/`](research/).

## In short

Forge is not a general coding agent. It is a pipeline with a chat in front of it, and that shows in the results.

- **Forge is ahead where Go code decides.** Phases need proof, a helper agent cannot give itself more rights, a cost that
  is not known is never shown as $0, and the chat has no shell.
- **Forge is behind where a long chat meets the real world.** Cut answers, short network failures, silent streams, lost
  error details, a chat that is not saved, and scripts that see success after a failure.
- **Most fixes are small.** They fit the files that exist. No finding asks for a new design of Forge.

Four problems deserve attention first, because they can hurt a person without any sign:

1. A block labelled "read" can send a POST, and no safety rule sees it (SA-1).
2. After ten more chats, cleanup deletes the only copy of paid research (SE-1).
3. An Enter meant for the prompt box can sign a contract (TU-1).
4. A password typed as an answer is saved in plain text in the project (SI-1).

## What was compared

24 readers each took one topic and read the source code of Forge, Codex, OpenCode and Pi, plus the owner's notes on harness
failures ("the vault", the `harness-learning` folder). Four skeptics then checked 143 findings. They confirmed 132, called 11
partly right and refuted none as a whole.

Keep these limits in mind:

- **OpenCode here is the older Go version.** The vault also describes a newer TypeScript version, which is better in places.
- **This is a reading of code, not a race.** Nobody ran the four products on the same task. Many findings were tried with
  small test programs, but no paid model was called.
- **Frequency is mostly unknown.** The reports show what happens, not how often it happens.
- **Topic 22 (testing) was checked later, by one more reader.** Eight of its nine findings held, one held in part.
- **The scorecard shows Forge before the work of this feature.** The backlog says what was built since then.

## Scorecard

The words are a judgement from the reports, not a measurement: **strong**, **good**, **mixed**, **weak**. "Not compared"
means that the report did not look at it closely enough.

| Topic | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| [01 Agent loop](research/01-agent-loop.md) | **Mixed.** Step cap and repeated-failure guard, but a cut answer counts as finished | **Strong.** Retries streams, tells the model about an interrupt, takes corrections during a turn | **Mixed.** Simple loop, no limits, refuses input while busy | **Strong.** Refuses cut tool calls, takes corrections and follow-ups |
| [02 Model streaming](research/02-model-streaming.md) | **Mixed.** Refuses a stream without an ending, but ignores why the model stopped and never times out | **Strong.** Typed errors and an idle limit for each event | **Weak.** Accepts a cut stream as success | **Strong.** Maps every stop reason, has an idle limit |
| [03 Retries and errors](research/03-retries-and-errors.md) | **Weak.** Two short retries that miss many failures, and raw JSON on the screen | **Strong.** One table decides per error, reads `Retry-After`, shows the wait | **Mixed.** Reads `Retry-After`, but retries only 429 and 500 | **Strong.** Knows OpenRouter's errors and recovers from a full context |
| [04 Tool design](research/04-tool-design.md) | **Good.** Clear task tools and useful errors, but unknown arguments are ignored | **Good.** Newer tools refuse unknown fields | **Mixed.** Good descriptions, lenient reading of arguments | **Strong.** Checks and repairs arguments, then names each problem |
| [05 Tool output](research/05-tool-output.md) | **Mixed.** Good file results, but a failed phase loses its details | **Strong.** Keeps head and tail, and the output of a failed command | **Good.** Keeps the output of a failed command, can split a character | **Strong.** Saves the full output and names the file |
| [06 File tools](research/06-file-tools.md) | **Mixed.** Very safe, but can say "no matches" when that is false | **Good.** Uses `rg` through the shell inside a sandbox | **Mixed.** Clear size errors, but reads any absolute path | **Good.** Accurate reads and path patterns, no limit to the project |
| [07 Parallel work](research/07-parallelism.md) | **Good.** Bounded workers and safe order, but one slow page blocks all researchers | **Strong.** Each tool says whether it may run in parallel | **Good.** One by one, simple and safe | **Good.** Parallel tools with results in order |
| [08 System prompts](research/08-system-prompt.md) | **Mixed.** Strong on data safety, but some prompts disagree with the code | **Good.** One prompt per model family, facts in separate messages | **Mixed.** Two versions, with the date inside | **Strong.** Built from the chosen tools, without repeats |
| [09 Compaction](research/09-compaction.md) | **Good.** Moves old results to files first, but cuts the earlier summary | **Good.** Knows each model's window and keeps recent messages word for word | **Mixed.** Checks only after a finished answer | **Strong.** Updates the earlier summary and carries file lists over |
| [10 Prompt caching](research/10-prompt-caching.md) | **Mixed.** Very stable prompt, but never asks for a cache on Anthropic models | **Strong.** Cache key per session, shows cached tokens | **Mixed.** Asks for the cache, but the date and tool order change the prompt | **Strong.** Cache marks and a session id for OpenRouter |
| [11 Cost and budgets](research/11-cost-and-budgets.md) | **Mixed.** Most honest price of one run, but the total leaves out the phases | **Good.** One token budget for the whole tree of agents, no prices | **Good.** Adds the cost of a child, from a fixed price table | **Strong.** Real cost, and a total with every entry |
| [12 Safety and permissions](research/12-safety-permissions.md) | **Mixed.** No shell and exact approvals, but built code runs without a sandbox | **Strong.** Operating-system sandbox and no network by default | **Weak.** No sandbox, and approves everything without a screen | **Weak.** No sandbox and no questions, and says so openly |
| [13 Secrets and injection](research/13-secrets-and-injection.md) | **Good.** One scanner for almost every output, with a few gaps | **Good.** Keyring, secret answers shown as dots, labelled sources | **Weak.** Readable key file, no redaction found | **Mixed.** Safe key file, injection is declared out of scope |
| [14 Saving and resuming](research/14-session-persistence.md) | **Mixed.** Saves the project very well, the chat not at all | **Strong.** Saves as it goes, one writer, resume from scripts too | **Good.** Database, prompt saved before the call | **Strong.** Saves early, repairs a broken file, resumes with settings |
| [15 Memory](research/15-memory.md) | **Good.** Short editable notes the person approves, but plain notes are ignored | **Strong.** Background job, redaction first, labelled sources | **Weak.** Only instruction files | **Weak.** Only instruction files |
| [16 Helper agents](research/16-subagents-and-roles.md) | **Good.** Fixed task, tools and answer shape, but a failed researcher looks like "not found" | **Good.** Depth limit, and failures come back with a next step | **Mixed.** Read-only child, its cost is added | **Mixed.** Only an example extension, but failures are clear |
| [17 Helper processes](research/17-sidecar-and-processes.md) | **Mixed.** Clean start and stop, but a dead helper is never replaced | **Strong.** Careful clean-up of the whole group | **Mixed.** Kills only the direct child | **Strong.** Reconnects on the next call and shows the last error lines |
| [18 Screen](research/18-tui.md) | **Mixed.** Right design with scrollback, weak at questions, drafts and long answers | **Strong.** Waits while the person types, prints finished lines | **Good.** Full screen with its own scrolling | **Strong.** Keeps drafts, the box grows |
| [19 Scripts and command line](research/19-headless-and-cli.md) | **Weak.** Good exit codes, but failed work can exit 0 and all output is mixed | **Strong.** Clean answer on stdout, JSON events, clear refusals | **Mixed.** JSON result, but approves everything | **Strong.** Text, JSON and RPC modes |
| [20 Logs and diagnosis](research/20-observability.md) | **Mixed.** Phases are recorded well, the chat's tool calls are not | **Strong.** Saves every call, `/feedback` and `doctor` | **Good.** Every message in a database, a logs page | **Strong.** Reasons, crash records, bug report as a zip |
| [21 Settings and models](research/21-config-models-extensibility.md) | **Mixed.** Careful prices, but unknown models pass in silence | **Strong.** Facts per model, warns about unknown ones | **Good.** Refuses unknown models, list is fixed in code | **Strong.** Live list with window and tool support |
| [22 Tests and evaluation](research/22-testing-and-evals.md) | **Good.** Many tests and a fair bench, but the chat agent is not benched | **Strong.** Checks each faked request, draws the real screen | **Weak.** Four small test files, none for the loop | **Strong.** One session test kit and paired evaluations |
| [23 Pipeline quality](research/23-pipeline-quality.md) | **Good.** "Done" needs proof in code, but repair of common mistakes is weak | **Mixed.** Asks for proof in the prompt only | **Mixed.** Shows real errors after an edit, no proof needed | **Mixed.** Clear tool errors, the model decides when it is done |
| [24 Speed of the Go code](research/24-go-performance.md) | **Good.** Fast, with one slow path in old projects | Not compared | Not compared | Not compared |

## Where Forge is ahead

- **Proof before "done".** Gates are checked in code, "not checked" never counts as passed, and a design must cover every
  requirement. In the other three the model decides, or the prompt asks for evidence.
- **Helper agents cannot misbehave in the usual ways.** Go code starts each one with a fixed task, tool list and answer
  shape. They cannot start more agents, change files as a reviewer, or raise their own rights.
- **The most dangerous tools do not exist.** The chat has no shell, no write tool and no deploy tool. Approvals belong to
  the exact content that will be sent.
- **Honest money.** Real billed cost first, estimates marked, unknown never shown as $0.
- **Finished work survives.** Research is saved part by part, and a phase can start again after a crash. A general coding
  agent has nothing like this.
- **Old results are moved to files before anything is lost.** None of the three does this at compaction.
- **Limits in the loop.** Forge has a step cap and stops a tool that keeps failing. The others have neither.

## Where Forge is behind

| Gap | Who does it better | Main ids |
|---|---|---|
| A cut, empty, silent or broken answer is not handled | Codex, Pi | AL-1, AL-3, RE-1 |
| Error messages do not say what to do, and failed phases lose their reasons | Codex, Pi | RE-5, TO-1, PQ-1, SR-1 |
| Code written by a model runs without a sandbox | Codex | SA-2, SI-6 |
| Scripts cannot trust the exit code or the output | Codex, Pi | HE-1, HE-2, HE-5 |
| The conversation cannot be saved or continued | all three | SE-2 |
| The total cost leaves out the phases | OpenCode, Pi | CB-1, CB-4 |
| Models are not known by window or tool support | all three | CO-3, CF-4 |
| The screen is weak with questions, drafts and long texts | Codex, Pi | TU-1, TU-2, TU-3, TU-5 |
| After a crash the helper is not started again | Pi | RE-6 |

## Lessons from the vault that matter most

The vault holds failures that real harnesses had. These explain most of the backlog. Paths are inside the vault's
`Failures/` folder.

| Lesson | Vault note | What it means for Forge |
|---|---|---|
| Never run tool calls from a cut answer | `01-loop/length-truncated-tool-calls-executed` | Forge does it today (AL-1) |
| A stream needs a limit on silence, not only on the start | `02-model-interface/stream-stall-without-header-timeout` | `forge -p` can hang for ever (AL-3) |
| Tell the model that the person stopped it | `01-loop/interrupted-turn-invisible-to-model` | After Esc the old request still stands (AL-4) |
| An unclear tool error makes the model guess and repeat | `03-tools/ambiguous-tool-error-causes-retry-loop` | A failed simulation says only a number (TD-1) |
| A tool must not state something false | `03-tools/tool-result-misreports-facts` | "No matches" for a file that was skipped (FT-1, TD-2) |
| A failed helper must not look like a success | `09-subagents/subagent-error-reported-as-success` | "Not found" when the account is empty (SR-1) |
| Changing old messages throws the cache away | `06-caching/ephemeral-history-rewrite-busts-cache` | Compaction should wait until it is worth it (PC-3) |
| Replacing text in a prompt fails in silence | `04-prompting/anchor-based-prompt-injection-silently-fails` | The Python builder prompt works this way (SP-5) |
| A guard on one path is passed by another path | `07-safety/secret-guard-bypassed-by-other-tools` | One place skips a secret, the other saves it (SI-1, SI-4) |
| Cost is easy to count twice or to lose | `02-model-interface/usage-double-counting` | `summary.json` does both (CB-4) |
| The first prompt is the most expensive thing to lose | `08-state/session-lost-before-first-response` | The chat is only in memory (SE-2) |
| Parallel work shows every hidden shared state | `03-tools/parallel-tools-reveal-latent-bugs` | Fix the shared state before adding workers (PA-1, PA-2, PA-3) |

## What not to copy

- **A shell and general extensions in the chat.** They would remove the safety Forge gains by not having them.
- **Running the chat's own tools in parallel.** Forge's tools are few and local, and one by one is simple and safe.
- **OpenCode's approval of everything without a screen**, and its acceptance of a cut stream.
- **Codex's memory with a database and a merging agent.** Short files that a person can read fit Forge better.
- **General coding benchmarks.** Forge's own bench tasks measure the right thing.

## What happens next

- [`backlog.md`](backlog.md) holds every finding after merging, with the corrections of the skeptics.
- The confirmed items of high and medium impact are split into two waves of seven work packages.
- Five items changed a recorded decision and waited for the owner, who said yes on 2026-12-23: retrying after the model started
  to think (AL-2), the model behind `tier:fast` (CF-1, CF-2), paying twice for a long valid answer (PQ-3), restarting a crashed
  helper (RE-6) and saving the chat (SE-2). All are built.
