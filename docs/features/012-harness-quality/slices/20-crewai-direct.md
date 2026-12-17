# Slice 20: CrewAI done properly (direct build, agents and tasks, tokens)

Ledger: S01-015, 090, 146; S02-005, 043 to 046, 096, 118, 122; S05-103, 113; S06-071, 091, 101.
Spec: S01 step 5 CrewAI row; S02 step 4 CrewAI; S06 part 5 CrewAI row; decisions D11, D16, D70 (crewai 1.15.52, mcp 1.30.0, Python 3.11-3.13), D85, D87 (CrewAI storage folder inside project), D101 (keeping readiness check free for CrewAI belongs here), D117. Depends on slice 16 blocks, slice 17 Python direct build/productProgram, slice 18 proof runs.

## Facts
- CrewAI orchestrator today: `internal/assets/python/project/crewai/orchestrator.py:27-29` role/goal/backstory constants; `CrewAiLlmClient.complete` builds 1 agent + 1 Task + Crew `:58-82` (allow_delegation=False `:73`, Task `:76`, Crew `:77`), `framework_available` `:34`, `run` `:39`, `make_llm_client` `:46`, kickoff/HTTP error `:105-112`. Tokens hardcoded 0 `:82`; CountingLlmClient sums `internal/assets/python/project/common/forge_runtime/llm_client.py:215-229`; old test pins 0-token unknown `internal/assets/python/tests/test_span_cost_source.py:38`.
- Requirements `internal/assets/python/project/crewai/requirements.txt:1-2` unpinned today (slice 6 renders from versions.json pinned). Python target is generic family target `compile-target/python/target.go:82-87,110-147,170,205-226,233-242` (no framework branches); `IsPythonFamilyFramework` `internal/services/intake/framework_choice.go:84`.
- Stubs `internal/assets/python/node_body_stub.py.tmpl:1-18`; return contracts `compile-target/python/target.go:38-45`; no agent.task/text.write/code.custom block code yet.
- Shared runtime: `internal/assets/python/project/common/forge_runtime/entrypoint.py:30-45,48-59,63-111,120-125` (`--check`, `--run-once`, `run_once` injectable environment/clock/connector_factory/llm_client, `build_llm_client` hook). CrewAI runs each AI call as one-agent crew `run_workflow.py:114-124,196-204` + orchestrator `:39-41,58-82`. Approvals `approvals.py:28-31`; effect gate `effect_gate.py:13-16`; idempotency `entrypoint.py:90-93`.
- Load check today `compile-target/compile_service.go:34-35,148-158,361-381`, `compile_service_guards.go:115-142` tolerates `framework_available=false` (slice 6 makes missing not-ready). Deploy python family already `deploy_service.go:116-123,1162-1178`, guard `deploy_service_guards.go:129-137`.
- Lint generic `can_be_built_rule.go:44-54`; no crewai-specific rule. Slice 17/18 code (BuildStrategy/proof_service/ProductRunner/--proof) is not merged in this checkout; base on those branches after their merge.
- Tests: `tests/internal/services/build/python_target_test.go:33-34,57,223-237`; `compile_service_python_test.go:47-71`; `framework_export_service_test.go:219-248`; runtime `internal/assets/python/tests/test_frameworks.py:170-221`, `test_main_entrypoint.py:60-68`; goldens only agentsdk/n8n/typescript (no python/crewai); e2e framework fixed tests `framework_fixed_e2e_test.go:56-75,110-123`, `framework_fixed_paths_e2e_test.go:112-173,214-289,418-429`.

## Behaviour
1. Direct CrewAI build through Python runtime family/BuildStrategy; `exports/crewai/` with named agents/tasks from design, right Python/pinned requirements, shared cases; no TypeScript intermediate; proof runner uses real CrewAI package (never fake the framework; fake only feed, model answer, send).
2. Each AI step becomes a named agent. New optional SpecNode fields `role`, `goal`, `backstory` (or block settings) with block default like "News editor"; each agent has one task with expected output and output schema. Neighbouring AI steps that pass only their result form ONE crew with several tasks; an approval, a check or a send ends the crew. Two AI steps in sequence -> two named agents in one crew. No delegation between agents by default. `agent.task` and `approval.ask` blocks work inside CrewAI (`text.write` = agent+task, `agent.task` = agent with listed tools, `code.custom` = model writes Python).
3. Read used tokens from the CrewAI result instead of writing 0 (confirm exact field with pinned crewai 1.15.52); record them in spans; tokens above 0 in real CrewAI proof; CountingLlmClient keeps working.
4. CrewAI storage folder set to a folder inside the project for every run Forge starts (D87); readiness check free/cheap for CrewAI (D101); missing package says not done/not run, never passed; load check with `framework_available: true` and pinned version required.
5. Proof: expected agents ran and used tokens >0; a CrewAI product whose AI step does not call CrewAI fails proof; demo workflow passes every proof sheet row except real email in CrewAI; every CheckSpec accepted spec compiles for CrewAI; demo intent valid with same blocks.

## Tests (red first)
| Row | Test |
|---|---|
| T1 | Direct CrewAI build; no TS intermediate; pinned requirements; shared cases; load check needs real framework_available true |
| T2 | Each AI step named agent with role/goal/backstory defaults+overrides and one task with expected output/schema; two AI steps -> two agents; neighbouring AI steps one crew; approval/check/send ends crew; delegation off |
| T3 | Used tokens read from CrewAI result not 0; span records tokens/cost source; CountingLlmClient; `test_span_cost_source` updated with record decision if needed |
| T4 | agent.task and approval.ask blocks in CrewAI; code.custom writes Python; storage folder inside project; readiness check free; missing package not done |
| T5 | Proof runner: expected agents ran, tokens >0; product whose AI step bypasses CrewAI fails; demo proof sheet CrewAI all rows except real email |
| T6 | Design/CheckSpec compile CrewAI with same blocks; lint/checks per framework; docs/glossary updated |

## Out of scope
LangGraph (21), Agent SDK (22), n8n (19), templates/SETUP (23), real email, other S02 steps.
