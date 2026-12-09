# S31 review (quote-verifier)

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/adapters/text_extractor_html.go, sidecars/python/forge_sidecar/text_extract.py | Head not closed by a body-content start tag, so pages without `</head>`/`<body>` gave no text | fixed (round 1, new T11/T32 rows) |
| F02 | major | fixer | internal/services/quote_verifier_service_guards.go | `sourceOutcomeForRefusal` branches untested | fixed (table test over 7 refusals) |
| F03 | major | fixer | internal/services/quote_verifier_service.go | Extractor-error to cancelled path untested | fixed (T27 test with cancelling extractor) |
| F04 | minor | human | internal/services/quote_verifier_service.go | Final URL lost on page-cache hit, so primary-https rule differs on rerun | fixed (settled by recorded decision: `.url` file beside text) |
| F05 | minor | fixer | sidecars/python/tests/test_sidecar_host_dispatch.py | S16 test edited outside Owns cell, order check weakened | fixed (order restored, deviation documented) |
| F06 | minor | fixer | internal/services/quote_verifier_service.go | Shared helpers live in use-policy file | fixed (comments, decision recorded; move deferred) |
| F07 | minor | fixer | internal/apperrors/quote_verifier_errors.go | Error messages and codes untested | fixed (new errors test) |

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 90.9%, minimum 60%)
- lint: not run (golangci-lint not installed)
- extra: passed (typescript-sidecar, python-sidecar 243 passed / 1 skipped, typescript-runtime)
- make verify exit code 0

## Verdict

ready. 0 blockers and 0 majors open; all required checks passed; lint not run.
