# S42 cases (summary; full text in the spec)
EARS: run selection (all / chosen / unknown / blank / duplicates), one node process per node via RunBounded,
argument list, per-case classification, file-level crash and no-tests, exit-code cross-check, run error, ctx cancel,
missing test file, node unavailable (CheckVersion), layer status, metrics, failure text cap, report cap, logging.
Edge cases (edge-case-finder checklist): empty spec, zero selected, duplicates, whitespace ids, missing file, FileExists error,
huge stdout, non-XML stdout, nested suites (depth), skipped-only, todo, exit 0 with failures, exit 1 without failures,
timeout failure type, infra marker, cancelled ctx before/during, node missing, message with secrets/control chars → kept as data, truncated.
Open questions: worker limit default (4), per-node timeout (5 min), cancel error type (ctx.Err raw), syntax error = error_infra.
