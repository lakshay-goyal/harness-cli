# 013 · Backlog: what to change in Forge

> Built from the 24 reports in [`research/`](research/). Four skeptics checked 143 findings; duplicates are merged here.
> Overview and scorecard: [`comparison.md`](comparison.md).

## How to read this

- **Order.** High impact first, then medium with small effort, then medium with more effort, then low. Inside a group the
  order is a judgement: what a person notices most, for the least work, comes first.
- **Impact** is the value after the check, not the first claim. When two merged findings had different values, the higher
  one is used.
- **Effort:** S is small, M is medium, L is large.
- **Checker:** *confirmed* means a skeptic read the code or ran a probe and agreed. *Partly* means that a part of the claim
  did not hold; the text below already uses the corrected version.
- **Plan.** *Wave 1* and *wave 2* name the work package. *Deferred* gives the reason; most deferred items need a yes from
  the owner, because they change a recorded decision. *Later* means low impact.
- **Files:** a name without a folder is in the same folder as the file before it, or is a well-known file:
  `chat_client.go`, `chat_response_builder.go` and `model_price_fetcher.go` are in `internal/adapters/openrouteradapters/`,
  and `session_*.go` in `internal/cli/agentcommands/`.
- **Status** (added on 2026-12-23, after the work) says what was built. In the tables below, *built* stands in the plan column.
- The evidence with file and line is in the report of the topic. Search for the id there.


## High impact

### 1. `http.read` can send a POST, but every safety rule treats it as a read

**SA-1** · impact high · effort S · checker: confirmed · wave 2 · product-sandbox

- **Problem:** The block accepts `method: POST` with a body, and its effect is fixed as `read`. So a POST needs no approval, no send-once key and no declared host, and a simulation really sends it. The n8n writer sends the POST but drops the body.
- **Fix, as corrected:** Allow only GET: remove POST and the body from the block settings, and refuse any other method in the writers and both runtimes. Saved specs that use POST will now fail the spec check, so that problem needs a `how_to_fix` line and a decision entry.
- **Files:** internal/assets/blocks/http.read/block.json, internal/assets/typescript/runtime/blocks.ts, internal/assets/python/project/common/forge_runtime/blocks.py, compile-target/blocks/n8n_writer.go
- **Test:** POST is refused by the settings check, by every writer and by both runtimes before any fetch. No block with effect `read` lists a method other than GET.
- **Status:** built.

### 2. A password typed as an answer is saved in plain text

**SI-1** · impact high · effort S · checker: confirmed · wave 1 · stage-tool-results

- **Problem:** `ask_user` skips saving an answer to a credential question, but the wrapper around the prompter records every answer in `.forge/config.json` (mode 0644, not in `.gitignore`). The agent is told to read that file first.
- **Fix, as corrected:** In `ConfigPrompter.Ask`, skip only the record, never the answer, when the question asks for a credential or the value matches a key pattern. Do not use the entropy rule. Losing a harmless record now and then is acceptable.
- **Files:** internal/services/shared/config_prompter.go, internal/services/intake/intake_service_guards.go, internal/services/agent/agent_tools.go
- **Test:** A token question, and a harmless question answered with `xoxb-...`, both leave the value out of `config.json`. A Google Sheets link is still recorded.
- **Status:** built.

### 3. A question that opens while the person types can be answered by accident

**TU-1** · impact high · effort S · checker: confirmed · wave 1 · chat-screen

- **Problem:** The prompt box takes text during a turn. When a question opens, the next Enter answers it, and the cursor starts on the recommended choice. For signing that is yes.
- **Fix, as corrected:** Remember when a key was last typed in the box. If the question opened less than one second later, ignore keys until it has been open for one second, and say why. Esc and Ctrl-C always work. Compare clock times; no timer.
- **Files:** internal/cli/agentcommands/session_keys.go, session_model.go, session_question.go
- **Test:** With a fake clock: no reply at once, a reply two seconds later, and an immediate reply when nothing was being typed.
- **Status:** built.

### 4. After ten more chats, cleanup deletes the only copy of the research and design files

**SE-1** · impact high · effort S · checker: confirmed · wave 1 · secrets-and-stored-data

- **Problem:** Every chat is its own run, and cleanup deletes `work/` of runs older than the last ten. Readers still fall back to those old folders. After the tenth later chat the claims are gone and no error is shown.
- **Fix, as corrected:** Walk the runs in the order the readers use (`ListRunIDs`). Delete an old work file only when a newer run has the same relative path. `outputs/` can go as today. This refines S08-036 and D134; record it.
- **Files:** internal/services/shared/run_cleanup_service.go, internal/repositories/sharedrepositories/run_summary_repository.go
- **Test:** Claims in run 1 and 11 later runs with only a summary: the claim is still found. Claims in runs 1 and 5: only the copy in run 1 is deleted.
- **Status:** built.

### 5. A Google Sheets link is taken for a secret, so the simulation fails after a paid build

**SI-3** · impact high · effort S · checker: confirmed · wave 1 · secrets-and-stored-data

- **Problem:** The entropy rule matches the long id in Sheets and Drive links. In a test 9,997 of 20,000 random ids were flagged. The product check then stops with 'holds a secret-like value' and names nothing.
- **Fix, as corrected:** Before the entropy rule, skip an id that follows `docs.google.com/<kind>/d/`, `drive.google.com/file/d/` or `drive.google.com/drive/folders/`. Name the rule and the line in the product check message. Such ids will then also stay visible in logs, which is acceptable.
- **Files:** internal/services/shared/secret_scanner.go, internal/services/simulate/product_check.go, internal/services/simulate/n8n_check.go
- **Test:** A Sheets link is not flagged, the same id after `token=` still is, and the product check passes for a sheet link.
- **Status:** built.

### 6. When the researcher cannot run, research says 'not found' and asks the person

**SR-1** · impact high · effort S · checker: confirmed · wave 2 · research-and-role-runs

- **Problem:** No credit, a refused key or a crashed helper all become the answer 'unknown'. Nothing is logged or returned.
- **Fix, as corrected:** Keep 'unknown' only for a reached limit: the thinking limit, the question's own deadline, or the turn limit (S10 and a test need the last one). Log and return every other error. A cancelled context keeps its own path.
- **Files:** internal/services/research/focused_researcher_service.go, internal/services/research/open_questions_service.go
- **Test:** A core that returns a 402 error: that error comes back and no question is asked. A core that hits the time limit: 'unknown' and no error.
- **Status:** built.

### 7. Most short provider failures end the turn at the first try

**AL-2, MS-3, RE-1** · impact high · effort S · checker: confirmed · wave 1 · model-call-endings

- **Problem:** An error inside the stream loses its code and is never retried. Neither is a stream that ends early, a refused connection, a DNS failure or HTTP 520 to 529. A failure after the first reasoning piece is not retried either, and with the default effort reasoning comes first.
- **Fix, as corrected:** Keep the code in `ChatStreamError` (it can be a number or a string) and mark an early end with its own field. Retry only when a transient code or that field is set, because the same error type is used for an unsafe address. Also retry DNS errors, refused connections, EOF and every 5xx except 501. Retrying after reasoning contradicts D167 (4), so it waits for a decision.
- **Files:** internal/adapters/openrouteradapters/chat_client.go, chat_response_builder.go, internal/services/agent/agent_service_guards.go
- **Test:** A stream error 429 and 502, an early end, a refused connection and HTTP 529 each succeed on the second call. A stream error 400, and a 502 after answer text, make one call.
- **Status:** built, after the owner said yes on 2026-12-23.

### 8. A failed phase tells the agent almost nothing

**TD-1, TO-1** · impact high · effort M · checker: confirmed · wave 1 · stage-tool-results; the error comparison in wave 2

- **Problem:** The phase services return a result together with the error, but the toolbox drops the result. For a failed simulation the model sees only a run id and a count. The new run id also hides repeats from the same-error stop rule.
- **Fix, as corrected:** Return the error line followed by the short result, still marked as an error, with the size limit applied to both. For a simulation list up to five failed checks and the path of `result.json`. Keep `run_id` in the success result, because `collect_acceptance` needs it. Keep the original exit code and error code. The text used to compare two errors must not hold a run id or a report path.
- **Files:** internal/services/agent/agent_toolbox.go, internal/services/agent/agent_tools.go, internal/services/agent/agent_service.go, internal/types/services_agent.go
- **Test:** A fake run with a failed SC2: the result is an error and holds SC2, its message and the file path. The same for a blocked verify and a failed build.
- **Status:** built.

### 9. A valid long answer is paid for twice and the good first answer is thrown away

**PQ-3** · impact high · effort S · checker: confirmed · built after the owner said yes

- **Problem:** Every structured answer over 1,500 tokens is asked for again as 'the shortest complete answer', in one turn, and the second answer wins. A research topic can lose its quoted claims this way.
- **Fix, as corrected:** Keep a complete valid answer and only log its length. This changes how slice 30 built rule 6 of S07 step 7, so the owner must decide first.
- **Files:** internal/services/shared/helper_model_call.go, internal/services/shared/prompt_limits.go
- **Test:** One valid answer of 2,000 tokens gives one paid call, and exactly this answer is returned.
- **Status:** built, after the owner said yes on 2026-12-23.

### 10. The build does not recognise a wrong value or a syntax error, so it may stop instead of repairing

**PQ-1** · impact high · effort M · checker: confirmed · wave 1 · build-repair

- **Problem:** Forge picks the cause from the shortest line of the failure, which is `{` for a wrong value. A syntax error in `body.ts` arrives only as 'test failed'. A small model then has to guess the cause.
- **Fix, as corrected:** Classify a failed case with valid inputs as code. Accept both the file name and the full path in the crash rule. After a crash, run the test file once without `--test` and keep the first error lines. A crash in the step's own body is a failure, not infrastructure; a missing npm package or Forge runtime file stays environment. Decode `&quot;` in the message.
- **Files:** internal/services/build/failure_cause.go, cause_chooser.go, l1_runner_service_test_file_runner.go, internal/assets/typescript/tests/nodes/support/, forge_runtime/node_cases.py
- **Test:** With real node, a wrong value and a syntax error each get one repair without a cause call, and the builder prompt holds the real error text.
- **Status:** built.

### 11. A step that passes alone but breaks the whole workflow blocks every later build

**PQ-2** · impact high · effort M · checker: confirmed · wave 1 · build-repair

- **Problem:** The body is saved as good before the whole workflow runs. When that run fails there is no repair, and every later build reuses the body and fails at the same place. The phase stays 'running' without a reason.
- **Fix, as corrected:** Name the failed step in the typed error. If it is the step just built, use the normal body repair within the limits of 2 and 6. Give the builder the sample input too, because the sample data is invented and may itself be wrong. If it still fails, block the phase with the reason, name the sample as a possible cause, and remove the marker so the next build writes the step again.
- **Files:** internal/services/build/whole_workflow_sample.go, build_service.go, build_repair.go, python_build_strategy.go, agent_sdk_build_strategy.go, internal/apperrors/builderrors/build_errors.go
- **Test:** One failure: one repair and a passed build. Always failing: blocked after two repairs, and the next build asks the builder again. The same for Python.
- **Status:** built.

### 12. The chat's 'total' leaves out the cost of every phase

**CB-1** · impact high · effort M · checker: confirmed · wave 2 · costs-and-live-answer

