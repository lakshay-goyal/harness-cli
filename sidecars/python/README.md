# Forge Python sidecar host (`forge_sidecar`)

Forge (Go) can run Claude Agent SDK sessions through this host. With `FORGE_CORE=sidecar-py`, Forge starts it as
`<python> -m forge_sidecar` in this folder and talks to it with JSON-RPC 2.0 over stdin and stdout. The protocol is
in [`../protocol/README.md`](../protocol/README.md). `<python>` is `.venv/bin/python` when it exists, else `python3`.

- Python ≥ 3.11. An older interpreter gets a message on stderr and exit code 1.
- stdout carries protocol frames only. `print()`, C extensions and child processes are redirected to stderr at
  the file-descriptor level. Forge starts the host with stdin and stdout as pipes.
- Logs go to stderr at `FORGE_LOG_LEVEL` (`debug`, `info`, `warn`, `error`; anything else means `warn`). Logs
  never contain prompts, params, tool inputs, tool outputs or environment values.
- Capabilities: `agent.run`, `agent.fork` and `agent.abort` when `claude-agent-sdk` is installed, none otherwise.
  The registry is `forge_sidecar/capabilities.py`: adding a capability is one entry there.
- Every tool call is sent to Forge's gate (`gate.decide_tool_call`) first. A timeout (5 s), an error answer, a
  malformed answer or a stopped run denies the tool.

## Set up

```bash
cd sidecars/python
python3 -m venv .venv
.venv/bin/pip install -e '.[test]'      # claude-agent-sdk==0.2.189 and pytest==9.2.0 (needs network)
```

## Run by hand

```bash
printf '%s\n' '{"jsonrpc":"2.0","id":1,"method":"sidecar.hello","params":{"forge_version":"dev","protocol_version":1}}' \
              '{"jsonrpc":"2.0","id":2,"method":"sidecar.shutdown","params":{}}' | .venv/bin/python -m forge_sidecar | cat
```

## Test

```bash
python3 -m pytest -q            # no SDK needed; test_sdk_bridge_builds_claude_agent_options is SKIPPED without it
.venv/bin/python -m pytest -q   # with the SDK installed every test runs
make test-sidecars              # from the repo root; prints NOT RUN when Python or pytest is missing
```

The tests use a fake SDK (`tests/fakes/fake_sdk.py`) and replay every transcript in `../protocol/conformance/`.
They never use the network.

## Files

| file | what it does |
|---|---|
| `forge_sidecar/__main__.py`, `version_check.py` | the old-Python check, then `main()` |
| `forge_sidecar/main.py` | stdout guard, logger, SDK load, event loop, signals, exit code |
| `forge_sidecar/sidecar_host.py` | `SidecarHost`: dispatch, hello, shutdown, requests to Forge, end of input |
| `forge_sidecar/capabilities.py` | the capability registry |
| `forge_sidecar/agent_handlers.py` | `agent.run`, `agent.fork`, `agent.abort` |
| `forge_sidecar/agent_runner.py` | one run: events, gate, budget, result |
| `forge_sidecar/tool_gate.py` | the fail-closed gate |
| `forge_sidecar/sdk_loader.py` | the only `claude_agent_sdk` import: options, gate callbacks, message dicts |
| `forge_sidecar/options_mapper.py`, `event_mapper.py`, `result_mapper.py`, `usage_tracker.py` | the mappings and the token budget |
| `forge_sidecar/json_rpc.py`, `line_transport.py`, `stdio_guard.py`, `logger.py` | frames, lines, stdout guard, logs |
| `forge_sidecar/request_validation.py`, `protocol_types.py`, `sdk_types.py`, `host_services.py` | params checks and shared types |
