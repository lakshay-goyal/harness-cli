# 04 — Tool design

Topic: names, descriptions, JSON schemas, argument checks and repair, error texts, number of tools and their cost,
tools offered in the wrong phase.

"Measured" below means: a throwaway Go test run against the real `agent.Toolbox` and `AgentService` with fake services
and a scripted model (`go test -overlay`, nothing written into the repo). No paid model was called, so how *often* a
real model makes each mistake was not measured.

## In short

Forge has a small, fixed set of 23 task-level tools with clear names, a free error route back to the model, and a stop rule
that I did not find in this form in the three clones. Its size is reasonable: 15,841 characters of definitions,
about 4,000 tokens (measured characters, tokens estimated at 4 characters each). The weak side is what happens at the
edges. A failed simulation tells the model only "failed 1 ledger assertion(s)" and throws the reasons away. A normal
file glob such as `**/*.ts` answers "no files match" although the files exist. Unknown argument names are ignored in
silence, and the stop rule refuses a call after the model has done exactly what the refusal told it to do. All of these
are small fixes.

## How Forge works today

- **Definition.** `NewToolbox` lists all 23 tools in a fixed order (`internal/services/agent/agent_toolbox.go:40-68`).
  Descriptions and schemas are constants (`agent_tools.go:71-104`, `agent_file_tools.go:55-61`, `agent_memory_tools.go:13-24`).
  The same list goes with every model call (`agent_service.go:425-433`), whatever the phase is.
- **Dispatch.** `Toolbox.Run` finds the tool by exact name, turns empty arguments into `{}`, runs the framework check for
  the eight stage tools, then the handler (`agent_toolbox.go:95-122`). A failure becomes `"error: " + err.Error()`; the
  handler's output is dropped when there is an error (`agent_toolbox.go:108-111`).
- **Argument check.** The JSON Schema is only sent to the model. Go never checks arguments against it. Most tools use a
  lenient `json.Unmarshal` (`agent_toolbox.go:171-176`); `repair_spec` alone is strict (`agent_tools.go:575-634`).
- **Result.** Text as is, anything else as indented JSON, cut at 12,000 bytes with a notice (`agent_toolbox.go:155-168`).
- **Stop rule.** Same error twice in a row, or four errors in a row, and the tool is refused for the rest of the turn
  (`agent_service.go:493-543`, `agent_service_guards.go:52-71`). Decisions D1714, D1721 (feature 009), D148, D163, D166
  (feature 012).
- **Wrong phase.** Every tool is always offered; a tool called too early is refused by the phase services with a text that
  names the tool to call next (D155 in feature 012, guarded by a table test).
- **Research helpers.** `read_page` and `search_web` are offered to the researcher only (`sidecars/typescript/src/agent_runner.ts:220-255`),
  and each call must first pass the gate (`internal/adapters/coreadapters/sidecar_core_adapter.go:795-812`).

Measured size of the definitions, in characters of JSON: `start_project` 2,730; `remember` 1,299; `ask_user` 1,153;
`grep_project` 1,120; `repair_spec` 1,011; `run_design` 971; the other 17 are between 212 and 955 each. Total 15,841. The
system prompt is 14,696 bytes.

## How the others do it

| Question | Forge | Codex | OpenCode (Go) | Pi | Vault (newer OpenCode and lessons) |
|---|---|---|---|---|---|
| Schema checked by the harness | no | by typed decoding | no, lenient decode | yes, with a compiled validator | friendly schema errors |
| Unknown argument name | ignored (refused in `repair_spec`) | refused in many newer tools | ignored | validated against the tool's own schema | — |
| Wrong shape (`"20"`, one object for a list) | refused | refused | refused | repaired first | repair near-misses, a refusal costs a turn |
| Bad-argument text | Go decoder text with Go type names | decoder text | decoder text | path of the field, message and the received arguments | one error per remedy |
| Path glob `src/**/*.ts` | "no files match" | no such tool, uses the shell | supported | supported | listed as a real bug (`find-glob-semantics-mismatch`) |
| Reply cut at the token limit | calls still run | incomplete reply is an error | loop continues only on a tool-use finish | all calls refused with a reason | "a length stop poisons every call" |
| Unknown tool | "there is no tool named X" | "unsupported call: X" | "Tool not found: X" | "Tool X not found" | lowercase match, else a hidden `invalid` tool |