- **Problem:** The status line and `/cost` count only the chat model. A $3.00 build after a $0.02 chat call shows as $0.02. Chat calls also never reach the project's build cost.
- **Fix, as corrected:** Send each `run_finished` cost to the screen and show the sum, with estimate and unknown marks. Ignore the core's `model_call` so nothing counts twice. `/cost` prints one line for the chat and one per phase. In the event log, add chat calls (provider openrouter) to the project total.
- **Files:** internal/cli/agentcommands/session_bridge.go, session_model.go, internal/commands/cost_command.go, internal/types, internal/services/shared/event_log_service.go
- **Test:** $0.02 chat plus a $3.00 run shows $3.02 in the footer and both parts in `/cost`. A core `model_call` of the same run changes nothing.
- **Status:** built.

### 13. `forge -p` exits 0 when the work failed or needs a person

**HE-2** · impact high · effort M · checker: confirmed · wave 2 · headless-mode

- **Problem:** A refused step, a blocked phase and a question nobody could answer all become text for the model, and Forge then reports success. A script goes on after a failure.
- **Fix, as corrected:** After a turn without its own error, return a typed error when a question had nobody to answer it, when a phase was blocked, or when the last call of a stage tool failed. Count only what happened in this turn, so asking about an old blocked phase still exits 0. Failed file reads do not count. Decide and document whether an unanswered question is exit 7 or 10.
- **Files:** internal/cli/agentcommands/session_command.go, internal/apperrors/agenterrors/, internal/services/agent/agent_toolbox.go, docs/architecture/errors-and-validation.md
- **Test:** A failed `run_build` followed by an answer exits with the build's code. A failed then good build exits 0. An old blocked phase plus a question exits 0.
- **Status:** built.

### 14. Step code written by a model runs with full network and disk access in tests and simulation

**SA-2** · impact high · effort M · checker: confirmed · wave 2 · product-sandbox

- **Problem:** Only code that uses Forge's helpers is stubbed. A body that calls a service directly sends real messages, once per virtual run, and the report does not show it.
- **Fix, as corrected:** Step 1 now: an offline guard loaded before step code in step tests, edge tests and simulation (Python audit hook, TypeScript `--import`). Its error names `context.connectors` and `performWrite`. Do SA-3 first. The guard must stay out of proof runs or allow this computer's own address, because proofs use a local stand-in server. Correct the prompt text. Step 2, an operating-system sandbox, is large and needs an ADR.
- **Files:** offline_guard.ts and offline_guard.py (new), internal/services/build/l1_runner_service_test_file_runner.go, internal/services/shared/product_program.go, internal/assets/python/project/common/main.py
- **Test:** A step that calls a local test server: the server counts 0 requests and the step fails with the guard's message, in both languages.
- **Status:** built in part: step 1, a guard that refuses connections opened by a step; an operating-system sandbox needs an ADR.

### 15. A workflow with an agent step cannot pass verify unless a person writes test cases by hand

**PQ-4** · impact high · effort M · checker: confirmed · wave 2 · prompts-verify-and-texts (part; generating cases changes S54 R26)

- **Problem:** Forge makes test cases only for llm steps. An agent step has none, so verify is blocked after research, design and build were paid. The message does not say what to do.
- **Fix, as corrected:** Now: name the missing file in the message and warn at design time. Later, with a decision: generate a few cases. `EvalSetGenerator` is written for llm steps, so its prompt and checks need an agent form.
- **Files:** internal/services/verify/trajectory_eval_service.go, internal/services/design/design_service.go; later internal/services/verify/eval_set_generator.go
- **Test:** The blocked result names `evals/<step>/cases.jsonl` and how to fix it. A design with an agent step outside n8n carries the warning.
- **Status:** built in part: a clear message and a warning in the design; generating the cases needs the owner (S54 R26).

### 16. `tier:fast` is priced as Haiku but runs as Opus, or as a model that does not exist

**CF-1** · impact high · effort M · checker: confirmed · built after the owner said yes

- **Problem:** Only the price table knows the alias. Block steps send the literal text as the model id; other steps drop it and use the default, Opus. Both built-in templates that use it are affected, and a simulation does not show it.
- **Fix, as corrected:** Replace the alias by its model id once, on a copy of the spec before the product is written. In the same function copy a step's model into the block settings when the block names none. Update the two conformance cases that use `tier:fast`. D671 says the opposite, although D05 of S22 agrees with this fix.
- **Files:** compile-target/definitions/, compile-target/compile_service.go, compile-target/blocks/n8n_writer.go, the TypeScript, Python and CrewAI runtimes
- **Test:** Compile the feed template for all six frameworks: no file contains `tier:` and the model step names Haiku.
- **Status:** built, after the owner said yes on 2026-12-23.

## Medium impact, small effort

### 17. A cut-off or empty answer counts as a finished turn

**AL-1, MS-1, TD-7** · impact medium · effort S · checker: confirmed · wave 1 · model-call-endings

- **Problem:** The reason why the model stopped is stored and never read. The person sees half an answer or nothing, `forge -p` exits 0, and tool calls of a cut answer still run.
- **Fix, as corrected:** With `length` and tool calls: run none, and answer each with 'not run, send it again shorter'. With `length` and text, or an empty answer: ask the model to go on, once. The second time return a typed error. Return an error for content_filter and error. A blank reason is fine when there is text or a tool call. Do not keep an empty assistant message, and do not count the nudge as a turn of the person. A cut summary is refused.
- **Files:** internal/services/agent/agent_service.go, agent_service_guards.go, agent_context.go, internal/apperrors/agenterrors/agent_errors.go
- **Test:** A cut answer with a tool call runs no tool and leads to a second call. Two empty answers return the typed error. A cut summary leaves the messages alone.
- **Status:** built.

### 18. Model errors reach the person as raw JSON without a next step

**RE-5** · impact medium · effort S · checker: confirmed · wave 1 · model-call-endings

- **Problem:** The message is the HTTP status plus the whole body, up to 64 KiB. For errors inside the stream the provider's real reason is lost.
- **Fix, as corrected:** Show `error.message` and `metadata.raw`, or the first 300 characters of another body. Add advice: 401 `/login`, 402 add credits, 404 `/model`, 429 wait and continue. Keep the whole body for the reasoning-refusal check.
- **Files:** chat_client.go, chat_response_builder.go, internal/apperrors/agenterrors/agent_errors.go, internal/services/agent/agent_service.go
- **Test:** Over 401, 402, 404, 429, an HTML body and a stream error: the text holds the advice and the reason, no brace, and is short.
- **Status:** built.

### 19. Normal globs answer 'no files match' when the files exist

**TD-2, FT-3** · impact medium · effort S · checker: confirmed · wave 2 · file-tools

- **Problem:** `**/*.ts`, `src/*.ts` and `*.{ts,go}` match nothing, because the pattern is compared with the file name only. The list also stops at depth 3 without saying so.
- **Fix, as corrected:** One small matcher that turns a glob into a standard-library regexp. A pattern with `/` matches the relative path, others the name. Say when folders were not entered.
- **Files:** internal/services/agent/agent_file_tools.go
- **Test:** A table of patterns for both tools, each finding `src/util.ts`, and a deep file that gives the note.
- **Status:** built.

### 20. A simulation reads the real website once for every virtual run

**SA-3** · impact medium · effort S · checker: confirmed · wave 2 · product-sandbox

- **Problem:** A feed read every 5 minutes means 2,016 real requests in one burst, and again in verify.
- **Fix, as corrected:** Keep the answers of one simulation in a map by address. Remember failed reads too, otherwise a site that is down is still called every time.
- **Files:** internal/assets/typescript/runtime/blocks.ts, simulation_adapter.ts, node_context.ts, forge_runtime/blocks.py, simulate.py
- **Test:** Seven days of an hourly read: 1 call and 168 good runs, in both languages.
- **Status:** built.

### 21. Real websites whose name starts with fc or fd are refused as private

**SA-4** · impact medium · effort S · checker: confirmed · wave 2 · product-sandbox

- **Problem:** `fda.gov` and `fcbarcelona.com` always fail in TypeScript and Agent SDK products. Python is right.
- **Fix, as corrected:** Apply the IPv6 prefix tests only when the host is an IPv6 address.
- **Files:** internal/assets/typescript/runtime/blocks.ts
- **Test:** A table of hosts gives the same answer in both languages.
- **Status:** built.

### 22. A model stream that goes silent never ends

**AL-3, MS-2** · impact medium · effort S · checker: confirmed · wave 1 · model-call-endings

- **Problem:** Only the wait for the headers is limited. A live but silent server holds `forge -p` until something kills it.
- **Fix, as corrected:** Use a child context and `time.AfterFunc`, reset on every line, keep-alive comments included. Return a typed idle error only when the parent context is still alive, so Esc stays a cancel. Also limit the connect and TLS time. ADR 0005 needs one line. A provider that hangs behind keep-alive comments is still not covered.
- **Files:** internal/adapters/openrouteradapters/chat_client.go, docs/decisions/0005-bounded-concurrency.md
- **Test:** With a short limit, a silent stream ends with the idle error, and a stream that sends only comments stays alive.
- **Status:** built.

### 23. SIGTERM or SIGINT from outside can hang Forge and leave the terminal broken

**TU-9, HE-4** · impact medium · effort S · checker: confirmed · wave 1 · chat-screen

- **Problem:** Forge and Bubble Tea both handle the signal and then wait for each other. A small test program hung in 15 of 60 runs.
- **Fix, as corrected:** Pass `tea.WithoutSignalHandler()`. The same test then hung in 0 of 60 runs.
- **Files:** internal/cli/agentcommands/session_command.go
- **Test:** Start the program with a pipe and a signal context, send SIGTERM many times, and expect every run to end within 2 seconds.
- **Status:** built.

### 24. A waiting question ignores the first Ctrl-C and SIGTERM

**HE-3** · impact medium · effort S · checker: confirmed · wave 2 · headless-mode

- **Problem:** The signal only cancels the context, but the question sits in a blocking read. The same holds for `forge login`.
- **Fix, as corrected:** Read each line in one goroutine with a channel of size 1 and wait for it or the context. Keep a pending read for the next question. Share the helper with login. ADR 0005 needs one line.
- **Files:** internal/cli/sharedcommands/terminal_prompter.go, login_command.go, docs/decisions/0005-bounded-concurrency.md
- **Test:** A question on a pipe that never sends returns soon after the cancel. Two questions in a row still get lines one and two.
- **Status:** built.

### 25. Notes written by hand in normal Markdown are silently ignored

**ME-1** · impact medium · effort S · checker: confirmed · wave 1 · memory-and-compaction

- **Problem:** Only lines of the form `- **name**: text` are loaded. A plain bullet stays in the file and is never sent.
- **Fix, as corrected:** Load the other lines after the entries, for the session, the reflection and `/memory`. Skip headings, HTML comments and lines with a key, and cut each line to 300 characters.
- **Files:** internal/services/agent/memory_service.go
- **Test:** A plain bullet appears in the session and in `/memory`. A line with a key does not.
- **Status:** built.

### 26. A second compaction cuts the first summary and long requests, and the text can be sent twice

**CO-1, SP-3** · impact medium · effort S · checker: confirmed · wave 1 · memory-and-compaction

