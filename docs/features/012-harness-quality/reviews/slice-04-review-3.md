# Slice 4, final re-check of 20ed2193 (M1 to M6)

Verdict: M1, M2 and M3 are closed, and so are the minors about credentials wiring and the double signature check.
0 blockers, 1 new major (F1). Under D90 it is split off as slice 4b; the rest can merge.

| Id | Severity | Finding | Fix |
|---|---|---|---|
| F1 | major | `FrameworkConfirmed` can be true without a person's yes to this framework (`internal/services/pipeline/pipeline_service.go:365`, `internal/services/agent/agent_tools.go:236`). (a) Draft typescript, config changed to crewai, `resume --answers` with `pipeline.sign_intent: yes` signs crewai with nobody there; D89 wants exit 6. (b) The question shows "Framework: typescript", the config changes to crewai while it is open, "yes" signs crewai | `ConfirmedFramework string` in place of the bool: the name that was shown, set only when a person was asked. Signing skips its own question only when it equals the framework it is about to sign |
| F2 | minor | No test notices: chat login ignoring "settled at signing" (`session_keys.go:328`), the interview taking an old copy silently, chat never or always setting the flag, chat passing no prompter, the pipeline always setting it | Add these tests; record the `SignIntentRequest` in `agent_framework_check_test.go` |
| F3 | minor | `intake_service.go:1264` also asks for a draft without a target when its slot answer differs from the config. Safe, but D89 does not say it | Recorded in D95 |
| F4 | minor | With a blank config and a hand-edited target the text says "your settings say typescript", although that comes from the contract's own answer | Name the real source |
| F5 | nit | `config_answers.go:94`: the finder adds nothing here | Remove it if that makes the code simpler |

Mutations: each of the M1 to M3 and M6 fixes was undone, and a named unit test turned red each time, except that the login
command asking the question is noticed only by its e2e test. 124 cells of the reviewer's own table: 0 wrong. Existing projects
made by c70692c: nothing stops except on a real mismatch (login n8n with an answers file naming python: exit 6).

Checks run by the reviewer: gofmt, vet, Go tests of app, cli, services, apperrors, requests and mappers, the framework and
login e2e tests: passed. Not run by the reviewer: full e2e, race, lint, cover, sidecars, runtime, `make verify`.
