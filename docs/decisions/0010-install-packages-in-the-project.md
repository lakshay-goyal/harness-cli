# 0010 · Forge installs packages, but only inside the project folder and after one yes

- **Status:** accepted
- **Date:** 2026-12-17
- **Sources:** `docs/features/012-harness-quality/specs/` (S01, Part A "The right Python version", Part B step 5) ·
  requirement rows S01-094 to S01-107 · owner approval of installs in the project folder

## Context
Until now Forge installed nothing. A CrewAI or LangGraph product ran on whatever `python3` the user had, and the
packages were the user's to install. Many default Pythons do not fit: CrewAI needs a Python below 3.14, LangGraph one
from 3.11 on, and the packages are missing on almost every computer. The load check then said
`"framework_available": false`, Forge still said "done", and the product had never run. The user had already paid for
research, design and a build by then.

Later parts of the same feature need packages too: the Agent SDK export, and the helper that runs the agent core.

## Decision
- **One place.** Forge installs only inside the project folder. A Python product gets its own environment in
  `exports/<framework>/.venv`. Node packages go into the `node_modules` of the folder that needs them, with `npm ci`
  and a lock file: the helper of the agent core and the Agent SDK export. Forge never writes to the system Python or to
  global npm packages, and never uses `sudo`, `--user` or `--break-system-packages`.
- **One yes.** Nothing is installed or downloaded without a yes of the user, recorded in `.forge/config.json`. The
  setup check (S11) uses the same rule for the AI helper: `forge login` offers the repair after the check, runs
  `npm ci` in the real helper folder of the running copy (the pinned `package-lock.json`) only after a yes, and
  never runs it in `forge -p`. Without a writable folder or `npm`, it prints the command. The check reports ready
  only after hello announces `agent.run`. The install question is asked once per framework for a folder Forge made, and that yes is reused. Forge writes
  `.venv/forge-made.txt` into every environment folder it made or may empty; a folder without Forge's own mark (its
  owner mark or its ready mark) is never emptied on an earlier yes: Forge asks again, says the folder is emptied first
  with everything in it, and without a person refuses (`python_environment_not_made_by_forge`, exit 7). Without a
  person to ask and without a recorded yes, nothing is installed: the build stops with "built, not run" (exit 7),
  approves no gate, and its message holds the line to add to `.forge/config.json`. The next build after the yes pays
  for nothing that is already built.
- **A repair keeps a working environment.** When a deployed product runs but lacks a package (for example `mcp` only
  for the notice of a failed run), a repair adds the missing packages without emptying the folder; only an
  environment that is not ready is emptied. A repair that cannot add them leaves the product running as before
  (`python_packages_not_added`, exit 9).
- **Exact versions.** `internal/assets/frameworks/versions.json` pins one version per framework, with the Python or
  Node range it works on. `requirements.txt` of an export is written from it with `==`. A package list line must be
  `name==version`: any other line that names a version stops with `python_requirement_invalid` (exit 2), because it
  would be read as an installer option.
- **The right Python.** `FORGE_PYTHON_COMMAND` wins, and one that does not fit is an error, never replaced. Then the
  project's `.venv`, then `python3.12`, `python3.13`, `python3.11` and `python3` on PATH, then `uv python find`. With
  `uv` and the yes, Forge may run `uv python install 3.12`, which writes into uv's own folder of the user, not into the
  system. Without `uv` Forge says exactly what to install.
- **`uv` when it is there, `pip` when it is not.** `uv` is never required.
- **Checked before money is spent.** A missing Python stops research and build with `framework_runtime_missing`
  (exit 9) before the first model call. When `uv` can download one, research asks for the yes and goes on.
- **The ready mark is written last.** `.venv/forge-ready.txt` lists the installed pins. It is removed before an
  install starts, so a failed or interrupted install is made again by the next build.
- **Never through a link.** An install empties the environment folder first. When `.venv`, the framework folder or
  `exports` is a link, that folder is not ours: one that is ready is used as it is, one that would need an install is
  refused (`python_environment_is_link`, exit 7) before any question, and nothing in it changes.
- **One install at a time.** An install takes `.forge/python-install.lock`, which names its process. A second one stops at
  once (`python_install_running`, exit 4). The lock of a killed install does not count: its process is gone, and Forge
  takes it over. If Forge itself is killed during that takeover, `.forge/python-install.lock.takeover` remains; the next
  install names the process and that file, and says to delete it once no other Forge installs
  (`python_install_lock_left`, exit 4).
