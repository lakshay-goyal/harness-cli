# Second validation of slice 6 at 22eaf086

Real binary built from a detached copy of 22eaf086, scripted model, real installs through uv (and once through pip) into
project folders. P = `/private/tmp/claude-501/s/280198371554/scratchpad/validate-06/p`: projects made by a0f69b43 in the first
round. Every check ran on a fresh copy of one of them, with `FORGE_INTERNAL_COMMANDS=1` and the project's `env.sh`.
Live CrewAI runs had the network closed on purpose, so no live run finished green; they ended at the first AI step or at
`connector_not_configured`. "The run starts" below means it got that far.

**Verdict: V01 to V12 are closed. Not accepted yet: three new majors, all in states the fixes did not cover.**

## 1. V01 to V12

| Id | Result | Steps and deciding line |
|---|---|---|
| V01 | pass | Canary, `.venv` deleted, no yes, `forge update --abort`: exit 0, "Aborted update ...; v1.1.0 serves.", plus a warning that names `forge update --reinstall`. Both for a canary made by a0f69b43 and a new one. `--reinstall` with the yes repaired both |
| V02 | pass, with a gap (N4) | `uv pip uninstall pydantic`, `forge build`: installs again, "load check passed", and `import crewai` works |
| V03 | pass | Install stopped with TERM, yes removed, `forge build`: exit 7, "built, not run: the install into exports/crewai/.venv never finished", gate not approved; `forge verify` then refuses (exit 5) |
| V04 | pass | Plain Python with mcp, no yes, and a no in a terminal: exit 7, gate `none`. After a yes: "build passed", mark `mcp==1.30.0` |
| V05 | pass | `FORGE_PYTHON_COMMAND` = 3.15 with a ready `.venv`: build and research both exit 9 with the same text |
| V06 | pass | `forge update`: no input exit 7 "so nothing was changed"; no in a terminal exit 7; yes in a terminal: canary v1.1.1 |
| V07 | pass | uv but no fitting Python: no terminal exit 9 with the line to record; after a yes research goes on; the build then says "Downloading Python 3.12 with uv into uv's own folder" and passes (test HOME) |
| V08 | pass | `crewai/` deleted, version record kept: `forge build` installs again, exit 0 |
| V09 | pass | deployment.json without `python_path`, python3 = 3.15: manual run and a scheduled run with an old crontab line both start the `.venv` |
| V10 | pass | "Installing ... about 570 MB", then "Still installing ... (15s)" |
| V11 | pass | After an abort no `.venv` is left under `.forge/updates` (744 KB, was 50 MB) |
| V12 | pass | Live CrewAI run: files are in `exports/crewai/.crewai` (in .gitignore); `~/Library/Application Support` unchanged |

## 2. The one readiness function

| State | load check | build | deploy | live run | `--reinstall` |
|---|---|---|---|---|---|
| healthy | ok | ok | ok | starts | nothing to do |
| mcp in a wrong version | not run here | installs again | exit 9, "mcp is installed as 1.26.0, not 1.30.0" | exit 9, same reason | not run here |
| mark of other versions | "built, not run" | not run here | not run here | exit 9, same reason | repairs |
| `.venv` is a link to a good folder | not run here | not run here | ok | starts | see N1 when broken |
| `.venv` is a link to nothing | not run here | not run here | not run here | exit 9 "has no Python" | exit 9, clear error, link stays |
| folder moved while live | not run here | not run here | not run here | exit 9 "does not start" | deploys again with the new path, no install; status goes from live to canary |
| `.venv` read-only and ready | not run here | not run here | not run here | starts | not needed |
| read-only and broken, or `exports/langgraph` read-only | not run here | not run here | not run here | exit 9 | exit 9, clear error; works after `chmod` |
| full disk (45 MB image) | not run here | not run here | not run here | exit 1, "no space left on device" | exit 9, no mark, JSON state files intact |
| two runs at once (3 times) | | | | one runs, the other exit 4 "is still running" | |
| two `--reinstall` at once | | | | starts afterwards | one exit 0, the other exit 9; the end state is good |

Where several callers were tried on the same state they gave the same answer. Abort and restore deploy anyway and warn, as D76 asks.
`forge compile` prints "built, not run" but exits 0; `forge build` exits 7.

## 3. A deployed product on a Python outside the project

- Saved path outside, crewai 1.15.2 (not the pin), no yes: the run starts. Without a saved path, with
  `FORGE_PYTHON_COMMAND` set to it: the run starts.
- A new deploy of it is refused: exit 9, "exports/crewai/.venv has no Python". This is the changed rule.
- `forge update` with the yes, then `--abort` without it: the old outside path comes back and the run starts.
- It does not keep running in two cases: N2 and N3.

## 4. target.version (S01-145): pass

Real `forge intake` and `forge intent sign`, six frameworks. No draft had a target. Signed: n8n 2.50.14 (n8n_self_hosted), crewai
1.15.52, langgraph 1.3.4, agent-sdk 0.3.332; typescript and python without a version.
Old contract without a version, and one signed with 1.0.0: `intent.yaml` byte for byte the same (shasum) after run and build, and
after run, update and abort. Live runs start. The product of the 1.0.0 contract is built with 1.3.4.

## 5. Time of the check

| | Time |
|---|---|
| start check alone, crewai, 6 times | 6.02 s the first time, then 1.81 to 2.04 s |
| langgraph / plain Python with mcp | 0.54 to 1.29 s / 0.74 to 1.24 s |
| same script with versions only, no import | 0.09 to 0.14 s |
| whole run, new binary against a0f69b43 | 3.23 and 2.25 s against 0.32 and 0.20 s |
| scheduled tick that is not due | 0.10 s, no check |

