# Slice 19 implementation notes (n8n direct build, import check and proof)

- Direct n8n build: `n8nBuildStrategy` is registered in the six strategies. It calls the n8n target once (no
  TypeScript compile/export, no builder runs), places the four files directly in `exports/n8n/` (`workflow.json`,
  `workflow.mock.json`, `forge_workflow.json`, `compile-report.json`), and removes the old one-level-deeper copies.
  `ErrN8nImportFailed` is the typed check error (`n8n_import_failed`, exit 6).
- Blocks/catalogue: the n8n writer fills real settings for every news block from the catalogue (scheduleTrigger cron,
  rssFeedRead url, httpRequest method/url/timeout, filter/if conditions with if two outputs, removeDuplicates
  operation/logic/dedupeValue, limit maxItems/keep, aggregate aggregateAllItemData, set assignments, chainLlm +
  lmChatOpenRouter with openRouterApi, gmail send/sendAndWait with options.limitWaitTime, dataTable
  forge_failures_log with message/level, code jsCode). A finished block product has no `needs_setup` step; notes
  keep the safe-reading limit, Gmail/OpenRouter/data table setup and the two differences:
  - approval email means two emails each run; Forge can send directly instead only if the user agrees;
  - removeDuplicates marks items seen before sending; retry the send and write titles and links to the failure log.
  Failure routes use the node error output (`onError: continueErrorOutput`) and retries set `retryOnFail`/`maxTries`.
  The embedded `node_types.json` is Forge's own; `gmail` 2.2 is emitted and older 2.1 files still import.
- Licence (D02): no n8n `nodes.json` or generated file is stored. `scripts/check_n8n_catalogue` is a developer tool
  that checks names, versions and required settings against a developer-provided n8n file. **Owner action item
  (not a code blocker, S02-063): a person with legal responsibility must confirm the Sustainable Use License handling
  before release.** ADR 0012 records the pinned temporary container decision.
- Check levels (`simulate.CheckN8nProduct`): level 1 rules incl. no empty setting, no placeholder, framework detector
  and no `needs_setup`; level 2 pinned temporary container imports the file (`--network none`, temporary folder);
  level 3 test copy from `workflow.mock.json` runs twice: it removes chat-model sub-nodes, replaces feed, AI answer,
  approval, send and the dataTable failure log (and httpRequest for offline shared block cases) with local Code
  stand-ins, and routes source-failure and refused-send outputs to the failure-log stand-in, with an early Remove
  Duplicates memory finding. Unavailable docker/image says `not checked: <reason>`, never
  passed; a real failure returns `ErrN8nImportFailed`. ADR 0012.
- Proof runner (`n8nProofRunner`): proves import and no empty setting, uses the S02 test copy/import, reports
  `framework n8n` and `framework_steps`, checks the 24h schedule with `internal/cron` and runs the workflow twice
  (not 24 times) with the proof sheet note; demo proof sheet passes every row except real email with a scripted
  container stand-in; unavailable container rows say `not done: not checked: <reason>`.
- Deploy/run: `productProgram` for n8n is tested `exports/n8n/`; deploying or starting an n8n workflow no longer
  starts TypeScript, and refuses local-cron with `ErrN8nRunsInN8n` (runs inside n8n after the user activates it).
  Detector reads top-level `forge_workflow.json` + `workflow.json` + spec hash. `ImportN8nWorkflow` roundtrip keeps
  the same steps in order and maps feed.read/list.new_only/list.limit/list.combine back.
- Tests added/updated: `tests/internal/services/build/n8n_direct_slice19_test.go`,
  `tests/internal/blocks/n8n_slice19_test.go`, `tests/internal/services/simulate/n8n_proof_check_test.go`,
  `tests/internal/services/adopt/n8n_roundtrip_test.go`; existing expectations updated for direct n8n status and
  routes; n8n goldens regenerated through the test `-update` flag (retryOnFail/maxTries fields and the corrected
  retry note).
- Review fixes: n8n simulate uses the S02 import/test-copy container check and never runs node on `workflow.json`;
  n8n LLM node evals report not checked (unknown) instead of a fake node pass; simulate/verify tests assert no node
  run. Test copies now change real node settings (`FeedEmpty`, `SourceFails`, refused send/failure-log markers)
  instead of URL fragments, and the failure-log dataTable is replaced by its Code stand-in in the container.
  `FindEmptySettings` reports empty lists; condition list values are encoded as JSON strings; non-email approval
  channels are refused; the n8n build export line says the import check has not run (no contradictory `tested`).
- S02-037: the n8n writer test checks every shared block case, and the optional container check executes each
  positive shared `cases.json` case once in the pinned `--network none` container, reporting
  `SharedBlockCases: passed: <count> ...`, `failed: <reason>` or `not checked: <reason>`; shared-case test copies
  replace `httpRequest` with an offline Code stand-in (`forge_offline_http`) while normal product test copies keep
  the real `httpRequest`. S02-107: real n8n import/run commands with the pinned image were not verified here
  because `n8nio/n8n:2.50.14` is not available locally; the real container tests skip with `not checked: ...` and
  the `--network none` container runner contract is covered with a fake docker process runner.
- Skipped/not checked: `TestN8nPinnedContainerImportCheck` uses the real pinned image `n8nio/n8n:2.50.14`; on this
  machine it skipped with `not checked: the pinned n8n image n8nio/n8n:2.50.14 is not available locally` (docker is
  installed, the image is not). No real email or network was used.

