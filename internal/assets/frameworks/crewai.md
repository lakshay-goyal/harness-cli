# CrewAI

## Strengths
- Named agents and tasks match natural-language AI steps.
- Uses the same Python export folder and `forge_runtime` package as plain Python.
- One pinned version (`crewai==1.15.52`) runs on Python 3.11 to 3.13.

## Limits
- Each model call starts a crew, so keep AI steps few and focused.
- Delegation between agents is off by default (it adds cost and loops).
- External writes stay in the workflow engine, never in an agent's tools.

## Step mapping
- `text.write`: a one-agent, one-task crew (role, goal, backstory from the step).
- `agent.task`: an agent with the listed tools and a capped step count.
- `code.custom`: Python source in `nodes/<id>_body.py`.
- Non-AI blocks use the shared Python runtime unchanged.
- `approval.ask`: the shared approval file stops the run until a person decides.

## Correct example
```python
# nodes/summary_body.py
from forge_runtime.blocks import run_block

def body(inputs, context):
    return run_block("text.write", {"prompt": "Summarise the news items.", "model": "tier:fast"}, inputs, context)
```
