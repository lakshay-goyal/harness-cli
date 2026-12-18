# 0011 · Build directly for each framework, with three runtimes and shared test cases

- **Status:** accepted
- **Date:** 2026-12-17
- **Sources:** `docs/features/012-harness-quality/specs/` (S01 Part B steps 4 and 6, S06) · requirement rows S01-080 to S01-089, S01-109 to S01-111, S01-118, S01-135, S01-141 · supersedes D1671 and D1673 of feature 005

## Context
Feature 005 always built and tested one TypeScript project first. `python`, `crewai`, `langgraph`, `n8n` and
`agent-sdk` were converted from that TypeScript build at the end. The Python families were translated node by node by a
model (`portEveryBody`), one model call per step, and that translated code was never tested. The demo run failed a
TypeScript test and produced no n8n workflow at all. Verify and simulate always started `node src/main.ts`, so they
could prove only the TypeScript copy, not the framework the user picked.

D1671 rejected separate tests for each framework because it "would multiply the test surface by six". D1673 allowed
the untested Python translation. This decision replaces both.

## Decision
- **Build directly in the picked framework.** Forge never builds a TypeScript project as an intermediate for another
  framework. The builder writes the family's own language: TypeScript for the Node family and Python for the Python
  family. `portEveryBody` and `legacyFrameworkBuildStrategy` remain unreferenced historical code; no registered
  strategy uses them, and `CheckSpecForFramework` appends no TypeScript rules for any framework.
- **Six build strategies, three runtimes.** `BuildStrategy` has `Framework()` and `Build(ctx, *BuildRun)`.
  The six strategies are registered in `internal/app/app.go`: Node (`typescript`, `agent-sdk`), Python (`python`,
  `crewai`, `langgraph`) and n8n (`n8n`). A missing strategy is the typed internal error
  `framework_has_no_strategy` (exit 1), never a fallback to TypeScript. Every strategy follows the same order: check
  the framework, compile, run the whole workflow with sample data, let the builder write the remaining parts, test each
  part, run the whole workflow again, and check the framework again.
- **Shared test cases.** One JSON case file per step holds inputs and expected outputs. The Node and Python test
  runners read the same files, so cases are written once and cannot drift between runtime families. The shared runtime
  cases under `internal/assets/conformance/runtime_cases/` follow the same rule.
- **One product program.** `shared.ProductProgramFor(target)` returns the tested program, folder and arguments used by
  verify, simulate and deploy instead of the fixed `src/main.ts`: Node runs `node src/main.ts --proof <case>` (regular
  run: this computer's scheduler); Python runs `<environment>/python main.py --proof <case>` (regular run: this
  computer's scheduler); n8n runs through n8n after user activation via `exports/n8n/workflow.json`; `ProductProgramFor`
  returns `tested` for every framework. n8n deploys no legacy TypeScript branch.
- **Unfinished frameworks (historical implementation notes).** The `converted, not tested` fallback, legacy n8n deploy
  branch and legacy strategy were the interim state while slices 19 to 22 were built. All six direct strategies are now
  registered; every framework reports real proof results, and an unknown framework returns its typed error rather than
  falling back to TypeScript.
- **Adding a framework** means: a name in `FrameworkOptions`, a build strategy, a detector, block writers, a framework
  page, a pinned version, a product program, and one bench request.

## Options considered
| Option | Good | Bad |
|---|---|---|
| **Direct build, three runtime families, shared cases (picked)** | every framework gets a real product and real tests; three engines, not six | more code than one TypeScript engine; shared cases must stay in sync with both runners |
| Keep TypeScript first and translate (D1671/D1673) | one engine | wrong language built, untested output, a model call per step, stages prove only TypeScript |
| Six independent engines | clean separation | six test surfaces and six sets of runtime bugs |
| Translate once without tests | cheap | the demo showed it produces code that never runs |

## Consequences
- The TypeScript target output stays byte-identical (goldens); the Node strategy carries today's build path.
- Python products are built directly with the builder, tested with `main.py --test-node` using the shared case JSON
  files, and offer `main.py --test` and `main.py --proof <case>` next to `--check` and `--run-once`.
- `CheckSpecForFramework` no longer adds TypeScript problems for any framework, because no TypeScript intermediate is
  built. All six frameworks run their own direct checks.
- Installing the Agent SDK with `npm ci` and keeping one environment per product follow ADR 0010.
