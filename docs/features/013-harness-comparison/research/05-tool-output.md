# 05 · Tool output handling

Paths without a prefix are in this repo. `codex/`, `opencode/` (the archived Go version) and `pi/` are the reference
clones; `vault/` is the owner's harness-learning vault.
Numbers marked **measured** come from a Go probe that called the real `Toolbox` with fake services. The probe lived
in the scratchpad and was compiled with `go test -overlay`, so nothing in the repo changed. Sizes are characters
(bytes) of tool result text, not tokens.

## In short

Forge has one size limit for successful tool results (12,000 bytes), and its file tools handle paging well. Old results
are moved to files the model can read again, which Codex does not do. The weak part is the phase tools.
When a simulation, a build or a verify run fails, the service returns the full result together with the error, but the
toolbox throws the result away and the model gets one sentence. When a phase succeeds, the model gets the raw saved
model instead of the short DTO the CLI commands already print, so the most important fields can fall behind the cut.
Two smaller gaps are in the file tools: a very long line can never be read past its start, and binary files are returned
as garbage.

## How Forge works today

| Step | What happens | Where |
|---|---|---|
| Limit | `MaxToolResultLength = 12000` bytes, keeps the head only, adds one fixed notice | `internal/services/agent/agent_toolbox.go:14-19`, `encodeToolOutput` at the end of the file |
| Encoding | Strings as they are, everything else as indented JSON | same function |
| Errors | `error: ` + the error text. The handler's output is dropped and no limit applies | `Toolbox.Run` and `errorToolResult`, same file |
| `read_project_file` | A small file whole, else a window of 400 lines (at most 2,000) that fits 11,000 characters, under `lines a-b of n` | `internal/services/agent/agent_file_tools.go:46-51`, `:527-625` |
| `grep_project` | 50 matches (at most 200), 200 characters per line, at most 5,000 files, skips binaries and files over 1 MiB | `agent_file_tools.go:37-44`, `:440-510` |
| `list_project_files` | 200 entries, then says how many were left out | `agent_file_tools.go:34-36`, `:360-385` |
| Phase tools | Return service models directly | `internal/services/agent/agent_tools.go:565` (design), `:659` (spec), `:705` (build), `:769` (verify), `:813` (simulation) |
| Old results | At 50% of the window: tidy, deduplicate, move to `.forge/context/` with a 3-line preview, clear only what could not be moved. The newest 4 stay | `agent_compaction.go:124-132`, `agent_compaction_offload.go:15-60`, `agent_context.go:20-31` |
| Child processes | 16 MiB per stream, keeps the head, sets a `Truncated` flag | `internal/adapters/processadapters/process_runner.go:16`, `:132-151` |
| Screen | First 4 lines of a result, control characters removed | `internal/cli/agentcommands/session_render.go:33`, `:129-150` |

## How the others do it

| | Forge | Codex | OpenCode (Go) | Pi |
|---|---|---|---|---|
| Limit | 12,000 bytes | 10,000 tokens, set per model | 30,000 characters for bash, 250 KB file size for view | 2,000 lines or 50 KB, whichever is first |
| Part kept | head | head and tail | head and tail for bash | head for reads, tail for bash |
| Safe UTF-8 cut | not in the main cut | yes | no | yes |
| Failed command | error sentence only | output and exit code | output and exit code | output and status |
| Full copy | saved file of old results, but only of the already cut text | session log only, the model is not told | none | temp file, path in the notice |
| Next step in the notice | generic | size of the original | generic | exact next offset or file path |
| Over-long line | cut, rest cannot be reached | not applicable (shell) | cut at 2,000 | says how to read it with the shell |

Details:

- **Codex.** The limit is part of the model entry (`codex/codex-rs/models-manager/models.json:16`). It is applied when an
  output enters the history (`codex/codex-rs/core/src/context_manager/history.rs:920-925`). The cut removes the middle on
  character boundaries (`codex/codex-rs/utils/string/src/truncate.rs:28-40`) and a header gives the original size
  (`codex/codex-rs/utils/output-truncation/src/lib.rs`, `format_truncated_text`). A failed command still returns its
  output with the exit code (`codex/codex-rs/core/src/tools/mod.rs:123`, `tools/context.rs:630`). Saved copies have their
  own 64 KiB limits (`codex/codex-rs/rollout/src/policy.rs:20-28`).
