# Exported Forge workflow

`forge build` generated this folder from the verified TypeScript build of your workflow. It runs the same nodes
with the same rules (retries, write-once idempotency, approvals, run records and traces) in Python.
Forge keeps verifying and simulating the TypeScript build; this folder is what `forge deploy` schedules when you
picked python, crewai or langgraph.

## Run it

```bash
python3.12 -m venv .venv                       # Python 3.11 to 3.13; skip both lines when Forge made .venv
.venv/bin/python -m pip install -r requirements.txt
cp connectors.example.json connectors.json     # then fill in how to start each MCP server
.venv/bin/python main.py --check               # loads everything; prints one JSON line
FORGE_DIR=/path/to/project/.forge .venv/bin/python main.py --run-once
```

`--run-once` prints the run summary as its last line:
`{"run_id":...,"status":"succeeded|failed|waiting_approval","nodes_run":N,"nodes_skipped":N,...}`.
Exit codes: 0 succeeded, 3 waiting for an approval (`forge approve`, then run again with `--run-id <id>`),
1 failed, 2 usage.

## Files

| Path | What it is |
|---|---|
| `main.py` | the entry point (`--check`, `--run-once`) |
| `requirements.txt` | the packages this project needs, at the versions Forge tested |
| `.venv/` | this project's own Python and packages; stays on this computer (`.gitignore`) |
| `orchestrator.py` | how this framework runs the nodes (plain loop, CrewAI or a LangGraph StateGraph) |
| `forge_workflow.json` | the compiled workflow: run order, edges, node definitions, schemas |
| `nodes/<id>_body.py` | the body of each llm, agent, transform, check and branch node |
| `prompts/<id>.md` | the prompt of each llm node |
| `forge_runtime/` | the shared runtime; do not edit |

## Settings

| Variable | Default | Use |
|---|---|---|
| `FORGE_DIR` | `.forge` next to `main.py` | the state folder: runs, traces, approvals, the idempotency log |
| `FORGE_CREDENTIALS_DIR` | `FORGE_DIR` | the folder holding `credentials.json` from `forge login` |

State files: `runs/<run_id>/run.json`, `runs/<run_id>/trace.jsonl`, `idempotency.jsonl`,
`approvals/<run_id>.json`, `store/<node_id>.jsonl`, all inside the state folder.