- **Problem:** Every message is cut to 3,000 characters for the summarizer, the earlier summary too. Without a saved intent the whole transcript also goes into the task card, so it is sent and paid for twice.
- **Fix, as corrected:** Cut by role: tool text stays at 3,000, user messages get 40,000. Add a rule to carry over what still holds from an earlier summary. Pass a short fixed request to the task card, in the summary and in the reflection. A test pins the task line at the end of the summary prompt; keep that line.
- **Files:** internal/services/agent/agent_context.go, agent_reflection.go, internal/assets/agent/compaction_prompt.md
- **Test:** A marker at the end of a 6,000-character summary survives the next compaction. A unique marker appears once in each request.
- **Status:** built.

### 27. The prompt box is one row high, so pasted text is invisible

**TU-3** · impact medium · effort S · checker: confirmed · wave 1 · chat-screen

- **Problem:** After a 20-line paste the box looks empty, and Enter sends all 20 lines.
- **Fix, as corrected:** Set no maximum of lines, and set the height after each key to the wrapped rows, from 1 to 8.
- **Files:** session_keys.go, session_model.go
- **Test:** 3 lines show 3 rows, 20 lines show the last 8, and the box is one row again after sending.
- **Status:** built.

### 28. The Up key deletes the draft

**TU-4** · impact medium · effort S · checker: confirmed · wave 1 · chat-screen

- **Problem:** Up recalls history even when a draft wraps over several rows. The draft is not saved.
- **Fix, as corrected:** Save the draft when recall starts and put it back when Down returns. Recall also from an unchanged history entry with several lines.
- **Files:** session_keys.go, session_model.go
- **Test:** Up then Down brings the draft back. Recall goes past a two-line entry.
- **Status:** built.

### 29. Messages and signed contracts name commands that users cannot run

**HE-7** · impact medium · effort S · checker: confirmed · wave 2 · prompts-verify-and-texts

- **Problem:** The default failure notice in the contract is `forge status`, which has not existed for users since D1697. Other errors name old commands and flags.
- **Fix, as corrected:** Change the default to words that are true today and accept the old value when loading. Do the same in the adopt service and the shared cache list, and in the update, deploy and pipeline errors that agent tools can return.
- **Files:** internal/services/intake/intake_service.go, internal/assets/intent_slots.yaml, internal/services/adopt/adopt_service.go, internal/services/research/shared_cache_service.go, designerrors, deployerrors
- **Test:** Over the errors agent tools return and the default contract, no text matches `forge <word>` except `forge login`.
- **Status:** built.

### 30. Failed, stopped and usage-less calls are missing from the session cost

**MS-4** · impact medium · effort S · checker: confirmed · wave 2 · chat-session-and-context

- **Problem:** Usage that arrived before an error is lost, and a stream without usage counts as a known $0. Whether a stopped call is billed was not tested.
- **Fix, as corrected:** Start with 'cost unknown' and let a usage event replace it. Return usage together with an error. Count every attempt that got a 200 answer; count nothing for a refused call or a call that never connected.
- **Files:** chat_client.go, chat_response_builder.go, internal/services/agent/agent_service.go
- **Test:** Usage before an error is returned. No usage means unknown. A stopped call makes the session cost unknown.
- **Status:** built.

### 31. A retry or a 'last answer' turn loses the first attempt's usage

**CB-3, SR-4** · impact medium · effort S · checker: CB-3 partly, SR-4 confirmed (low) · wave 2 · research-and-role-runs

- **Problem:** The fix loop can pass its hard token budget by a whole run. The build cost stays right.
- **Fix, as corrected:** Add the first result's usage in `retryModelCallOnTimeLimit`, `retrySmallerJudgeTask` and the tool-limit wrapper. The named fix was not enough for the judge: `core_judge_adapter.go` must return its usage together with its errors. Give the last turn only the tokens that are left.
- **Files:** internal/services/shared/helper_model_call.go, thinking_judge.go, tool_limit_adapter.go, internal/adapters/judgeadapters/core_judge_adapter.go
- **Test:** A first attempt that hits the limit plus a second answer: the result holds both. The fix loop stops at its budget.
- **Status:** built.

### 32. Misspelled argument names are ignored without a word

**TD-3** · impact medium · effort S · checker: confirmed · wave 1 · stage-tool-results

- **Problem:** The schemas forbid unknown names, but Forge drops them and runs with defaults. `start_line` reads lines 1 to 400; a narrowing argument on a paid stage runs the whole stage.
- **Fix, as corrected:** Before the framework question, compare the names with the tool's own schema. Refuse an unknown name whose value is not null, false or empty, list the valid names, and say that nothing ran.
- **Files:** internal/services/agent/agent_toolbox.go, internal/apperrors/agenterrors/
- **Test:** An unknown argument is refused and the service is not called. An extra null argument still runs.
- **Status:** built.

### 33. The stop rule refuses a call after the model did what the refusal asked

**TD-4** · impact medium · effort S · checker: confirmed · wave 1 · model-call-endings (part; the reset after a repair contradicts D1721)

- **Problem:** Changed arguments help only for six tools. `run_simulation` with '2w' twice and then the valid '14d' is refused as 'the same arguments'. A successful `repair_spec` does not unlock the failed stage.
- **Fix, as corrected:** Now: add `run_simulation`, `ask_user`, `remember`, `forget_memory` and `collect_acceptance` to the list. This extends D166. Later, with a decision: let a successful repair reset the same-error count of other tools. `run_research` stays out.
- **Files:** internal/services/agent/agent_service_guards.go
- **Test:** A corrected window runs after the same error twice. The cap of four failures still holds.
- **Status:** built in part: unlocking a stage after a repair needs the owner (D1721).

### 34. Installing the AI helper shows nothing and cannot be stopped

**TU-7** · impact medium · effort S · checker: confirmed · wave 1 · chat-screen

- **Problem:** After 'yes', `npm ci` runs for up to 10 minutes without a spinner, and Esc does nothing.
- **Fix, as corrected:** Copy the shape of `BeginCompaction`: mark the screen busy, keep the cancel function, print one line, end the work when it finishes.
- **Files:** session_model.go
- **Test:** After 'yes' the screen is busy and shows the line. Esc cancels the context.
- **Status:** built.

### 35. Questions are drawn without removing terminal escape codes

**SI-2** · impact medium · effort S · checker: confirmed · wave 1 · chat-screen

- **Problem:** Text from a web page that reaches a question can clear the screen, write to the clipboard, or change how an approval reads.
- **Fix, as corrected:** Clean the text, reason, labels, descriptions and the placeholder once when the panel is built. `ask_user` options have only a value, so set a cleaned label and keep the value. Also drop direction-control characters.
- **Files:** session_question.go, session_render.go
- **Test:** The view holds none of the codes, and picking the option returns its original value.
- **Status:** built.

### 36. The no-literal-secrets rule skips block settings, and no rule knows a Slack webhook

**SI-4** · impact medium · effort S · checker: confirmed · wave 1 · secrets-and-stored-data

- **Problem:** An API key in a header setting is found only after the paid build. A `hooks.slack.com` address is never found.
- **Fix, as corrected:** Scan the settings with sorted keys as `key: value` texts and keep `$NAME` references allowed. Add role, goal and backstory, and one Slack webhook pattern. Do SI-3 first.
- **Files:** internal/services/lintrules/secrets_rule.go, internal/services/shared/secret_scanner.go, internal/models/sharedmodels/secret.go
- **Test:** One finding for the header and one for the webhook. No message holds the value.
- **Status:** built.

### 37. A key pasted into the chat is sent to the model, although `/compact` refuses the same text

**SI-5** · impact medium · effort S · checker: confirmed · wave 2 · chat-session-and-context

- **Problem:** The normal prompt check looks only at blank and length. A pasted `SLACK_BOT_TOKEN=xoxb-...` goes to the provider on every later call.
- **Fix, as corrected:** Refuse a prompt that matches a key pattern before it joins the conversation, and name the `.env` path. For the 'name = value' rule, skip a value that is itself a variable name. No entropy rule.
- **Files:** internal/services/agent/agent_service_guards.go, internal/services/agent/agent_service.go
- **Test:** The fake model gets no call and the session no new message. A prompt with a sheet link is sent.
- **Status:** built.

### 38. A workflow secret set in the shell is never hidden from run output

**SA-5** · impact medium · effort S · checker: confirmed · wave 2 · product-sandbox

- **Problem:** Only values from `.env` go into the list of texts to hide. No full leak was shown.
- **Fix, as corrected:** For every name in `.env`, add the value the run will really get, from the shell or the file. The shell still wins (D1680).
- **Files:** internal/services/build/secret_env_file_service.go
- **Test:** A value from the shell is in the list and `PATH` is not.
- **Status:** built.

### 39. The log of the person's prompts is not kept out of git

**ME-8** · impact medium · effort S · checker: confirmed · wave 1 · memory-and-compaction

- **Problem:** `.forge/memory/episodes.jsonl` holds the start of every prompt and answer. The other private folders add an ignore line, this one does not.
- **Fix, as corrected:** Add the ignore line before the first append. Leave `facts.md` and `procedures.md` in git. A log git already tracks stays tracked; say that in the README.
- **Files:** internal/repositories/agentrepositories/memory_repository.go
- **Test:** After one append `.gitignore` has the line once, and the person's own lines are kept.
- **Status:** built.

### 40. `forge login` shows the API key while it is typed

**HE-6** · impact medium · effort S · checker: confirmed · deferred: needs a new direct dependency

- **Problem:** The first command every user runs leaves a paid key in the scrollback.
- **Fix, as corrected:** Read the key without echo with `charmbracelet/x/term`. It is only an indirect module today, so it needs an ADR line. The Bubbles input is not allowed in this package. Turn echo on again after Ctrl-C.
- **Files:** internal/cli/sharedcommands/login_command.go
- **Test:** A terminal uses the hidden reader, a pipe the line reader, and the output never holds the key.
- **Status:** not built, see the plan above.

### 41. After one crash of the AI helper, every phase that needs it fails until Forge is restarted

**RE-6, PR-2** · impact medium · effort S · checker: confirmed · built after the owner said yes

- **Problem:** The dead helper is kept, and it repeats its first error for every later call.
- **Fix, as corrected:** When a call ends with a crash or protocol error, forget and close that client so the next call starts a new one. Do not repeat the failed run. S17 Q04 says 'no restart', decided when one command was one process.
- **Files:** internal/adapters/coreadapters/sidecar_core_adapter.go
- **Test:** The first run returns the crash error, the second succeeds, and the helper was started twice.
- **Status:** built, after the owner said yes on 2026-12-23.

### 42. `Retry-After` is ignored and Forge gives up after 4 seconds

**RE-3** · impact medium · effort S · checker: confirmed · wave 1 · model-call-endings

- **Problem:** Response headers are dropped and all tries are used in 1 s + 3 s, so a per-minute limit cannot pass.
- **Fix, as corrected:** Read `Retry-After` (seconds or a date; ignore bad and negative values). Wait the longer of it and the own wait. Over 60 s, do not wait but say when to come back. Own waits become 1 s, 3 s and 10 s; D167 names the two waits, so note the change.
- **Files:** chat_client.go, internal/services/agent/agent_service.go, agent_service_guards.go
- **Test:** A table of header values, and a 10-minute value that gives one call and a message with the time.
- **Status:** built.

### 43. The summary, `/compact` and the reflection have no retry

**RE-4** · impact medium · effort S · checker: confirmed · wave 1 · model-call-endings

- **Problem:** One 503 on the summary uses up the only summary of the turn, and up to 25 steps then pay for the large conversation.
- **Fix, as corrected:** Use one retry helper for both kinds of call. Each try keeps its own `model_call` event. A helper call may also be retried after text arrived, because nothing is shown.
- **Files:** internal/services/agent/agent_service.go
- **Test:** 503, then a summary, then an answer: the compaction count is 1. One row for the reflection.
- **Status:** built.