- **OpenCode (Go).** Bash output keeps both halves and says how many lines were removed
  (`opencode/internal/llm/tools/bash.go:329-340`); it slices bytes, so it can split a character. stderr and the exit code
  are added to the output (`bash.go:293-316`). View refuses files over 250 KB and cuts lines at 2,000
  (`opencode/internal/llm/tools/view.go:35-37`, `:154-157`, `:256-257`).
- **Pi.** Shared helpers in `pi/packages/coding-agent/src/core/tools/truncate.ts`. Read names the exact next offset and
  has a special answer for a line that is too long (`read.ts:329-348`). Bash saves the full output on any cut and names
  the file (`bash.ts:383-403`); a timeout or an abort still carries the output so far (`bash.ts:418-435`). Grep says when
  lines were shortened (`grep.ts:340-355`).

### Vault failures checked against Forge

| Vault note | Forge |
|---|---|
| `Failures/09-subagents/subagent-output-truncated` (parent gets no failure details) | **Has it**: TO-1 |
| `Failures/05-context/tool-output-bypasses-truncation` | Successful results all pass one limit. Error text does not: part of TO-1 |
| `Failures/03-tools/bash-output-integrity` (split characters, notice that points nowhere) | **Partly**: TO-3 |
| `Failures/03-tools/partial-file-read-acted-on` | Mostly handled: line range, total and a hint. The long-line case is not: TO-4 |
| `Absences/no-binary-detection-in-read` | Handled in grep, not in read: TO-5 |
| `Failures/03-tools/empty-success-output-read-as-failure` | Handled: "no matches", "no files match", explicit success texts |
| `Failures/05-context/spill-failure-reports-successful-side-effect-as-failed` | Handled: a failed save is logged and the result is cleared instead (`agent_compaction_offload.go:55-58`) |
| `Failures/05-context/prompt-states-stale-harness-limits` | Handled: the system prompt names no size. The tool descriptions repeat 400 and 2,000 as literals, which match today |
| `Failures/05-context/truncation-budget-drift-on-replay` | Does not apply: one fixed limit for every model |
| `Failures/08-state/unbounded-payload-in-transcript` | Does not apply to tool results in memory; sidecar event text is limited (`sidecars/typescript/src/event_mapper.ts:11-17`) |
| `Failures/03-tools/model-truncates-command-output` | Does not apply: the agent has no shell |

## What Forge already does well

- A file window is built to fit under the result limit, so its `lines a-b of n` header is true. A test proves it
  (`TestReadProjectFileKeepsAWindowOfLongLinesUnderTheResultCap`).
- Search and listing always say when something was left out and how to narrow the search.
- Moving old results to files happens before anything is lost, and a result that looks like a secret is never written.
- Secret values are hidden before text is cut, so no half secret is left at an edge.
- `run_research` puts the counts and `next` before the long part (decision D1739 in
  `docs/features/009-research-loop-fixes/decisions.md`). The other phase tools do not follow this yet.
- Test failure messages are limited to 2,000 characters where they are made
  (`internal/services/build/l1_runner_service_test_file_runner.go:24`).

## Findings

### TO-1 · A failed phase tells the agent almost nothing, because its result is thrown away

- **Problem.** The simulate, build, verify and design services return their result *together with* the error on purpose.
  `SimulatePhase` says so in its comment. The CLI commands print the result first and then the error. `Toolbox.Run`
  returns only `errorToolResult(err)` and drops the output.
