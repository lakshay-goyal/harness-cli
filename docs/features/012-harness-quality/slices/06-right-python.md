# Slice 6: the right Python, local environments

Ledger: S01-023 to 026, 094 to 107, 119, 132, 133, 142, 148 to 153. Spec: S01 Part A "The right Python version", Part B step 5 "The right Python".

## Facts (`I/` = internal/)
- Command: `I/config/python_config.go:13-45` (passes VIRTUAL_ENV and PYTHONPATH today). Readers: `app.go:818-827` (compile check), `app.go:1069,1094`
  (deploy). Load check: `compile-target/compile_service.go:259-283`, result `compile_service_guards.go:116-146` (passes with
  `framework_available: false`). Deploy: `deploy_service.go:598` LookPath, scheduler entry `:608-628`, live run `:1072-1110`.
  Verify, simulate and monitor never start Python.
- Requirements: `I/assets/python/project/{python,crewai,langgraph}/requirements.txt` with `>=`. No golden test. No export `.gitignore`.
- `Deployment` `deploymodels/deployment.go:22-44` has no Python path. Yes/no: `types.Prompter` with `QuestionKindConfirm`; tools get one,
  services do not. Process runner: `I/types/adapters_process_adapters.go:9-51`.

## Behaviour
1. `I/assets/frameworks/versions.json` as in the spec, plus a pinned `mcp` version and the Agent SDK and n8n pins used later. Check that each
   version exists on its registry before pinning it, and that it can be installed together with Python 3.12. If a version of the
   spec does not exist, take the newest that does and report it. Generated `requirements.txt` is rendered from this file with `==`.
2. `FindPythonFor(framework)` in `I/services/build`, behind an interface in `I/types` (slice 7 and research use it). Order and rules: the
   spec's table. It runs `--version` (a version suffix such as `3.13.0rc1` is handled) and returns path, version and source.
   `FORGE_PYTHON_COMMAND` that does not fit: error, never replaced. A blank upper limit means no limit.
3. `PrepareProductEnvironment(framework)`: creates `exports/<framework>/.venv` with that Python, installs the pinned packages (`uv` when
   there, else `python -m pip`), once, after one yes. The yes is recorded as a decision and not asked again for the same
   project. Headless without a recorded yes: not installed, reported. The system Python is never written to.
   An existing environment with the right Python and packages is reused. A broken or half-installed one is rebuilt.
4. `.venv` is in a generated `.gitignore` of the export, and outside every file list, hash and cleanup of an export. A rebuild of
   the export keeps a fitting `.venv`.
5. Load check, live run and scheduled run start `.venv/bin/python` (Windows path form too). Child processes get no PYTHONPATH and
   no VIRTUAL_ENV. `deployment.json` saves the interpreter path; a run uses the saved path, not the current default.
6. The load check passes only with `framework_available: true` and the pinned version. Without an installation the result is
   "built, not run", in the build result, its DTO and the printed text; never "done".
7. Before research starts, the Python of the chosen framework is looked up; missing gives `framework_runtime_missing`, exit 9, before any
   model call, with the exact command to install (with and without `uv`).
8. ADR `docs/decisions/0010-install-packages-in-the-project.md` (also covers `npm ci` for the helper and the Agent SDK).

## Tests (red first; Go tests never need a real Python or the network)
| Row | Test |
|---|---|
| T1 | Order of places, each one, with a fake runner; first fitting wins; odd `--version` output is skipped |
| T2 | Only 3.15, no `uv`: CrewAI stops before research with no model call; with `uv` and 3.12: found and used |
| T3 | `FORGE_PYTHON_COMMAND` 3.15: error for CrewAI, works for python |
| T4 | Yes once, no, headless; second build reuses; failed install leaves a clear error and no half environment marked ready |
| T5 | Child environment has neither variable; scheduler entry and live run use the saved path |
| T6 | Requirements use `==` for all three; the version file is valid and every Python framework has an entry |
| T7 | `framework_available: false` or another version: "built, not run" |
| T8 | `.gitignore` written; file list, hash and rebuild ignore `.venv` |

## Live proof (validator)
Create the CrewAI and LangGraph environments for real with `uv` in a scratch folder and run the load check of a generated export.

## Out of scope
Setup list (7), direct Python build (17), proof mode (18).
