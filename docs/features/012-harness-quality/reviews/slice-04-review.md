# Review of slice 4 (9d8b202..26a4c25): 1 blocker, 3 majors, 5 minors

Worktree `../harness-cli-worktrees/012-04-fixed-framework`. Old/new comparison test of the reviewer: `/private/tmp/claude-501/s/280198371554/scratchpad/new/tests/e2e/zz_review_test.go`.

| Id | Severity | Place | Problem | Fix |
|---|---|---|---|---|
| F01 | blocker | `login_service.go:185-200`, called from `app.go:731` | Every process start copies the old framework of `credentials.json` into a config without one, before the check can write the signed one back. A deployed typescript project with old credentials `python` then stops on every run. Even `forge version` writes the file | `SavedFramework`/`FixedFramework` only read. A blank is filled from the signed contract first, and from the old copies only when nothing is signed, at login too. e2e test |
| F02 | major | `framework_change_service.go:97-128` | In old Forge a later login overwrote the framework. Such a deployed project without `target` stops after the upgrade | D62 |
| F03 | major | `status_command.go:72-75`, `agent_tools.go:126-129` | One torn line in `deploy/runs.jsonl` makes the whole status fail | Show the status and say that the runs could not be read. Test both |
| F04 | major | `app.go` `addForgeAgentService` | No test notices when the check service is missing in the chat wiring | Extend `app_framework_check_test.go` with a toolbox stage tool and a person |
| F05 | minor | `framework_change_service.go:231` | A broken config.json stops live runs | D63 |
| F06 | minor | `framework_change_service.go:125,269` | A config that cannot be written stops a live run | In a run only log it |
| F07 | minor | `research_facet_service_guards.go:167-187` | Old facets without a target are wiped after any re-signed edit, with only a log line | Visible notice; wipe only when the framework really differs, otherwise the old conflict error |
| F08 | minor | `framework_change_service.go:87,146`, `agent_toolbox.go:124`, `pipeline_service.go:157`, `deploy_service.go:490` | The nil handling is written five times, and a lost wire means no check | One helper; a nil service is an error. Extract the save-and-sign helper |
| F09 | minor | docs 003 | A proxy in `FORGE_AGENT_API_BASE_URL` without `/v1/key` can no longer be used at login | Document it |
