# Third validation of slice 6 at 17c32e86

Binary built from a detached copy of 17c32e86 (the worktree's own `bin/forge` was older than the fix). Real uv installs into
project folders, scripted model, fake scheduler. Projects: copies of those in
`/private/tmp/claude-501/s/280198371554/scratchpad/validate-06/p`, made in the first round. They have no connectors and no model key, so a
healthy live run ends with `connector_not_configured`. "The run starts" means it got that far instead of exit 9.

**Verdict: N1 to N5 are closed. Nothing new is blocking or major. Five minor findings.**

## N1 to N5

| Id | Result | Command and deciding line |
|---|---|---|
| N1 | closed | `forge update --reinstall`, exit 7: "but exports/langgraph/.venv is a link, and Forge never empties or writes a folder through a link, so nothing was changed. Remove the link, not the folder it points to ..." |
| N2 | closed | `kill -9` in the second install, then `forge runs start`: the run starts. `python_path` was saved before the install began |
| N3 | closed | `forge runs start`, `approve`, `reject --reason`: exit 0 and "Warning: mcp is not installed, so the notice of a failed run cannot be sent. To repair it, run forge update --reinstall ..." |
| N4 | closed | `openai` removed: exit 9, "openai is not installed, and an AI step needs it". 119 packages removed one at a time: none missed |
| N5 | closed, known limit confirmed (F3) | second `forge update --reinstall`: exit 4, "Forge already installs Python packages into this project (process 42242) ... try again when it ends" |

### N1 in detail

| Link | Not ready | Own files |
|---|---|---|
| `.venv`, to a folder outside | refused, exit 7 | 2456 files, same names and times before and after |
| `exports/langgraph` | refused, exit 7 | checksums equal; own file inside its `.venv` still there |
| `exports` | refused, exit 7 | checksums equal; own file inside its `.venv` still there |
| each of the three, broken link | refused, exit 7 | link stays, its target is not created |
| `.venv` of CrewAI | refused, exit 7 | 8522 files before and after |
| `lib` and one more link inside a real `.venv` | installed again | only the links were removed, own files stay |

- `forge build` of a project that is not deployed gives the same refusal for all three places, before it writes the export through the
  link. Tried without a recorded yes for `exports/langgraph`: the refusal comes before the question.
- A link to a ready `.venv` is used as it is: run, `forge update` and abort work, and the folder's checksum does not change.
- `forge update` with a link that is not ready is refused before the architect is called.
- After the `.venv` link is removed, the same command repairs the product.
- When the linked folder `exports/langgraph` is ready, `forge build` still writes its own export files through it (an own README.md was
  replaced), as it does in a real folder. Files Forge does not know stay. I read D101 as being about environment folders, so I do not
  count this as a finding.

`LocalFileStore.DeleteFolder` has one caller, the cleanup of an update. Normal abort: 67 MB becomes 752 KB, no `.venv` is left. It is correct
for a missing folder, a broken link, a link inside the store, a store that is itself reached through a link, and a link out of the store
(refused, target kept). The new check can make a cleanup fail in one case: F2.

### N2 in detail

Product with its Python outside the project and no saved `python_path`.
- A run about every 3 to 10 seconds during a whole update, in both installs: all start, until the canary replaces the old version.
- `kill -9` in the second install: the run starts, also with `FORGE_PYTHON_COMMAND` unset. `--abort` says "v1.1.0 serves"; the run starts.
- TERM in the first and in the second install: the run starts.
- A run holds the run lock when the update starts: the path is not saved in `deployment.json`. After the kill, runs start while
  `FORGE_PYTHON_COMMAND` is set, and fail without it. Such a product needs that variable before the update too.
- Killed in the moment when the old version is undeployed: "nothing is deployed"; `--abort` deploys the old version again with the
  outside Python, and the run starts.
- Live Python gone, then abort: "Warning: the live version cannot run now (... does not start) ... run forge update --reinstall".
- Product with langgraph 1.3.3 (older pin): it runs, updates to a canary, and keeps 1.3.3 in its `.venv`.
- Between the old version and the canary nothing is deployed for about 3 seconds (busy computer). Not counted as a finding: the order
  "undeploy, copy, deploy" is the update design of feature 002.

### N3 in detail

I edited the spec so that no node has `uses`, with the matching hash in `deployment.json` and `meta.json`, and gave the exported code fixed
node results, to reach the approval without a model. approve: "run succeeded". reject: "run failed (approval_rejected)".
With a node that uses mcp: exit 9, "mcp is not installed". Without a notice target: no warning. A project `.venv` without mcp gives the same warning.
New deploy with such a `.venv`: exit 9, "the langgraph export is not ready to run (mcp is not installed)".
`--reinstall` asks first (exit 7 without a yes). After the yes it installs, and the warning is gone.

### N4 in detail

Each of the 119 packages of a real CrewAI `.venv` was removed alone. Then (a) the start check and (b) the product's own AI step (one agent,
text answer) ran against a fake model on this computer, and the package was put back.
- Missed by the check but needed by the step: **0**.
- Refused although the AI step works: `mcp` and eight packages it needs (right, this product uses mcp), and `tqdm`, which openai requires.
- `lancedb` removed: the check passes, and the step works.
- One file of openai deleted: "openai is not complete". `--reinstall` repairs a missing openai.
- Product without an AI step, openai missing: the run starts. The check is not wrong there.
- Time, three tries each: 1.87 to 2.53 s without the late lookup, 1.83 to 1.96 s with it.