- **Evidence.**
  - `internal/services/agent/agent_toolbox.go`, `Run`: the `err != nil` branch ignores `output`.
  - `internal/services/simulate/simulation_service.go:116-140` returns `run, outcomeError`;
    `internal/cli/simulatecommands/simulate_command.go` prints the run before returning the error.
  - `internal/services/agent/agent_tools.go:705` returns the build result with its error. `:766-768` drops the verify
    report when verify is blocked without a repair report; `internal/cli/verifycommands/verify_command.go:112-124`
    prints it.
  - **Measured**, a simulation where criterion SC1 failed with the message "email … was sent at 13:00, expected 09:00".
    The model received exactly: `error: simulation sim-20261201T090000-0a1b2c failed 1 ledger assertion(s)`.
  - **Measured**, a blocked verify: `error: verification is blocked: L3, L4 has no passing evidence (report:
    reports/verify-1.json)`. Calling `read_project_file` with that path fails with "it does not exist or cannot be
    read", because the real path starts with `.forge/`.
  - Reference: Codex `codex/codex-rs/core/src/tools/mod.rs:123`, OpenCode `opencode/internal/llm/tools/bash.go:293-316` and
    Pi `pi/packages/coding-agent/src/core/tools/bash.ts:418-435` all keep the output of a failed command.
- **Consequence.** The agent cannot say which promise of the workflow failed, or it guesses. It needs extra calls to find
  the file, or runs the phase again. The run id is part of the error text, so each failure looks like a new error: the
  "same error twice" guard (`agent_service.go:521-535`) never fires and only the limit of four failures stops it.
- **Fix.** For `run_simulation`, `run_build`, `run_verify` and `run_design`, return a short failure output with the error.
  In `Toolbox.Run`, when both exist, build the text as the error line followed by the encoded output, still with
  `IsError: true`. Apply the size limit to this text and to plain errors too. Details that matter:
  - Handlers must return a plain `nil` when there is no result. A nil `*SimulationRun` stored in `any` is not nil.
    A build result with an empty `Status` also means "no result", as in `build_command.go`.
  - Add a field to `types.ToolResult` that holds only the error line and let `recordToolResult` compare that, so
    costs and times in the output do not hide a repeated error (this keeps decision D1737).
  - Print report paths with `.forge/` in front in what the agent sees.
- **Files.** `internal/services/agent/agent_toolbox.go`, `agent_tools.go`, `agent_service.go`,
  `internal/types/services_agent.go`.
- **Test.** `TestRunSimulationFailureTellsTheAgentWhichAssertionFailed`: a fake simulation service returns a run with a failed
  SC1 and `ErrSimulationFailed`; the result must be an error and contain `SC1` and its message. The same for a blocked
  verify (failed layer notes and a readable path) and a failed build. One more test: a service that returns nil and an
  error gives only the error line.
- **Impact** high · **Effort** M · **Confidence** high

### TO-2 · Phase tools send the raw saved model, so the key facts can be cut off

- **Problem.** The tools return internal models, although AGENTS.md section 9 says a command never returns a model, and
  short DTOs with mappers already exist for all of them. Fields the agent needs come after the long part, and the
  limit keeps only the head.
- **Evidence.** `agent_tools.go:565`, `:659`, `:769`, `:813`; field order in
  `internal/models/designmodels/design_variant.go:91-98` (`picked` after `variants`) and `agent_tools.go:745-748`
  (`blocked` after `report`). Existing mappers: `internal/mappers/designmappers/design_mapper.go:42`,
  `spec_mapper.go:17`, `simulatemappers/simulation_mapper.go:18`, `verifymappers/verify_mapper.go:18`,
  `buildmappers/build_mapper.go:19`. **Measured:**

  | Tool result | Raw model | DTO | What was lost at 12,000 |
  |---|---|---|---|
  | `run_design`, 1 variant (7 nodes) | 9,541 | 717 | nothing |
  | `run_design`, 2 variants | 18,972 | 1,028 | `recommended` and `picked` |
  | `run_design`, 3 variants | 28,403 | 1,339 | `recommended` and `picked` |
  | `run_verify`, blocked, 16 failing nodes | cut | not measured | the whole `blocked` part, with the stop reason |
  | `run_simulation`, 28 sends | 12,939 | 8,093 | the last sends |
  | `run_simulation`, 168 sends (hourly for the default 7 days) | 69,359 | 41,273 | 142 of 168 sends |
  | `show_spec` (6 nodes) | 5,744 | 1,269 | nothing |

  The design rows use a test spec with empty lint, review and score parts, so real results are larger. The verify row uses
  made-up failures of about 300 characters each; with 12 nodes it still fitted.
