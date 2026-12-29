# Forge sidecar protocol, version 1

Forge (Go) talks to its sidecar hosts (TypeScript in `sidecars/typescript/`, Python in `sidecars/python/`) with
JSON-RPC 2.0 over the host's stdin and stdout. This folder is the language-neutral contract both hosts and the Go
client (`internal/sidecar/`) must follow:

| path | what it is |
|---|---|
| `schemas/envelope.schema.json` | the shape of every message |
| `schemas/<method>.params.schema.json`, `schemas/<method>.result.schema.json` | params and result of each method (JSON Schema draft 2020-12) |
| `error_codes.json` | every error code a message may carry |
| `conformance/<nn>_<name>.json` | recorded conversations every host and the Go client replay |

## 1. Rules

- **Transport.** stdin carries Forge → sidecar, stdout carries sidecar → Forge. UTF-8, one JSON object per line,
  `\n` after each, no newline inside a message (a newline in a string is the escape `\n`), at most 8 MiB per line
  (the JSON text without its line ending). stderr is free-form logs; Forge logs each stderr line at debug level and
  never parses it. Nothing else may be written to stdout.
- **Envelope.**
  - request: `{"jsonrpc":"2.0","id":<int>,"method":"…","params":{…}}`
  - notification: `{"jsonrpc":"2.0","method":"…","params":{…}}` (never answered)
  - response: `{"jsonrpc":"2.0","id":<same>,"result":{…}}` or
    `{"jsonrpc":"2.0","id":<same>,"error":{"code":<int>,"message":"…","data":{…}}}` (exactly one of `result` and `error`)
  - Forge's ids are integers from 1. Sidecar → Forge request ids are any JSON string or integer; Forge echoes them back
    byte for byte. Each direction numbers its own requests.
- **No batches.** A JSON array line is answered by hosts with -32600 and `id: null`; Forge ignores it. A line that is
  not JSON is answered by hosts with -32700 and `id: null`; Forge logs it and ignores it.
- **Order.** The first message Forge sends is `sidecar.hello`. A host answers any other method that comes before
  hello with -32600. A host may send notifications and requests before it answers hello.
- **Params.** `params` is always an object (`{}` when empty). Hosts ignore params fields they do not know (forward
  compatibility). Unknown methods are -32601, except the reserved name `test.not_a_capability`, which no host ever
  announces and every host answers with -32001.
- **Capabilities.** A host lists in its hello result only the methods whose transcripts pass in its own suite.
  Forge never sends a method the hello result did not list (`sidecar.hello` and `sidecar.shutdown` are always allowed).
- **Gate.** Before every tool call the host sends `gate.decide_tool_call` and waits at most 5 s. A timeout, an error
  response or `allow: false` means the tool does not run. `capture: true` means the tool does not run and the host
  answers the model with a stub. The SDK hands back the answer to `output_schema_json` by calling its own
  `StructuredOutput` tool; Forge allows that tool (rule `structured_output`) only in a run that sent a schema.
- **Shutdown.** On `sidecar.shutdown` the host answers `{}`, flushes stdout and exits 0 within 2 s. When stdin
  reaches end of file the host exits too. Forge kills the host's whole process group when it has not exited after
  the 2 s grace.

## 2. Methods

Required fields are **bold**. Raw JSON fields (`output_schema_json`, `structured_output_json`, `input_json`,
`data`) carry JSON, never base64.

