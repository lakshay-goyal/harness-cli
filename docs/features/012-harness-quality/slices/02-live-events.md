# Slice 2: live, complete events

Ledger: S08-010, 014 to 020, 022 to 030, 071, 072, 075, 077, 080, 089. S08-021 only as an event type (slice 5 emits it).
Spec: S08 Part B section 2. Depends on slice 1.

## Facts (`I/` = internal/)
- Event `I/types/adapters_event_adapters.go:34`, sink interface `EventSink` `:49`, payloads `:52-140`. Version 1 and closed type list:
  `I/adapters/eventadapters/events.go:11-47`. Two readers refuse any other version: `event_repository.go:86`,
  `verify/agent_sdk_eval_runner.go:269`. Version writers: `event_log_service.go:85`, `pipeline_service.go:593`, `intake_service.go:643`,
  `exec_service.go:151,472`, `persona_prompter.go:297`, `jsonl_event_sink.go:105`, `sidecars/typescript/src/event_mapper.ts:34`,
  `I/assets/agentsdk/project/src/forge/run_agent.ts:184`.
- One file writer: `EventLogService.Emit` `event_log_service.go:68-122`; redaction `:155-169`. Live listener:
  `observed_event_log_service.go:25-40`. Decorator to copy for phases: `forge_index_phase_service.go:30-58`.
- Held-back research events: `research_facet_service.go:696-751`, workers `:545` with `shared.RunBounded`.
- Sinks that drop events: `judgeadapters/core_judge_adapter.go:46,95`, `verify/eval_set_generator.go:93,134`. Judges: core, codex, fallback, scripted,
  unavailable (`I/app/app.go:699`). Callers: quote_verifier `:434`, spec_review `:115`, monitor `:616`, llm_eval `:678`, holistic_judge `:339`,
  trajectory_eval `:271`.
- `num_turns`: missing in both result mappers, in the result schema (`additionalProperties:false`), in the Go wire struct
  `sidecar_core_adapter.go:107`; a TypeScript test forbids it (`result_mapper.test.ts:65`; the spec reverses that line).
- Cut text: `event_mapper.ts:10-37`, `event_mapper.py:8,92`. Screen: `session_render.go:138,179`, `session_model.go:20,134,193-214`,
  `session_bridge.go:63,82`. Headless: `session_command.go:92-205` (no timer). Questions: `ScreenPrompter.Ask`, `TerminalPrompter.Ask`.

## Behaviour
1. Event version 2 adds `seq`, `phase`, `elapsed_ms`. Both readers accept 1 and 2. `EventLogService` is the only writer: it assigns `seq`
   (strictly rising per project file) under one lock (ADR 0005 note), phase (current phase) and elapsed time since the run started.
2. Research workers send events at once through the shared sink. Delete the buffer and its cap.
3. New types: `phase_started`, `phase_finished` (result, ms), `progress` (label, done, total), `model_call` (role, provider, model, tokens,
   thinking tokens, ms, result, cost and source), `repair` (cause, attempt), `waiting_for_user` (question id; a second event or a
   field marks its end), `framework_check`, `tool_limit`. Phases by a PhaseService decorator; model calls by one Judge decorator around
   every judge plus the helper call sites; repairs at the existing repair loops. No type without a payload struct and a test.
4. Judges get a real sink. Both discard sinks go. Codex: calls and tokens are counted and shown on their own line
   ("Codex: 14 calls, 230,000 tokens, no price") in `/cost`, status and the summary.
5. `num_turns` through both sidecars, schema, Go and conformance.
6. Thinking text is never saved: only tokens, time, level (level is blank until slice 11).
7. Long text: the event keeps the cut text and a `text_hash`; the full text, after the same redaction, is saved once in
   `.forge/runs/<run-id>/texts/<hash>.txt` by a repository. The sidecar must send the full text once; respect the message
   size limits of the protocol, and say what happens above them.
8. Heartbeat: after 15 s without an event, the screen, `forge -p` and long internal commands show the current label and elapsed
   time, then again every 15 s. Use an injected clock or ticker. While waiting for the user, no heartbeat.
   Status line: phase, label, seconds, total cost ("unknown" when not known): `Design      planning (12 s)      total $0.11`.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Version 1 files load; new events carry version 2 and all old fields; unknown version still refused |
| T2 | Two parallel workers: `seq` unique and rising, different times, events visible before the workers end (race detector) |
| T3 | Every new type: emitted at its place with its data. Every judge kind gives `model_call`, also on error |
| T4 | Waiting time and working time are separate numbers |
| T5 | Codex line; unknown cost never shown as $0 |
| T6 | `num_turns` in both sidecars, schema and Go |
| T7 | Long text: cut event plus one file; a secret is absent in both; thinking text is in neither |
| T8 | 30 s silent call with a fake clock: at least one heartbeat, in chat and in `-p`; none while waiting for the user |

## Out of scope
Moving other files of `.forge` (slice 31), tool limits (10), framework check emission (5), thinking level (11).
