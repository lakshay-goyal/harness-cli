# S16 · Agent sidecar (Python): test manifest

Written by `feature-tdd` on 2026-12-09, on branch `feature/002-S16-agent-sidecar-python` (base `feature/002-forge-v1`).
Rows T01–T29 come from spec §7. T30 is the e2e row handed to wire-wave-2 (S20), so it is not written here. Rows T31–T55
are new. They come from the edge-case-finder list (step 2, below).

All tests are pytest under `sidecars/python/tests/`, with no plugins (async code runs through `asyncio.run()`). The
shared fakes are in `sidecars/python/tests/fakes/`. "red: import" means the test module fails to collect with
`ModuleNotFoundError: No module named 'forge_sidecar'`, so every test in it is red. The two process-level files
(`test_stdio_guard.py`, `test_process.py`) import nothing from the package. They start a child Python and fail on assertions.

How the red state was checked: the host has Python 3.14.6 but no pytest, so `make test-sidecars` prints
`NOT RUN (pytest missing)`. The suite was run with `pytest==9.2.0` (the spec D19 pin) in a throwaway venv outside the worktree:
`cd sidecars/python && <venv>/bin/python -m pytest -q tests` → 17 collection errors (`No module named 'forge_sidecar'`) and
8 failed (the process tests). To check that the tests can pass and don't contradict each other, they were also run against
a throwaway scratch implementation in a copy outside the worktree. That run gave 212 passed and 1 skipped, stable over 5 runs.
The skip is T13, which needs `claude-agent-sdk` and is reported as skipped, never as passed. No scratch or production
file is in this branch.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R24 | test_is_supported_python_accepts_3_11_and_later | `sidecars/python/tests/test_version_check.py` | red: import (no `forge_sidecar.version_check`) |
| T02 | R05 | test_parse_frame_classifies_every_frame_kind | `sidecars/python/tests/test_json_rpc.py` | red: import (no `forge_sidecar.json_rpc`) |
| T03 | R01, R04 | test_line_splitter_splits_chunks_strips_cr_and_skips_long_lines | `sidecars/python/tests/test_line_transport.py` | red: import (no `forge_sidecar.line_transport`) |
| T04 | R03 | test_frame_writer_writes_compact_frames_in_order_and_drains | `sidecars/python/tests/test_line_transport.py` | red: import (no `forge_sidecar.line_transport`) |
| T05 | R02 | test_stdio_guard_sends_print_and_fd1_writes_to_stderr | `sidecars/python/tests/test_stdio_guard.py` | red: assertion (child exits 1: `forge_sidecar` missing; stdout empty) |
| T06 | R26 | test_create_logger_uses_level_and_defaults_to_warn | `sidecars/python/tests/test_logger.py` | red: import (no `forge_sidecar.logger`) |
| T07 | R06, R07 | test_host_answers_hello_first_and_refuses_methods_before_it | `sidecars/python/tests/test_sidecar_host_dispatch.py` | red: import (fakes import `forge_sidecar.host_services`, `sdk_loader`, `sidecar_host`) |
| T08 | R07, R08, R25, R29 | test_host_without_sdk_announces_no_agent_capabilities | `sidecars/python/tests/test_sidecar_host_dispatch.py` | red: import (as T07) |
| T09 | R08, R09 | test_host_rejects_unknown_methods_ignores_notifications_and_reports_crashes | `sidecars/python/tests/test_sidecar_host_dispatch.py` | red: import (as T07) |
| T10 | R29 | test_registry_lists_agent_capabilities_in_order | `sidecars/python/tests/test_capabilities.py` | red: import (no `forge_sidecar.capabilities`) |
| T11 | R10 | test_validate_agent_run_params_rejects_each_bad_field | `sidecars/python/tests/test_request_validation.py` | red: import (no `forge_sidecar.request_validation`) |
| T12 | R12 | test_to_query_options_maps_request_and_never_preapproves_tools | `sidecars/python/tests/test_options_mapper.py` | red: import (no `forge_sidecar.options_mapper`, `tool_gate`) |
| T13 | R12, R25 | test_sdk_bridge_builds_claude_agent_options | `sidecars/python/tests/test_sdk_loader.py` | red: import (no `forge_sidecar.sdk_loader`). After the build it is SKIPPED without `claude-agent-sdk` (NOT RUN, never passed) |
| T14 | R13 | test_to_forge_events_maps_assistant_user_and_other_messages | `sidecars/python/tests/test_event_mapper.py` | red: import (no `forge_sidecar.event_mapper`) |
| T15 | R14 | test_to_agent_run_result_maps_every_subtype | `sidecars/python/tests/test_result_mapper.py` | red: import (no `forge_sidecar.result_mapper`: `RunState`, `to_agent_run_result`) |
| T16 | R19 | test_usage_tracker_counts_each_message_once | `sidecars/python/tests/test_usage_tracker.py` | red: import (no `forge_sidecar.usage_tracker`) |
| T17 | R17 | test_tool_gate_allows_only_on_valid_allow_and_asks_once | `sidecars/python/tests/test_tool_gate.py` | red: import (no `forge_sidecar.tool_gate`) |
| T18 | R18 | test_tool_gate_denies_on_timeout_error_malformed_abort_and_capture | `sidecars/python/tests/test_tool_gate.py` | red: import (as T17) |
| T19 | R13, R14 | test_run_agent_streams_events_then_returns_completed_result | `sidecars/python/tests/test_agent_runner.py` | red: import (no `forge_sidecar.agent_runner`, `host_services.RunHandle`) |
| T20 | R15, R16 | test_run_agent_maps_sdk_failures_and_keeps_result_before_trailing_raise | `sidecars/python/tests/test_agent_runner.py` | red: import (as T19) |
| T21 | R19 | test_run_agent_stops_a_run_over_its_token_budget | `sidecars/python/tests/test_agent_runner.py` | red: import (as T19) |
| T22 | R11, R20 | test_host_aborts_a_running_run_and_refuses_duplicate_run_ids | `sidecars/python/tests/test_sidecar_host_runs.py` | red: import (as T07) |
| T23 | R21 | test_host_forks_a_session_through_the_sdk | `sidecars/python/tests/test_sidecar_host_runs.py` | red: import (as T07) |
| T24 | R27 | test_conformance_transcripts_replay_exactly | `sidecars/python/tests/test_conformance_replay.py` | red: import (no `forge_sidecar.capabilities`; fakes need `sidecar_host`). Parametrized over `sidecars/protocol/conformance/01…08` |
| T25 | R22 | test_host_shuts_down_after_aborting_runs | `sidecars/python/tests/test_sidecar_host_lifecycle.py` | red: import (as T07) |
| T26 | R23 | test_host_aborts_runs_on_end_and_broken_pipe | `sidecars/python/tests/test_sidecar_host_lifecycle.py` | red: import (as T07) |
| T27 | R28 | test_host_drops_answers_to_unknown_requests | `sidecars/python/tests/test_sidecar_host_runs.py` | red: import (as T07) |
| T28 | R02, R07, R22, R24 | test_real_sidecar_answers_hello_and_shutdown_with_only_frames | `sidecars/python/tests/test_process.py` | red: assertion (`stdout closed early`: `No module named forge_sidecar`) |
| T29 | R23 | test_real_sidecar_exits_zero_when_stdin_closes | `sidecars/python/tests/test_process.py` | red: assertion (all 4 cases: stdin closed, SIGTERM, SIGINT, SIGTERM twice; `stdout closed early`) |
| T30 | R27 | e2e: Go starts the real Python host with `FORGE_CORE=sidecar-py` | `tests/e2e/wave_02_e2e_test.go` | not written: handed to wire-wave-2 (S20) per `.claude/rules/testing.md` |
| T31 | R24, D22 | test_main_module_refuses_an_old_python_without_touching_stdout | `sidecars/python/tests/test_version_check.py` | red: import (as T01; the body also fails: no `__main__.py` to parse) |
| T32 | R05 | test_parse_frame_rejects_bad_ids_non_json_numbers_and_deep_nesting | `sidecars/python/tests/test_json_rpc.py` | red: import (as T02) |
| T33 | R02, §4.10 | test_frame_builders_write_jsonrpc_envelopes | `sidecars/python/tests/test_json_rpc.py` | red: import (as T02) |
| T34 | R01, R04 | test_line_splitter_limit_is_exact_reported_once_and_dropped_at_eof | `sidecars/python/tests/test_line_transport.py` | red: import (as T03) |
| T35 | R02 | test_frame_writer_survives_lone_surrogates | `sidecars/python/tests/test_line_transport.py` | red: import (as T03) |
| T36 | R07 | test_host_answers_a_repeated_or_unusual_hello_with_the_same_result | `sidecars/python/tests/test_sidecar_host_dispatch.py` | red: import (as T07) |
| T37 | R01, R04, R05 | test_host_answers_unreadable_lines_and_keeps_serving | `sidecars/python/tests/test_sidecar_host_dispatch.py` | red: import (as T07) |
| T38 | R08 (protocol README §1) | test_host_answers_the_reserved_test_method_with_capability_not_supported | `sidecars/python/tests/test_sidecar_host_dispatch.py` | red: import (as T07) |
| T39 | R10 | test_validate_agent_run_params_checks_boundaries | `sidecars/python/tests/test_request_validation.py` | red: import (as T11) |
| T40 | R07, R20, R21 | test_validate_hello_abort_and_fork_params | `sidecars/python/tests/test_request_validation.py` | red: import (as T11) |
| T41 | R25 | test_load_agent_sdk_reports_the_reason_and_is_the_only_sdk_import | `sidecars/python/tests/test_sdk_loader.py` | red: import (as T13). Runs without the SDK |
| T42 | R13, D20, §4.4 | test_to_forge_events_cuts_at_exact_limits_and_writes_utc | `sidecars/python/tests/test_event_mapper.py` | red: import (as T14) |
| T43 | R14, §4.8 | test_to_agent_run_result_zeroes_bad_usage_values | `sidecars/python/tests/test_result_mapper.py` | red: import (as T15) |
| T44 | R19, Q03 | test_usage_tracker_budget_boundaries_and_unidentified_messages | `sidecars/python/tests/test_usage_tracker.py` | red: import (as T16) |
| T45 | R18 | test_read_gate_decision_accepts_only_well_formed_answers | `sidecars/python/tests/test_tool_gate.py` | red: import (as T17) |
| T46 | R17 | test_tool_gate_never_caches_calls_without_a_tool_use_id | `sidecars/python/tests/test_tool_gate.py` | red: import (as T17) |
| T47 | R16 | test_run_agent_cuts_long_sdk_error_messages | `sidecars/python/tests/test_agent_runner.py` | red: import (as T19) |
| T48 | R14 | test_run_agent_ignores_messages_after_the_first_result | `sidecars/python/tests/test_agent_runner.py` | red: import (as T19) |
| T49 | R11, R20 | test_host_reuses_a_finished_run_id_and_answers_each_run_once | `sidecars/python/tests/test_sidecar_host_runs.py` | red: import (as T07) |
| T50 | R17, D23 | test_host_numbers_gate_requests_from_one_and_routes_answers_by_id | `sidecars/python/tests/test_sidecar_host_runs.py` | red: import (as T07) |
| T51 | R26 | test_host_never_logs_prompts_tool_inputs_or_outputs | `sidecars/python/tests/test_sidecar_host_runs.py` | red: import (as T07) |
| T52 | R22 | test_host_ignores_lines_after_shutdown | `sidecars/python/tests/test_sidecar_host_lifecycle.py` | red: import (as T07) |
| T53 | R23 | test_host_end_is_idempotent | `sidecars/python/tests/test_sidecar_host_lifecycle.py` | red: import (as T07) |
| T54 | §4.2, R02 | test_real_sidecar_exits_one_when_start_up_fails | `sidecars/python/tests/test_process.py` | red: assertion (the healthy start exits 1: `No module named forge_sidecar`) |
| T55 | §4.2 | test_real_sidecar_runs_from_a_folder_with_spaces | `sidecars/python/tests/test_process.py` | red: error (`FileNotFoundError` copying the missing `forge_sidecar` folder) |

