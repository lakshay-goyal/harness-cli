# Slice 20 implementation notes

- CrewAI is built directly through the Python runtime family (`pythonBuildStrategy` with framework `crewai`). The
  builder writes Python bodies with the `python_body` schema; there is no TypeScript intermediate and no
  `portEveryBody` call. Block nodes (`text.write`, `agent.task`, `approval.ask`, `code.custom`, shared blocks) are
  compiled by the block writers and are not rewritten by the builder. `CheckSpecForFramework` no longer adds
  TypeScript target problems for CrewAI, and `ProductProgramFor("crewai")` is `tested` in `exports/crewai`.
- `SpecNode` has optional `role`, `goal` and `backstory` fields (schema and variant-proposal schema updated). They
  travel into the node definition when set; the Python orchestrator and `compile-target/definitions/crewai_agents.go`
  use the same defaults: `text.write` -> "News editor", `agent.task` -> "Task agent", legacy llm/agent ->
  "Forge workflow step"/"Forge workflow agent". Each AI step gets one named agent and one task with expected output
  and output schema; `allow_delegation` is false. Neighbouring AI steps with an edge and inputs only from the
  previous step run as one crew; an approval, check, send, branch or any other non-AI step ends the crew.
- Token field confirmed from the pinned `crewai==1.15.52` source: `CrewOutput.token_usage` (a `UsageMetrics` with
  `prompt_tokens`, `completion_tokens`, `total_tokens`, also exposed as the plain dict `usage_metrics`). The
  orchestrator reads per-agent deltas when available, else the aggregate on the first task response; tokens flow
  through `LlmResponse` and `CountingLlmClient` into spans with `cost_source: "unknown"` (D31). A 0-token result stays
  `unknown`, never free; the old `test_span_cost_source` test is kept and a positive-token test was added.
- D87: the CrewAI orchestrator always points `CREWAI_STORAGE_DIR` at `<export>/.crewai` (inside the project) when it
  imports CrewAI; the build product environment also sets it to `exports/crewai/.crewai`. The old test that kept a
  user-set folder outside the project was updated to the D87 rule.
- D101: the `--check` readiness path stays free: it uses `importlib.util.find_spec` and `importlib.metadata.version`
  without importing CrewAI, and proof checks availability before importing. The product environment check for a
  CrewAI project's own `.venv` is free too: it reads `.dist-info` metadata, module files, unconditional `Requires-Dist`
  entries and late-package `RECORD` files instead of starting Python on every run or deploy. Missing or broken packages
  still give the same "not installed", "cannot be imported", wrong-version and late-package reasons; a notice-only
  package stays a warning for a deployed product. Missing CrewAI reports "not done: CrewAI is not installed" and never
  passed; the Go proof demo test skips with that wording when the package is absent in this environment.
- Proof: the Python `--proof` line reports `framework_steps`, `agents` and `tokens`. The Go proof runner checks the
  printed framework on every scenario, requires `framework_steps > 0` on the full run (empty input and a failed
  source may legitimately run no AI step), and for CrewAI's extra full-run row requires every expected agent role
  (from `definitions.CrewAIAgentRoles`) to have run and used tokens to be above 0. The proof model wrapper is a real
  CrewAI `BaseLLM` subclass that takes its answer from the injected proof model client, so the real CrewAI package
  runs tasks/agents and reports usage while only the model answer, feed and send are fakes.
- Runtime tests: `internal/assets/python/tests/test_crewai_direct.py` (named agents/tasks, crew grouping, approval
  ending crew, tools on `agent.task`, approval.ask, code.custom Python, tokens, proof metrics, free check/missing
  package). Shared conformance child uses a fake CrewAI package for the package-free conformance cases.
- Documentation: `docs/glossary.md` defines CrewAI agent step, CrewAI crew, CrewAI storage folder and used tokens;
  `internal/assets/frameworks/crewai.md` reflects direct build, named agents/tasks, crew boundaries and tokens.

## Validation fix round

- Direct Python/CrewAI verify now uses the real Python product tests: L1 runs `main.py --test-node <id>` for every
  tested node and reads its JSON result; L2 writes an edge case into the product and runs `main.py --edge-test` with
  the same schema checks, seeded samples and producer-to-consumer flow as the TypeScript harness. Node is never asked.
- `agent.task` tools now import `BaseTool` from `crewai.tools` (the 1.15.52 location) so real `crewai.Agent` accepts
  them. Block AI tasks carry their fixed JSON Schema in `expected_output` and the task description, and the CrewAI
  orchestrator parses the answer as a JSON object and validates it against that schema; a plain-text, invalid-JSON or
  wrong-shape answer raises `MalformedResponseError` instead of passing raw text, and a valid block answer is unwrapped
  into the block's `text`. A mocked probe against real `crewai==1.15.52` passed.
- Proof checks every expected AI step occurrence, not unique role strings, so two steps sharing one role still need
  two agent runs. The design test now runs the demo news-email intent through the design service for CrewAI.
- Update shadow runs for Python products use the live environment when present, or the candidate environment when
  the live one was moved outside; a forced Python is the fallback simulation program. The live-install hold fixture
  sits in `.crewai`, which update workspaces never copy, so candidate builds are not blocked by it.

- CrewAI tasks keep `request.system` (in the agent backstory and task description) and later crew steps carry the
  previous task's result as their input context; block nodes run through the same `run_node` dispatch and body loading
  in `--edge-test` and `--test-node`, and the readiness check reads `pyvenv.cfg` (version and range), checks RECORD
  completeness for every required distribution chain, and reports the environment Python version without starting Python.