### 44. Chats on Anthropic models never use the prompt cache

**PC-1** · impact medium · effort S · checker: confirmed · wave 2 · chat-session-and-context

- **Problem:** Anthropic models cache only when asked. Every step pays full price for the whole conversation. The default DeepSeek model is not affected.
- **Fix, as corrected:** Set cache marks on the system message, the last tool and the last message, as Pi does, only for `anthropic/` models and only for conversation calls. The simpler top-level field may stop routing to other hosts of the same model. A live check of `cached_tokens` is needed before release.
- **Files:** chat_client.go
- **Test:** The marks are there for an Anthropic conversation call, and absent for DeepSeek and for a summary.
- **Status:** built in part: the marks are sent and tested; whether OpenRouter then reports cached tokens was not tried, because it costs money.

### 45. After Esc the model does not know the person stopped it

**AL-4, MS-5** · impact medium · effort S · checker: confirmed · wave 2 · chat-session-and-context

- **Problem:** Shown text is thrown away and the old request stays open. After research, the newest advice in the conversation is to run the paid step again. After a question it names a flag `forge` does not have.
- **Fix, as corrected:** When a turn ends early, add one assistant message with the shown text and a neutral note. Never save reasoning or partial tool calls. When Esc ended a running tool, replace its error by 'stopped: the person pressed Esc; finished parts are saved'.
- **Files:** internal/services/agent/agent_service.go
- **Test:** After Esc in a stream the next request holds the text and the note. After Esc in `ask_user` no message holds `--answers`.
- **Status:** built.

### 46. Code repaired in verify is thrown away by the next build

**PQ-6** · impact medium · effort S · checker: confirmed · wave 2 · prompts-verify-and-texts

- **Problem:** The build marks a body with the hash of the step, the fix loop with the hash of the whole design. The marks never match.
- **Fix, as corrected:** Use `build.NodeSpecHash` in the fix loop for reading, comparing and writing bodies.
- **Files:** internal/services/verify/fix_loop_service.go
- **Test:** Build, repair in verify, build again: no builder call.
- **Status:** built.

### 47. The Python builder waits without any time limit

**PR-4** · impact medium · effort S · checker: confirmed · wave 1 · build-repair

- **Problem:** The TypeScript builder calls the model through a helper with a limit; the Python one calls it directly.
- **Fix, as corrected:** Use `shared.RunModelCall` with the same role and task as the TypeScript builder.
- **Files:** internal/services/build/python_build_strategy.go
- **Test:** A silent core ends with the time-limit error instead of hanging.
- **Status:** built.

### 48. A very short judge failure stops the quote check for the whole run

**PA-2** · impact medium · effort S · checker: confirmed · wave 2 · research-and-role-runs

- **Problem:** Three calls that fail in the same moment count as three failures in a row.
- **Fix, as corrected:** Read the count before each call. If it already rose, another call reported the same outage, so do not add one. The rule 'stop after 3 in a row' (D1710) stays.
- **Files:** internal/services/research/quote_verifier_service.go
- **Test:** The first three simultaneous calls fail and then succeed, with 60 facts: all are checked.
- **Status:** built.

### 49. One slow research question can use the time of all the others

**PA-4** · impact medium · effort S · checker: partly · wave 2 · research-and-role-runs

- **Problem:** The limit of one question equals the whole budget. The checker showed that an equal share could be too short for a normal lookup.
- **Fix, as corrected:** Stay serial. Give a question the remaining time minus 15 to 20 s for each web question still open, never below 30 s. Ask must-have questions first. Questions Go or the cache can answer need no reserve.
- **Files:** internal/services/research/focused_researcher_service.go
- **Test:** The core hangs on question 1: it is unknown, and questions 2 and 3 are answered.
- **Status:** built.

### 50. `repair_spec` does not say how to write a change

**TD-5** · impact medium · effort S · checker: confirmed · wave 1 · stage-tool-results

- **Problem:** The description uses internal names and the fields have no description. The model learns the format by failing, and four failures end the repair.
- **Fix, as corrected:** Describe every property, give one line per operation and one real example, and list the valid fields in the unknown-field error. `node` must keep accepting an object as well as text.
- **Files:** internal/services/agent/agent_tools.go
- **Test:** The example in the description is accepted by the parser. No tool description holds 'step-N' or 'SNN'.
- **Status:** built.

### 51. Files over the size limits give a false 'no matches' and a false line count

**FT-1** · impact medium · effort S · checker: confirmed · wave 2 · file-tools

- **Problem:** Search skips files over 1 MiB without saying so, even a file named in `path`. Read scans 4 MiB and then states a wrong total.
- **Fix, as corrected:** Name up to three skipped files. Search one named file line by line up to 32 MiB, and read up to the same limit. Keep hiding `.env` values in each line of a `.forge` file.
- **Files:** internal/services/agent/agent_file_tools.go
- **Test:** A match at the end of a 1.2 MB file is found, skipped files are named, and the end of a 5 MB file can be read.
- **Status:** built.

### 52. Forge's own records push the person's files out of the results

**FT-2** · impact medium · effort S · checker: confirmed · wave 2 · file-tools

- **Problem:** `.forge/` sorts first, so events and moved results fill the limit before the source code is searched. The list keeps the first 200 entries instead of the top folders.
- **Fix, as corrected:** Search the project first, then `.forge`. Leave out `.forge/context` unless `path` points there, and make the text of a moved result say so. Sort the list by depth, with `.forge` last, then cut.
- **Files:** internal/services/agent/agent_file_tools.go, agent_compaction_offload.go, internal/assets/agent/system_prompt.md
- **Test:** A source match appears before 60 matches in `.forge/context`. A search with that path still finds them.
- **Status:** built.

### 53. Text far along a very long line cannot be seen

**TO-4, FT-5** · impact medium · effort S · checker: confirmed · wave 2 · file-tools

- **Problem:** Search shows the first 200 characters of a line, not the match. Read cuts one line at 12,000 bytes, and an offset cannot go further.
- **Fix, as corrected:** Show about 200 characters around the match. For read, state the line's full length and point to `grep_project`. Hide secrets before the cut.
- **Files:** internal/services/agent/agent_file_tools.go
- **Test:** The match is visible, the long line is announced, and a `.env` value across the cut stays hidden.
- **Status:** built.

### 54. After a summary the saved tool results cannot be found

**CO-2** · impact medium · effort S · checker: confirmed · wave 1 · memory-and-compaction

- **Problem:** The path of a moved result lives only in the message that the summary replaces. `/compact` also summarizes the newest four results without saving them.
- **Fix, as corrected:** Before a summary, move every big result inside the part to be summarized. Then let code add a short list of tool names and paths (newest 20) and carry an earlier list over.
- **Files:** internal/services/agent/agent_compaction_offload.go, agent_compaction.go, agent_context.go
- **Test:** Six big results, then `/compact`: six files and six paths. A second compaction keeps the paths. A secret-looking result is neither saved nor listed.
- **Status:** built.

### 55. Above half of the window, compaction often rewrites old messages for little gain

**PC-3** · impact medium · effort S · checker: confirmed · wave 1 · memory-and-compaction

- **Problem:** Each new result pushes an older one out of the newest four, and everything after it loses the cache. A probe with long reasoning rewrote history in 84 of 120 calls, without reasoning in 3.
- **Fix, as corrected:** Run the tool-result steps only when they free at least 10% of the window. At 75% or more always run them before the summary, otherwise a lossy summary would come before the lossless steps (D11).
- **Files:** internal/services/agent/agent_context.go
- **Test:** At 60% with one old result the messages stay the same. At 75% the lossless steps still run first.
- **Status:** built.

### 56. The end-of-session summary is cut before 'what is still open', and a key on the cut is partly saved

**ME-4, ME-5** · impact medium · effort S · checker: confirmed (ME-5: low) · wave 1 · memory-and-compaction

- **Problem:** Every episode is cut to 240 characters, although the prompt asks for what was done and what is open. The secret check runs after the cut, so up to 22 of 73 characters of a key can stay.
- **Fix, as corrected:** Limits by kind: 240 for a turn, 800 for the session end, 2,000 for a summary. Say 'at most 700 characters' in the prompt. Remove secrets first, then cut (D102 already sets that order for events).
- **Files:** internal/services/agent/memory_service.go, internal/assets/agent/reflection_prompt.md
- **Test:** A 600-character session end is saved whole. A key that starts at character 210 leaves only the notice.
- **Status:** built.

### 57. Correcting a wrong memory does not affect the running conversation

**ME-7** · impact medium · effort S · checker: confirmed · wave 1 · memory-and-compaction

- **Problem:** The memory block is built once. `/memory forget` changes only the file, and the model keeps following the old rule.
- **Fix, as corrected:** Keep the system prompt unchanged for the cache. Add one note to the conversation that says what was deleted or saved.
- **Files:** internal/commands/memory_command.go
- **Test:** After `/memory forget`, the next request holds the note once.
- **Status:** built.

### 58. The architect sees other requirement ids than the ones Forge checks

**SP-1** · impact medium · effort S · checker: confirmed · wave 2 · prompts-verify-and-texts

- **Problem:** The card numbers the goal and the answers; the plan check numbers the success criteria. A good plan can be refused, or 'covers 3 of 3' can mean nothing. The plan itself still reaches the design unharmed.
- **Fix, as corrected:** Build the design card from `RequestRequirementsForIntent`, as the builder does. Put the requirement text into the 'missing from the plan' message.
- **Files:** internal/services/design/design_service.go, design_plan.go
- **Test:** With 3 criteria and 5 answers, the first design prompt holds exactly the ids and texts of the check.
- **Status:** built.

### 59. Some prompts ask for an 'unknown' answer that Forge refuses

**SP-4, PQ-9** · impact medium · effort S · checker: confirmed (PQ-9: low) · wave 2 · prompts-verify-and-texts

- **Problem:** The Python builder, the design fill and the interview are told to return `unknown` with a reason, but their schemas forbid it. The reason is lost, or the model invents a value. Only Python steps with a model-written body are affected.
- **Fix, as corrected:** Give Python the field and the handling TypeScript has. Name `python_body` in the return line and send the context document once. For the design fill and interview, drop the escape sentence.
- **Files:** internal/assets/schemas/python_body.schema.json, internal/services/build/framework_export_service_guards.go, python_build_strategy.go, build_service_prompt.go, internal/services/shared/answer_sources.go
- **Test:** Two unknown answers in a Python build end with `ErrBuilderUnknown` and the reason. Every prompt that mentions `unknown` has a schema with the field.
- **Status:** built.

### 60. The architect and builder role files describe a job these calls no longer do

**SP-5** · impact medium · effort S · checker: confirmed · wave 2 · prompts-verify-and-texts

- **Problem:** The system prompt says to write files while the task says not to. For Python, Forge swaps two sentences by exact text and never checks that they were found. No measured failure was shown.
- **Fix, as corrected:** Keep only role, quality and safety rules, plus 'Return only the JSON the task asks for'. Delete the text swap. The update service, script inference and the fix loop also load these files, and projects may have their own copy, so the format rule must be in each call's prompt too.
- **Files:** internal/assets/profiles/architect.md, builder.md, internal/services/build/python_build_strategy.go, internal/services/verify/fix_loop_service.go
- **Test:** Requests for python, crewai, langgraph and n8n do not contain `body.ts`. The first design request does not say to read or write files.
- **Status:** built.