- Re-review fixes: (F1) CheckSpecForFramework("n8n") adds only the shared spec checks and the n8n target check,
  never the TypeScript target's block/language rules, so JavaScript code.custom passes L0-17 and compiles; (F2)
  simulate and proof pass the current spec hash into CheckN8nProduct/n8nProofRunner, which require label hash ==
  compile-report hash == current spec hash, so stale exports fail level 1/proof; (F3) verify and the L1/L2 runners
  skip Node test-file runs for n8n (zero Node requests), report L1/L2 as not checked (unknown), and let the n8n
  simulation/proof layer cover the product; (F4) list-level `items` conditions read the n8n item stream
  (`$input.all()`) instead of `$json["items"]`, and the feed test copy returns real rssFeedRead item shape (sample
  item at top level, `return []` for empty). (F5) adopt treats output 2 of an if node with onError
  continueErrorOutput as its error output and restores on_fail; (F6) the 24-hour schedule wording is gated to n8n
  and requires schedule runs; (F7) a FileExists error while cleaning old n8n files returns
  ErrWritingCompiledProject; (F8) placeholder matching uses precise TODO markers and known Forge text, so a real
  TODO-list prompt/URL passes; (F9) level 1 validates workflow/mock block settings and expression bindings and scans
  all product files for secret-like values before passing.

- Re-review fixes (R1-R12): (R1/R5) test copies replace the dataTable failure log with a separate Code stand-in,
  source-fails throws in the feed stand-in and routes its error output to the failure-log node, refused-send no longer
  marks the failure log on the send output and routes to the separate failure-log node; the scripted container now
  follows the test copy graph and records which nodes ran; ADR 0012 records the failure-log stand-in. (R2) block
  node on_fail routes must name an existing direct successor in BlockProblems and n8n guards, so CheckSpec/Compile
  refuse dangling/wrong routes. (R3) approval.ask defaults a missing message and rejects an explicit empty one;
  fields.set requires at least one field in schema and writer. (R4) container runs with `--user <uid>:<gid>` so
  mounted files/folders work on Linux Docker. (R6) n8n report note and intake warning no longer say n8n is unverified
  or must be installed before build; goldens updated. (R7) unchecked n8n build omits tested status/folder in result,
  export, CLI JSON and agent run_build output. (R8) CheckN8nProduct takes a required current spec hash. (R9) level 1
  validates workflow.mock.json as well as workflow.json. (R10) execute output parser accepts multi-line JSON and log
  lines; real n8n output format remains unverified (S02-107). (R11) app reads pinned n8n image version from
  versions.json and fails startup loudly if missing. (R12) list.limit uses converted settings consistently.

- Re-validation fixes (slice 19): shared-case test copies replace `httpRequest` with an offline Code stand-in
  (`forge_offline_http`) for the `--network none` container while normal product test copies keep the real
  `httpRequest`; a failed shared block case is never discarded when a later shared case's container call errors or
  turns unavailable (the earlier failures return `ErrN8nImportFailed` first); the simulate note for passed levels
  with shared block cases not checked reports the `SharedBlockCases` reason instead of "did not pass"; the
  list.limit writer test asserts `keep == "lastItems"` for the shared `from_end` case and `"firstItems"` otherwise.

- Re-review fixes (slice 19 n8n): (M1) simulate and verify claim `exports/n8n` / `tested` and add the tested-folder
  note only when the n8n container check actually passed; unavailable/unknown and failed checks leave the tested
  folder and status empty. (m2) the execute output parser decodes each JSON object with `json.Decoder` and keeps the
  last one, tolerating trailing log lines, multiple objects and nested objects. (m3) the glossary, product comments
  and these notes match the actual test copy: chat-model sub-nodes removed, failure-log stand-in, source-failure and
  refused-send routing, and the offline httpRequest stand-in for shared block cases.

- Real pinned n8n 2.50.14 verification (S02-107 resolved): `n8n execute --file` is removed in 2.50.14 and
  `--rawData` is now `--rawOutput`; `execute --id=<id> --rawOutput` starts only an Execute Workflow Trigger or a
  manual trigger, and the serialized workflow needs a top-level id. The container runner now writes a temporary
  runnable copy with `id: forge-check-workflow`, imports it with `import:workflow`, and runs
  `execute --id=forge-check-workflow --rawOutput`; it parses the real `data.resultData.runData` node outputs and
  treats a non-success `status`, missing JSON, missing run output or a missing `Execute Workflow Trigger` as a
  failed run (n8n 2.50.14 exits 0 after `execute` errors). The test copy adds the documented Execute Workflow
  Trigger stand-in `Forge Test Copy Trigger` (one workflow input `sample`, linked like the product trigger);
  the delivered `workflow.json` and `workflow.mock.json` stay unchanged. Empty/unreadable output makes check
  level 3/shared cases fail and proof rows `not_done: not checked: ...`, never passed. The real pinned image
  runs use `--network none`, host uid/gid, `HOME=/home/node`, no image pull, temporary folders removed after the
  call, and disable optional n8n diagnostics/templates/runners startup for the offline CLI. Real results:
  `TestN8nPinnedContainerImportCheck` passed (import + level 3 + all shared positive block cases) and
  `TestN8nPinnedContainerProofSheetIsNotCheckedWhenUnavailable` passed every row except the real-email row
  (repeat-run sent nothing; source-fails, refused-send and approval-rejected rows passed their behavior checks).
