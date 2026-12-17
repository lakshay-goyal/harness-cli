# 005 · Build the workflow in the framework the user picks

> Status: **done** · Built as one owner change (no spec waves) on top of D1670 · Decisions: [`decisions.md`](decisions.md)

## What it does

The first `forge login` asks which framework or service the workflows are built with (D1670): `typescript`, `python`,
`n8n`, `crewai`, `langgraph` or `agent-sdk`. The answer is fixed for the project (feature 012); intake asks only when
no framework is saved yet. This feature makes that choice drive the build and the deploy.

Forge still builds, verifies and simulates its own TypeScript project, because every check (L1 tests, the holistic
judge, the simulated clock) runs on that runtime. After the TypeScript build passes, `forge build` **exports** the
verified workflow to `exports/<framework>/` in the picked framework, checks that the export loads, and only then
records the `build_compiled` gate. `forge deploy` then schedules the picked framework's project.

| Picked | What `forge build` writes | Load check | What each deployed run starts |
|---|---|---|---|
| `typescript` | nothing extra (the project root is the TypeScript project) | `node src/main.ts --check` | `node src/main.ts --run-once --run-id <id>` in the project |
| `python` | `exports/python/`: `main.py`, the `forge_runtime` package, a plain sequential `orchestrator.py`, `requirements.txt` (`mcp`), `forge_workflow.json`, `nodes/<id>_body.py`, `prompts/<id>.md` | `python3 main.py --check` | `python3 main.py --run-once --run-id <id>` in `exports/python` |
| `crewai` | as python, with a CrewAI `orchestrator.py` and `requirements.txt` | `python3 main.py --check` | as python, in `exports/crewai` |
| `langgraph` | as python, with a LangGraph `orchestrator.py` and `requirements.txt` | `python3 main.py --check` | as python, in `exports/langgraph` |
| `n8n` | `exports/n8n/` with the n8n workflow JSON (the `n8n` compile target) | none (import it into n8n) | the verified TypeScript project; the n8n export runs inside n8n |
| `agent-sdk` | `exports/agent-sdk/` (the `agent-sdk` compile target; single-agent specs only) | none | `node src/main.ts --run-once --run-id <id>` in `exports/agent-sdk`; deploy needs `npm install` there first |

Before the first builder run, `forge build` checks that the picked framework is known and dry-compiles its target
in memory, so a hand-edited `framework: cobol`, or a multi-agent spec with `agent-sdk`, is refused before any
builder cost (review F02).

### How a Python export gets its node bodies

The builder already wrote and L1-tested each body in TypeScript. For python, crewai and langgraph the export step
asks the builder once per body node (llm, agent, transform, check, branch) to **port the verified TypeScript body**
to Python: read-only tools, the `python_body` output schema (`internal/assets/schemas/python_body.schema.json`), the
node, its output schema, the return contract and the verified TypeScript in `<forge-data>` blocks. An invalid
answer is retried once with the problem quoted, then the build fails with `builder_output_invalid`. Forge writes the
answer to `exports/<framework>/nodes/<id>_body.py` and copies the verified `prompts/<id>.md`. The prompt also
carries the Python body API (`internal/assets/python/node_context_api.txt`: imports, `context.node_id`, synchronous
`context.llm.complete(LlmRequest(...))`), and an answer that keeps `await`, `async def` or a camelCase
`context.` name from the TypeScript is refused as a problem and retried, because it would still load but fail on
every live run. The first line of a ported body is a marker (`# forge:port node=… source=… body=…`): a later build keeps the port
and pays nothing while its source and its text are unchanged (feature 012). When the saved ports do not load (a
syntax error, a node whose kind changed), every body is ported again; the first compile's load check failing on it is
expected. Ported bodies and prompts are LLM-owned: a recompile keeps them. Port runs count in the build's builder runs and cost.

| Kind | The Python file must define |
|---|---|
| llm | `def build_prompt(prompt_text: str, inputs: dict) -> str` |
| agent, transform | `def body(inputs: dict, context) -> object` |
| check | `def body(inputs: dict, context) -> dict` returning `{"passed": bool, "failures": [str]}` |
| branch | `def body(inputs: dict, context) -> dict` returning `{"take": [ids of direct successors]}` |