### 61. Every chat message arrives behind a card with the old request

**SP-2** · impact medium · effort S · checker: confirmed · deferred: reverses S09 step 2 and D116

- **Problem:** 'every hour instead' comes after the saved 'every day at 9am', and values such as '15' have no name. Without an intent the message is sent twice.
- **Fix, as corrected:** Send the person's message unchanged. The agent can read the intent with a tool. S09 asks for one card for every AI call, so this needs a decision.
- **Files:** internal/services/agent/agent_service.go
- **Test:** With a saved intent, the last user message is exactly what the person typed.
- **Status:** not built, see the plan above.

### 62. Every repair in verify pays for the model checks of all steps two times

**PQ-8** · impact medium · effort S · checker: confirmed · deferred: changes S62 D03

- **Problem:** Unchanged llm steps are checked again after each repair. The 540 calls in the report are a calculation, not a measurement.
- **Fix, as corrected:** Set the scope to the repaired step in both runs. The carry-over does not compare the design hash, so use it only inside one loop. An existing test pins three unscoped runs.
- **Files:** internal/services/verify/fix_loop_service.go
- **Test:** With two llm steps, the unchanged one is evaluated once in total.
- **Status:** not built, see the plan above.

### 63. A moved Forge program runs code from the folder it is started in

**CF-5** · impact medium · effort S · checker: confirmed · deferred: reverses S09 R18 and E29, and D154

- **Problem:** Without a `sidecars` folder beside the program, Forge starts `./sidecars` from the current folder, before login. A normal checkout is safe.
- **Fix, as corrected:** Remove that step and name `FORGE_SIDECAR_HOME` in the message. Set it in `make run`; people who use `go run` must set it too. One test pins the old behaviour.
- **Files:** internal/config/sidecar_config.go, Makefile, docs/architecture/overview.md
- **Test:** A copied binary beside a planted folder does not run it.
- **Status:** not built, see the plan above.

### 64. The silence timer stops a researcher that is busy with tools

**SR-3** · impact medium · effort S · checker: confirmed · deferred: reverses S09 step 7

- **Problem:** Only answer text restarts the timer. The second try has one turn and starts from nothing. Calls with a schema get at least 180 s, so it needs about three minutes of tool work.
- **Fix, as corrected:** Restart the timer on tool calls and results, and give one turn only when the request has no tools. S09 defines the limit as 'time without any answer text'.
- **Files:** internal/services/shared/thinking_limits.go
- **Test:** A core that keeps sending tool results and then answers: one call, no error.
- **Status:** not built, see the plan above.

### 65. 'Still working' is printed into an answer that is streaming

**TU-6** · impact medium · effort S · checker: confirmed · wave 1 (the method), wave 2 · costs-and-live-answer and headless-mode (the calls)

- **Problem:** Only phase events reset the silence counter, not the words of the chat model.
- **Fix, as corrected:** Add `NoteActivity()` to the heartbeat and call it for both kinds of streamed text, on the screen and in print mode.
- **Files:** internal/types/services_shared.go, internal/services/shared/heartbeat.go, session_model.go, session_command.go
- **Test:** 60 seconds of steady text print no heartbeat. 15 silent seconds after it print one.
- **Status:** built.

### 66. A failed model call is stored without its reason

**OB-2** · impact medium · effort S · checker: confirmed · wave 1 · model-call-endings; the call id in wave 2

- **Problem:** The event says only `result: error`. A rate limit, an empty account and a broken connection look the same, and a cut answer looks normal.
- **Fix, as corrected:** Add `error`, `finish_reason` and `generation_id` to the event. Remove secrets first, then cut the error to 500 characters.
- **Files:** internal/types/adapters_event_adapters.go, internal/adapters/eventadapters/best_effort_event.go, internal/services/shared/event_log_service.go, internal/services/agent/agent_service.go
- **Test:** A 400 gives an event whose error holds HTTP 400. A 5,000-character error with a key is stored short and without the key.
- **Status:** built.

### 67. The log with the real error mixes all projects, and nobody is told where it is

**OB-5** · impact medium · effort S · checker: confirmed · wave 1 · models-and-logs

- **Problem:** All projects write to one `session.log` without a project or run id, and no message names the file.
- **Fix, as corrected:** Add the run id and the project folder to every log line. Add a `/logs` command that prints both places, and show 'Details: /logs' when a turn ends with an error.
- **Files:** internal/app/app.go, internal/cli/execute.go, internal/commands/logs_command.go (new), session_model.go
- **Test:** A warning has the run id and the folder. `/logs` prints both paths and is in `/help`.
- **Status:** built.

### 68. In an older project every event reads all event logs again

**GO-1** · impact medium · effort S · checker: confirmed · wave 1 · secrets-and-stored-data

- **Problem:** A log whose last line has no number is never remembered, so every log is decoded for every event, inside the event lock. Only projects with an old or half-written log are affected.
- **Fix, as corrected:** Decode only that one log, take its highest number (0 for an old log) and remember it with its size.
- **Files:** internal/repositories/sharedrepositories/event_repository.go
- **Test:** The old log is read whole once, and ten more calls read no log whole. The same for a half-written last line.
- **Status:** built.

### 69. Two reasoning blocks with the same index become one damaged block

**MS-7** · impact medium · effort S · checker: confirmed · wave 1 · model-call-endings

- **Problem:** Pieces are joined by index alone, so an encrypted block can be glued to another one. ADR 0009 says blocks are sent back unchanged. Which live models send this shape was not checked.
- **Fix, as corrected:** Keep the blocks in arrival order. Join a piece only when index and type match and the type is not `reasoning.encrypted`. A piece without a type counts as the type of the last block with that index.
- **Files:** chat_response_builder.go
- **Test:** A summary plus an encrypted block, and two encrypted blocks, stay apart. A late signature piece joins its block.
- **Status:** built.

### 70. Text inside a tool result can look like the person's own words

**ME-6** · impact medium · effort S · checker: partly · wave 1 · memory-and-compaction

- **Problem:** The transcript has no escaping. A file with a blank line and `user: ...` looks like a message from the person. The checker found a second way: the whole transcript inside the task card.
- **Fix, as corrected:** Indent every content line, and say in both prompts that only unindented `user:` lines are the person. The card part is fixed with CO-1. How often a model falls for it was not tested.
- **Files:** internal/services/agent/agent_context.go, reflection_prompt.md, compaction_prompt.md
- **Test:** With a planted line in a tool result, exactly one line starts with `user:`, and the transcript is never inside the card.
- **Status:** built.

## Medium impact, medium or large effort

### 71. Phase tools send the raw saved model, so the key facts can be cut off

**TO-2, TO-3** · impact medium · effort M · checker: confirmed (TO-3: low) · wave 1 · stage-tool-results

- **Problem:** With three design variants, which one was picked falls behind the 12,000-byte cut. The cut notice says to read the rest but names no file, and the cut can split a character.
- **Fix, as corrected:** Map design, verify, simulation and build with the existing mappers, with the verdict and the pick first. Leave `show_spec` raw, because `repair_spec` needs blocks and settings. For a failed lint return the findings, not only a count. Name the file with the full result, and cut on a character boundary.
- **Files:** internal/services/agent/agent_tools.go, agent_toolbox.go, internal/dtos/simulatedtos/simulation_dto.go
- **Test:** Three variants: the result names the picked one and has no cut notice. A cut result names its file and is valid UTF-8.
- **Status:** built.

### 72. A conversation that is too long is not recognised, and the session seems stuck

**RE-2** · impact medium · effort M · checker: confirmed · wave 2 · chat-session-and-context

- **Problem:** The refusal looks like a normal failure, and the next prompt fails the same way. `/compact`, `/clear` and `/model` would help, but the error names none of them.
- **Fix, as corrected:** Recognise the refusal (413, or 400 with known phrases, never 429). Lower the window, run the lossless steps first, then summarize with a transcript that fits the lower window, and call once more. If it fails again, return a typed error that names `/compact` and `/model`.
- **Files:** internal/services/agent/agent_service.go, agent_service_guards.go, agent_context.go, agent_compaction.go, internal/apperrors/agenterrors/context_errors.go
- **Test:** Refusal, summary, answer: 3 calls and no error. A 429 with 'too many tokens' is not treated as this.
- **Status:** built.

### 73. One window size for every model

**CO-3** · impact medium · effort M · checker: confirmed · wave 1 · models-and-logs (data), wave 2 · chat-session-and-context (use)

- **Problem:** All limits are a share of 128,000 tokens. A small model compacts too late, a large one loses detail too early.
- **Fix, as corrected:** Read `context_length` from the price list Forge already downloads. Use the smaller of the person's setting and the model's size, with an upper limit for very large models because cost grows with every call.
- **Files:** model_price_fetcher.go, internal/types/adapters_openrouter_adapters.go, internal/services/agent/agent_context.go
- **Test:** With a 32,000-token model, compaction starts at 16,000. After a change to a larger model the same conversation is left alone.
- **Status:** built.

### 74. Text piped into `forge -p` becomes the saved answer to a question

**HE-1** · impact medium · effort M · checker: partly · wave 2 · headless-mode (part; the new default would contradict ADR 0009)

- **Problem:** Codex and Pi treat piped text as context. In Forge the first question takes the first line and saves it. This is designed and recorded, and a test uses it.
- **Fix, as corrected:** Now: add `-p -` (the prompt comes from stdin) and `--answers <file|->`. Later, with an ADR change: refuse questions when stdin is not a terminal and no `--answers` was given.
- **Files:** session_command.go, internal/cli/sharedcommands/, internal/adapters/prompteradapters/, README.md
- **Test:** `-p -` sends the piped text as the prompt. `--answers -` answers in order.
- **Status:** built in part: `-p -` and `--answers`; refusing piped text by default needs the owner (ADR 0009).

### 75. A script cannot get the result: everything is mixed on stdout

**HE-5** · impact medium · effort M · checker: confirmed · wave 2 · headless-mode (part; moving the default output needs a yes)

- **Problem:** Thoughts, tool calls, progress and the answer are one text stream. There is no JSON.
- **Fix, as corrected:** Now: add `--json`, which prints one object at the end and sends the other lines to stderr. Later: send only the answer to stdout by default; ADR 0009 documents plain lines today.
- **Files:** session_command.go, internal/dtos/shareddtos/, internal/mappers/sharedmappers/
- **Test:** With `--json`, stdout is one JSON object, also when the turn fails, and the exit code equals its field.
- **Status:** built in part: `--json`; only the answer on stdout by default needs the owner (ADR 0009).

### 76. `summary.json` can double a cost, lose it, or call an estimate real

**CB-4** · impact medium · effort M · checker: confirmed · wave 2 · costs-and-live-answer

- **Problem:** The summary adds two event types and removes duplicates only when they match exactly. One unknown cost clears the whole sum, and the last source wins.
- **Fix, as corrected:** Give each kind of call one source: core calls from `run_finished`, chat calls from `model_call`, Codex on its own. Keep the known sum next to the unknown tokens, and use the weakest source. This raises the schema version.
- **Files:** internal/services/shared/run_summary_service.go, internal/models/sharedmodels/run_summary.go
- **Test:** $0.50 stays $0.50, $2.50 plus a Codex call stays $2.50, and mixed sources report the estimate.
- **Status:** built.

### 77. `summary.json` calls a failed chat ready and counts idle time as work

