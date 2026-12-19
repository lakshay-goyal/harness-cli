# Slice 4b, review of 1d48e645

Verdict: 0 blockers, 0 majors, 3 minors, 1 nit. F1, F2, F3 and F5 are closed, F4 partly (N2).

Real binary: (a) `resume --answers` with a changed config and nobody there exits 6, names both frameworks and leaves the contract
and the config unchanged. (b) `resume` and `forge -p` ask again when the config changed while the question was open; no or closed
input signs nothing. At 8ee2f0d5 both cases signed crewai without asking.

| Id | Severity | Finding | Fix |
|---|---|---|---|
| N1 | minor | `intake_service.go:1265`: the question shows crewai, the config goes back to typescript while it is open, "yes" signs typescript without asking | Also ask when the confirmed name is not blank and differs from the chosen one |
| N2 | minor | With a blank config, two texts still name the settings or the login as the source (`framework_change_service.go:31`, `framework_lines.go:8`) | Neutral reason, no login claim |
| N3 | minor | No test notices a wrong source in the question text | Assert the whole text |
| Nit | nit | `config_answers.go:93` is a one-line wrapper | Call `FindAnswerForSlot` directly |

Known and accepted: `echo yes | forge -p` counts as a person (documented); closed input is never a yes.
700 intake states and signing from answers files give the same results as at 8ee2f0d5 (`change_answers` was not covered).
Mutations: 6 of 7 noticed; the seventh is N3. Passed: gofmt, vet, -race on eight package groups, 51 e2e tests. Not run by the
reviewer: full e2e, lint, cover, sidecars, runtime, `make verify`.

Re-check of 8e65b8e4 by the coordinator (read the diff, every removed test line looked at): N1, N2, N3 and the nit are closed,
no new finding. The fixer's checks there: gofmt, vet, unit tests, lint and the framework, login and signing e2e tests passed.