- **Consequence.** After the person asks for alternatives and picks one, the result no longer says which one was picked;
  the agent must look it up or guess. After a large failed verify the result does not say why the repair loop stopped. Every design result also costs about 13 times more text
  than needed, and it is sent again with each model call until compaction moves it.
- **Fix.** Map each result with the existing mapper before returning it. Services already import mappers
  (`internal/services/design/design_service.go:24`), so no layer rule changes. For the simulation, keep all assertions and
  notes, show the first 20 timeline lines and say how many more there are and in which file. Put the verdict, status,
  `picked` and `blocked` fields first, as D1739 did. Correct the `show_spec` description if it keeps returning more
  than a summary; today it promises "a summary" and returns the whole spec.
- **Files.** `internal/services/agent/agent_tools.go`; a small field-order change in `internal/dtos/simulatedtos` if needed.
- **Test.** `TestRunDesignTellsTheAgentWhichOfThreeVariantsWasPicked` (three variants of a test spec, result contains
  `"picked": "b"` and no cut notice) and `TestRunVerifyShowsWhyTheRepairStoppedForALargeReport`.
- **Impact** high · **Effort** M · **Confidence** high

### TO-3 · The cut notice sends the agent to a file it does not name

- **Problem.** Every cut result ends with "read the rest with read_project_file using offset and limit". For a phase result
  there is no file name, so the advice cannot be followed. The full text is not kept either: a later move to
  `.forge/context/` saves only the text that was already cut, while the system prompt promises "the whole result". The cut
  can also split a character in two.
- **Evidence.** `agent_toolbox.go:18-19` and the last line of `encodeToolOutput` (`text[:MaxToolResultLength]`). The safe
  helper `cutText` is in the same package (`memory_service.go:339-344`). `agent_compaction_offload.go:55` saves
  `message.Content`. **Measured:** the cut simulation result does not contain the name `result.json`, and a file with
  Hindi text gave a result that is not valid UTF-8. Pi names the saved file in its notice
  (`pi/packages/coding-agent/src/core/tools/bash.ts:383-403`), Codex cuts on character boundaries
  (`codex/codex-rs/utils/string/src/truncate.rs:34`).
- **Consequence.** The agent guesses a path, runs the phase again, or answers from the first part only. The broken
  character is replaced when the request is encoded, so that part is only cosmetic.
- **Fix.** Use `cutText`. Give the notice two forms: the current text for the three file tools, and for phase tools "the
  full result is in `<path>`", using the folder or report path the DTO of TO-2 carries. When a tool has no file, say
  that the rest is not available. No new spill file is needed, because the simulate, verify and design phases already save their
  results.
- **Files.** `internal/services/agent/agent_toolbox.go`, `agent_tools.go`.
- **Test.** `TestACutPhaseResultNamesTheFileWithTheFullResult` and `TestACutToolResultNeverSplitsACharacter`
  (`utf8.ValidString`).
- **Impact** medium · **Effort** S · **Confidence** high

### TO-4 · A very long line can never be read past its start, and grep may not show the match

- **Problem.** The first line of a window is always kept whole and then cut at 12,000 bytes. The header says "use offset and
  limit to read more", but offset counts lines, so the same call returns the same text again. `grep_project` cuts each
  line to its first 200 characters, even when the match is further right, and does not say that the match is hidden.