### N5 in detail

- Two and three `--reinstall` at once (langgraph), two at once (CrewAI), two `forge build` at once: one finishes, the others exit 4. The lock
  is gone afterwards.
- `kill -9` during an install, then the same command at once: "took over the lock of an install that was killed", it installs, imports work.
  The uv of the killed Forge was still running in the same folder at that moment; the end state was good.
- Lock with the number of another running process: exit 4. With a lock 5 hours old it is taken over; the limit in the code is 47 minutes.
- `python-install.lock.takeover` left behind: F3.

## After the merge

| Check | Result |
|---|---|
| Build, no yes, older spec with a schema `Record` | "Warning: schemas.Record: cannot compile schema name Record ..." and "built, not run: its packages are not installed" in one result, exit 7, gate not approved. With the yes the first stays and the second goes |
| Update whose proposal has `draft_post` | "Schema names corrected: draft_post is now DraftPost." and "Warning: lint warning L0-02 ..." |
| Abort with a broken Python | "Warning: the version that ran before is deployed again, but its Python environment is not ready ..." |
| `forge adopt` with framework n8n | contract and spec both: n8n, 2.50.14, n8n_self_hosted. With langgraph both have 1.3.4 |

I did not get the Python warning and the lint warnings in one and the same update result; they came from different commands.

## New findings, all minor

**F1. After following the link text, `--reinstall` can promise a run that cannot work.**
`internal/apperrors/builderrors/python_environment_errors.go:71`, `internal/services/monitor/update_service.go:449`.
The product is live and `exports/langgraph` is a link to a folder that also holds the product's code. The text says to remove the link and start
again. `--reinstall` then says "its next run can start", the run fails with `runtime_exit_2` because the product's code is gone, and a second
`--reinstall` says "Nothing to reinstall". Fix: for a link above `.venv`, say to put the real folder in its place; and check that `main.py` exists.

**F2. Abort fails when `.forge/updates` is a link to another disk.** `internal/storage/local_file_store.go:262`.
The old version is deployed again, but the command ends with exit 1, "could not save the update record: storage: path is not a folder inside
the store", and 66 MB stay. By reading the diff: before this fix the folder was removed. Rare.