## Test helpers (test paths only)

| file | what it is |
|---|---|
| `sidecars/python/tests/fakes/__init__.py` | package doc |
| `sidecars/python/tests/fakes/fake_clock.py` | `fixed_clock()` = 2026-11-28 09:00:00 UTC (same as `testutil.FixedTime`), `FIXED_TIME_TEXT`, `fixed_clock_one_hour_east()` |
| `sidecars/python/tests/fakes/memory_streams.py` | `MemoryStreamWriter` (a StreamWriter stand-in), `MemoryFrameWriter` (a FrameWriter stand-in with `break_pipe`), `wait_until` |
| `sidecars/python/tests/fakes/fake_sdk.py` | `FakeAgentSdk` / `FakeAgentSession` playing scripts (message dicts, `ToolCallStep`, `RaiseStep`, `WaitForCancelStep`, `IgnoreCancelStep`), `CLINotFoundError`, `ProcessError`, message builders |
| `sidecars/python/tests/fakes/fake_core_sdk.py` | `fake_agent_sdk_from_fake_core(fake_core)` for the transcript replay |
| `sidecars/python/tests/fakes/host_builder.py` | `build_test_host`, `build_test_services`, `RecordingForge`, `memory_logger`, request-line helpers. This file is not in the §4.1 list; it is a test helper |