- **Evidence.** `agent_file_tools.go:600-612` (first line always kept), `:615-625` (header), `:459` (grep cut).
  **Measured** with a two-line JSON-lines file whose first line is about 76 KB: reading it with and without
  `offset:1, limit:1` gave identical text, and searching for a word at the end of that line returned a line that did not
  contain the word. Pi gives a separate answer for an over-long line
  (`pi/packages/coding-agent/src/core/tools/read.ts:329-331`) and says when grep shortened a line (`grep.ts:350-351`).
- **Consequence.** Forge's own records are JSON lines: `sim/<run>/ledger.jsonl` with full payloads such as an email body,
  `transcript.jsonl`, `events.jsonl` and `research/claims.jsonl`. These are the files the agent opens when a check fails.
  It can loop on the same window, or decide the text is not there.
- **Fix.** In grep, use `FindStringIndex` and show about 200 characters around the match, with "…" on the side that was
  cut. In read, when one line is longer than the budget, cut it on a character boundary and say "line 1 has 76,000
  characters; only the first 11,000 are shown; search it with grep_project". Also name the next offset in the header, for
  example "use offset=401 to read on". The long line must be cut *after* `hideEnvValuesInRecord` has run, or a secret at
  the edge could be half visible.
- **Files.** `internal/services/agent/agent_file_tools.go`, `agent_tools.go` (order of hiding and cutting).
- **Test.** `TestGrepProjectShowsTheMatchInsideALongLine` and `TestReadProjectFileSaysWhenOneLineIsTooLong`, plus one with a
  `.env` value placed across the cut in a `.forge/` file.
- **Impact** medium · **Effort** S · **Confidence** high

### TO-5 · Reading a binary file returns garbage instead of a refusal

- **Problem.** `grep_project` skips binary files with `looksBinary`; `read_project_file` has no such check.
- **Evidence.** `agent_file_tools.go:481-502` (grep) against `:527-537` and `agent_tools.go:931-943` (read). **Measured:** a
  40 KB binary file named `x.png` came back as a normal result of 10,844 bytes. As JSON it was 44,441 bytes, with 5,394
  replacement characters. The vault lists the same gap for Pi (`vault/Absences/no-binary-detection-in-read.md`) and
  describes the check in the newer OpenCode.
- **Consequence.** One wrong read, for example of a picture or a spreadsheet in the project, fills the conversation with
  noise that is paid for on every later call.
- **Fix.** Check the start of the file with `looksBinary` in both read paths and refuse with "it is a binary file".
- **Files.** `internal/services/agent/agent_file_tools.go`, `agent_tools.go`.
- **Test.** `TestReadProjectFileRefusesABinaryFile`, with and without `offset`.
- **Impact** low · **Effort** S · **Confidence** high

## Does not apply

- **Head and tail buffers for shell output, streaming decoders, tail windows.** The Forge agent has no shell tool. Child
  programs run inside services, which parse the output.
- **A setting for the output limit, or a limit per model.** No Forge need was found. After TO-2 most phase results
  fit easily.
- **A new spill folder with cleanup.** The simulate, verify and design phases already save their results under `.forge/`; naming that file is enough.
- **Compact JSON instead of indented JSON.** It would save characters (**measured:** 5,744 to 3,039 for `show_spec`), but a
  moved result would then be one long line, which paging by lines and grep handle badly (TO-4). The DTOs save more.
- **Delegating a large file to a sub-agent**, as the newer OpenCode suggests in its notice (source: vault).

## Open questions

- How large are real results? No real project was read. The sizes above come from test specs and made-up runs.
- How often do real ledger or event lines pass 12,000 characters? The event limits allow it (32 KB of tool input), but no
  real file was checked.
- `run_research` and `show_intent` also return models (`GapAnalysis`, `IntentDescription`). Their real size was not measured.
  `next` is safe in research because of D1739; in `show_intent` the field `SignatureMatches` comes last.
- `docker pull` errors carry the whole stderr (`internal/adapters/processadapters/n8n_container_runner.go:353-367`). It was
  not tested whether this gets long in practice. The limit on errors in TO-1 would cover it.
- Go's JSON encoder writes `<`, `>` and `&` as six characters each. This makes HTML previews longer; the effect on real
  results was not measured.
