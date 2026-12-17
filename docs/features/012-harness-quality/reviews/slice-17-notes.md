# Slice 17 implementation notes

- The direct Python build uses `BuildStrategy` (`python`) with the `python_body` schema. The builder prompt and system
  prompt name only Python; no TypeScript body is passed and no `portEveryBody` translation runs for plain Python.
- Intentionally changed test expectation: `tests/internal/services/build/build_service_prompt_test.go` now expects the
  TypeScript prompt to say `Write only TypeScript.` (S01 step 4: the builder prompt names its family's language).
- Test helper extension: `buildServiceNodeIDOfRequest` also recognizes `exports/<framework>/nodes/<id>_body.py`, so
  Python strategy tests reuse the existing core-adapter fake without changing any existing assertion.
- Unfinished frameworks (CrewAI, LangGraph, n8n, Agent SDK) keep today's path and their build, verify and simulate
  results carry `tested_status: "converted, not tested"` and `tested_folder` evidence; they never say `tested`.
- The update workspace mirrors `exports/` product code recursively on install and copy, skipping `.venv`,
  `node_modules`, `.crewai` and caches, so the canary runs new product code while the live environment stays (D88).
- Out of scope by the slice brief and absent on this base: framework detectors/pages/block writers (slices 5, 16) and
  the framework bench request list (slice 9); the checklist test covers the parts this branch owns.
