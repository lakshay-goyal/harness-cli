# Slice 23 implementation notes — templates, three check levels, SETUP.md, other blocks

- Templates: `internal/assets/templates/{feed-digest-email,sheet-report-email,webhook-to-message}/` are embedded by
  `internal/assets/template_assets.go` and loaded by `compile-target/definitions/templates.go`. Each has a block-only
  `spec.yaml` (no target or framework parts), `tags.yaml` with `written_by: forge`, `sample.json`, and one
  `expected/<framework>.json` product per supported framework (13 files: 6 + 6 + n8n only for
  `webhook-to-message`). The loader refuses missing/broken files with `ErrTemplateInvalid`, checks settings,
  bindings and block support for every supported framework, and never writes a template from a model. Template
  matching in research/design remains slice 29.
- Blocks: the remaining block writers were already present on this base; slice 23 adds the exhaustive
  blocks × frameworks matrix test proving every pair has a working writer with real settings or a typed
  `ErrBlockNotForFramework` refusal naming the supporting frameworks. `trigger.webhook` stays n8n only; `agent.task`
  stays CrewAI/LangGraph/Agent SDK; `list.filter`, `list.limit`, `list.combine`, `fields.set`, `flow.condition` and
  `code.custom` work in every framework through their runtime writers. No generated output has an empty setting,
  placeholder or throwing-only body. L0-11 refuses a not-yet block for a targeted spec with the block name and
  supporting frameworks.
- Three check levels: `internal/services/simulate/product_check.go` adds `CheckProduct`, `ProductCheckReport`,
  `ProductCheckLevelResult` and `ErrProductCheckUnavailable` (exit code 0, `product_check_unavailable`, text starts
  `not checked:`; error lives in `builderrors/product_check_errors.go`). Level 1 checks spec settings/bindings,
  framework detection, no secret values, no placeholders, no raw bindings, and records product read errors instead of
  skipping them; level 2 requires the complete `--check` contract (framework, node count, current spec hash and
  `framework_available`; the Node check line now prints `framework` and `framework_available` and the compile
  service accepts both the old and extended line), requires pinned packages plus `framework_available: true`
  (CrewAI and LangGraph need the pinned version; Agent SDK needs its pinned package in the product; missing
  tools/packages are `not_checked`, never passed); level 3 runs the shared proof scenarios against the real product
  (n8n wraps `CheckN8nProduct`: temporary import and test copy, `ErrN8nImportFailed` on real failure, and carries
  `SharedBlockCases` into passed/unavailable so unchecked shared cases never pass). `CheckProduct` is wired into
  `ProofService.RunProof` (levels 1 and 2, `SkipProof`) for block products; the proof sheet carries
  `ProductCheck`, and `SimulationService` records a `product_check` assertion and ledger row, so simulate, verify
  and proof run the same checks for Node and Python. An omitted `PythonProgram` defaults to `python3` in level 2 and
  level 3 (the proof-service fallback is `python3` when no product environment Python exists). The compile service
  reports Python and Agent SDK products as not checked (`Checked=false`, `NotRunReason` starts `not checked:`) when
  their framework package is absent, `framework_available` is false, the environment is not ready, or the final
  environment turns not ready after the final Agent SDK compile. `T3` tests cover TypeScript/Python real products,
  simulated simulation-pipeline assertions, unavailable CrewAI/LangGraph/Agent SDK, strict incomplete check lines,
  omitted PythonProgram, n8n shared block cases, read errors, local stand-in feed/model/connector server hits and
  sends with second-run-sends-nothing for TypeScript and Python, and conditional real-package runs (skipped with
  "not checked: <framework> is not installed" when the package is absent here).
- SETUP.md: `compile-target/definitions/setup_guide.go` writes `SETUP.md` from the workflow blocks (no model).
  Accounts are ordered Gmail, OpenRouter, n8n (n8n only when the framework is n8n; OpenRouter only when AI
  blocks exist). TypeScript is in the project root and starts with `npm start`; Python/CrewAI/LangGraph are in
  `exports/<framework>/` and run `main.py --run-once` in the local environment; n8n is in `exports/n8n/` and imports
  `workflow.json` then activates; Agent SDK is in `exports/agent-sdk/` and starts with `npm start`. Non-n8n guides say
  the product works only while the computer is on and explain scheduling with the system scheduler. Folder names are
  unchanged. The n8n direct build moves five files (four JSON files + `SETUP.md`) into `exports/n8n/`; the old
  `exports/n8n/n8n/` layout stays gone.