**OB-4** · impact medium · effort M · checker: confirmed · wave 2 · costs-and-live-answer (the result), chat-session-and-context (idle time)

- **Problem:** Leaving the screen returns no error, so the result is always 'ready'. Eight hours at an empty prompt count as work.
- **Fix, as corrected:** Take the result from the last `phase_finished`. A chat with no phase keeps today's 'ready', because 'needs_you' would mislead. Record the idle time at the start of the next turn and at exit.
- **Files:** internal/services/shared/run_summary_service.go, internal/services/agent/agent_service.go, agent_reflection.go
- **Test:** A last phase that failed gives failed. Two turns eight hours apart give less than one working minute.
- **Status:** built.

### 78. The chat agent's tool calls are not in the event log

**OB-1** · impact medium · effort M · checker: partly · wave 2 · chat-session-and-context (part; full results need a yes)

- **Problem:** The run's log does not show arguments, time or the session of a chat tool call. The checker noted that tool names are in the episodes and failures are in `session.log`.
- **Fix, as corrected:** Add a `chat_tool` event with session, turn, tool, arguments, error text, result length and time. Remove secrets before the cut. Store full results only if the owner agrees to change ADR 0009.
- **Files:** internal/adapters/eventadapters/events.go, internal/types/adapters_event_adapters.go, internal/services/agent/agent_service.go
- **Test:** A good, a failing and a refused call give three events. A key in the arguments is stored as the marker.
- **Status:** built in part: the event has name, arguments, error and length; storing full results needs the owner (ADR 0009).

### 79. A long question loses its top, so the person approves what they cannot read

**TU-2** · impact medium · effort M · checker: confirmed · wave 1 · chat-screen

- **Problem:** The panel can be taller than the terminal, and the first rows are dropped. About seven research gaps fill 24 rows, fewer on a narrow terminal.
- **Fix, as corrected:** Store the height. When the panel does not fit, print the full question to the scrollback and keep one line in the panel. When there are too many choices, show a window around the cursor.
- **Files:** session_model.go, session_question.go, session_view.go
- **Test:** With 24 rows and 8 gaps the view fits and the printed text holds every gap. With 30 options the cursor is always visible.
- **Status:** built.

### 80. A long answer cannot be read from its start until it is finished

**TU-5** · impact medium · effort M · checker: confirmed · wave 2 · costs-and-live-answer

- **Problem:** The whole answer stays in the live part, and only its last rows are visible.
- **Fix, as corrected:** Print finished paragraphs to the scrollback and keep only the rest live. Only the first piece gets the bullet.
- **Files:** session_model.go, session_render.go
- **Test:** After two paragraphs the first is printed and the view holds the second. The final text is complete, in order, with one bullet.
- **Status:** built.

### 81. A design repair during a build breaks that build

**PQ-7** · impact medium · effort M · checker: confirmed · wave 1 · build-repair

- **Problem:** A yes to a design repair marks the running build stale. The build goes on, pays for the other steps and then fails at its gate.
- **Fix, as corrected:** Stop this build at once after an applied design change and start it again, at most once per change. Finished steps are reused.
- **Files:** internal/services/build/build_repair.go, build_service.go, python_build_strategy.go
- **Test:** With the real phase service, a yes gives a build that ends passed with one new builder call. A no stops as today.
- **Status:** built.

### 82. Generated TypeScript is tested with every secret of the user's shell

**SI-6** · impact medium · effort M · checker: confirmed · wave 2 · product-sandbox

- **Problem:** Python checks get a short allowlist; the default framework gets everything, also in proof runs.
- **Fix, as corrected:** Add a `NodeCheckEnvironment` allowlist like the Python one, plus `FORGE_DIR`. Leave simulation, live runs and LLM evals alone. Run the proof tests of all frameworks, because the Agent SDK proof uses the environment for its local model server.
- **Files:** internal/config/python_config.go, internal/services/build/l1_runner_service_test_file_runner.go, compile-target/compile_service.go, internal/services/simulate/proof_service.go, internal/app/app.go
- **Test:** A test file that writes a shell variable sees undefined.
- **Status:** built in part: edge tests still see the shell, because they may call a model.

### 83. Two Forge windows can run the same paid phase

**SE-3** · impact medium · effort M · checker: confirmed · wave 1 · secrets-and-stored-data

- **Problem:** The lock covers one change of `state.json`, not the work of a phase. The second window can start the same build or make the first one stale.
- **Fix, as corrected:** Hold a second lock on `.forge/phase.lock` while a tool works on a phase. When it is taken, return a typed error at once. Reading and chatting stay possible. Decide whether starting and signing take the lock too, and say which internal runs are not covered.
- **Files:** internal/storage/, internal/types/storage.go, internal/services/shared/locked_phase_service.go
- **Test:** Two services on one folder: the second gets the error while the first works, and runs after it ends. A killed process frees the lock.
- **Status:** built.

### 84. In deep research, a failed topic is saved as finished with zero claims

**SR-2** · impact medium · effort M · checker: confirmed · wave 2 · research-and-role-runs (part; the new call count narrows S10)

- **Problem:** After the last allowed tool call, any failure becomes an empty success. One bad claim also removes all good ones.
- **Fix, as corrected:** Now: record a failure whenever the run returned an error, keep the good claims and log the bad ones. A last turn without an answer stays empty, as S10 and a test want, but the reason is logged. Later, with a decision: give a failed topic its full number of calls again.
- **Files:** internal/services/research/research_facet_service.go, research_facet_service_guards.go
- **Test:** The good claim is kept and the bad one logged. An upstream error after the limit gives status failed with its reason.
- **Status:** built in part: a failed topic now fails with its reason; a full new number of calls needs the owner (S10).

### 85. The model a person picks reaches only part of the work

**CF-3** · impact medium · effort M · checker: confirmed · wave 1 · models-and-logs

- **Problem:** `/model` changes only the chat and does not say so. Small helper calls read the login model once at start, so a login during a session does not reach them until a restart.
- **Fix, as corrected:** Read the helper model at each call. Let `/model` say that it changes only the chat and that `/models` sets the phases. Say when a role file names an unused model. Correct the `FORGE_BUILDER_MODEL` docs. Keep the order of D1695.
- **Files:** internal/app/app.go, internal/services/shared/use_policy_service.go, internal/services/research/quote_verifier_service.go, open_questions_service.go, internal/commands/model_command.go
- **Test:** Start without credentials, log in, run the use policy: the request names the login model.
- **Status:** built in part: the texts and the helper model; the notice about a role file with an unused model is open.

### 86. A wrong or unfit model is accepted without a word

**CF-4** · impact medium · effort M · checker: confirmed · wave 1 · models-and-logs

- **Problem:** A typing mistake is found only at the first call; for the builder model that is after paid research and design. `/models` even accepts `:batch` ids that `/model` refuses.
- **Fix, as corrected:** Save tool support and the window from the list Forge downloads, and keep models without a price as known. Print a notice, not an error, for an unknown model or one without tools. Stay silent without a list. `/models` uses the same check as `/model`.
- **Files:** model_price_fetcher.go, internal/services/shared/model_price_service.go, login_service.go, internal/commands/, session_models.go
- **Test:** A misspelled name gives the notice and is still set. `/models build x:batch` is refused. An old saved list still loads.
- **Status:** built.

### 87. The person cannot send a correction while a turn runs

**AL-5** · impact medium · effort M · checker: confirmed · deferred: product decision

- **Problem:** Enter is refused during a turn, so the only way to correct the agent is Esc, which stops the running phase. It is a missing feature, not a defect.
- **Fix, as corrected:** Let one message wait, and give it to the model after a whole batch of tools. The owner must choose what Enter means (steer, queue or both) and accept a new row in the ADR 0009 concurrency table. Slash commands stay refused.
- **Files:** session_keys.go, session_bridge.go, internal/services/agent/agent_service.go
- **Test:** A message sent during two tools is in the next request after both results.
- **Status:** not built, see the plan above.

### 88. One slow page stops all researchers, and their tool calls are refused

**PA-1, PR-1** · impact medium · effort M · checker: confirmed · deferred: reverses S09 D07 and D08

- **Problem:** Page downloads run on the only goroutine that reads the helper. Other runs lose their gate questions after 5 s, and a stopped run is recorded as free. Only deep research is affected.
- **Fix, as corrected:** Let the core adapter name slow request methods, and answer those on their own goroutine. After the helper exits, call `failAll` before waiting. Guard the robots map with a lock in the same change. The generic sidecar package must not name `tool.call`. ADR 0005 must change.
- **Files:** internal/sidecar/, internal/types/sidecar.go, sidecar_core_adapter.go, internal/adapters/webadapters/
- **Test:** A gate request is answered while a slow request is still running. Run it with the race detector.
- **Status:** not built, see the plan above.

### 89. Normal use has no spend limit

**CB-2** · impact medium · effort M · checker: confirmed · deferred: product decision, after CB-1

- **Problem:** Many runs inside their own budgets can still add up. With `forge -p` nobody may be watching.
- **Fix, as corrected:** An optional dollar limit, off by default, checked before each call. The owner must choose the setting, the default and what happens at the limit. D1717 left it for its own feature, and it needs the total of CB-1.
- **Files:** internal/config/, internal/services/shared, internal/services/agent/agent_service.go
- **Test:** With a $1 limit and $0.60 runs, the third run does not start.
- **Status:** not built, see the plan above.

### 90. The model of a block step is not checked and not priced

**CF-2** · impact medium · effort M · checker: confirmed · built after the owner said yes

- **Problem:** The runtime uses the model in the settings, but price, token limit and data summary read the step's field. An invented model name is accepted.
- **Fix, as corrected:** One helper for 'the model of this step', used everywhere, and a lint warning for unknown models. Without CF-1 the helper would price a model that does not run. It must stay a warning, because models without a price are missing from the list.
- **Files:** internal/services/shared/cost_service.go, internal/services/monitor/monitor_service.go, internal/services/lintrules/
- **Test:** An invented model gives a finding that names the step.
- **Status:** built, after the owner said yes on 2026-12-23.

### 91. The model can save a global memory without asking

**ME-3** · impact medium · effort M · checker: partly · deferred: product decision, after HE-1

- **Problem:** A planted sentence could shape every later project. But D2 and D7 chose this on purpose, the memory is marked as data, and every call is shown.
- **Fix, as corrected:** Ask one yes/no question only for a global `remember`. This adds a question, against the aim of fewer questions. The refusal without a person needs a prompter that reports 'no person', which comes with the second half of HE-1.
- **Files:** internal/services/agent/agent_memory_tools.go
- **Test:** A no saves nothing. A project memory asks nothing.
- **Status:** not built, see the plan above.

### 92. The conversation is never saved, and no chat can be continued

**SE-2** · impact medium · effort L · checker: partly · built after the owner said yes

- **Problem:** The facts are right, but ADR 0009 says so on purpose: quitting loses the chat, not the project.
- **Fix, as corrected:** Small step without an ADR change: the step-limit text of `forge -p` must stop promising 'continue'. Saving and resuming is its own feature; the saved file must hide `.env` values and pasted keys.
- **Files:** internal/apperrors/agenterrors/agent_errors.go; later a chat repository
- **Test:** Kill during a call, continue, and the request holds the first prompt.
- **Status:** built, after the owner said yes on 2026-12-23.

## Low impact

All of these are real but small. Take one when its file is open anyway.

