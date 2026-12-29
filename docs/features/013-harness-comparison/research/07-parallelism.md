# 07 Parallel execution

Compared: Forge, Codex, OpenCode (Go), Pi and the learning vault. The vault's OpenCode notes describe the newer
TypeScript OpenCode, so they are cited as "vault".

## In short

Forge has one good tool for parallel work, `shared.RunBounded`, and uses it in the right places. The forge agent runs
its own tool calls one after another, and I recommend keeping that. The real problem is one level lower: in deep
research, six researchers run "at once", but every page they read is downloaded on the single goroutine that also reads
all messages from the sidecar. One slow page therefore stops all six, and other tool calls are refused after 5 seconds.
A second bug makes a very short judge failure count as "three failures in a row", because three judge calls run at once.
The remaining findings are waiting time: LLM node evals, research questions and Python node tests run one at a time.

Three things were checked with small probes: the wait behind a slow page, the judge stop, and a data race in the web
fetcher. No model was called. All other times are calculated from limits in the code and are marked as such.

## How Forge works today

**Agent tool calls.** `runToolCalls` loops over the calls in order (`internal/services/agent/agent_service.go:475-489`).
The prompt also asks for "one tool at a time" (`internal/assets/agent/system_prompt.md:36`).

**Inside phases.** ADR 0005 allows goroutines, channels and `sync` only in listed places
(`docs/decisions/0005-bounded-concurrency.md:12-22`). The shared tool is `RunBounded`
(`internal/services/shared/parallel_runner.go:22`): a fixed number of workers, one error slot per task, and it waits for
every started task.

| Work | How it runs | Where |
|---|---|---|
| Research facets (deep research) | 6 at once | `internal/services/research/research_facet_service.go:744` |
| Quote judge batches | 3 at once | `internal/services/research/quote_verifier_service.go:485` |
| TypeScript node tests (L1) | 4 at once | `internal/services/build/l1_runner_service.go:275` |
| Python node tests (L1) | one by one | `internal/services/build/l1_runner_service_python.go:74-88` |
| Edge tests (L2) | one by one | `internal/services/build/edge_test_service.go:246-256`, `edge_test_service_python.go:80-93` |
| Focused research questions | one by one | `internal/services/research/focused_researcher_service.go:463-476` |
| LLM node eval cases and samples | one by one | `internal/services/verify/llm_eval_service.go:503-558` |
| Proof scenarios | one by one | `internal/services/simulate/proof_service.go:301` |
| Node builds, verify layers | one by one, on purpose | `internal/services/build/build_service.go`, `internal/services/verify/verify_service.go:310` |

**The sidecar.** One reader goroutine handles every line the sidecar sends (`internal/sidecar/reader.go:26-45`).
Requests from the sidecar are answered on that same goroutine (`reader.go:101-126`).

## How the others do it

| | Tool calls in one answer | What decides | Order of results |
|---|---|---|---|
| Forge | one by one | nothing to decide | call order |
| Codex | safe tools together, others alone | a flag per tool | call order |
| OpenCode (Go) | one by one | nothing to decide | call order |
| Pi | together, unless one tool is marked sequential | `executionMode` per tool | call order |
| Newer OpenCode (vault) | each call starts while the answer still streams | no limit | not checked |

- **Codex** uses one read/write lock per turn. A parallel-safe tool takes the read side, any other tool takes the write
  side and runs alone (`codex-rs/core/src/tools/parallel.rs:59`, `:220`, `:347`). Each running call is its own future,
  so the message loop is never the thing that waits (`codex-rs/core/src/session/turn.rs:3434`, drained at `:3266`).
- **OpenCode (Go)** loops in order and fills the remaining calls with a "canceled" result after a stop
  (`internal/llm/agent/agent.go:352-420`). Forge does the same.
- **Pi** checks all calls one by one first, runs them together, and stores results in call order
  (`packages/agent/src/agent-loop.ts:518-533`, `:592-660`).
- **Vault** warns that parallel tool calls took Codex months of follow-up fixes
  (`Failures/03-tools/parallel-tools-reveal-latent-bugs.md`). Its lesson is to check every piece of shared state first.
  PA-1 and PA-2 are that kind of problem.

## What Forge already does well