- End-to-end/completeness/version pins: `TestT5NewsEmailTemplateCompilesForAllSixFrameworksFromOneDesign` compiles
  the one `feed-digest-email` design for all six frameworks, checks detector paths/expected products/no empty
  steps/placeholders. `TestFixF05ExpectedProductsMatchActualDeliveryAndRepeatProof` builds every template in its real
  delivery layout, including the direct n8n build into `exports/n8n/`, compares expected folder/start/entry/accounts/
  switch-on/SETUP/actual steps for all templates and supported frameworks, and runs the real product repeat proof
  for TypeScript and Python (first run sends, second sends nothing). CrewAI/LangGraph/Agent SDK/n8n repeat proof
  subtests skip with explicit "not checked" reasons when the real package or pinned container is not available; they
  never pass as checked. `TestT5FrameworkOptionsCompletenessLoop` fails if a framework misses its strategy, product
  program/entry, compile target, framework page, version entry, SETUP guide or template product.
  `shared.GuardFrameworkVersionUpdate` validates one exact pin syntax (rejects `latest`, ranges and spaces) and
  refuses a pin change before all shared block cases pass; the pin test checks the exact pinned versions in
  `versions.json`, every block has `cases.json`, and bad strings are rejected. Owner check: there is no runtime
  framework-pin updater; the owner edits `versions.json` only after the shared runtime cases pass, then runs the
  targeted runtime and pin tests.
- S02-104 bench measure: **NOT_RUN** — this slice made no live bench or model network call and spent no budget. The
  owner must run `qwen/qwen4-35b-a3b` for 10 tries per framework with S08 `forge bench` under the approved budget and
  record the tool/request numbers; the test notes this reason. S02-053 (Agent SDK tool-support bench) likewise stays
  **NOT_RUN** from slice 22.
- Minor fixes: `SetupGuideFor` refuses a missing spec/unknown framework with `ErrInvalidInput` (not `ErrTemplateInvalid`); the template loader refuses placeholder settings including the prompt stub text; product file read errors fail level 1. `n8n_container_runner.go` passes `HOME=/home/node` and `N8N_USER_FOLDER=/home/node` so the real pinned container can write its `.n8n` folder when running as the host user.
- Docs/glossary: `docs/glossary.md` adds Template, Product check levels, Product check unavailable, SETUP.md and
  Framework version pin update rule; root `README.md` now says all six frameworks build directly with blocks,
  templates and `SETUP.md`.
- Changed existing test expectations: the compile-service helper now answers `framework_available: true` with the
  pinned version for a ready environment; Python and Agent SDK compile results are `Checked=false` while not ready
  (matching "not checked, never passed"); golden file lists include `SETUP.md` (typescript x_posting/all_kinds,
  agentsdk job_search_agent/minimal_agent, n8n x_posting/supported_kinds); n8n target/direct-build tests expect five
  files in `exports/n8n/` including `SETUP.md`.

## Commands run (targeted; NOT `make verify` or `golangci-lint`)

- `go test ./tests/internal/services/build -count=1` — passed (templates, setup, matrix, T5/F05 actual delivery layouts and direct n8n build, strict check contracts, compile/environment fixes, goldens, real node checks).
- `go test ./tests/internal/blocks ./tests/internal/adapters/processadapters -count=1` — passed (blocks × frameworks, L0-11, n8n/shared cases, container command flags).
- `go test ./tests/internal/services/simulate -skip 'TestN8nPinnedContainer' -count=1` — passed (three check levels, proof-service and simulation pipeline product check assertions, strict check lines, omitted PythonProgram, local stand-in server proof hits/sends/repeat for TypeScript/Python, n8n shared cases, read errors; real CrewAI/LangGraph/Agent SDK package subtests skip with "not checked: ... is not installed" in this environment).
- `python3 -m pytest internal/assets/python/tests/test_product_modes.py -q` — 20 passed (proof product modes after adding the stand-in server support).
- Real pinned n8n container: `TestN8nPinnedContainerImportCheck` passed (~271s) after passing `HOME=/home/node` and `N8N_USER_FOLDER=/home/node` to the container; `TestN8nPinnedContainerProofSheetIsNotCheckedWhenUnavailable` still failed against the real container because the real `n8n execute --rawData` output did not expose the test-copy output markers (`no output was captured`, send/approval markers missing). This is pre-existing slice 19 S02-107 real-container behavior, not introduced by this slice; it was not skipped or weakened.
- Not run (as instructed for this slice): `make verify`, `golangci-lint`, full e2e suite, live bench/network calls.