| # | Ids | What is wrong | Effort | Checker | Plan | Fix, as corrected | Files | Test |
|---|---|---|---|---|---|---|---|---|
| 93 | TO-5, FT-4 | `read_project_file` returns binary files as text | S | confirmed | built (wave 2 · file-tools) | Check the first 8,000 bytes in both read paths and refuse. No harm to a session was shown. | internal/services/agent/agent_file_tools.go, agent_tools.go | A binary file is refused, with and without an offset. |
| 94 | PQ-5 | Agent test results are reused after the prompt changed | M | partly | later, with PQ-4 | Put the prompt hash in the run name. D1095 records the current rule on purpose, so record the change. Hidden until agent steps have cases. | internal/services/verify/verify_service.go, verify_ladder_trajectory_source.go | A changed prompt gives one new run per case. |
| 95 | CO-4 | Automatic compaction happens in silence | S | confirmed | later | Tell the screen after a summary, with the sizes before and after. | internal/services/agent/agent_context.go, internal/types/services_agent.go | A summary gives one event, moved results give none. |
| 96 | CO-5 | After results are moved, Forge thinks the window is emptier than it is | S | confirmed | later | Keep the provider's count and subtract the removed characters, measured before and after. | internal/services/agent/agent_compaction.go | At 85% with one small result moved, the summary still runs. |
| 97 | PC-4 | Cached tokens of chat calls are not shown | M | confirmed | later; useful for checking PC-1 | Read them into the usage, the event and `/cost`. The cost itself is right today. | chat_client.go, internal/services/agent/agent_service.go, run_summary_service.go | 100 prompt tokens with 80 cached give 20 input and 80 cached. |
| 98 | PC-2 | No session id is sent to OpenRouter | S | confirmed | later | Send it for conversation calls only. The cost effect was never measured; mainly the first steps are exposed. | chat_client.go, internal/services/agent/agent_service.go | The same id on every step, none on a summary. |
| 99 | CB-6 | With the user's own provider key the chat cost is only part of the bill | S | confirmed | later | Read `is_byok` and the upstream cost, or mark the cost unknown. | chat_client.go, chat_response_builder.go | Three streams: no own key, own key with and without the upstream cost. |
| 100 | CB-5 | Small jobs run on the main model | S | confirmed | later | Add a `helper` job to `/models`. It matters only for people who chose an expensive model. | internal/services/shared/model_jobs.go, internal/commands/models_command.go, internal/app/app.go | The helper job is used when set; the environment variable still wins. |
| 101 | OB-6 | Every finished agent run reads all old event logs | S | confirmed | later | Read only this process's run folder (`storageRunID`, else the event's run id), then filter. The event's own run id would find no file for child runs. | internal/services/shared/event_log_service.go | With ten old logs, none is read. |
| 102 | OB-7 | Run logs are kept out of git only after the first run ended | S | confirmed | later | Add the ignore line before the first append. | internal/repositories/sharedrepositories/event_repository.go | After one event `.gitignore` has `runs/` once. |
| 103 | OB-3 | Nobody is told when the deployed workflow fails | S | confirmed | later, before the chat can deploy | Show the newest failed run and unread notices in `project_status`. The text `forge status` is fixed in HE-7. | internal/services/agent/agent_tools.go, internal/app/app.go | A failed newest run and a notice are both shown. |
| 104 | SI-7 | The chat agent is never told that tool results are data | S | confirmed | later | Add three prompt lines. Skip only `.forge/cache` by path, not every folder named cache. | internal/assets/agent/system_prompt.md, internal/services/agent/agent_file_tools.go | The prompt says it, and a search skips saved pages but not `src/cache`. |
| 105 | AL-6 | 'No' at the step limit gives no answer | S | confirmed | later | One last call without tools that says what is done and what is left. Esc there means cancelled. | internal/services/agent/agent_service.go | After No, call 26 has no tools and is the answer. |
| 106 | AL-7 | A stuck model still uses all 25 steps | S | confirmed | later | After three identical calls ask 'Continue?' early. Not seen with a real model. | internal/services/agent/agent_service.go | Three identical calls ask at step 3. |
| 107 | SE-4 | One half-written line in the claims file blocks the project | S | confirmed | later | One shared append helper that repairs a broken last line. Include `deploy/runs.jsonl`, which the finding left out. It needs a crash in the middle of a write. | internal/repositories/sharedrepositories/json_lines.go and four repositories | Half a line at the end is repaired; a broken line in the middle stays an error. |
| 108 | PR-3 | The helper's last words are thrown away when it dies | S | confirmed | later | Keep the last 20 lines and log them at warn level. For the setup text show a short cleaned line (S11 forbids local paths). The Node version example is already caught earlier. | internal/sidecar/stderr_writer.go, reader.go, client.go | A crash logs the last lines; a normal close logs nothing. |
| 109 | PR-5 | Stopping an n8n check leaves its container running | S | confirmed | later | Name the container and remove it after an error. Only a hung run leaks. Not tested with a real container. | internal/adapters/processadapters/n8n_container_runner.go | A cancelled run is followed by `docker rm -f` with the same name. |
| 110 | TU-8 | A panic in a worker leaves the terminal broken | S | confirmed | later | Recover in `runOneTask` and in the turn, return a typed error, log the stack. No input is known that causes one. | internal/services/shared/parallel_runner.go, session_keys.go | A panicking task ends as an error and the others finish. |
| 111 | HE-8 | Small first-run stumbles | S | confirmed | later | A hint to use `-p`, a `--version` flag and an example in the help. Exit 2 for a piped goal narrows D1690. | internal/cli/root_command.go, command_usage_errors.go | The hint, the version and the example are shown. |
| 112 | SP-6 | The chat prompt repeats rules and ends in a step the person cannot take | S | confirmed | later | End with what is true. Move the loose sentence into the key paragraph instead of deleting it, because a test needs its phrases. | internal/assets/agent/system_prompt.md | The prompt says that the chat cannot deploy. |
| 113 | ME-9 | The person can approve a memory change that is then refused | S | confirmed | later | Apply forgets before remembers, and drop a forget whose entry is missing. | internal/services/agent/agent_reflection.go | A full file has room after a forget. |
| 114 | ME-2 | A very full memory pushes the project's notes out of the prompt | M | partly | later | Give each section its own share and show the number of entries not loaded in `/memory`. Do not refuse entries by size. The model is told about the cut today; the person is not. | internal/services/agent/memory_service.go | A project fact, one episode and FORGE.md survive full global files. |
| 115 | MS-6 | Changing the model can turn thinking off for the rest of the session | S | partly | later | Restore the effort after the one retry without reasoning, or print a notice. That a model change really causes the refusal was not shown. | internal/services/agent/agent_service.go | After one refusal the next turn has its effort again. |
| 116 | MS-8 | Each delta draws the whole reasoning again | S | confirmed | later | Wrap only the last few thousand bytes. It is wasted CPU, not a visible stall. | session_view.go | The cost per delta stays flat for 100,000 characters. |
| 117 | RE-7 | The person cannot see that Forge or the SDK is waiting to try again | M | confirmed | later | Map the SDK's `api_retry` message to a notice, and print one line for the chat retry. | sidecars/typescript/src/event_mapper.ts, sidecars/python/forge_sidecar/event_mapper.py, internal/services/agent/agent_service.go | The observer is told once per wait. |
| 118 | RE-8 | One busy moment of a website counts as a lasting refusal | S | confirmed | later, after PA-1 | Do not cache a robots 5xx now. Add the retry only after PA-1, because a longer wait would block all runs. | internal/adapters/webadapters/web_fetcher.go, web_fetcher_robots.go | A busy robots file is asked again. |
| 119 | TD-6 | Near-miss argument shapes are refused with Go type names | M | confirmed | later | First replace the Go text by the expected JSON shape. Add repair of shapes only if real logs show the need. | internal/services/agent/agent_toolbox.go | The error never says 'Go struct'. |
| 120 | FT-6 | Search reads up to 1 MiB of every binary file and does not count it | S | confirmed | built (wave 2 · file-tools) | Check the first 8,000 bytes, then read on. Count every opened file. | internal/services/agent/agent_file_tools.go | Binary files count toward the limit. |
| 121 | SR-5 | One small role call hides its cost and its errors | S | confirmed | later | Give it the event sink and log a failure. At most 4,000 tokens per call. | internal/services/build/check_examples.go, internal/app/app.go | One call gives one event; a failing core gives one warning. |
| 122 | CF-6 | A typing mistake in `config.json` is ignored and then deleted | S | confirmed | later | Report unknown keys at the start of a session, as a notice. | internal/repositories/sharedrepositories/config_repository.go, internal/services/shared/config_service.go | `models.desgin` is named on the start screen. |
| 123 | PA-3 | LLM step checks run up to 90 samples one after another | M | partly | later | Measure first; the 15 minutes is a calculation. Serial samples are a recorded choice (S40 D13), and all samples share one state folder, which must be split first. | internal/services/verify/llm_eval_service.go, both eval runners | More than 1 and at most 3 active calls, with the same results and order. |
| 124 | PA-5 | Python step tests run one by one, TypeScript tests four at once | S | confirmed | later | Use `RunBounded` as the TypeScript path does. The gain was not measured. | internal/services/build/l1_runner_service_python.go | At most 4 active calls, with results in step order. |
| 125 | PA-6 | The list of allowed concurrency in ADR 0005 is out of date | S | confirmed | later | List the five missing places and add a test that compares the code with the list. | docs/decisions/0005-bounded-concurrency.md | The test fails for a file that is not on the list. |

## Tests and evaluation, checked later

These findings come from [report 22](research/22-testing-and-evals.md). They were not in the set of the four skeptics. One more
reader checked them on 2026-12-23: TE-1 and TE-3 to TE-9 are confirmed, TE-2 holds in part. TE-10 was found while the checks
ran on the unchanged code. The corrections are at the end of the report.

- **Built:** TE-3, TE-7, TE-9 and TE-10.
- **Needs the owner:** TE-1 (changes S67 D08), TE-4 (D169), TE-6 (S27 R01).
- **Not built, each its own piece of work:** TE-2, TE-5, TE-8.

