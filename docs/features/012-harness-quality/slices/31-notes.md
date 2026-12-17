# Slice 31 notes: clean `.forge` folder

The project folder now keeps one top-level page per kind of state and one folder per run:

```
.forge/
  config.json        choices and answers, each once
  intent.yaml        the signed contract, with the target
  spec.yaml          the accepted design
  research.md        facts that were used, with links
  state.json         current phase
  credentials.json   as before
  runs/<run-id>/
    summary.json     one page of numbers and the result
    events.jsonl     the run's event log
    proof.json       the proof sheet of S06
    work/            variants, staged facts, pages, outputs, facets, data handling
  cache/             can be deleted at any time
  judge/, acceptance/, sessions/   kept where the tool gate expects them
  sim/               kept; ignored by .forge/.gitignore (D44)
```

## What moved and how old projects keep working

Every repository reads the new path first, then the newest earlier run work file, then the old top-level path. It
writes only the new path. Both paths stay readable for two releases (S08-085), so an old `.forge` folder loads and
the next write uses the new layout (S08-073):

- `events.jsonl` -> `runs/<run-id>/events.jsonl`; old top-level lines are still read and merged by `seq`.
- `research/claims.jsonl`, `research/reference.json`, `research/gaps.json`,
  `research/facets.json`, `research/facet_outputs/` -> `runs/<run-id>/work/research/...` (the first append moves old
  claim lines into the new file, so nothing is lost).
- `research/brief.md` -> `research.md` at the top of `.forge`.
- `research/pages/` -> `cache/pages/` (old pages still read).
- `variants/<x>/` -> `runs/<run-id>/work/variants/<x>/`; logical paths in records stay `variants/<x>/...`.
- `data_handling.json`, `traceability.json`, `variants/<x>/spec.yaml` -> under `runs/<run-id>/work/`.
- `answers.json` -> the `answers` list of `config.json`; old `answers.json` is still read, and `config.json` wins.
- Runs are listed in `runs/index.jsonl` so cleanup and readers also find them through store wrappers.

The `judge/`, `acceptance/` and `sessions/` folders did not move, so the tool gate rules stay as they were. The
operation folders (`deploy/`, `monitor`, `updates/`, `reports/`, `sim/`) also stay at their fixed paths, because
the scheduler, report renderer and update flow address them there. Update workspaces copy the new paths too.

## Retention and cleanup

`RunCleanupService.Clean` keeps the last 10 runs in full. For older runs it deletes only `runs/<run-id>/work/`,
leaving `summary.json`, `events.jsonl` and `proof.json`. A deployed run (named in `deploy/runs.jsonl`, or a runtime
run folder with `run.json`) is never touched. The service returns the removed file paths and a one-line message
naming the removed runs; `App.FinalizeRun` logs it and the CLI prints it on stderr when anything was removed.
`ClearCache` removes `cache/` any time and reports what was removed.

## Run summary

`RunSummaryService` writes `runs/<run-id>/summary.json` with `schema_version`, `run_id`, `target`, `complexity`,
`framework_checks`, `result` (`ready`/`needs_you`/`failed`), `minutes_working`, `minutes_waiting`, `cost_usd`,
`cost_source`, `tokens {input, output, cached}`, `questions`, `web_calls`, `facts_used`, `facts_kept`,
`denied_calls`, `repairs`, and `proof {passed, failed, not_run}`. Long text stays in the slice-2 texts repository,
and the summary, event log, proof/cache and logs are redacted; page cache text is redacted before saving.

## Findings

- **D114 event log size:** rechecked with a 6 MB legacy log fixture
  (`TestFindLastSequenceReadsOnlyTheLastLineOfABigLog`). Finding the next sequence reads only the last line (0
  whole-file reads). `FindOpenPhases` still reads the readable log once at phase start/end; this is the accepted D114
  finding (no measurable difference at 6 MB) and is guarded by the last-line test above and by D112's skipped-line
  count.
- **D44 `.forge/sim` and sim-inputs:** saving a simulation adds `sim/` to `.forge/.gitignore`; saving a page cache
  adds `cache/`. Recorded node inputs stay under `judge/sim-inputs/`; the label-eval case builder redacts every
  string in them before writing a case (`TestSimInputsSecretIsRemovedFromEvalCases`), and the builder profile still
  cannot read `judge/`.
- **Stale references:** `traceability.json` and the missing rubric are no longer advertised. The design index point
  drops `traceability.json` and `data_handling.json`; intake creates a default rubric file when a judge criterion is
  accepted (`RubricRepository`), and the index names `research.md`. Old `FORGE.md` points the user wrote are kept.

## Tests (T1 to T5)

- T1: `TestOldForgeLoadsAndNextWritesUseNewLayout`, `TestRepositoriesReadNewPathBeforeOldPath`
- T2: `TestSimulationRepositoryKeepsSimAndRunsOutOfGit`, `TestSimInputsSecretIsRemovedFromEvalCases`
- T3: `TestConfigSavesEachAnswerOnceAndKeepsOnlyNonAnswerDecisions`, `TestSavedAnswersReadsOldAnswersFileAndWritesConfigJSON`,
  `TestForgeIndexNamesNoNeverMadeFile`, `TestRubricRepositoryCreatesDefaultRubricOnce`,
  `TestRunIntakeCreatesTheRubricOfAnAcceptedJudgeCriterion`
- T4: `TestCleanupKeepsLastTenRunsAndNeverDeletesDeployedRun`
- T5: `TestRunSummaryWritesExactSchemaAndFields`, `TestRunSummaryRedactsSecrets`,
  `TestFindLastSequenceReadsOnlyTheLastLineOfABigLog`