- `RunBounded` keeps every error, keeps the order and never leaves a worker behind.
- After Esc, every remaining tool call still gets a result, so the message history stays valid
  (`agent_service.go:479-487`).
- Event numbers are guarded by a lock, and `state.json` is guarded between processes (ADR 0005, amendments 2026-12-17).
- Two researchers that ask for the same page share one download, and a waiting one tries again if the first one failed
  (`internal/services/research/page_reader_service.go:81-113`).
- The shared web limit is counted before a call starts, so parallel calls cannot pass it together.

## Findings

### PA-1 One slow page stops all six researchers, and their tool calls are refused

*Bug. Impact medium, effort M, confidence high.*

**Problem.** `read_page` runs inside `handleToolCall`, on the sidecar's reader goroutine
(`internal/adapters/coreadapters/sidecar_core_adapter.go:741`, `:786`, called from `internal/sidecar/reader.go:134`).
Until the download ends, Forge reads nothing else: no events, no answers and no gate questions from any run. The
contract says these handlers "must be quick" (`internal/types/sidecar.go:23-24`, spec S09 D08). A page request may take
30 seconds, a new site first needs its `robots.txt`, and an unreadable page is followed by the next official links.

**What happens.** The TypeScript host waits 5 seconds for a gate answer and then refuses the tool call
(`sidecars/typescript/src/sidecar_host.ts:339-350`, `:401-404`). The Python host does the same
(`sidecars/python/forge_sidecar/host_services.py:58`). So while one page takes longer than 5 seconds, the other
researchers' tool calls are refused with "gate timeout after 5s". Forge later answers the old question anyway and counts
the call against the web limit, although it never ran.

**Measured.** With the real Go client and a fake host, a gate question sent 0.1 s after a 7 s tool call waited 6.9 s.

**Who notices.** People who ask for "deep research"; that is the only normal path with several runs in one sidecar
(`focused_researcher_service.go:133-138`). Page downloads there are really one at a time, not six.

**Reference.** Codex runs each tool call as its own future beside the message loop
(`codex-rs/core/src/session/turn.rs:3434`).

**Fix.**
1. Add one field to `types.Handlers`: `SlowRequestMethods []string`. The core adapter sets it to `tool.call`.
2. In `handleSidecarMessage`, answer a method from that list on its own goroutine. Everything else stays in order on the
   reader, so gate questions and events keep their order (needed by decision D149). `writeMessage` already has a lock.
3. Count these goroutines in a `sync.WaitGroup`, and wait for them after the sidecar has exited. The run's context already
   cancels them. Their number is limited by the runs and by the gate, which allows each call first.
4. **In the same change**, guard the `robots.txt` map with a mutex. `robotsAnswers` is a plain map
   (`internal/adapters/webadapters/web_fetcher.go:49`, `web_fetcher_robots.go:187-194`). It is safe today only because
   this bug makes all downloads wait for each other. A probe with six parallel fetches and `-race` reported a data race
   there. Without the mutex, step 2 could crash Forge with a concurrent map write.
5. Amend ADR 0005 (new goroutine in `internal/sidecar`) and S09 D07 and D08. This changes recorded decisions: D07 says
   that no other goroutine is started, and D08 says every request runs on the reader goroutine.

**Test.** In `tests/internal/sidecar`: a slow request handler blocks on a channel, a gate request sent after it is
answered before the slow one is released. In `tests/internal/adapters/webadapters`: parallel fetches of different hosts
pass with `-race`.

### PA-2 A very short judge failure stops the quote check for the whole run

*Bug. Impact medium, effort S, confidence high.*

**Problem.** The judge stops for the rest of the run after 3 failures in a row
(`internal/services/research/quote_verifier_service.go:45`, decisions D1710 and D1723 of feature 009). That rule was
written when calls ran one by one. Now 3 calls run at once (`quoteCheckWorkerLimit`) and share one counter (`:596-609`).
Three calls that fail in the same moment are one event, but count as three in a row.

**Measured.** A fake judge failed every call for the first 300 ms and then worked. Six runs of each size:

| Facts | Today: facts left unverified | With the fix below (six runs) |
|---|---|---|
| 20 (2 batches) | 0 in every run | 0 in every run |
| 60 (6 batches) | 10, 20, 60, 20, 60, 20 | 0 in every run |