The Python runtime (`internal/assets/python/project/common/forge_runtime`) is a standard-library port of the
TypeScript live runtime with the same files on disk (approvals, idempotency, ledger, credentials) and the same
last-line run summary and exit codes (0 succeeded, 3 waiting for approval, anything else failed), so `forge runs`,
`forge approvals` and the canary work the same way. crewai and langgraph are imported only when a run needs them;
when the package is missing the run fails with error code `framework_not_installed` and the check line says
`"framework_available": false` (the export still loads). The crewai and langgraph check line also has
`"framework_version"`. A Python product is ready when its Python starts and imports the framework and the product's
packages at their pinned versions; plain Python with a connector needs `mcp` and follows the same rule. Anything else is
`built_not_run`, printed as "built, not run" (feature 012). Such a build exits with 7 (`built_not_run`), leaves the build
phase blocked, approves no `build_compiled` gate and does not point to `forge verify`. To allow the install, answer yes
at the next build, or, without a person to ask, add
`{"id":"python_environment.<framework>","values":["yes"]}` to `decisions` in `.forge/config.json` and build again.

## Output

`forge build` prints one more line after a framework export (TypeScript prints nothing new):

```text
Export: crewai project in exports/crewai · 31 files · 2 bodies ported · load check passed
```

When the product cannot run yet the last part says why, for example `built, not run: the install into
exports/crewai/.venv never finished`.

`--json` adds `export: {framework, exported, directory, files, checked, built_not_run, not_run_reason, ported_nodes}`;
`ported_nodes` is never null, `not_run_reason` is there only when `built_not_run` is true.

An install says its size first and then every 15 seconds that it still runs: in the session, and on stderr for a command
that the harness starts.

## New settings, errors and files

