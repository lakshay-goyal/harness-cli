# Slice 17 implementation notes

- The direct Python build uses `BuildStrategy` (`python`) with the `python_body` schema. The builder prompt and system
  prompt name only Python; no TypeScript body is passed and no `portEveryBody` translation runs for plain Python.
- Intentionally changed test expectation: `tests/internal/services/build/build_service_prompt_test.go` now expects the
  TypeScript prompt to say `Write only TypeScript.` (S01 step 4: the builder prompt names its family's language).
- Test helper extension: `buildServiceNodeIDOfRequest` also recognizes `exports/<framework>/nodes/<id>_body.py`, so
  Python strategy tests reuse the existing core-adapter fake without changing any existing assertion.
- Unfinished frameworks (CrewAI, LangGraph, n8n, Agent SDK) keep today's path and their build, verify and simulate
  results carry `test_status: "converted, not tested"` and `tested_folder` evidence; they never say `tested`.
- The update workspace mirrors `exports/` product code recursively on install and copy, skipping `.venv`,
  `node_modules`, `.crewai` and caches, so the canary runs new product code while the live environment stays (D88).
- Out of scope by the slice brief and absent on this base: framework detectors/pages/block writers (slices 5, 16) and
  the framework bench request list (slice 9); the checklist test covers the parts this branch owns.

## Validation fix round (9a64e9c9)

- Python `main.py` now has `--eval-node <id> --case <file>` and `--simulate --window ...`: verify and simulation use the
  productProgram contract on plain Python (S01-109 to S01-111); the runtime supports simulate mode with auto-approval.
- Node `src/main.ts` accepts `--proof <case>` (basic shared case driver, including `sample_stubs` for the preflight run).
  The TypeScript golden `src/main.ts` copies were updated for this intentional output change.
- Both build strategies now follow the S01-082 order: framework check, compile blocks, whole-workflow sample run,
  builder writes each part, tests each part, whole-workflow run with the real parts, final compile/export check.
- Python `--test-node` prompt entries were added to the e2e builder script next to the legacy port entries; the guard
  body catches the three mutants so direct Python node tests pass.
- deploy: n8n keeps an explicit legacy branch until slice 19; an unknown ProductProgram now returns its typed error
  instead of falling back to the fixed TypeScript entry.
- Test expectations changed intentionally: the Python unknown-mode test now uses `--unknown-mode` because `--simulate`
  is a real mode; the TypeScript golden `src/main.ts` now includes `--proof`.

- Added `TestUpdateCanaryRunsTheNewExportedCode` (e2e): a real-binary update installs the candidate's exports/ code
  into live and the canary's `runs start` loads the new guard body and writes its marker in the live project folder.
- Python `main.py --simulate` uses the product folder for the workflow and `--project` for the Forge `.forge/sim`
  output folder, so the real plain-Python simulate e2e (`TestSimulatePlainPythonProductRunsThroughMainPy`) passes.

## Review fix round (af218b28)

- Confirmed the only TypeScript golden change is `src/main.ts` (the `--proof` driver and its temporary state folder);
  every other TypeScript golden file stays byte-identical.
- The default builder profile now lists the Python export write paths explicitly (`exports/*/nodes/*_body.py` and
  `exports/*/prompts/*.md`); the Python build checks the profile allowlist before compiling or calling the builder.
- Proof runs keep their state in a temporary folder and remove it; update skips a leftover `.forge-proof` folder.