Details:

- **Pi** validates and coerces before the tool runs; the comment says models often send `"42"` for a number, one value for
  a list or `null` (`pi/packages/ai/src/utils/validation.ts:15`, `:45-48`). The error lists each field path and
  repeats the received arguments (`:64-68`). The edit tool also accepts its list as a JSON string or one object
  (`pi/packages/coding-agent/src/core/tools/edit.ts:102-121`). Globs with a `/` match the path, others match the name at
  any depth, and the description says so (`.../tools/find.ts:27-30`, `:226-259`; `.../tools/grep.ts:26`). Calls in a reply
  that hit the output limit are never run (`pi/packages/agent/src/agent-loop.ts:273-279`, `:481-512`).
- **Codex** returns parse failures to the model (`codex/codex-rs/core/src/tools/handlers/mod.rs:109-116`) and marks newer
  argument structs "deny unknown fields" (for example `.../handlers/sleep.rs:34`, `.../multi_agents_v2/spawn.rs:210`); the
  decoder then names the accepted fields (`.../multi_agents_tests.rs:1928`). An incomplete response is an error
  (`codex/codex-rs/codex-api/src/sse/responses.rs:562-590`).
- **OpenCode (Go)** has long descriptions with "when to use", syntax and examples, and its glob tool documents `**` and
  `{ts,tsx}` (`opencode/internal/llm/tools/glob.go:18-52`). Decoding is lenient (`glob.go:90-94`). Tool results are fed
  back only when the finish reason is tool use (`opencode/internal/llm/agent/agent.go:300`).
- **Vault notes used:** `tool-arg-shape-drift`, `tool-arg-coercion-breaks-unions`, `tool-description-drifts-from-implementation`,
  `ambiguous-tool-error-causes-retry-loop`, `find-glob-semantics-mismatch`, `tool-name-semantics-misfire`,
  `silent-eof-causes-paging-loop`, `partial-file-read-acted-on`, `foreign-harness-tool-hallucination` (all in
  `Failures/03-tools/`), and `Failures/01-loop/` on length-truncated tool calls.

## What Forge already does well

- Tools are named after what they do for the person (`run_research`, `sign_intent`, `decide_gaps`). No two overlap, so
  the `tool-name-semantics-misfire` failure is unlikely.
- The tool list never changes during a session, so the start of the prompt stays the same for provider caches.
- `read_project_file` counts from 1 in both the argument and the header, always says `lines a-b of N`, refuses an offset
  past the end with the real line count, and hides host paths (`agent_file_tools.go:513-567`, `:615-625`). This avoids three
  vault failures (`read-offset-index-mismatch`, `silent-eof-causes-paging-loop`, `partial-file-read-acted-on`).
- Search runs in Go, not through a command, so `search-tool-argument-injection` cannot happen.
- Success is always stated ("saved the global fact memory ..."), and `run_research` errors say what is done, what failed
  and the exact next call (`internal/apperrors/agenterrors/agent_errors.go`, `ErrResearchStepFailed`).
- Tool calls run one at a time (`agent_service.go:475-489`), so two questions can never overlap.
- Schemas are not sent as strict, so providers that refuse `minimum` or `maxLength` in strict mode are not a problem.

## Findings

### TD-1 — A failed simulation tells the model only how many checks failed

- **Problem.** `SimulatePhase` returns the run *together with* the error, so the caller can still show the result. The
  hidden CLI command does show it. The agent's toolbox drops every output that comes with an error, so the
  model (and the person in the chat) sees one line with a count. The description promises "Returns every assertion and the timeline".
