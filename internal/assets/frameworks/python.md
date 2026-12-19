# Python (plain runtime)

## Strengths
- Standard library only (plus `mcp` when a connector is used), so the export runs with Python 3.11+.
- One shared `forge_runtime` package mirrors the TypeScript runtime's bindings, retries, approvals and failure log.
- `main.py --check` and `main.py --run-once` are the two entry points.

## Limits
- The project folder is an export; Forge runs it with its own `.venv` when packages are installed.
- Plain Python has no agent loop of its own; use `code.custom` or the framework exports for tool use.
- All values cross steps as JSON-serialisable data.

## Official links
Version: 1 · Checked: 2026-12-19
- https://docs.python.org/3.11/library/index.html — Python 3.11 standard library index
- https://docs.python.org/3.11/ — Python 3.11 documentation
- https://openrouter.ai/docs — OpenRouter API documentation

## Step mapping
- `trigger.schedule`: trigger window fields come from `forge_runtime.trigger_window`.
- `action`: `run_action_node` calls a connector; writes pass through the effect gate and idempotency store.
- `llm` / `text.write`: `run_llm_node` reads `prompts/<id>.md` and asks OpenRouter.
- `file.write`: writes the real path only in a live `--run-once` run; tests, proofs and simulations write `<state>/sandbox/files/<path>` instead. `http.read_each` and `text.format` need no model.
- `agent` / `transform` / `check` / `branch`: a `nodes/<id>_body.py` function named `body` (or `build_prompt`).
- `human`: `approval_file_path` stores approvals in `<state>/approvals/<run_id>.json`.

## Correct example
```python
# nodes/summarize_body.py
def build_prompt(prompt_text, inputs):
    import json
    return prompt_text.strip() + "\n\nDATA:\n" + json.dumps(inputs)
```