A check before every run is right: an environment can break between two runs, and without it the first nodes write to the outside
before the first AI node fails. The second Python start is not needed. `main.py` could import the framework and mcp itself
before its first node and end with a code of its own that Forge reads as "not ready". That is as safe, because it is the same
process that does the work, and a run that reaches an AI step then pays nothing extra. Not built or measured by me.
I would not cache the answer by time or by the mark: V02 and V08 were exactly such changes.

## New findings

**N1, major: `--reinstall` empties a folder outside the project when `.venv` is a link.**
`internal/services/build/product_environment_service.go:597` (`uv venv --clear` follows the link).
Steps: copy P/u0, move `exports/langgraph/.venv` to a folder outside, put `my-notes.txt` in it, link `.venv` to it, delete
`forge-ready.txt` there, record the yes, `forge update --reinstall`. It says "Installed ... again", and `my-notes.txt` is gone.
`forge build` uses the same function. Fix: refuse a link, or remove only the link.

**N2, major: an update stops a live product that has no saved `python_path`** (D63, D76). That is every Python product deployed before slice 6.
`internal/services/deploy/deploy_service.go:791` prefers `.venv` as soon as its python exists, finished or not;
`internal/services/monitor/update_service.go:1377` makes that `.venv` while the old version is live.
Steps: copy P/u0, move `.venv` outside, remove `python_path`, set `FORGE_PYTHON_COMMAND` to the outside python, record the yes, start
`forge update "..."`. Runs during the second install: exit 9, "never finished". Kill the update: still exit 9, also after
`--abort`, which says "v1.1.0 serves" without a warning. a0f69b43 starts the same state. `--reinstall` is the named way out.
Fix: use `.venv` there only when its mark exists, or save the Python that is used now before the install starts.

**N3, major: a deployed product is refused because mcp is missing, though only its failure notice needs it** (D63, D76).
`product_environment_service.go:238` with `compile-target/definitions/project_data.go:81`.
Steps: outside Python with crewai and without mcp, a spec where no node has `uses` and `on_error.notify` is `slack:#ops`.
`forge runs start`: exit 9, "mcp is not installed"; a0f69b43 starts the run; without the notify line this binary starts it too.
I edited the spec of a deployed project for this and put the matching hash into deployment.json; the exported code stayed the old one.
Fix: for a Python outside the project, count only nodes with `uses`.

**N4, minor: a package that CrewAI loads late is not noticed.** `internal/assets/python/environment_start.py` imports `crewai` only.
Steps: `uv pip uninstall openai` in a ready `.venv`: the load check passes and the run starts, but `crewai.LLM(...)` gives
"No module named 'openai'", and the live run failed at its first AI node after `next_post` had run. Fix: also check that the
installed packages have what they require, from their metadata.

**N5, minor: two `--reinstall` at once work in the same `.venv`.** No lock; one fails with a long uv error. The end state was good.

## 6. Ledger rows of slice 6

| Row | Result | Command and deciding line |
|---|---|---|
| S01-023, 098, 100 | pass | `forge build`, normal PATH (python3 = 3.15): uses uv's 3.12 and then `.venv`; "load check passed" |
| S01-024, 142 | pass | `forge resume` in a terminal: question, yes, "build passed"; answer in config.json. No version line is printed after the install |
| S01-025, 101 | pass | V07 above |
| S01-026, 132, 150 | pass | `forge research`, no uv: exit 9, "install Python 3.12 from https://www.python.org/downloads/, or install uv ..."; 4 e2e tests of the slice for this pass |
| S01-094, 095, 148 | pass | `versions.json`; `requirements.txt` = `langgraph==1.3.4`, `mcp==1.30.0` |
| S01-096, 099 | pass | `python_finder_service.go`; unit tests in `services/build` ok. Order not run again by hand |
| S01-097, 133 | pass | V05 above; a path with a space works. Plain Python with 3.15: first round and unit tests only |
| S01-102, 152 | pass | snapshots of site-packages, uv tools and LaunchAgents equal to the first round's "before" |
| S01-103, 149, 153 | pass | `.gitignore` has `.venv/`; "27 files"; a scheduled line with PYTHONPATH=/evil starts. Variables inside the process: first round |
| S01-104 | **not yet** | load check and runs use `.venv`. With a trace file in `.venv`, `forge verify` and `forge simulate` started its python 0 times: they test the TypeScript project. Windows not run |
| S01-105 | pass | `python_path` = `.../exports/crewai/.venv/bin/python` |
| S01-106 | **not yet** | before research: yes. After login: the finder is used only by the environment service, login does not call it (S11 setup check) |
| S01-107 | pass, see N4 | V02 to V04 above |
| S01-119 | **partly** | Python: exit 9. Node and n8n not seen in this slice |
| S01-151 | pass | `docs/decisions/0010-install-packages-in-the-project.md` |

## Tests run

All 7 e2e tests in `python_environment*_e2e_test.go` pass. Unit tests of build, deploy, monitor, intake, research and config pass.
NOT RUN: `make verify`, lint, race, coverage, the other e2e tests, the sidecar and runtime suites.

## Not checked

Windows; real launchd or crontab (fake crontab only); `forge new`; promotion of a canary to live; a CrewAI install through pip this time
(langgraph through pip passed, 1:47 min); the install question in the chat screen this time; a product without packages with the real
binary (my project needs connectors, and a spec without them is refused; unit tests only); a green live run with a model.
