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
  and proof run the same checks for Node and Python block products. `CheckProduct` runs levels 1 and 2 in
  `ProofService.RunProof` only for non-n8n block products; n8n uses `n8nProofRunner`/`CheckN8nProduct`. An omitted
  `PythonProgram` defaults to `python3` in level 2 and level 3 (the proof-service fallback checks the product's
  `.venv` path via `pythonProgramFor` before falling back to `python3`). The compile service
  reports Python and Agent SDK products as not checked (`Checked=false`, `NotRunReason` starts `not checked:`) when
  their framework package is absent, `framework_available` is false, the environment is not ready, or the final
  environment turns not ready after the final Agent SDK compile. `T3` tests cover TypeScript/Python real products,
  simulated simulation-pipeline assertions, unavailable CrewAI/LangGraph/Agent SDK, strict incomplete check lines,
  omitted PythonProgram, n8n shared block cases, read errors, local stand-in feed/model server hits with per-endpoint
  assertions, first-run recorded sends and second-run-sends-nothing for TypeScript/Python, and conditional real-package
  runs (CrewAI/LangGraph skip only when the package is absent; Agent SDK runs the real package with
  `FORGE_REAL_AGENT_SDK_NODE_MODULES` against the stand-in feed server and its own local Messages stand-in). Level 1
  skips Forge's metadata folder `.forge` (state, research, profiles, logs, audit) so dirty non-product files never fail
  a TypeScript root product check. The compile check also refuses an extended check line naming another target
  framework (`typescript` vs `agent-sdk`) and reuses `shared.JSONText` for the expected line.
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
  for TypeScript, Python and Agent SDK when the real package is present (first run sends, second sends nothing).
  CrewAI/LangGraph run when their real package is installed and skip with "not checked: <framework> is not
  installed" only when absent. n8n has no CLI `main.ts`/`main.py --proof` entry; its proof rows run through
  `n8nProofRunner` (`internal/services/simulate/n8n_proof_runner.go`) using pinned-container import and a test copy
  (shared cases). The generic build repeat-proof helper skips n8n with that fixed reason rather than claiming the
  container is unavailable. A missing package or fixed
  reason never counts as passed. `TestT5FrameworkOptionsCompletenessLoop` fails if a framework misses its strategy, product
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
- Minor fixes: `SetupGuideFor` refuses a missing spec/unknown framework with `ErrInvalidInput` (not `ErrTemplateInvalid`); the template loader refuses placeholder settings including the prompt stub text; product file read errors fail level 1; level 1 skips `.forge` metadata and a symlinked `node_modules` entry. `n8n_container_runner.go` runs with `--user uid:gid`, `HOME=/home/node`, `N8N_USER_FOLDER=/home/node`, the temporary `n8n-data` mounted at `/home/node/.n8n`, and `N8N_DIAGNOSTICS_ENABLED=false`, `N8N_TEMPLATES_ENABLED=false`, `N8N_RUNNERS_ENABLED=false`.
- Docs/glossary: `docs/glossary.md` adds Template, Product check levels, Product check unavailable, SETUP.md and
  Framework version pin update rule; root `README.md` now says all six frameworks build directly with blocks,
  templates and `SETUP.md`.
- Changed existing test expectations: the compile-service helper now answers `framework_available: true` with the
  pinned version for a ready environment; Python and Agent SDK compile results are `Checked=false` while not ready
  (matching "not checked, never passed"); golden file lists include `SETUP.md` (typescript x_posting/all_kinds,
  agentsdk job_search_agent/minimal_agent, n8n x_posting/supported_kinds); n8n target/direct-build tests expect five
  files in `exports/n8n/` including `SETUP.md`.

## Commands run (targeted; NOT `make verify` or `golangci-lint`)

- `go test ./tests/internal/services/build -count=1` with `FORGE_REAL_AGENT_SDK_NODE_MODULES` pointing at the real Agent SDK package — passed (templates, setup, matrix, T5/F05 actual delivery layouts and direct n8n build, strict and target-matched check contracts, compile/environment fixes, goldens, real node checks; the Agent SDK repeat proof ran the real package and passed).
- `go test ./tests/internal/blocks ./tests/internal/adapters/processadapters -count=1` — passed (blocks × frameworks, L0-11, n8n/shared cases, container command flags).
- `go test ./tests/internal/services/simulate -skip 'TestN8nPinnedContainer' -count=1` with `FORGE_REAL_AGENT_SDK_NODE_MODULES` set — passed (three check levels, proof-service and simulation pipeline product check assertions, strict check lines, omitted PythonProgram, local stand-in server per-endpoint hits, first-run sends and second-run-sends-nothing for TypeScript/Python and the real Agent SDK package, n8n shared cases, `.forge` metadata skip, symlinked `node_modules` skip, read errors; real CrewAI/LangGraph package subtests skip with "not checked: ... is not installed" in this environment).
- `python3 -m pytest internal/assets/python/tests/test_product_modes.py -q` — 20 passed (proof product modes after adding the stand-in server support).
- Real pinned n8n container: resolved by `54f0e16b`/`26e5b434` and D136: the runner imports a workflow with an id then runs `n8n execute --id=<id> --rawOutput`, parses `data.resultData.runData`, and treats non-success/missing output/exit-0-with-error as failed, never passed; the test copy carries a documented `Forge Test Copy Trigger`. `TestN8nPinnedContainerImportCheck` and `TestN8nPinnedContainerProofSheetIsNotCheckedWhenUnavailable` pass against the real `n8nio/n8n:2.50.14` image (all proof rows except real email, ~7m16s); S02-107 is DONE.
- Not run (as instructed for this slice): `make verify`, `golangci-lint`, full e2e suite, live bench/network calls.
