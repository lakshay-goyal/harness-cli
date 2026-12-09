# S40 review (llm-node-evals)

## Findings

| ID | Severity | Owner | Summary | Status (round 1) |
|---|---|---|---|---|
| F01 | major | fixer | ErrEvalSetCorrupt named the case position, not the physical line (R07) | fixed: `EvalCase.Line` (untagged), guard reports it, T14 subtests added |
| F02 | major | fixer | Held-out judge reasons and failure text leaked output into results.json and NodeResult (D02, R26) | fixed: `redactHeldOutSample`, T24 extended |
| F03 | minor | fixer | No test for the nine eval errors' messages and codes | fixed: `llm_eval_errors_test.go` |
| F04 | minor | fixer | S34 goldens edited outside the Owns cell | fixed: named in built doc with reason; wave merge must regenerate with -update, not hand-merge |
| F05 | minor | fixer | `EvalGenerationRequest.WorkingDirectory` undocumented | fixed: built doc and decision recorded |
| F06 | nit | fixer | Links compared by exact spelling | fixed: decision recorded (fail closed, T03 row pins it) |
| F07 | nit | fixer | Step 4 early-stop check read oddly | fixed: moved under `if err != nil` with a comment |

Open: 0 blockers, 0 majors. Still handed on: T29 (e2e) to wire-wave-5.

## Checks

From my own `make verify` run (exit 0):

- fmt_check: passed
- vet: passed
- build: passed
- test: passed (includes `-race`)
- test_e2e: passed
- cover: passed (total 91.7%, minimum 60%)
- lint: NOT RUN (golangci-lint is not installed)
- extra: passed (typescript-sidecar, python-sidecar 243 passed / 1 skipped, typescript-runtime 615 passed)

## Verdict

ready. 0 blockers and 0 majors are open, and fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