The result depends on timing. In the worst case the judge got only 3 calls, and all 60 facts stayed unverified although
it worked again 0.3 seconds later.

**Consequence.** One short rate limit or network problem leaves correct facts "unverified", and the user cannot see that
a second try would have worked. It needs 3 or more batches, so more than 20 facts for the judge. That is realistic for
deep research, where each topic may return 20 claims (`research_facet_service.go:32`).

**Reference.** Pi keeps the outcome of each parallel call apart and combines them afterwards, in call order
(`packages/agent/src/agent-loop.ts:592-660`).

**Fix.** Count only failures of calls that **started after** the last counted failure. In `askJudgeBatchItems` and
`retryJudgeBatchItems`, read the current failure count before each call and pass it to `recordJudgeCall`. If the count
has already risen above that number, another call reported the same outage, so do not add one. This is a small change
under the lock that already exists. The rule "stop after 3 in a row" stays as decided; only what "in a row" means for
parallel calls becomes exact. I tried this on a copy outside the repo: the existing `VerifyClaims` and `Slice13` tests
passed with it.

**Test.** Judge that fails its first three simultaneous calls and then succeeds, 60 facts: all are verified. The existing
`TestVerifyClaimsStopsAskingTheJudgeAfterThreeFailuresInARow` must still pass.

### PA-3 LLM node evals run up to 90 samples one after another

*Performance. Impact medium, effort M, confidence medium.*

**Problem.** `runEveryCase` and `runCaseSamples` are two plain loops (`internal/services/verify/llm_eval_service.go:503-558`).
A node can have 12 golden cases plus 6 adversarial cases, with 5 samples each (`:35-37`). That is up to 90 samples per
LLM node. Each sample starts one product process and then makes one judge call.

**Consequence.** Calculated, not measured: if one sample takes 10 seconds, a full set is 15 minutes for one node.
`forge verify` waits for all of it. The samples do not depend on each other.

**Reference.** Forge's own quote judge already runs 3 judge calls at once (`quote_verifier_service.go:485`). Codex runs
independent safe calls together (`codex-rs/core/src/tools/parallel.rs:347`).

**This partly reverses recorded decisions.** S40 D13 says samples run one after another inside a node
(`docs/features/002-forge-v1/specs/S40-llm-node-evals.md:67`). S54 D17 keeps the ladder serial but allows a layer
service to fan out inside itself under its own spec (`S54-verify-ladder.md:73`). So S40 D13 needs a new decision, and
S54 D17 can stay.

**Fix.** Run **cases** through `RunBounded` with 3 workers; keep the samples of one case in order. Each case already has
its own case file. `judgeSample` changes shared totals without a lock (`:770-773`), so give each case its own small totals
struct and add them up in case order after `RunBounded` returns. Before the change, confirm that Python samples may share
the folder `.forge/evals/<node>/run`; if not, use one folder per case.

**Test.** Fake runner that records how many calls are active: more than 1 and at most 3. Results, costs and case order are
the same as today. Must pass with `-race`.

### PA-4 One slow research question can use the time of all the others

*Reliability. Impact medium, effort S, confidence high.*

**Problem.** Up to five questions share 120 seconds and run in order (`focused_researcher_service.go:37`, `:463-476`).
The limit for a single question is 2 minutes (`:34`), which is the whole budget. The limit per question therefore never
helps.

**Consequence.** If question 1 hangs, questions 2 to 5 are never asked and are saved as `unknown` (`:483-484`). Must-have
questions then go to the user, who has to answer something Forge could have looked up. This is the normal research path.

**Reference.** The spec already allows "at most 2 at the same time"
(`docs/features/012-harness-quality/specs/S10-right-tools-few-steps.md:187`), so no decision is reversed.

**Fix.** Start with the small step, without goroutines: give each question a fair share, which is the remaining time
divided by the questions still open, but at least 30 seconds. A fast question leaves its time to the later ones. Only if
real runs still end with unanswered questions, run 2 at once with `RunBounded`. That needs PA-1 first, because the two
questions would share one sidecar reader.

**Test.** Fake core that hangs on question 1, total limit of a few hundred milliseconds (the minimum share must be a
setting for tests): question 1 is `unknown` and questions 2 and 3 are answered.

