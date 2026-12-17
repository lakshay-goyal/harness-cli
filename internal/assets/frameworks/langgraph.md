# LangGraph

## Strengths
- The workflow becomes a `StateGraph`; branches and failed checks become real conditional edges.
- Every graph node still calls the shared engine step, so approvals, retries and "send once" stay consistent.
- Pinned `langgraph==1.3.4`, Python 3.11 to 3.13.

## Limits
- The graph is generated from `spec.yaml`; do not add nodes that the spec does not name.
- An approval saves the state and ends the graph until the person answers.
- Model calls run through the shared OpenRouter client, not a framework-specific chat model.

## Step mapping
- `flow.condition`: a graph node whose output chooses the edge.
- `text.write` / `agent.task`: graph nodes that call the model with an optional tool loop.
- `approval.ask`: the graph stops with a pending approval and resumes from saved state.
- Other blocks use the shared Python runtime.
- Trigger scheduling is outside the graph; the trigger node reads the run window.

## Correct example
```python
# The generated graph node for "summarize" calls the shared engine step:
def run_step(state):
    continued = workflow_run.step("summarize")
    return {"stopped": not continued}
```