- **Evidence.** `internal/services/simulate/simulation_service.go:116-141` (run returned with the error);
  `internal/services/simulate/simulation_service_guards.go:65-74`; text in
  `internal/apperrors/simulateerrors/simulation_errors.go:172-178`; dropped at `internal/services/agent/agent_toolbox.go:108-111`
  after `agent_tools.go:813`; contrast `internal/cli/simulatecommands/simulate_command.go:41-52` and `run_verify`, which returns
  its blocked report (`agent_tools.go:762-770`). Reference: `harness-learning/Failures/03-tools/ambiguous-tool-error-causes-retry-loop.md`
  ("the error text is the model's only debugging signal") and Pi's detailed errors, `pi/packages/ai/src/utils/validation.ts:64-68`.
  Measured: a run whose check SC2 failed with "sent twice on 23 Dec" gave the model exactly
  `error: simulation run-20261222T100000-abc123 failed 1 ledger assertion(s)`.
  (When whole workflow runs failed, or the proof sheet failed, the first reason is in the text. A failed success criterion,
  constraint or duplicate-send check gives only the count.)
- **Consequence.** The model cannot explain the failure or choose a repair. It guesses, runs the simulation again, or asks
  the person. Because the text holds a new run id each time, the "same error twice" rule does not see a repeat; only the
  four-errors cap stops it.
- **Related, on success.** The timeline comes before `test_status` and `proof` in the result
  (`internal/models/verifymodels/simulation.go:200-222`). Measured: an hourly workflow over the default 7 days (168 lines) gives 47,737
  characters, cut at 12,000. The model then never sees "converted, not tested", and the cut notice says to use
  `read_project_file` without naming a file (`agent_toolbox.go:19`).