### PA-5 Python node tests run one by one, TypeScript node tests four at once

*Performance. Impact low, effort S, confidence high.*

**Problem.** The same step has two speeds. TypeScript uses `RunBounded` with 4 workers (`l1_runner_service.go:264-287`).
Python uses a plain loop and starts one `main.py --test-node <id>` process per node (`l1_runner_service_python.go:74-88`).
I found no recorded reason.

**Consequence.** Every verify of a Python product (python, crewai, langgraph) pays the start time of Python and its
framework once per node, in a row. How long that is was not measured.

**Reference.** ADR 0005 names this case: "per-node checks are too slow if run one after another"
(`docs/decisions/0005-bounded-concurrency.md:9`).

**Fix.** Build one task per node and call `RunBounded` with `service.WorkerLimit()`, exactly as `runNodeTestFiles` does.
It is safe: the Python node tests load their files, run in memory and refuse writes
(`internal/assets/python/project/common/forge_runtime/node_cases.py:68-73`, `:246`).

**Test.** Fake Python runner with a lock that records the number of active calls: more than 1, at most 4, results in node
order. The fake in `python_l1_l2_test.go` needs a mutex.

### PA-6 The list of allowed concurrency in ADR 0005 is out of date

*Maintainability. Impact low, effort S, confidence high.*

**Problem.** The ADR says a reviewer rejects any use that is not listed. These uses are in the code but not in the ADR:
`page_reader_service.go:39`, `:101`, `:306`, `:409` (mutexes and done channels), `shared/tool_budget.go:60`, `:128`,
`shared/thinking_limits.go:170`, `:186`, `:261`, `:275` (mutexes and `time.AfterFunc`, which runs on its own goroutine),
`adapters/eventadapters/jsonl_event_sink.go:31` and
`repositories/sharedrepositories/forge_gitignore.go:18` (a global mutex). I saw no bug in them.

**Consequence.** The list can no longer be used to review new code. PA-1 shows why that matters: a
slow tool on the reader goroutine and an unguarded map are what such a review should catch.

**Reference.** Codex keeps this knowledge in code: each tool states whether it is parallel-safe
(`codex-rs/core/src/tools/parallel.rs:220`).

**Fix.** One amendment that lists these places, together with the one for PA-1. Add a test that searches production code
for `sync.`, `make(chan`, `go ` statements and `time.AfterFunc`, and compares the file names with a fixed list.

**Test.** That test is the check: it fails when a new file uses concurrency without being added to the list.

**Suggested order:** PA-1 and PA-2 first (bugs), then PA-4, PA-5, PA-3. PA-6 goes with PA-1.

## Does not apply

- **Parallel read-only tools in the agent.** Codex and Pi do this, but their tools include slow commands and network
  calls. Forge's read-only agent tools read small local files. The gain is small, and the serial loop avoids the
  ordering, approval and cancel problems the vault describes.
- **Parallel node builds.** Later nodes use examples from earlier ones, and the build stops at the first failure before
  it pays for more model calls.
- **Parallel verify layers.** A layer only runs when the required ones below it passed. This saves money.
- **n8n proof scenarios in parallel.** They share one container.
- **A lock per edited file.** The agent never runs two writes at the same time.

## Open questions

- **Proof scenarios.** Eight product processes run in a row (`proof_service.go:301`). Python and TypeScript cases use
  their own temporary folders, so they look independent. The total time was not measured. If it is long, run the first
  one alone, because a "not done" result skips the rest, and then the others with `RunBounded`.
- **Edge tests (L2)** run in a row for both languages. The Python ones use their own temporary folder. Whether the
  TypeScript ones share a folder was not checked.
- **"One tool at a time" in the agent prompt.** It may cost extra model calls when several files must be read. Asking for
  several reads in one answer needs no parallel code. This was not measured.
- **Two page reads in one answer.** I did not confirm whether the Agent SDK sends them to Forge at the same time. If it
  does, PA-1 also affects normal research with a single run.
- **Page downloads in the quote check** run one by one inside the same 3-minute limit as the judge. Pages read with
  `read_page` are already saved, so this matters only when the SDK's own web tools were used. How often is unknown.
- **A panic inside `RunBounded`** ends the whole process. I found no case that causes one.
