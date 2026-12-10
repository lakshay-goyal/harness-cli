# S83 review (forgebench-seed-expansion)

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | fixer | internal/repositories/bench_task_repository_seed_data_test.go | ad-spend-report persona id mismatch (spec 4.3 `shop-owner` collides with S59; R09 uniqueness wins) | fixed (table expects `plant-shop-owner`; decision recorded) |
| F02 | blocker | fixer | internal/assets/bench/tasks/cold-outreach-prospects/persona.yaml | persona answered the typed `canary_runs` slot with prose; intake rejected it; A/B e2e had no headline | fixed (`canary_runs` neutral answer "1" in internal/adapters/persona_prompter.go, plus unit test; file outside Owns cell) |
| F03 | minor | fixer | docs/features/002-forge-v1/built/S83-forgebench-seed-expansion.md | built doc described a knowingly red test and gave no real check results | fixed |

## Checks

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test_e2e | passed |
| cover | passed (92.3%, minimum 60%) |
| lint | not run (golangci-lint is not installed) |
| extra: test-sidecars (pytest) | passed (243 passed, 1 skipped) |
| extra: test-runtime (node --test) | passed |
| extra: test-race | failed: `TestRedactTextHandlesLargeTexts` (internal/services/secret_scanner_test.go:423) is a timing test, too slow under -race (49s). S83 does not touch that code. All other packages pass under -race. Because of this, `make verify` exits 2 at test-race, so test-e2e, sidecars, runtime and cover were run as separate make targets. |

## Verdict

ready. 0 blockers and 0 majors open. fmt_check, vet, build, test, test_e2e and cover all passed. Open note: the pre-existing slow race test in S83-untouched code makes the combined `make verify` stop at test-race; lint is not run.
