# LangGraph

## Strengths
- The workflow becomes a real LangGraph `StateGraph`: one graph node per spec step, built from the design's edges.
- `flow.condition`, checks and failure routes are real conditional edges, so the drawing matches the design.
- Every graph node still calls the shared engine step, so approvals, retries, null bindings, routes and
  send-only-once keep one implementation.
- Pinned `langgraph==1.3.4`, `mcp==1.30.0`, Python 3.11 to 3.13.

## Limits
- The graph is generated from `spec.yaml`; do not add nodes or edges that the design does not name.
- An approval saves the graph/workflow state in a checkpoint, ends the graph, and continues later from that state.
- Model calls run through the shared OpenRouter client, not a framework-specific chat model (used tokens stay unknown).
- Each graph node is one workflow step; never put several spec steps into one graph node.

## Official links
Version: 1 · Checked: 2026-12-18
- https://docs.langchain.com/oss/python/langgraph/overview — LangChain LangGraph documentation

## Step mapping
- `flow.condition`: a graph node whose output chooses conditional edges to `true_node` or `false_node`.
- Check and any step with `on_fail: route(x)`: conditional edges route success and the failure step.
- `text.write`: graph node with one model call; `agent.task`: graph node with a capped tool loop (`step_cap`).
- `approval.ask`: the graph saves state and ends; the same run id resumes after the approval file is decided.
- `code.custom`: Python source in `nodes/<id>_body.py`.
- Other blocks use the shared Python runtime.

## Correct example
```python
def build_graph(graph_module, workflow, workflow_run):
    graph = graph_module.StateGraph(RunState)
    for node_id in workflow.order:
        graph.add_node(graph_node_name(node_id), NodeStep(workflow_run, node_id))
    for edge in workflow.edges:
        # design edges become graph edges and conditional routes
        graph.add_conditional_edges(graph_node_name(edge[0]), route(edge[0]), path_map(edge[0]))
    return graph.compile()
```