| method | direction | params | result |
|---|---|---|---|
| `sidecar.hello` | Forge → sidecar | **forge_version**, **protocol_version** | **protocol_version**, **language** (`typescript`\|`python`), **sdk_version**, **capabilities** (string array), custom_tools? (bool), unavailable? {code: `sdk_not_installed`\|`sdk_incomplete`} |
| `agent.run` | Forge → sidecar | **run_id**, **phase**, **profile_name**, system_prompt, **prompt**, **model**, allowed_tools, write_allowlist, max_turns, token_budget, output_schema_json, resume_session_id, working_directory, thinking_level (`off`\|`low`\|`medium`\|`high`), thinking_token_limit | **session_id**, final_text, structured_output_json, **usage** {model, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_usd, session_models?, reported_cost?, helper_calls?, has_unreadable_helper_calls?, over_budget_tokens?}, **stop_reason** (`completed`\|`max_turns`\|`budget`\|`aborted`\|`error`\|`length`), error_reason (`answer_format`) |
| `agent.fork` | Forge → sidecar | **session_id**, working_directory | **session_id** |
| `agent.abort` | Forge → sidecar | **run_id** | **aborted** (bool), usage (as in `agent.run`) |
| `text.extract` | Forge → sidecar (Python) | **html**, **url** | **text**, title |
| `sidecar.shutdown` | Forge → sidecar | (empty object) | (empty object) |
| `agent.event` | sidecar → Forge, notification | **run_id**, **event** {**at** (RFC 3339 UTC), **run_id**, **type**, data (object)} | — |
| `gate.decide_tool_call` | sidecar → Forge, request | **run_id**, **phase**, **profile_name**, **tool_name**, **input_json** (object), target_path, effect_class (`read`\|`write`\|`external_write`\|`unknown`) | **allow**, **capture**, **rule**, **reason** |
| `tool.call` | sidecar → Forge, request | **run_id**, **tool_name**, **input_json** (object) | **text**, is_error? (bool) |

