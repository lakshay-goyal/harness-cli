# CrewAI

## Strengths
- Named agents and tasks match natural-language AI steps.
- Neighbouring AI steps share one crew with several tasks.
- Uses the same Python export folder and `forge_runtime` package as plain Python.
- One pinned version (`crewai==1.15.52`) runs on Python 3.11 to 3.13.

## Limits
- An approval, a check or a send ends the crew; the next AI step starts a new crew.
- Delegation between agents is off by default (it adds cost and loops).
- External writes stay in the workflow engine, never in an agent's tools.
- The readiness check never calls a model and does not start Python for a ready project environment; it reads the
  installed package metadata and files. A missing package says "not done", never passed.

## Official links
Version: 1 · Checked: 2026-12-18
- https://docs.crewai.com/ — CrewAI documentation

## Step mapping
- Each AI step becomes a named agent (role, goal, backstory from the step or the block default, such as "News editor") with one task, expected output and output schema.
- `text.write`: an agent and task for one text answer; the answer must be the block's JSON object (`{"text": ...}`).
- `agent.task`: an agent with the listed tools and a capped step count; the answer must match the block's JSON object.
- `code.custom`: Python source in `nodes/<id>_body.py`.
- `approval.ask`: the shared approval file stops the run and ends the crew.
- Non-AI blocks use the shared Python runtime unchanged.
- Used tokens come from the CrewAI result (`token_usage`) and are saved on the node span.

## Correct example
```python
# nodes/summary_body.py
from forge_runtime.blocks import run_block

def body(inputs, context):
    return run_block("text.write", {"prompt": "Summarise the news items.", "model": "claude-haiku-5-5"}, inputs, context)
```