- **One answer to "can it run".** `ProductEnvironmentService.CheckProductEnvironment` starts the product's Python and
  imports the framework and the product's packages, without a network. It says ready, not ready with the reason, or not
  allowed yet. Build, load check, deploy, live runs, restores and repairs all ask it. Plain Python with packages follows
  the same rule; plain Python without packages needs no environment and no question. With an AI step it also looks for
  the packages that step imports only when it runs (`late_packages` in `versions.json`), and for everything they
  require: it finds their files and does not import them, which would double the time.
- **What only a notice needs never stops a live product.** When `mcp` serves only the notice of a failed run and is
  missing, a deployed product runs with a warning that names the repair command. A new deploy still needs every package.
- **The way back never installs.** A rollback, an abort or a failed update deploys the old version with the Python it
  had, also when that Python is broken now, and names `forge update --reinstall`, the one command that repairs it.
  If changing that Python with `--reinstall` needed an undeploy and the restore fails, the product is not deployed
  now: the error says so and names `forge deploy` (`reinstall_deploy_failed`). A restored version that cannot run
  passes its warning on to the result. If a link under `.forge/updates` leaves the Forge folder, Forge deletes
  through no link: the record is saved, the working files are left behind, and the error says so
  (`update_files_left`).
- **A reject is saved first.** `forge approve` checks the deployed Python before saving and refuses a broken one.
  `forge reject` only stops a run, so it saves the answer first, starts nothing, and when the product cannot go on
  ends the run failed with a warning naming the reason and `forge update --reinstall`.
- **An update asks first.** `forge update` gets the yes before live is touched; without one it changes nothing (exit 7).
- **An update keeps the live Python.** Before it installs anything it saves the Python the live product uses now in
  `deployment.json`, when an older Forge did not. A `.venv` without the ready mark is never chosen for a live product.
  `forge update --abort` warns when the live version cannot run.
- **What runs uses that environment.** The load check, live runs and scheduled runs start the environment's python
  without `PYTHONPATH` and `VIRTUAL_ENV`. `deployment.json` saves its path.

Both parts of this decision are built now. The Python part installs into the project environment after a recorded
yes. The `npm ci` part uses a lock file inside the helper's own `node_modules` and in `exports/agent-sdk/node_modules`,
pinned by `internal/assets/frameworks/versions.json`; the Agent SDK export needs Node 22.18 or newer. The helper
repair runs through `SetupCheckService.RepairHelper` after login or chat yes (never silently in `forge -p`); Agent SDK
`npm ci` also runs only after a yes. Forge never installs global npm packages and never runs `npm install` in a folder
it did not create.

## Options considered
| Option | Good | Bad |
|---|---|---|
| **Install into the project folder after one yes (picked)** | the product really runs; nothing outside the project changes except uv's own cache and Pythons; deleting the folder undoes it | a CrewAI environment takes several hundred MB per project |
| Keep telling the user to install | no new risk | most products never run, and Forge finds out after the money is spent |
| Install into the user's Python | no extra disk space | breaks other programs; many systems refuse it |
| One shared environment for all projects | less disk space | two frameworks in one environment cannot both keep their pins; one project can break another |
| Require `uv` | one code path, fast | one more program every user must install first |
| Docker | the same everywhere | too heavy for a local schedule; many users do not have it |

## Consequences
- Every live run starts Python once more for the check, about 2 to 3 seconds for CrewAI. Finding the packages of an AI
  step is about 0.1 to 0.2 seconds of it.
- A product that says "load check passed" has its pinned framework installed and imported. Anything else says "built, not run".
- Packages run code while they install. The installer therefore gets an allowlisted environment without API keys.
  It does reach the network, through the user's own proxy and index settings. A person's own `uv`/`pip` configuration
  stays in force (D115): switching it off would drop a company package index; when packages land elsewhere, readiness
  says "not run" and names what is missing.
- During an update, about 3 seconds have nothing deployed; after a kill there, `forge update --abort` restores the old
  version. Gates and phases changed by another process during an update are lost (only costs and calls are preserved).
- The `.venv` belongs to one computer. It is in the export's `.gitignore` and outside every file list, hash and cleanup.
- An environment is not changed while a canary or live deployment runs from it. Undeploy first.
- `mcp` is pinned at 1.30.0, not at the newest 2.x, because CrewAI 1.15.52 needs `mcp<2`. New pins must be checked
  together: every framework with `mcp`, on Python 3.12.
- When the CrewAI pin changes, check again what its AI step imports late: take each package away in turn and start one.
  LangGraph 1.3.4 imports nothing late.
- When the pins change, the next build makes an existing environment again.
