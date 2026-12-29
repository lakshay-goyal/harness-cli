# Slice 30: help small models succeed

Ledger: S07-001 to S07-096, S07-097 to S07-104 (except S07-048 to 053 moved to slice 12; slice 26/27/12/13 own their boundaries).
Spec: S07 steps 1, 3, 5, 6, 7, 2 (order 1,3,4,5 then 6,7,2; step 4 done in slice 12). Depends on slices 12, 16 (blocks/pages), 17 (direct language prompts), 19-22 (framework context), 25/26/27.

## Facts
- Builder prompt: `internal/services/build/build_service_prompt.go:25-40` BuildNodePrompt blocks node/output_schema/criteria/current_body/current_prompt/earlier_failures/answer_problem; input `types/services_build.go:47`; build node flow `build_service.go:250,279,305,342,358,393,407,439` (`stopUnlessL1Passed` no repair loop; askBuilder retries once with AnswerProblem); `framework_export_service.go:276` BuildPythonPortPrompt uses python_context_api; prompt tests `tests/internal/services/build/build_service_prompt_test.go:18-19,54`; profiles `internal/assets/profiles/{builder.yaml:1,builder.md:1,architect,...}` 7 profiles; builder tools Read/Glob/Grep/Write/Edit allowlist src/nodes/*/body.ts prompts/** denylist .forge/judge/**, max_turns60 token_budget300000.
- Framework context: S07 step1 matrix spec :86-96 (TS+agent-sdk TS function/helper; python/langgraph/crewai `internal/assets/python/node_context_api.txt`; n8n settings/prompt/code only code.custom; writers create CrewAI/LangGraph/AgentSDK wiring); add input_example/output_example/allowed_imports/tests blocks; builder tools none normal, Read only repair.
- Tool gate: `internal/services/shared/tool_gate_service.go:68` DecideToolCall; `tool_gate_service_guards.go:221-226` denies `.` above `.forge/judge/**`; `BuildGuard` ReadOnlyBuilderTools `build_service_guards.go:49`; keep judge hidden, allow wide search and strip denied results else own list_files/search_files or improved denial text.
- Failures/fix: verify fix loop `internal/services/verify/fix_loop_service.go:113,155,182-186,336,342-345,395`; budget `fix_budget.go:12-24`; config `config/fix_config.go:14`; no failure_cause.go in build; tests `tests/internal/services/verify/fix_loop_service_*`; build `stopUnlessL1Passed` `:439`; node_body schema `internal/assets/schemas/node_body.schema.json` 4 fields, decoder `build/node_body_writer.go:72-165`, model `buildmodels/build_result.go:59`.
- Config/models: `internal/models/sharedmodels/project_config.go:10` model+preferences only (no models block); `config_service.go:36-82`; env/types `config/config.go:45`, `types/config.go:14`; `login_model_profile_service.go:26-55` replaces every profile model; wiring app.go:642; login `login_service.go:44-113`.
- Prompt rules/size: no size limits/validator; S07 :200-214 (task first+last, one task per call, full tested fixture example, closed lists, stable text first/data last, token size limits intake 4000/builder 6000/design 15000, drop least important block + log, never cut JSON, answers <1500 tokens split, wrong shape only wrong field+reason); prompt sites design `design_service.go:470,630,733,740`, intake `intake_service.go:895`, research `research_facet_service.go:494`, builder above.
- Bench model table slice 9 pending; S07 open question: suggest stronger model only from S08 bench pass table, suggested yes; stronger model only after 2 failed repairs + recorded yes, headless explicit setting.
- Tests: profile tests `tests/internal/services/shared/profile_service_test.go:133-289`, login model tests; config tests; build prompt tests; fix loop/tool gate; no small-model e2e yet.

## Behaviour
1. Step 1: BuildNodePrompt includes framework-specific writer/context blocks: TS/agent-sdk TS function + helper list; python/langgraph/crewai Python `node_context_api.txt`; n8n settings/prompt/code only code.custom; add `input_example`, `output_example`, `allowed_imports`, `tests` blocks; normal builder tools none, repair gets Read only; one language per framework prompt.
2. Step 3: add `failure_cause.go` in build shared with verify: one cause rule per 8-row evidence->cause table (process could not start/timeout/network -> environment retry once then stop; missing file; wrong import; compile error; test data; unclear rule; impossible input; other), diagnose returns FailureDiagnosis{cause,node_id,evidence shortest deciding line,fix}; one small model call chooses only from list if needed; `stopUnlessL1Passed` becomes `repairUntilL1Passed`: diagnose, repair right part, test again; max 2 repairs/step, 6/build; stop early when same failure returns unchanged; only code failures go to builder; spec repair changing signed promise needs user yes; environment/missing package failure = environment cause with zero builder calls; missing example regenerated with zero builder calls.
3. Step 5: extend `node_body.schema.json` optional `problems` list {kind: missing_file|unclear_rule|impossible_input|other, detail}; model problems are hints (Forge verifies file really missing/impossible before diagnosis); Go detects empty catch in TS, except: pass/bare except in Python, code returning normal value from error without spec rule; send back once naming line number; read builder notes.
4. Step 6: ProjectConfig `models` block (`default`, `design`, `build`, `review`, `stronger`), blank = default, old config files load unchanged; lookup by profile job in loginModelProfileService; stronger model never called without recorded yes after 2 failed repairs (headless requires explicit setting); suggestion only from bench pass table; show `Reviews: Codex` where relevant; step 2 tool gate helpful: keep .forge/judge/** hidden, allow wide search with stripped denied results or own list_files/search_files, improved denial text naming src/prompts/tests.
5. Step 7 prompt rules across intake (<=4000 tokens), builder (<=6000), design (<=15000): task first+last, one task per call, full tested fixture example, closed lists, stable text first/changing data last, over-limit drop least important block + log, never cut JSON, answer <~1500 tokens split, wrong shape returns only wrong field+reason; add test failing when a prompt exceeds limit.
6. Tests: each cause table row with demo-like text; missing example regenerated zero builder calls; same failure twice stops; blank models.design default; old config loads; stronger never without yes; catch {}/except pass returned once; missing CrewAI package = environment cause zero builder calls; prompt sizes/one language/closed lists/examples/stable order; tool gate behavior; 80% failed bench steps repaired without person (bench metric or NOT_RUN with action).

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Builder prompt per framework has context/helper/example/imports/tests blocks, one language; normal tools none, repair Read only |
| T2 | FailureCause 8-row table each row evidence; FailureDiagnosis; missing example zero builder call; environment cause zero builder calls; repairUntilL1Passed max 2/step 6/build/unchanged stop/only code to builder/spec yes; repair events |
| T3 | node_body problems schema/hints verified; empty catch/except pass/bare/return-normal detection sent back once with line; missing_file impossible_input start diagnosis before tests |
| T4 | models config block default/design/build/review/stronger + old config; job lookup; stronger requires recorded yes/headless explicit; bench pass table suggestion; Reviews line |
| T5 | Prompt rules all 4 prompt sites: task first/last, one task, example, closed list, stable order, size limits/drop block+log/no JSON cut, wrong-shape field+reason; size test fails over limit |
| T6 | Tool gate deny stripped/wide search or own tools/improved text/judge hidden; docs/glossary updated |

## Out of scope
Slice 12 format values (done), slices 16/17/19-22 engines, slice 24 intake, slice 27 thinking, bench 9 live numbers, real email.

## Implemented (slice 30)

- Builder prompts: `BuildNodePrompt`/`BuildPythonNodePrompt` now include `input_example`, `output_example`,
  `allowed_imports`, `tests` (and `python_context_api` for python/langgraph/crewai), one language per framework
  (TypeScript for typescript/agent-sdk, Python for python/langgraph/crewai, n8n settings/prompt/code for code.custom,
  no framework wiring). New builder steps get no tools; repairs get `Read` only.
- Failure diagnosis and repair: `internal/services/build/failure_cause.go` maps all 8 evidence rows to
  `FailureDiagnosis{cause,node_id,evidence,fix}` with a closed-list `CauseChooser` for unknown. Build (TypeScript,
  Agent SDK and direct Python) runs `repairUntilL1Passed`/`testPythonNode`: missing example regenerated with zero
  builder calls, environment failures stop without code edits (process start/timeout/network retry once), only code
  repairs call the builder, spec repairs call `repair_spec` with the person's yes, hard caps 2 per step/6 per build,
  same failure unchanged stops early, and each repair emits a repair event while builder cost stays on the result and
  model_call event.
- Builder notes/hiding errors: `node_body.schema.json` and the Go decoders accept optional `problems` hints
  (`missing_file|unclear_rule|impossible_input|other` with `detail`); `VerifyNodeProblems` checks files really are
  missing and inputs really impossible; empty `catch {}`, `except: pass`/bare `except` and normal returns from error
  blocks without a spec rule are found with line numbers, sent back once, then reported in result warnings.
- Models per job: `.forge/config.json` has an optional `models` block (`default`, `design`, `build`, `review`,
  `stronger`); blank falls back to default then login model; old config files load and save without it. Profile lookup
  uses the job model, stronger model helper requires two failed repairs plus a recorded yes (headless needs
  `FORGE_STRONGER_MODEL=yes`), suggestion comes only from the S08 `model_table.json` pass table, and the start header
  shows `Reviews: Codex` when codex is installed.
- Prompt rules: task first and last on every task-card prompt; stable text before changing data; builder/intake/design/
  research prompts fit 6000/4000/15000/15000 token limits; `FitPromptToLimit`/`DropNamedPromptBlocks` drop least
  important whole blocks, log the drop and never cut JSON. The design variant prompt first drops its lint rules and then
  leaves out research claims one by one (rejected first, then info, could, should, must) and logs how many, so the claims
  block is no longer dropped whole (feature 013, PQ-3); answers over ~1500 tokens flagged for split; wrong-shape
  feedback carries field+reason only.
- Tool gate step 2: the Agent SDK has no proven hook to strip denied search results, so wide searches above
  `.forge/judge/**` stay denied and the denial text now suggests `src/`, `prompts/`, `tests/`; judge stays hidden.
- Bench metric: `bench.RepairedWithoutPersonMeasure` scores the 80% failed-steps-repaired-without-person target.
  Live bench proof is `NOT_RUN`: run `forge bench run --filter ten --repetitions 3 --models <models> --max-cost <usd>`,
  score it, and check `failed_steps_repaired_without_person` (owner action).

## Tests run (slice 30)

- `go test ./tests/internal/services/shared ./tests/internal/services/build ./tests/internal/services/design ./tests/internal/services/intake ./tests/internal/services/research ./tests/internal/cli/agentcommands ./tests/internal/services/bench -count=1` (build package full run 148 s) — PASS.
- Targeted prompt/fix tests in verify, monitor, adopt, agent and CLI packages — PASS.
- Not run: `make verify`, `golangci-lint` (coordinator gate), live bench (`NOT_RUN` above), sidecar/runtime suites (no sidecar files changed).

## Fix round 1 (slice 30)

- Prompt limits at every site: intake, builder, design, research, Python builder and verify fix loop pass real named drop
  orders and their logger; `DropNamedPromptBlocks` removes whole `<data>`, `<forge-data>`, `<forge_data>`, `<intent_data>`
  and task-card requirement blocks, never cuts JSON in the middle, and logs an explicit `nothing left to drop` error with
  `OverLimit` when the fixed text itself is too long. Feature 013 (PQ-3) changed one site: the design variant prompt
  leaves out single claims, the least important first, instead of the whole `claims` block. Size tests cover intake (4000), builder (6000), design (15000) and
  research (15000), plus over-limit drop+log tests.
- Answer handling: `RunModelCall` applies the answer limit: a long plain-text answer is split by `shared.SplitAnswer`
  at line/word boundaries into `AnswerParts`, while structured JSON is never cut. Slice 30 also asked once more for a
  shorter structured answer; feature 013 (PQ-3) removed that retry, so a long one is kept whole and logged. Wrong-shape retries
  use `shared.WrongShapeProblem` (wrong field + reason only) in the node body and Python body parsers.
- Repairs: every repair cause that acts (test/example, spec, code, transient environment retry) goes through the hard caps
  (2 per step, 6 per build), increments the counters and emits one repair event with the repair's known cost; a spec
  repair reloads the spec and regenerates tests before the next test. Verified-problem spec repairs obey the same caps.
- Unknown cause chooser: `NewSmallModelCauseChooser` goes through `shared.RunModelCall` with `ModelRoleBuildCause`, the
  app's event sink (so the real core sink guard passes and one `model_call` event with cost is emitted), a unique
  `cause-...` run id, a typed invalid-input error for a cause outside the list, and hands its usage back so the cost
  joins the node record and build result; the prompt is a task card with prompt-limit drop and the diagnosed cause drives
  the repair.
- Stronger model and prompter: `ConfigService`, `CauseChooser` and `RepairPrompter` are wired in the app; chat `run_build`
  carries the person prompter in context. After two failed repairs, Forge asks before using `models.stronger` (a headless
  run needs `FORGE_STRONGER_MODEL=yes` plus a recorded yes), records a yes, and only suggests a model present in the S08
  `model_table.json` pass table; without yes the stronger model is never called. The check requires the build repair total
  to be below 6, so Forge never asks or starts a repair over the build cap. The direct Python repair loop uses the same cap
  and escalation policy. The verify fix loop uses the same policy and repairs TypeScript node-body projects (typescript and
  agent-sdk); other frameworks get a clear blocked report.
- Cause table: rules read the real bound source schema and the actual fixture file inputs (falling back to a valid sample
  only when no fixture exists), parse the bound field from real runtime `missing_input` text (`needs field X of Y`), match
  the real `not_built` body-stub failure text, detect test-input rows, classify explicit module/version text as environment
  before a generic Python traceback while mixed code+package text still goes to code, and put step, cause, evidence and fix
  in the returned failure error.
- Builder problems: `VerifyNodeProblems` gets the real sample input (not nil), impossible_input on a usable example is not
  verified, verified missing_file becomes an actionable code cause, and the direct Python path verifies/diagnoses problems
  before tests. The hiding-error scanner is brace/indent/comment/string aware (multiline catch, Python re-raise safe,
  comments and string literals ignored) and still finds bare/except-pass/return-normal hiding. The direct Python builder
  path uses the logger prompt variant so over-limit drops are logged.
- Examples and repair reads: `output_example` uses schema-aware sampling for date/date-time/uri/email, enum and required
  fields; repair builder requests carry a per-request `ReadAllowlist` of the node's files and the tool gate denies other
  reads; TypeScript agent steps also get the instructions-only rule; fix-loop repair prompts use the logger; fix-loop
  requests set `Repair: true` and Read allowlist.
- Config/chat/minor: `/models [job] [id]` in the chat shows/sets/resets the models block (blank resets to default; test);
  blank `models.<job>` preferences clear the job; node_body schema keeps the old strict test (enum removed, kind described
  and validated by Go); `Reviews: Codex` uses `config.LoadJudgeConfig` and `ProcessRunner.LookPath`; intake task rules are
  outside the forge-data data warning block (`<rules name="task_rules">`) and still drop whole; the repaired-without-person
  measure is in `EvaluateMeasures` and is populated from task repair (attempt 1) and failed-phase events, while no failed
  steps still reports `not_measured` with the live owner action.
- Honest status: S07-094 is evidenced by the existing demo builder test `TestBuilderGetsNoRefusedCallsInDemoRequest` plus
  the slice-30 tool/read tests (0 builder tool calls refused). S07-095 live 80% bench repair proof is `NOT_RUN`: owner runs
  `forge bench run --filter ten --repetitions 3 --models <models> --max-cost <usd>`, scores it, and checks
  `failed_steps_repaired_without_person`.

## Fix round 1 tests

- `go test ./tests/internal/services/shared ./tests/internal/services/build ./tests/internal/services/design ./tests/internal/services/intake ./tests/internal/services/research ./tests/internal/services/verify ./tests/internal/commands ./tests/internal/cli/agentcommands ./tests/internal/services/bench -count=1` — PASS.
- Not run: `make verify`, `golangci-lint` (coordinator gate), live bench proof (NOT_RUN above), sidecar/runtime suites (no sidecar/runtime files changed).

## Fix round 2 (slice 30)

- Production chooser now passes the real core sink guard through `RunModelCall`/`ModelRoleBuildCause`, emits one
  `model_call` event with cost, uses a unique `cause-...` run id and typed invalid-input error, builds a task-first prompt
  with drop logging, and returns usage so chooser cost lands in the node record and build result.
- Real runtime texts: Python traceback `ModuleNotFoundError` is environment before generic code while mixed TypeError and
  package text stays code; `missing_input` field parsing handles `node X needs field Y of Z` / `has no field Y`; body-stub
  detection matches the real `not_built` / `has no body yet` text; actual fixture inputs are read and validated instead of
  the generated valid sample.
- Python direct build now uses the logger prompt variant and applies the shared repair cap and stronger-model escalation.
- Stronger escalation refuses to ask or start when the build repair total is already at 6.
- Hiding scanner blanks string literal contents; fix loop allows `agent-sdk` with TypeScript node bodies and still blocks
  other frameworks; intake rules are outside forge-data; bench repair counts are filled from repair/failed-phase events.

## Fix round 2 tests

- `go test ./tests/internal/services/build -count=1` — PASS (84 s, full build package).
- `go test ./tests/internal/services/shared ./tests/internal/services/design ./tests/internal/services/intake ./tests/internal/services/research ./tests/internal/services/verify ./tests/internal/commands ./tests/internal/cli/agentcommands ./tests/internal/services/bench -count=1` — PASS.
- `go test ./internal/... -run '^$'` — PASS (compile check).
- Not run: `make verify`, `golangci-lint` (coordinator gate), live bench proof (`NOT_RUN` above), sidecar/runtime suites
  (no sidecar/runtime files changed).


## Final fix round (slice 30)

- Agent SDK fix loop uses the prefixed `exports/agent-sdk` node-body writer, so it reads/writes the export-scoped
  bodies and prompts and never root `src/nodes/...`; prefixed-path test covers request allowlists and writes.
- Structured-answer retry in `RunModelCall` sums both paying calls' tokens/cost into the result and its one `model_call`
  event and propagates retry errors (cancellation and thought-too-long) — removed by feature 013 (PQ-3); `AnswerParts` has a documented plain-text
  caller contract (`FinalText` keeps the whole answer; use `AnswerParts` when non-empty).
- Missing fixture text (`fixture ... is missing` / not valid JSON) is a test cause and named missing fixture paths are
  kept; `missing_input` field parsing preserves camelCase and matches schema/bindings case-insensitively with precompiled
  patterns; the unused `failedRepairsByNode` field is removed.
- Python hiding scan masks comments and single/double/triple-quoted string contents preserving line numbers; bench
  `RepairCountsFromEvents` counts a repair as repaired only when its phase finishes passed (failed build after repair is
  1 failed/0 repaired, failing the 80% measure); docs aligned.

## Final fix round tests

- `go test ./tests/internal/services/build -count=1` — PASS (82 s, full build package).
- `go test ./tests/internal/services/shared ./tests/internal/services/design ./tests/internal/services/intake ./tests/internal/services/research ./tests/internal/services/verify ./tests/internal/commands ./tests/internal/cli/agentcommands ./tests/internal/services/bench -count=1` — PASS.
- `go test ./internal/... -run '^$'` — PASS (compile check).
- Not run: `make verify`, `golangci-lint` (coordinator gate), live bench proof (`NOT_RUN` above), sidecar/runtime suites
  (no sidecar/runtime files changed).