**F3. A left `takeover` file gives a wrong text.** `internal/services/build/python_install_lock.go:59`.
While a stale lock is there too, every install says "Forge already installs Python packages into this project (process 99999) ... try again when
it ends". That process does not exist, the file is never named, and it does not end by itself.
Likelihood: very low. It needs a killed install and then a second kill inside a step of about 7 ms (mean of 200). Damage: no install in this
project until someone finds the file; a product whose environment is ready is not affected. Fix: name the file, as the run lock does in
`internal/services/deploy/deploy_service.go:1146`. Not a blocker.

**F4. A stop during the second install of an update ends with "Error: context canceled", exit 1, `internal_error`.**
`internal/services/build/product_environment_service.go:656`. Tried with TERM. In the first install the same stop gives exit 10, "build cancelled".

**F5. `--abort` right after `kill -9` can end with exit 1, "directory not empty".** `internal/storage/local_file_store.go:262`.
The uv of the killed update still writes into the folder that is being removed. The update is ended, 28 KB stay, the live product runs.

## Ledger rows of slice 6

| Row | Result | This round |
|---|---|---|
| S01-023, 098 | pass | `forge build` with python3 = 3.15 first in PATH uses `.venv`: "load check passed" |
| S01-024, 142 | pass | `--reinstall` shows the question; answering it in a terminal: round 2 |
| S01-025, 101 | pass | without uv, run again: exit 9 with what to install. The download after a yes: round 2 |
| S01-026, 132 | pass | 3 e2e tests of the slice (only 3.15, forced 3.15, uv with 3.12) |
| S01-094, 095, 148 | pass | `versions.json`; `requirements.txt` = `crewai==1.15.52`, `mcp==1.30.0` |
| S01-096, 099, 100 | pass | unit tests of `services/build`; by hand only in earlier rounds |
| S01-097, 133 | pass | forced 3.15: exit 9, "FORGE_PYTHON_COMMAND is ... Python 3.15.2". Plain Python with 3.15: round 1 |
| S01-102, 152 | pass | lists of site-packages, uv Pythons, uv tools and LaunchAgents equal to those from before round 1 |
| S01-103, 149, 153 | pass | `.gitignore` has `.venv/`; "27 files"; a build with PYTHONPATH=/evil and VIRTUAL_ENV=/evil passes |
| S01-104 | not yet, on purpose | `services/verify` and `services/simulate` do not mention the environment |
| S01-105 | pass | `python_path` in `deployment.json`, now also filled in for older deployments |
| S01-106 | not yet, on purpose | slice 7 |
| S01-107 | pass | N4; "built, not run", exit 7 |
| S01-119 | not yet, on purpose | the Python part passes; Node and n8n in slice 7 |
| S01-150 | pass | "install Python 3.12 from https://www.python.org/downloads/, or install uv ..." |
| S01-151 | pass | ADR 0010, now also with the rules for links, the lock, notices and the live Python |

## Tests run

- Unit tests of build, deploy, monitor, adopt, storage, app, cli, repositories and assets: 33 packages ok, 0 failed.
- E2e: the 10 Python environment tests, the adopt test and the old-project test pass. The first run ended with FAIL because go test stopped it after
  10 minutes on a busy computer, during `TestAbortBringsTheOldVersionBack...`. That test and the one after it passed in a second run.
- NOT RUN: `make verify`, lint, race, coverage, the rest of the e2e suite, sidecar and runtime suites.

## Not checked

Windows; real launchd or crontab; a green live run with a real model or real connectors; a CrewAI AI step with structured output or tools; late
packages of another CrewAI version in an outside Python; the install question and the lock in the chat screen; promotion of a canary to
live; a full disk with the new lock.
A CrewAI install through pip ran once by accident (a variable was still set) and passed.

## Left behind

No tracked file changed. My git worktree is removed. The folder `/private/tmp/claude-501/s/280198371554/scratchpad/validate-06c` is still
there: the repo's hook `block_dangerous_commands.sh` refused my `rm -rf` of it, and I did not go around that. It can be deleted.
`/private/tmp/claude-501/s/280198371554/scratchpad/validate-06` (4.2 GB) is kept too.