| # | Id | What is wrong | Impact (as reported) | Effort | Fix | Files | Test |
|---|---|---|---|---|---|---|---|
| 126 | TE-1 | **The bench records bad model output as a broken machine** Exit code 9 always means 'infrastructure' in the bench, but Forge also uses it when the model gave an unusable design or step code. One such task hides the whole score. | high | M | Read `error_code` and count a short list of codes as failed tasks. Changes S67 D08. | internal/services/bench/bench_isolation.go and the sidecar error codes | `variant_proposal_invalid` is a failed task, `sidecar_unavailable` stays infrastructure. |
| 127 | TE-2 | **The chat agent is never tested or benched on a whole workflow** The bench runs `forge exec`, which users cannot start. Nine tool functions have no in-process coverage. | high | L (step 1: M) | Step 1: one offline end-to-end test that walks the agent through all phases. Step 2: a bench option that uses the agent. | tests/e2e/agent_session_e2e_test.go; later internal/services/bench | The test fails when one tool of the path is not wired. |
| 128 | TE-3 | **Two compared builds share one research cache** Every bench task uses the same `~/.forge` cache, so the second build can use answers the first one paid for. | medium | S | Set `FORGE_HOME` to a folder inside the task. | internal/services/bench/bench_isolation.go | Two tasks get two different folders. |
| 129 | TE-4 | **Real n8n containers run inside the unit tests, up to three times per verify** `make test`, `test-race` and `cover` each start them when the image is present. | medium | S | A `make test-containers` target that runs them once per verify. D169 refused to skip them, so they must still run. | Makefile, tests/internal/services/simulate | `verify` includes the target. |
| 130 | TE-5 | **End-to-end tests run one at a time while the machine waits** No test is parallel. Six of them ran more than twice as fast in parallel. | medium | M | Add `t.Parallel()` where only temporary folders are used, with `-parallel 4`. | tests/e2e, Makefile | The suite passes three times in a row. |
| 131 | TE-6 | **Each simulation flushes the disk about 500 times** The runtime flushes every line, which only a real run needs. | medium | S | A `flushToDisk` option, off for simulations. | internal/assets/typescript/runtime | A simulation makes only the summary flushes. |
| 132 | TE-7 | **Skipped Go tests are reported as `ok`** The repo says a check that did not run is never reported as passed, but Go hides skips. | medium | S | A small script that prints the skips with their reasons. | scripts/, Makefile | One skip prints the count and the reason. |
| 133 | TE-8 | **No test starts the chat screen** The code that starts and stops the screen has no test, and real bugs were found there (TU-9). | medium | M | One test with a pipe, a buffer and a fake agent. The test of TU-9 in wave 1 covers a small part. | tests/internal/cli/agentcommands | Type, see a tool line and an answer, quit within two seconds. |
| 134 | TE-9 | **The fake chat model accepts requests a real one would refuse** It never checks for a missing tool result, and says 'done' when its script is empty. | low | S | Check every request, and fail when the script is empty. | internal/testutil/agent_fakes.go | Three broken conversations give an error. |
| 135 | TE-10 | **Five sidecar tests fail on a fresh clone** They need the npm package zod, which only `make setup` installs, and the failure does not say so. | low | S | Skip them with a reason when the package is missing, and print NOT RUN. | sidecars/typescript/test | Without node_modules the suite passes and names the three skipped tests. |

## Found while building

Real, seen by the engineers or reviewers of this feature, and left as they are, except row 153, which is fixed. Rows 136 to 147 are older than this change; rows 148 to 152 were noted
when the five approved entries were built, row 153, also older, in a live run, and rows 154 to 159, also older or known limits, when row 153 was fixed.

| # | What is wrong | Where |
|---|---|---|
| 136 | A failure notice sent to a connector holds the raw error message; only the `log:` target hides secrets. | `run_workflow.ts`, `run_workflow.py` |
| 137 | In an n8n product, a password with a bracket in a plain setting is found by neither the design check nor the product check. A `password: x(y` inside a longer quoted text in step code is missed too. | `internal/services/lintrules/secrets_rule.go`, `internal/services/simulate/n8n_check.go`, `internal/services/shared/secret_scanner.go` |
| 138 | A key inside the goal text itself still reaches `intent.yaml`. Only answers are checked. Answers typed in `decide_gaps` and `collect_acceptance` were not looked at. | `internal/services/intake/intake_service.go` |
| 139 | The page cache has no age limit and no version, so an answer that is asked again can come from an old copy of the page. | `internal/services/research/page_reader_service.go` |
| 140 | Step code that ends the process while it loads (`process.exit(3)`) stops the build without naming the step. | `internal/services/build/workflow_repair.go` |
| 141 | A run that stops on its failure route before the log step, and is started again with the same run id, can log its failure twice. | `run_workflow.ts`, `run_workflow.py` |
| 142 | A failure notice in the person's own words without a colon, such as "email", sends nothing. | `compile-target/definitions/project_data.go` |
| 143 | The FORGE.md index lists `src/nodes/<id>/body.ts` for every framework. | `internal/services/shared/forge_index_service.go` |
| 144 | A few writes still happen before `phase.lock`: the difficulty at signing, the data handling record of a pick, and the install of Python packages before research. | `internal/services/agent/agent_tools.go`, `internal/services/design/data_handling_summary_design_service.go` |
| 145 | The compile step refuses any custom code that holds the text `token=`, also when it holds no secret. | `compile-target/definitions/text_safety.go` |
| 146 | CI has no Node setup and no `make setup`, so three sidecar tests are NOT RUN there. | `.github/workflows/ci.yml` |
| 147 | The model of the fallback judge is read once at start, so a login during a session does not reach it. | `internal/app/app.go` |
| 148 | The three product runtimes still drop a model that starts with `tier:` without a word. Only a product built by hand can hold one now. | `run_node.ts`, `run_node.py`, `crewai/orchestrator.py` |
| 149 | A design repair can move a scheduled workflow to a model without a price. The design check warns, but the repair does not show warnings. | `internal/services/design/design_repair_service.go` |
| 150 | An n8n block step with a plain Claude id such as `claude-opus-5-5` sends it unchanged to OpenRouter, which knows `anthropic/claude-opus-5.5`. | `compile-target/n8n` |
| 151 | The chat does not read or show how many tokens came from the cache of the provider. | `internal/adapters/openrouteradapters/chat_response_builder.go` |
| 152 | On Windows nothing stops two windows from opening the same saved chat. | the chat lock of `internal/repositories/agentrepositories` |
| 153 | **Fixed.** A design whose schemas differ from the fixed fields or the example output of a block stopped the build at its sample run, after the design was paid for. Seen twice in a live run: `trigger.schedule` without `window_start` and `window_end`, and `http.read` without `headers`. The review found the same stop for `fields.set`, `code.custom` and the items of list blocks. The product now accepts fields the design did not name (D2067, D2068), and the sample data follows the schemas of the design (D2069, D2070). Rows 156 and 157 are what is left. | `output_shape.ts`, `output_shape.py`, `compile-target/definitions/block_samples.go`, `read_each_samples.go` |
| 154 | The design check compares the names of the fields a block gives with the schema of the step, but not their types. A schema that calls the `status` of `http.read` a text passes the design and stops the build at its sample run. Found by reading the code, not seen in a run. | `BlockOutProblems` in `internal/services/design/design_proposal_repair.go` |
| 155 | **Fixed.** The generated tests of block steps failed on a sound TypeScript product, so `forge verify` could not pass it. The first finding was that `http.read`, `http.read_each`, `feed.read`, `file.write` and `log.write` failed because their test expected a connector. The tests of `email.send` and `approval.ask`, of `code.custom` that reads a text, and of a step behind a block without a schema failed too. Each block now has a test of what it really does (D2074, D2075). | `action_block_tests.ts`, `action_tests.ts`, `human_tests.ts`, `transform_tests.ts`, `node_test_kit.ts`, `test_generation_service.go` |
| 156 | **Fixed, the owner decided: warn and continue.** In a sample run every web address without its own sample answer gives an RSS feed. A `code.custom` step that reads JSON from `http.read`, and an `http.read_each` step whose list does not come straight from an `http.read` body, stopped the build there although the design is sound. The build now warns, and the proof sheet names the step as not tested (D2076 to D2079). Rows 160, 162 and 163 are what is left. | `internal/services/build/made_up_web_data.go`, `internal/services/simulate/made_up_web_data.go` |
| 157 | A `fields.set` step whose settings give other fields than its schema names is found by the sample run after that step, not by the design check. | `internal/services/design/design_proposal_repair.go` |
| 158 | The sample answers of all model steps are one queue in the order of the design. When a `flow.condition` skips one model step, the next one gets the answer of the skipped step. That stops the build only when the two steps ask for different listed values or lengths. Found by reading. | `buildSampleCase` in `internal/services/build/whole_workflow_sample.go` |
| 159 | The rule for refused things (D2071) still misreads rarer wordings. Refused but kept: "instead of an email", "avoid email", "don't notify me by email", "don't email me when the file is ready", "no email, wait until I approve the file". Wanted but dropped: "do not send emails after 6pm", "no emails at night", "don't send an email to my boss", "if the lead is not a customer, email or call them". The result is a wrong recipe or none; the person still answers the intake questions. A longer word list may cost more than it gives. | `internal/services/intake/refused_things.go` |
| 160 | The warning of row 156 does not cover n8n: its proof runs cannot give a sample output in place of a step, so a proof row of an n8n workflow can still fail on made-up web data. Found by reading, not run. | `madeUpWebDataRunner` in `internal/services/simulate/made_up_web_data.go` |
| 161 | A designer may write `verify.fixtures` on a block step that calls no connector (`http.read`, `file.write` …). Its generated TypeScript test then fails and says to remove the entry, because no recorded fixture can be replayed there. The design check does not say so earlier. | `describeActionBlockNode` in `action_block_tests.ts` |
| 162 | The warning of row 156 looks one step back. When a `code.custom` step passes the text of a web page on and the next step reads it as JSON, the build still stops. Seen in a probe of the review. | `readsWebText` in `internal/services/build/made_up_web_data.go` |
| 163 | The sample output of an untested step says `false` for every yes-or-no field. When a `flow.condition` decides on that field, the branch with the email never runs in the proof and rows such as "Email is refused" fail although the design is sound. Seen in a probe of the review. | `untestedStepOutput` in `internal/services/simulate/made_up_web_data.go` |
| 164 | A run of the whole pipeline (bench and exec) shows build warnings only in the log. The chat and `forge build` show them. Older than row 156. | `runBuildStep` in `internal/services/pipeline/pipeline_service.go` |

## Refuted findings

**No finding was refuted as a whole.** The skeptics confirmed 132 of 143 and called 11 partly right. These are the claims
inside findings that did not hold. They are left out or corrected above.

| Id | The claim that did not hold | Reason |
|---|---|---|
| MS-6 | Changing the model causes the refusal that turns thinking off | Only the effect after a refusal was shown, not that a model change causes one |
| PA-3 | Checks of LLM steps should simply run three at a time | Serial samples are a recorded choice (S40 D13). All samples share one state folder, so the simple fix would mix their records. The 15 minutes was calculated, not measured |
| PA-4 | Each research question should get an equal share of the time | With five questions the share is 24 to 30 s, which may be too short for a normal lookup |
| CB-3 | Adding the usage in two functions also fixes the judge | The judge adapter returns an empty result on an error, so the first usage never arrives there |
| SE-2 | Not saving the chat is an oversight | ADR 0009 says so on purpose |
| ME-2 | Nobody is told that memory was cut | The model is told; only the person is not |
| ME-3 | The missing question before a global memory is a gap | Decisions D2 and D7 chose it, the memory is marked as data, and each call is shown. The proposed refusal would not work with `forge -p` today |
| ME-6 | Indenting the transcript is enough | The same text also went into the task card, a second way in |
| HE-1 | Reading answers from stdin is a bug | It is recorded in ADR 0009 and has a test |
| OB-1 | The files cannot show which tools ran or why they failed | Tool names are in the episodes, stages leave phase events, and failures are in `session.log`. Arguments, results and times are missing |
| PQ-5 | Reusing an agent test result is an accident | D1095 records it on purpose |
| SP-1 | A good plan is usually refused | After a normal interview the opposite happens: 'covers 3 of 3' although the ids mean other things |
| PC-3 | Compaction rewrites a message before almost every call | True only with long reasoning: 84 of 120 calls, against 3 without reasoning |
| MS-1 | A cut tool call runs with broken arguments | Broken JSON was already refused. Earlier calls of the same answer, and a call without arguments, do run |
| PR-3 | The person never learns that Node is too old | The setup check looks at the Node version before it starts the helper |
| TO-1 | A blocked verify always loses its report | When a blocked report exists it is returned; it is lost for other endings |
