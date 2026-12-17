# Slice 21 implementation notes

- LangGraph is built directly through the Python runtime family (`pythonBuildStrategy` with framework `langgraph`).
  There is no TypeScript intermediate and no `portEveryBody` call; builder prompts ask for Python and write Python
  bodies with the `python_body` schema. `ProductProgramFor("langgraph")` is `tested` in `exports/langgraph`, and
  `CheckSpecForFramework` uses the LangGraph target (block checks, no TypeScript target problems). `requirements.txt`
  pins `langgraph==1.3.4` and `mcp==1.30.0`; `forge_workflow.json` carries framework `langgraph`, the spec hash, the
  design edges and ordered node definitions; shared cases are copied into `exports/langgraph/tests/fixtures/`.
- `internal/assets/python/project/langgraph/orchestrator.py` builds the real graph from `workflow.edges`: one graph
  node per spec step (`workflow_node_<id>`), root edges from steps with no incoming design edge, and conditional
  edges after every step whose path map holds that step's design successors (plus the end route). Branch,
  `flow.condition`, check and `on_fail: route(x)` decisions therefore appear as branches in the graph, not as a
  straight-line chain in `workflow.order`. Each graph node calls `workflow_run.step(node_id)` and routes along the
  edges the shared engine opened, so approval, retry, null bindings, route and send-only-once stay in the shared
  runtime. `framework_steps` counts graph node calls in `options.framework_metrics`.
- The shared runtime records steps bypassed by the design as skipped (matching the sequential Python/TypeScript
  runtimes), including a step between a routed failure and the failure target before a kill.
- Approval state: when a graph node raises `awaiting_approval`, the conditional edge ends the graph and the run
  writes `runs/<run-id>/checkpoint.json` with the graph state, status and pending entry step. Running again with the
  same run id starts at the earliest active step without a saved output (the pending approval step, or an earlier
  step whose saved output was lost), using Forge's approval file; finished steps keep their saved outputs, so the
  news/model/connector step is not called again. Approval payload edits or a changed send value stop with
  `approval_mismatch` and send nothing.
- Blocks inside LangGraph: `text.write` is a graph node with one shared model call; `agent.task` is a graph node with
  a capped tool loop (`step_cap`, tools through connectors, one final answer turn at the cap); `approval.ask` uses the
  shared approval file and checkpoint; `code.custom` writes Python into `nodes/<id>_body.py`.
- Proof: `main.py --proof` for LangGraph runs the real `langgraph` package (only feed, model answer and send are
  fakes). On a full run with a branch and approval it pauses at the approval file, approves it, resumes the same
  run id, and reports `branches`, `resumed_after_approval`, `rerun_steps`, `graph_nodes`, `graph_edges` and
  `framework_steps`. `internal/services/simulate/proof_service.go` checks the LangGraph full-run row: reported graph
  nodes/edges equal the design, a branch was taken along a direct successor, no finished step ran again after
  approval, and a design with an approval step actually resumed.
- Detector: For LangGraph the detector keeps checking both labels, the `langgraph` requirement and design edges in
  `forge_workflow.json`, and now also requires `orchestrator.py` to build the graph from `workflow.edges`
  (S01-057).
- Documentation: `docs/glossary.md` defines LangGraph graph and LangGraph approval checkpoint;
  `internal/assets/frameworks/langgraph.md` describes the real graph, blocks, approval checkpoint and the shared
  engine; `internal/assets/python/project/common/README.md` says python, crewai and langgraph are direct.
- Tests: `internal/assets/python/tests/test_langgraph_direct.py` (graph from edges, branch, shared step call,
  blocks, tool loop cap, approval checkpoint resume without news rerun, approval_mismatch, free check, real
  LangGraph package proof with branch and approval resume) and `tests/internal/services/build/langgraph_direct_test.go`
  (direct build strategy, pinned requirements/edges/hash/blocks, CheckSpec, detector S01-057, accepted specs compile,
  docs/glossary, load check). Existing tests updated for LangGraph tested status and new graph edges.
- Review fixes: `build_graph` records the compiled graph's nodes, edges and each conditional route target in
  `framework_metrics`; `--proof` emits and the judge checks that recorded evidence (no graph/branch evidence fails a
  full run; approval specs require resume evidence). `agent.task` refuses non-read tool/operation names in
  `ValidateSettings` and at runtime (`tool_not_allowed`), so a send/write tool never reaches a connector. The
  LangGraph detector strips Python strings, docstrings and inline comments and requires executable
  `workflow.edges` plus `add_conditional_edges`. Skipped steps after a terminal stop match the sequential runtime.
  Dead langgraph route constants/helper and the unused `start_nodes` parameter are removed.
- Re-review fixes: `approval.ask` output is decision-independent (`approved`, `decided_by: "person"`) so the previewed
  approval payload matches the resumed output for `cli`, `proof` and whole-output bindings; resuming after an approval
  starts every active step whose saved output is missing, including sibling branch descendants; Go and Python split
  digit-containing tool names the same safe way (`list2items` reads, `SEND2list` and `list2send` write); `--proof`
  emits and judges `conditional_routes` targets, including branch consistency and failed-check failure routes.
