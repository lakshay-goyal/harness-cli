# Slice 21: LangGraph done properly (real graph, branches, approval state)

Ledger: S01-016, 091; S02-047, 048, 049, 097, 123; S05-104, 114; S06-072, 102. Also completes the graph-built-from-edges condition of S01-057 (ledger slice 5, detected graph must be built from design edges).
Spec: S01 step 5 LangGraph row; S02 step 4 LangGraph; S06 part 5 LangGraph; decisions D11, D16, D70 (langgraph 1.3.4, mcp 1.30.0), D101, D109, D117, D118. Depends on slices 16 (blocks), 17 (Python direct build), 18 (proof service), 20 (CrewAI pattern).

## Facts
- LangGraph orchestrator today: `internal/assets/python/project/langgraph/orchestrator.py:17-36` `FRAMEWORK="langgraph"`, `framework_available()`; `:39-47` `run()` builds one WorkflowRun and invokes graph with `recursion_limit=len(order)+10`, no saved graph state/resume; `:50-66` `build_graph()` adds one node per `workflow.order` and chains them straight-line with conditional continue/stop only, prefix `workflow_node_`; `:69-85` `NodeStep.__call__` calls `workflow_run.step(node_id)` and returns stopped; no `make_llm_client` (entrypoint fallback `internal/assets/python/project/common/forge_runtime/entrypoint.py:120-125`).
- Shared runtime: `run_workflow.py:57-79` `WorkflowRun.step()/finish()` skips inactive-edge nodes, stops on failure/awaiting_approval; `:113-137` branch/check routing stays in shared runtime (`active_edges`, `_opened_successors`), so LangGraph graph itself never branches on design edges. Model tokens counted via `CountingLlmClient` (`llm_client.py:215-232`), span cost_source unknown.
- Python target: `compile-target/python/target.go:23-34` files, `:66-78,170-192` `forge_workflow.json` has framework, spec_hash, order, edges from `ProjectData.EdgesJSON`, nodes in run order; `:98-147` generic target; `:203-224` stubs; return contracts `:40-46`; no blocks dir/writers yet in this checkout. Approval `run_node.py:189-204` reads Forge approvals file, raises awaiting_approval while pending; rerun starts new `WorkflowRun` (`orchestrator.py:42`).
- D109: detector checks forge_workflow.json holds design edges; graph-built-from-edges is this slice (S01-057). Requirements `langgraph>=0.2`, `mcp>=1.0` unpinned today (slice 6 pins via versions.json).
- Tests: `internal/assets/python/tests/test_frameworks.py:24-67` `FakeStateGraph`, langgraph tests `:77-137` monkeypatch fake graph (no real-package test), approval test expects graph nodes in order and stops at review `:87-94`, missing framework `framework_not_installed` `:126-137`; `test_run_workflow.py:215-230` approval stop/resume same run id; `test_main_entrypoint.py:84-91` wrong framework label. Build tests `tests/internal/services/build/python_target_test.go:33-37,51-81,156-183,223-245`, `compile_service_python_test.go:95-137`; no python goldens; only langgraph e2e reference `wave_07_e2e_test.go:934`.

## Behaviour
1. Direct LangGraph build through Python runtime family/BuildStrategy; `exports/langgraph/` with pinned requirements, forge_workflow.json edges/label/hash; shared cases; proof runner uses real LangGraph package (never fake framework; fake only feed, model answer, send).
2. Build the real LangGraph graph from `spec.edges`: one graph node per spec step; `flow.condition`, checks and failure routes become conditional edges so the graph drawing/structure equals the design (a branch in design gives a branch in graph); `build_graph` must use edges, not a straight-line order; detector condition "graph is built from design edges" satisfied (S01-057).
3. Each graph node still calls the shared engine step (`workflow_run.step`) so approval, retry, null bindings, route, send-only-once keep one implementation; `agent.task` and `approval.ask` blocks work inside LangGraph; text.write = graph node with model call; agent.task = graph node with limited tool loop; code.custom = model writes Python.
4. Approval: save the graph/workflow state, end the graph, and continue later from saved state without rerunning finished steps, using Forge's approval file; after approval the news step is not called again; changed payload at send stops approval_mismatch; checkpoints are real LangGraph state or equivalent persisted workflow state.
5. Proof: graph took the expected branch and continued after approval without running old steps again; framework_steps >0 (count where LangGraph framework called); demo workflow passes every proof sheet row except real email; every CheckSpec accepted spec compiles for LangGraph; demo intent valid with same blocks.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | build_graph uses spec edges; branch/condition/check/failure routes become conditional edges; a design branch produces graph branch; no straight-line chain |
| T2 | Graph node calls shared engine step; approval/retry/null binding/route/send-only-once reuse; agent.task/approval.ask/text.write code.custom in LangGraph |
| T3 | Approval saves state, ends graph, resumes later from saved state without rerunning old steps; news not called again; approval_mismatch on changed payload |
| T4 | Real LangGraph package runs in proof (not fake); expected branch taken; resumed after approval skipping old steps; framework_steps >0; demo proof sheet LangGraph |
| T5 | Direct build exports/langgraph pinned requirements/edges label/hash; shared cases; CheckSpec accepted specs compile; detector graph-from-edges condition (S01-057) |
| T6 | Design/compilation rules per framework; docs/glossary updated |

## Out of scope
Agent SDK (22), n8n (19), CrewAI (20), templates/SETUP (23), real email, other S02 steps.