- **Fix.** In `runSimulation`, when a run comes back with an error, wrap it in a new typed error (same shape as
  `ErrResearchStepFailed`: keeps the cause's exit code) whose text lists up to five failed checks as
  `id: text — observed — message`, then `Full result: .forge/sim/<run-id>/result.json`. On success, return a small struct: run id,
  status, test status, proof, assertions, the first 10 timeline lines, the total number of lines and the result file.
- **Files.** `internal/services/agent/agent_tools.go`, `internal/apperrors/agenterrors/agent_errors.go`,
  `tests/internal/services/agent/agent_simulation_tool_test.go`.
- **Test.** `TestRunSimulationNamesTheFailedChecksAndTheResultFile`: a fake service returns a run with a failed SC2 plus the
  error; the tool result must hold `SC2`, its message and the file path. `TestRunSimulationKeepsTestStatusForAnHourlyWorkflow`: 168
  timeline lines, result has the test status and no cut notice.
- **Impact** high · **Effort** S · **Confidence** high.

### TD-2 — Normal globs and the depth limit answer "no files match" when the files exist

- **Problem.** `list_project_files.pattern` and `grep_project.glob` are matched against the file *name* with `filepath.Match`.
  That function knows neither `**` nor `{a,b}`, and a name never holds a `/`. So the globs models usually write match
  nothing, and Forge reports that as a fact instead of an error. The listing also stops at depth 3 without saying so.
- **Evidence.** `internal/services/agent/agent_file_tools.go:258-264` (name only), `:166-174` (these patterns pass the
  check), `:336-338` and `:366-376` (depth stop, no note). References: `pi/packages/coding-agent/src/core/tools/find.ts:27-30`,
  `:226-259`; `opencode/internal/llm/tools/glob.go:32-43`; `harness-learning/Failures/03-tools/find-glob-semantics-mismatch.md`.
  Measured on a project with `src/util.ts`: `*.ts` finds it; `**/*.ts`, `src/*.ts` and `*.{ts,go}` all give "no files
  match". `grep_project` with the same globs gives "no matches". A file at depth 6 gives "no files match" at the default depth and is
  found with `max_depth: 8`.
- **Consequence.** The model believes a generated file or a setting does not exist. It can tell the person something false or
  re-run a step to create what is already there.
- **Fix.** One small matcher that turns a glob into a regular expression (standard library `regexp`): `**/` is any folders,
  `*` stops at `/`, `{a,b}` is a choice. A pattern with `/` is matched against the path relative to the searched folder; without `/`,
  against the name. Remember whether a folder was not entered because of the depth, and add "folders deeper than N were not
  listed; raise max_depth". Say both in the two descriptions.
- **Files.** `internal/services/agent/agent_file_tools.go`, `tests/internal/services/agent/agent_file_tools_test.go`.
- **Test.** Table test with the four patterns above for both tools, plus a deep file that must produce the depth note.
- **Impact** medium · **Effort** S · **Confidence** high.

### TD-3 — Misspelled or invented argument names are ignored without a word

- **Problem.** The schemas say `additionalProperties: false`, but Go decodes leniently, so an unknown name is dropped
  and the tool runs with its default.
- **Evidence.** `internal/services/agent/agent_toolbox.go:171-176`; tools without arguments never look at them (for example
  `agent_tools.go:678`, `:752`). References: `codex/codex-rs/core/src/tools/handlers/sleep.rs:34` and the error that names
  the accepted fields, `.../multi_agents_tests.rs:1928`. Measured: `read_project_file` with `start_line: 450, end_line: 460`
  returned lines 1-400; `grep_project` with `case_insensitive: true` returned "no matches" for text that exists in another
  case; `read_project_file` with `file_path` failed with "cannot read : only files inside the project folder can be read", which
  hides the real mistake.
- **Consequence.** A wrong result that looks right, or up to 12,000 unneeded characters in the conversation. By reading the code, a
  narrowing argument on a paid stage (`run_verify {"layers":["L1"]}`, `run_build {"node":"x"}`) is dropped too and the whole stage runs.
- **Fix.** One check in `checkAndRunTool`, before the framework question: read the property names from the tool's own
  schema and refuse an unknown name whose value is not null, false or empty: `run_verify has no argument "layers"; it takes no
  arguments. Nothing was run.` or `... it takes: path, offset, limit`. The vault warns that a refusal costs a turn
  (`tool-arg-shape-drift`), which is why empty extras are let through; a refusal here is still cheaper than a wrong paid stage.
- **Files.** `internal/services/agent/agent_toolbox.go`, `internal/apperrors/agenterrors/agent_errors.go`,
  `tests/internal/services/agent/agent_tools_test.go`.
- **Test.** `TestToolboxRefusesAnUnknownArgumentAndNamesTheKnownOnes` (with a fake service that must not be called) and a
  row where an extra `null` argument still runs.
- **Impact** medium · **Effort** S · **Confidence** high on the behaviour, medium on how often models do it.

### TD-4 — The stop rule refuses the call after the model did what the refusal asked

- **Problem.** After the same error twice, the refusal says "call it again with different arguments, fix the input with
  another tool". Both routes are blocked in real cases. (a) Changed arguments are allowed only for six tools;
  `run_simulation`, `ask_user`, `remember`, `forget_memory` and `collect_acceptance` have arguments that can fix the error but are not
  in the list. (b) A successful fix with another tool does not clear the record, so the stage stays refused until the person writes again.
- **Evidence.** `internal/services/agent/agent_service.go:45`, `:521-535`; `agent_service_guards.go:55-71`. References:
  `harness-learning/Failures/03-tools/ambiguous-tool-error-causes-retry-loop.md`; Pi's texts always name a next call that
  works, `pi/packages/agent/src/agent-loop.ts:503`. Measured: `run_simulation` with window `2w` twice, then the valid
  `14d`, is refused with "same arguments", which is untrue. `run_simulation` failing twice, `repair_spec` applied, then
  `run_simulation`: refused, although the fixed design would pass.
- **Consequence.** The agent stops in the middle of a repair that worked. The person has to type something to unlock it, which the
  system prompt promises never to ask for.
- **Decisions.** (a) extends D166 (feature 012) with the same principle; `run_research` stays out (D1713). (b) partly
  **reverses D1721** (feature 009: "other tools in between do not reset it"). The four-errors cap (D148) stays, so a loop still ends.
- **Fix.** (a) Add the five tools to `toolsFixedByChangedArguments`. (b) When `repair_spec`, `start_project` or
  `sign_intent` succeeds, set `sameErrorInARow` of every other tool except `run_research` to 0 and keep `failuresInARow`. Record the change of D1721.
- **Files.** `internal/services/agent/agent_service.go`, `agent_service_guards.go`,
  `tests/internal/services/agent/agent_service_test.go`, the feature's `decisions.md`.
- **Test.** Two rows: "a corrected window runs after the same error twice" and "a stage runs again after repair_spec worked", plus one
  that shows the cap of four still holds across repairs.
- **Impact** medium · **Effort** S · **Confidence** high.

### TD-5 — `repair_spec` does not say how to write a change

- **Problem.** The description says "step-5 patch operations only" and "L0-17": names from Forge's own specs that the
  model has never seen. The schema gives `node`, `field`, `value`, `from`, `to` no description, and `node` and `value` no type.
  Which fields each operation needs, that `field` is a dotted path inside one node (`settings.url`), and that `set` cannot touch
  anything outside a node is written only in a Go comment.
- **Evidence.** `internal/services/agent/agent_tools.go:81`, `:102`; the real rules in
  `internal/models/designmodels/spec_patch.go:21-31` and `internal/services/design/spec_patch.go:131-148`, `:238-261`.
  References: `harness-learning/Concepts/03-tools/tool-description-design.md` (exact input shape, the model's own words) and
  `Failures/03-tools/tool-name-semantics-misfire.md` ("descriptions in harness vocabulary"); Codex gives its patch tool a full
  grammar, `codex/codex-rs/core/src/tools/handlers/apply_patch_spec.rs:16-27`. Measured: `node_id` instead of `node` gives
  `json: unknown field "node_id"` with no list of valid names.
- **Consequence.** The model learns the format by failing, one model call per guess, and four failures end the repair for the
  turn. This is the tool Forge tells it to prefer over a new, paid design.
- **Fix.** Describe each property in the schema and put one line per operation plus one example in the description, for example
  `{"op":"set","node":"save","field":"settings.path","value":"/data/report.md"}`. Say "run show_spec first for node ids". Drop "step-5" and
  "L0-17". When a field is unknown, name the six valid ones.
- **Files.** `internal/services/agent/agent_tools.go`, `tests/internal/services/agent/agent_tools_test.go`.
- **Test.** Every operation constant and every property of the schema has a description; the example in the description is
  parsed by `design.ParseSpecPatch`, so text and code cannot drift apart; no tool description matches `step-\d|S\d\d`.
- **Impact** medium · **Effort** S · **Confidence** medium (the gap is certain, the number of wasted calls is not measured).

### TD-6 — Near-miss argument shapes are refused with Go type names

- **Problem.** A list sent as a JSON string, one object instead of a one-item list, `"20"` for 20 and `2.0` for 2 are all
  refused, and the text speaks about Go types instead of the expected JSON.
- **Evidence.** `internal/services/agent/agent_toolbox.go:171-176`, `agent_tools.go:606-615`. References:
  `pi/packages/ai/src/utils/validation.ts:15`, `:45-48`; `pi/packages/coding-agent/src/core/tools/edit.ts:102-121`;
  `harness-learning/Failures/03-tools/tool-arg-shape-drift.md` (names models that do this and gave up on the tool). Measured, for
  `start_project` with `change_answers` as one object: `json: cannot unmarshal object into Go struct field
  startProjectArguments.change_answers of type []requests.IntakeAnswerChange`.
- **Consequence.** At least one extra model call with the full conversation for each miss. The two tools with nested lists, `start_project`
  (the person changed a requirement) and `repair_spec`, are the most exposed.
- **Fix.** One helper before decoding that looks at the top-level properties of the tool's schema only. If a value already
  has the right type it is left alone (the vault's `tool-arg-coercion-breaks-unions` lesson). Otherwise: a string holding
  JSON of the wanted type is unpacked, one object becomes a one-item list, a whole-number float becomes an integer. What is
  still wrong gets a plain text: `change_answers must be a list of objects with slot and answer`. No generics or
  reflection needed: decode into `map[string]json.RawMessage`.
- **Files.** new `internal/services/agent/agent_tool_arguments.go` (shared with TD-3), `agent_toolbox.go`,
  `internal/apperrors/agenterrors/agent_errors.go`, new test file next to `agent_tools_test.go`.
- **Test.** Table: the four shapes give the same result as the right shape; a right value is unchanged byte for byte; a
  hopeless value gives an error without the words "Go struct".
- **Impact** medium · **Effort** M · **Confidence** high on the behaviour, medium on frequency.

### TD-7 — Tool calls from a reply cut at the token limit are still run

- **Problem.** The client stores `finish_reason`, but no code in the agent reads it. When a reply ends with `length`
  after a tool's name and before its arguments, the empty arguments become `{}` and the tool runs with defaults.
- **Evidence.** `internal/adapters/openrouteradapters/chat_response_builder.go:97-99`, `:153` (stored);
  `internal/services/agent/agent_service.go:176-186` (not read); `agent_toolbox.go:100-103`. References:
  `pi/packages/agent/src/agent-loop.ts:273-279`, `:481-512`; `codex/codex-rs/codex-api/src/sse/responses.rs:562-590`.
  Measured: a `length` reply with a bare `run_design` call started the design with one variant and no guidance. Half-written
  arguments are refused, but with "unexpected end of JSON input", which does not say why.
- **Consequence.** Rare, but it can start a paid design without the guidance that was the reason for the call. In the other case the
  model repeats the same too-long call.
- **Fix.** In `runAgentLoop`, when `FinishReason` is `length` and there are tool calls, answer each with "not run: your
  reply hit the output limit, so the arguments may be cut. Send the call again with shorter arguments." and go on.
- **Files.** `internal/services/agent/agent_service.go`, `tests/internal/services/agent/agent_service_test.go`.
- **Test.** `TestRunTurnDoesNotRunToolCallsOfAReplyCutAtTheLimit`: the fake design service must not be called, and the call
  still gets one result.
- **Impact** low · **Effort** S · **Confidence** high on the behaviour, low on frequency.

## Does not apply

- **Hiding tools by phase, or loading tools on demand.** With 23 fixed tools (about 4,000 tokens) the gain is small, and
  a list that changes per phase would change the start of the prompt each time. Tools called too early are refused with the next step.
- **MCP failures** (name clashes, connect timeouts, unannotated tools): the agent session has no MCP client.
- **Edit, patch and shell failures** (heredocs, line endings, timeouts, background work): the agent has no general write or
  shell tool, by decision (D20, feature 012).
- **To-do tool, code mode, parallel tool batches:** the pipeline phases are the plan, and stages must run in order.
- **Strict schema mode and grammar tools:** Forge talks to many providers through OpenRouter, and the vault shows strict mode
  breaking whole sessions on some of them.
- **Aliases for `Read`, `Bash`, `apply_patch`:** no evidence that the models used with Forge call them here.
- **`run_design` with `variants: 4` runs one variant without saying so:** chosen on purpose and pinned by a test
  (`agent_design_variants_test.go`, "four falls back to one"), so not reported as a bug. A note in the result would be kinder.

## Open questions

- After malformed arguments, Forge sends the same broken `arguments` text back in the history on every later call
  (measured: `""` and `{"variants":3,"guidance":"no AI` are replayed as they are). Does OpenRouter accept that for providers
  that need the arguments as an object? If one answers HTTP 400, the session is stuck, because only reasoning refusals are
  retried (`agent_service.go:268-274`). This needs one real call to check.
- How often do the default models make the TD-3, TD-5 and TD-6 mistakes? The session event logs of real projects could
  answer this for free.
- `start_project`'s description is 17% of all tool text (2,730 of 15,841 characters) and repeats much of the system prompt.
  Whether shortening it changes behaviour needs the bench, not a guess.