`working_directory`, `max_turns` and `token_budget` may be left out; a host then uses its own default.
A host drops the top-level `$schema` key of `output_schema_json` before handing it to the SDK: Claude Code checks
the schema with a validator that knows no draft 2020-12 meta-schema, and fails the run when one is declared.
`usage.session_models` is a list of {model, input_tokens, output_tokens, thinking_tokens, thinking_tokens_known,
cache_read_tokens, cache_write_tokens, web_search_requests?}: the totals of the whole session per model, from the SDK's
`modelUsage` (TypeScript) or `model_usage` (Python). `thinking_tokens_known` is true only when the SDK reported
`thinkingTokens` for that model, so a missing count stays unknown instead of a measured 0. A host leaves the key out when
the SDK gives none. Forge subtracts the totals it saved for the session before, and prices the rest itself; it never
trusts `cost_usd` for that. `web_search_requests` is left out when it is 0; OpenRouter charges a fee for each search.
`usage.reported_cost` is {model, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_usd}: the cost
OpenRouter names in the last stream event of each answer (`message_delta`, `usage.cost`), added up over this run, with
the tokens of those answers. Helper calls of the SDK (page reading) are not streamed, so their tokens are in
`session_models` only. A host leaves the key out when no answer named a cost, and for calls made with the user's own provider key. A call
with a cost of 0 counts only when every call of the run has a cost of 0: next to paid calls the 0 is a missing number.
`usage.helper_calls` is a list of {generation_id, model}: the calls the SDK made on its own. A host finds them with a
receiver on 127.0.0.1, with a free port and a secret path, that runs for one `agent.run`. The SDK's child process sends
its OpenTelemetry log events there (only the log variables are set, and for the child only). The host keeps the
`request_id` and `model` of every `api_request` event whose `query_source` is not `sdk`, each id once, and drops
everything else; an export above 4 MiB is refused. Forge then reads the cost of each id from OpenRouter.
`usage.has_unreadable_helper_calls` is true when such an event has no id of OpenRouter (`gen-…`) or no model, and when an
export is too large or not JSON, because it can hold such an event. The cost of that call is missing, so Forge calls the
run an estimate. A host leaves the key out when it could read everything.
A host starts no receiver, and leaves `usage.helper_calls` out, when the user or an administrator has telemetry. Both
hosts look in the same places (`telemetry_settings.ts`, `telemetry_settings.py`). These reach the SDK's child process
although the hosts load no settings files (measured with Claude Code 2.1.332; the copy of a server's settings reaches it
only without Forge's address and key):

| Place | No receiver when |
|---|---|
| the environment | a telemetry variable (`OTEL_*`, `CLAUDE_CODE_ENABLE_TELEMETRY`, tracing) or a proxy is set |
| `managed-settings.json` and `managed-settings.d/*.json` in `/Library/Application Support/ClaudeCode` (macOS) or `/etc/claude-code` (Linux) | `env` names such a variable, a program makes settings or headers (`policyHelper`, `otelHeadersHelper`), or the file is broken or cannot be read |
| `com.anthropic.claudecode.plist` in `/Library/Managed Preferences`, or in a user's folder there | it exists |
| `remote-settings.json` in `CLAUDE_CONFIG_DIR` or `~/.claude` (the copy of a server's settings) | as for managed settings |
| the address and the key, also without such a copy, because a server's settings can arrive while the child process starts | the child process does not have Forge's own: the environment must have `ANTHROPIC_BASE_URL=https://openrouter.ai/api`, a key in `ANTHROPIC_AUTH_TOKEN` and no other provider variable (`ANTHROPIC_API_KEY`, `ANTHROPIC_UNIX_SOCKET`, `CLAUDE_CODE_USE_*`, `_CLAUDE_CODE_ASSUME_FIRST_PARTY_BASE_URL`), and no managed settings or global config may set one (`env`, `apiKeyHelper`) |
| `state/hybrid-settings.json` in the same folder (such a copy in another form) | it exists |
| `.claude.json` in `CLAUDE_CONFIG_DIR` or the home folder, and the older `.config.json` in `CLAUDE_CONFIG_DIR` or `~/.claude` | as for managed settings |
| Windows and WSL | always, because a policy can be in the registry |

`settings.json` files of the user and the project do not reach the child process, so a host does not look at them.

`usage.over_budget_tokens` is set when a finished answer passed the token budget with its last numbers. The answer is
kept, because it is already paid. A run that still wants to call a tool or the model is stopped with -32004.
A run that ends early (budget, abort, SDK failure) has no result message; its `usage` then holds the tokens the host
counted so far. `agent.abort` answers with the same `usage`, because Forge may have stopped waiting for the run's answer.
Result schemas say `"additionalProperties": false`; params schemas allow extra fields.

Example `agent.event` line:

```json
{"jsonrpc":"2.0","method":"agent.event","params":{"run_id":"run-20261128T090000-a1b2c3","event":{"at":"2026-11-28T09:00:01Z","run_id":"run-20261128T090000-a1b2c3","type":"assistant_text","data":{"text":"Reading the spec."}}}}
```

A text of an `assistant_text` or `tool_result` event is cut to 8 192 characters plus `…[truncated]` in `text`.
When it was cut, the same event also carries `full_text` with the whole text, once, up to 256 KiB of UTF-8 (the
largest text that still fits in one protocol line of 8 MiB even when every byte is escaped). Above that limit the
sidecar sends `text_too_long: true` instead of `full_text`; Forge then saves no full text and keeps the cut `text`.

## 3. Error codes (`error_codes.json`)

| code | name | Go error (`internal/apperrors/sidecar_errors.go`) | exit |
|---|---|---|---|
| -32700 | parse_error | `ErrSidecarCallFailed` | 1 |
| -32600 | invalid_request | `ErrSidecarCallFailed` | 1 |
| -32601 | method_not_found | `ErrSidecarCallFailed` | 1 |
| -32602 | invalid_params | `ErrSidecarCallFailed` | 1 |
| -32603 | internal_error | `ErrSidecarCallFailed` | 1 |
| -32001 | capability_not_supported | `ErrCapabilityNotSupported` | 9 |
| -32002 | run_aborted | `ErrSidecarRunAborted` | 10 |
| -32003 | upstream_sdk_error | `ErrSidecarUpstream` | 9 |
| -32004 | budget_exceeded | `ErrSidecarBudgetExceeded` | 10 |

`error.data` is passed to Forge's caller unchanged (for -32002/-32003/-32004 it holds the partial `agent.run` result).

## 4. Conformance transcripts (`conformance/<nn>_<name>.json`)

```json
{
  "schema_version": 1,
  "name": "agent_run_with_events",
  "description": "agent.run streams two events and returns a result",
  "requires_capabilities": ["agent.run"],
  "fake_core": {"events": [{"type": "assistant_text", "data": {"text": "Hello"}}], "tool_calls": [], "result": {"session_id": "sess-1", "…": "…"}},
  "steps": [
    {"from": "forge",   "message": {"jsonrpc": "2.0", "id": 1, "method": "sidecar.hello", "params": {"forge_version": "dev", "protocol_version": 1}}},
    {"from": "sidecar", "message": {"jsonrpc": "2.0", "id": 1, "result": {"protocol_version": 1, "language": "$any_string", "sdk_version": "$any_string", "capabilities": "$any_array"}}}
  ]
}
```

- `unavailable` (optional, S11): when a helper has no agent capabilities it says why with a code only, never local path or
  error text: `{"code": "sdk_not_installed"}` when the SDK package is missing, or `{"code": "sdk_incomplete"}` when
  it loaded partially. A hello result without the field still works; Forge treats it as "reason unknown".
- `requires_capabilities`: a host skips (and reports by name) a transcript whose methods it does not announce.
- `sdk_unavailable` (optional, S11): names an unavailable code (`sdk_not_installed` or `sdk_incomplete`); a host
  replays the transcript as if the SDK did not load with that code. Used by the hello reason cases 12 and 13.
- `fake_core` is a language-neutral script each host turns into its stubbed SDK:
  - `model_calls`: `{id, input_tokens, output_tokens, cache_read_tokens, cache_write_tokens, cost_usd}` items, streamed
    before the events as the SDK's `message_start` and `message_delta`;
  - `telemetry_calls`: `{request_id, model, query_source}` items the SDK's child process sends as telemetry before the events;
  - `events`: `{type, data}` items the run emits, in order, as `agent.event` notifications;
  - `tool_calls`: `{tool_use_id, tool_name, input}` items the run attempts, in order, after the events; each one goes
    through `gate.decide_tool_call` and emits one `gate_decision` event;
  - `wait_for_abort`: when true the run does not finish until `agent.abort` arrives;
  - `result`: the final `agent.run` result, or `error: {code, message}` for a run that fails.
- `steps` are in wire order. A `raw` step (`{"from": "forge", "raw": "not json"}`) sends a literal line; only Forge
  steps may be raw.
- Placeholders match any value of a kind: `$any_string`, `$any_timestamp` (RFC 3339), `$any_number`, `$any_array`,
  `$any_object`. Objects match when every recorded key matches; extra keys are allowed, except inside `result` of a
  sidecar message.
- Hosts replay the `forge` steps and assert the `sidecar` steps. The Go test
  (`tests/internal/sidecar/conformance_test.go`) replays the `sidecar` steps through a fake sidecar and asserts the `forge`
  steps; its fake announces in hello exactly the methods the `forge` steps call, and `sidecar.shutdown` comes from
  `Client.Close`.

| file | proves |
|---|---|
| `01_hello.json` | hello request and result shape |
| `02_agent_run_with_events.json` | events arrive as notifications before the result |
| `03_gate_deny.json` | the host asks the gate before `Write` to `.forge/judge/x`; Forge denies with `read_denied`; the tool does not run; the run completes |
| `04_gate_error_denies.json` | Forge answers the gate with error -32603; the tool does not run |
| `05_agent_abort.json` | `agent.run` (id 2), then `agent.abort` (id 3) → `{aborted: true}`, and id 2 is answered with -32002 |
| `06_capability_not_supported.json` | `test.not_a_capability` → -32001 |
| `07_malformed_line.json` | a raw line `{not json` → -32700 with `id: null`; the host keeps serving |
| `08_shutdown.json` | `sidecar.shutdown` → `{}` and the host exits 0 |
| `09_agent_run_session_models.json` | `usage` carries the session totals per model, with the web searches |
| `10_agent_abort_usage.json` | `agent.abort` and the aborted run both answer with the tokens and the cost counted so far |
| `11_agent_run_reported_cost.json` | `usage` carries the cost the provider named in its answers |
| `12_hello_sdk_not_installed.json` | hello carries `unavailable.code` `sdk_not_installed` when the SDK package is missing |
| `13_hello_sdk_incomplete.json` | hello carries `unavailable.code` `sdk_incomplete` when the SDK package is incomplete |