## Step 2: edge cases checked against the plan

| edge case | decision |
|---|---|
| E01 `\r\n`, blank, `\r`-only line | covered: T03 (CRLF, blank) + new T34 (`\r`-only line, and `\r` at EOF) |
| E02 multi-byte UTF-8 split across chunks | covered: T03 |
| E03 invalid UTF-8 | new T37 (host answers -32700 and keeps serving; spec E02 had no row) |
| E04 limit at exactly 8 MiB vs one byte over; `\n` in a later chunk; reported once | new T34 |
| E05 long line, then EOF with no `\n` | new T34 (`finish()` while skipping returns nothing) |
| E06 last line without `\n` | covered: T03 |
| E07 valid JSON that is not an object | covered: T02 (cases `3`, `"x"`, `null`, `true` added; R05 names them) |
| E08 `id` of the wrong type (bool, float, object, null) | new T32 (`-32600`, `id: null`) |
| E09 NaN/Infinity, deep nesting | new T32 (`-32700`, no crash). Duplicate keys: out of scope (Python's last-wins is kept; JSON allows it) |
| E10 `id` with no method, result or error | new T32 (`-32600` with the id) |
| E11 hello twice | new T36 (same result again) |
| E12 hello `protocol_version` 2 or 0 | new T36 (only types are checked, R07; Forge checks the host's version) |
| E13 blank/long/unicode `forge_version` | new T36 (blank accepted). Long or unicode: out of scope (no rule; the value is not used) |
| E14 request after shutdown was answered | new T52 (ignored, nothing written) |
| E15 `agent.run` with params `null` / absent | new T32 (`params: null` → -32600) + T22 (absent params → -32602 naming `run_id`) |
| E16 `run_id` 128 vs 129, unicode | new T39 |
| E17 empty/whitespace/huge prompt, lone surrogate | T11 (whitespace prompt) + new T35 (lone surrogate in an outgoing frame). Huge prompt: out of scope (already limited by the 8 MiB line rule, T34) |
| E18 lone surrogate in outgoing text | new T35 |
| E19 absolute but missing `working_directory` | covered: T20 (any SDK raise at session open → -32003, no hang). Paths with spaces: new T39 |
| E20 `..` segments, trailing slash | new T39 (accepted and passed through unchanged) |
| E21 `resume_session_id` 128 vs 129, leading `.`/`-` | new T39 |
| E22 `output_schema_json` `{}` | new T39 (valid; mapped as a present schema) |
| E23 `max_turns` float, numeric string, huge int | new T39 |
| E24 `allowed_tools` non-string, `read`, empty name | new T39 |
| E25 abort while finishing / racing the result | new T49 (abort after the run answered → `{aborted:false}`, each id answered once) |
| E26 abort `run_id` non-string or whitespace | new T40 |
| E27 run id reuse after finish (including after an SDK raise) | new T49 |
| E28 gate answer at/after the timeout | covered: T18 (timeout) + T27 (late answer dropped) |
| E29 gate answer extra field, `capture: null`, `allow: "true"` | new T45 |
| E30 gate for 8 MiB or non-serialisable input | out of scope: tool inputs come from the SDK already JSON-decoded, and Forge's client enforces its own line limit (S09) |
| E31 empty or missing `tool_use_id` | new T46 (never cached; Forge is asked each time) |
| E32 parallel gate asks, ids from 1, abort cleanup | new T50 (ids 1, 2; answers routed by id) + T22/T26 (pending ask denied) |
| E33 cancel swallowed by the SDK | covered: T25 (stubborn run, `{}` after the wait) |
| E34 stdout fails mid-run | covered: T26 (BrokenPipeError and ConnectionResetError) |
| E35 SIGTERM twice / end twice | new T53 (host level) + T29 case `SIGTERM twice` |
| E36 stdout guard when fd 2 is closed | new T54 (exit 1, nothing on stdout). Guard run twice: out of scope (`main()` calls it once) |
| E37 launch from a folder with spaces | new T55 |
| E38 `FORGE_LOG_LEVEL` case or spaces | covered: T06 (cases `DEBUG`, `" debug "`, `""` added; exact match, like Go D56) |
| E39 naive or non-UTC clock | new T42 (a +01:00 clock gives the same UTC `at`). Naive clock: out of scope (the clock is injected; production passes an aware UTC clock) |
| E40 `isoformat` with an offset | covered: T14, T42 |
| E41 text cut at 8 192 vs 8 193; tool input at 32 768 vs 32 769 bytes | new T42. Surrogate pairs: out of scope (Python strings count code points, so an emoji is never split) |
| E42 error message cut to 2 000 chars with unicode/newline | new T47 |
| E43 bad `usage` values / cost | new T43 |
| E44 assistant message without `message_id`, `usage: None` | new T44 |
| E45 budget exactly equal to used | new T44 (`>` rule: equal is not over) |
| E46 messages after the first `ResultMessage` | new T48 |
| E47 fork with a path-like or invalid `session_id`, relative directory | new T40 |
| E48 transcripts needing unannounced capabilities | covered: T24 (skip by name, never a pass) |
| E49 old-Python syntax in `__main__.py` / `version_check.py` | new T31 (parses with `feature_version=(3, 7)`; a pretend 3.10 run exits 1 with the message) |
| E50 wrong SDK version / missing `on_failure` | covered: T20 (a raise at session open → -32003, fail closed) + new T41 (import failure). Checking the SDK version at load: out of scope (pinned in `pyproject.toml`, D19) |

## Decisions taken while writing the tests

See the D?? lines returned with this stage. In short:
- `test.not_a_capability` is answered -32001 (protocol README §1, transcripts 06/07).
- The `validate_*_params` functions return `RpcError | None`.
- `RunHandle()` and `GateRequestFailed(code, message)` live in `host_services.py`.
- `RunState` lives in `result_mapper.py`, and `None` stands for "no result message".
- `SidecarHost` exposes `ask_forge` and `send_notification`.
- Several fail-closed defaults cover the edge cases above.