| Thing | Value |
|---|---|
| `FORGE_PYTHON_COMMAND` | the program that runs Python exports; blank means `exports/<framework>/.venv` when it exists, else `python3`. When set, a new `.venv` is made from it and from no other, and it must fit the framework (exit 9 otherwise). Used as one word, never split. `forge deploy` writes the absolute path of the python it uses into the scheduler entry and into `deployment.json` (`python_path`) |
| load check environment | `python3 main.py --check` gets only `PATH`, `HOME`, `LANG`, `TMPDIR` (when set) and `PYTHONDONTWRITEBYTECODE=1`, never `VIRTUAL_ENV`, `PYTHONPATH` or Forge's API keys: it imports builder-ported code no test has run yet |
| `connectors.json` | a Python export reads its own `exports/<framework>/connectors.json`, else the project's (deployed runs get `FORGE_PROJECT_DIR`), so one file serves both runtimes |
| `unknown_framework` (exit 2) | `config.json` or `intent.yaml` names a framework Forge does not know (hand edit); the message lists the six names |
| `python_not_installed` (exit 9) | python cannot be found or started during the export's load check |
| `python_check_failed` (exit 6) | `python3 main.py --check` failed, timed out or printed a wrong check line |
| `framework_export_not_found` (exit 3) | `forge deploy` found no `exports/<framework>/main.py` (or `src/main.ts` for agent-sdk); run `forge build` |
| `framework_export_not_installed` (exit 9) | `forge deploy` of agent-sdk found no `exports/agent-sdk/node_modules/@anthropic-ai/claude-agent-sdk`; run `npm install` there. For a Python product: its environment is not ready, with the reason; build again and say yes to the install |
| `framework_runtime_missing` (exit 9) | no Python on this computer fits the framework; research and build stop before any model call and name the install command |
| `built_not_run` (exit 7) | the product was built but cannot run yet, and nobody said yes to the install; the message says what is missing and holds the line to add to `.forge/config.json` |
| `python_install_not_allowed` (exit 7) | `forge update` needs to install Python packages and nobody said yes; nothing was changed and live stays up. The message holds the same line |
| `python_environment_is_link` (exit 7) | the packages must be installed, but `.venv` or a folder above it is a link; Forge never empties or writes through a link. Remove the `.venv` link, or move the link above `.venv` and put the real folder in its place (the product's files may live there), then start the command again |
| `python_environment_not_made_by_forge` (exit 7) | `exports/<framework>/.venv` exists without Forge's mark and an install would empty it; an earlier recorded yes does not count. With a person Forge asks and says the folder is emptied first; without one nothing changes and the message says to move the folder away or answer yes |
| `python_install_running` (exit 4) | another Forge installs Python packages into this project now; try again when it ends |
| `python_install_lock_left` (exit 4) | a Forge killed during the takeover of a killed install's lock left `.forge/python-install.lock.takeover`; the message names the old process and the file to delete once no other Forge installs |
| `python_requirement_invalid` (exit 2) | `requirements.txt` or a ready mark has a line that is not `name==version` (for example an option, a URL, an editable line or an extra specifier); Forge installs only exact versions, so correct or remove the line |
| `python_packages_not_added` (exit 9) | a repair of a working deployed product could not add its missing packages; the folder was not emptied, so the deployed product runs as before. Retry the command or delete the folder to let Forge make it new |
| `restored_version_not_ready` (exit 9) | joined to the error of a failed update: the old version is deployed again, but its Python environment is broken; `forge update --reinstall` repairs it |
| `reinstall_deploy_failed` (exit of the failed deploy) | `--reinstall` undeployed the deployed version to change its Python path and could not deploy it again; the workflow is not deployed now, and the message says to run `forge deploy` |
| `update_files_left` (exit 1) | the update record was saved, but its working files under `.forge/updates/current` could not be deleted and stay there (for example when `.forge/updates` is a link leaving the Forge folder); remove them yourself once no update runs |
| `python_environment_failed` (exit 9) | making `exports/<framework>/.venv` failed; the next build makes it again |
| `unknown_framework` on deploy (exit 2) | `forge deploy` refuses a framework Forge cannot run instead of silently running the TypeScript project |
| `deploy/deployment.json` | new optional `framework` field; absent means typescript, so older files are unchanged. Since feature 012 also `python_path`, the python every run starts; absent means the product's `.venv` when its install finished, else the configured python. `forge update` fills it in before it installs anything |
| `forge compile --target` | now also accepts `python`, `crewai` and `langgraph`. Without `--out` these three write into `exports/<target>/`, never the project root (their `README.md` and `requirements.txt` would replace the user's), and the summary says `check:  python loaded main.py (N nodes)` |

## Limits

- Verify, simulate and the holistic judge check the TypeScript project, not the export. The export is trusted
  because each body is a port of a body that passed L1, and the export must load; it is not run against the L1
  tests itself.
- n8n is an export only: Forge deploys the verified TypeScript project for it, and importing the JSON into n8n is up
  to the user.
- Python packages go into `exports/<framework>/.venv` after one recorded yes (feature 012, ADR 0010). Forge writes
  `.venv/forge-made.txt` into every environment folder it made or may empty; a folder without Forge's mark is never
  emptied on an earlier yes: Forge asks again and says the folder is emptied first, or refuses without a person
  (`python_environment_not_made_by_forge`, exit 7). Every export with a framework, and every plain Python export that
  uses a connector, lists `mcp`; crewai and langgraph add their framework, all at the exact versions of
  `internal/assets/frameworks/versions.json`. Without the yes the export still loads, but the build stops as "built,
  not run" (exit 7). An update builds in its own workspace and makes its own environment there, after a yes that it
  asks for before anything else.
- A rollback, an abort and a failed install never install, search for a Python, or ask. They deploy the old version with
  the Python saved in the update record, pass its warning on, and warn when that Python cannot run it. A reject is
  saved first; when the product cannot go on, the run ends failed with a warning naming `forge update --reinstall`.
  A repair of a working deployed product adds missing packages without emptying it; only a not-ready environment is
  emptied.
- A deployed product whose Python lacks only what the notice of a failed run needs (`mcp`) runs. `forge runs start`,
  `approve` and `reject` print a warning with the repair command.
- CrewAI keeps its own files in `exports/crewai/.crewai`, not in the user's home folder.
- agent-sdk: run `npm install` in `exports/agent-sdk` (deploy refuses until it is done) and put a `connectors.json`
  in `exports/agent-sdk` when the agent uses connectors; that runtime reads only its own folder.

## Code map

| Part | Where |
|---|---|
| framework constants and `FrameworkOf` | `internal/models/intakemodels/intent_contract.go`, `internal/services/intake/framework_choice.go` |
| python-family compile target | `compile-target/python/target.go`, assets in `internal/assets/python_assets.go` |
| python load check | `compile-target/compile_service.go` (step 7b), `compile-target/compile_service_guards.go` (`evaluatePythonCheck`) |
| export step of `forge build` | `internal/services/build/framework_export_service.go` (+ `_guards.go`), called as step 9 of `Build` |
| deploy and live runs | `internal/services/deploy/deploy_service.go` (`findRunnableProject`, `liveRunProgram`), `deploy_service_guards.go` |
| Python runtime and its pytest suite | `internal/assets/python/project/**`, `internal/assets/python/tests` (`make test-runtime`) |
