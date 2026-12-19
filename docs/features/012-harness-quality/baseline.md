# Slice 9 live bench baseline

Status: **BLOCKED** (probe failed; the 15-combination baseline was not run).

- Date: 2026-12-18 (UTC run `2026-12-17T19:45:31Z` to `19:58:43Z`)
- Old binary: Forge of `main` `c70692c` built in scratch (`baseline-main/forge-main`)
- Runner: slice 9 bench runner built from `feature/012-slice-09-bench` at `e3c42067`
- Model and key: `forge-live/.forge` login, model `z-ai/glm-5.3-flash`, repetitions 1
- Real number of live runs: 1 combination (`weekly-sales-report--typescript`), the only probe; the all-15 run was not started after the probe failed
- Real spend: **0.208236925 USD** (OpenRouter key usage delta `0.391121261` -> `0.599358186`; account credits delta `25.399109264` -> `25.607346189`). The old binary's own `run.json` cost `4.5270984 USD` is inflated ~21.7x. Running total live spend for feature 012: **0.286836925 USD** (0.0786 before this probe).
- Probe run: `run-20261217T194531-c07bdb`, status `incomplete`, counts completed 0 / error_infra 1 / cancelled 0, exit 9, wall 792.12 s
- Exact failure (design phase, after intake and research passed):
  `core_upstream_error`: `Failed to provide valid structured output after 5 attempts — /summary: must NOT have more than 600 characters (got 610)`
- Phases: intake passed, research passed, design blocked, build/verify/simulate pending; no scorecard exists.
- Two earlier probe attempts failed setup-only before any model call or spend (missing scratch sidecar path, then missing TypeScript sidecar `node_modules` in the scratch snapshot).
- Scratch diagnostic files: `/private/var/folders/1p/7c9_nmbj7pj9kf6cdkz2ttpm0000gn/T/opencode/slice9-baseline.md`, run output under `.../opencode/baseline-run/bench/runs/run-20261217T194531-c07bdb/`.

## Ledger effect

- S08-067 (baseline of the 10 requests): **BLOCKED** — old `main` + `z-ai/glm-5.3-flash` fails design validation on the first probe; only 1 of 15 combinations ran.
- S08-078 (baseline numbers saved in the feature folder): **BLOCKED** — no 10-request baseline numbers could be produced.
- S08-084 (build order baseline before section 3): **BLOCKED** — baseline was attempted late and failed before completing.

## Owner action

Choose a model that follows the old `main` design schema (or accept the failure as the old baseline), then run the 10 requests / 15 combinations once with Forge `main` `c70692c` and update this file with the real numbers and cost. Remaining live budget: about 14.71 USD of 15 USD. The slice 9 runner needs the old binary's own cost ignored (use OpenRouter usage delta) when setting `--max-cost`.
