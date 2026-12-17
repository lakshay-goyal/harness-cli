# Validation of slice 6 at a0f69b43: not accepted, 1 blocker, 5 majors

Real binary, scripted model, real package installs. Runs: `/private/tmp/claude-501/s/280198371554/scratchpad/validate-06/p`.

**Passed:** S01-023, 024, 026, 094, 095, 098, 099, 100, 102, 103, 104 (macOS; the runs stopped at the model call, network closed on purpose),
105, 119 (Python case), 132, 133, 142, 148 to 153, and D71 (exit 7, gate open, second build free). Interrupted installs are repaired.
No key reached the installer. **Partly:** S01-025, 097, 101, 107.

| Id | Severity | Problem |
|---|---|---|
| V01 | blocker | A live canary whose `.venv` is gone: `forge update --abort` gives exit 1 and leaves the live workflow NOT deployed. The restore looks for a Python again instead of using the old one (D76) |
| V02 | major | A package that CrewAI needs (pydantic) is missing in a ready `.venv`: "load check passed", but `import crewai` fails. Only two versions are compared, nothing is imported |
| V03 | major | A killed install without a recorded yes: the next build says "load check passed" and approves the gate |
| V04 | major | Plain Python with packages, without the yes or with a no: the build passes and approves the gate, and the product then fails on a missing package (against D71) |
| V05 | major | Forced Python 3.15 and a ready 3.12 `.venv`: `forge build` uses `.venv` silently, `forge research` gives exit 9 |
| V06 | major | `forge update` without a yes: exit 7 and live stays up, but it never asks, and its advice "build again" is refused on a deployed product (exit 4) |
| V07 | minor | Research stops also when uv could download the right Python, so Forge's own download is hardly ever used |
| V08 | minor | `crewai/` deleted but its version record kept: the build asks for a yes that is already recorded |
| V09 | minor | An old deployment.json without a Python path: a manual run uses python3 and fails |
| V10 | minor | No progress line during an install of up to 5 minutes |
| V11 | minor | The candidate `.venv` stays in `.forge/updates/current` after an abort |
| V12 | minor | CrewAI writes to `~/Library/Application Support/<folder name>` |
| V13 | older than the slice, serious | After a successful update deployment.json has the new hash, but `exports/<framework>` is still the old code, so the canary runs old code |

Sizes and times: CrewAI 567 MB, 2:58 min with uv (cold), 5:05 min with pip. LangGraph 52 MB, 11 s with uv (warm), about 43 s with pip.
Not tested: Windows, a real launchd or crontab entry, `forge new`, the login part of S01-106, `update --reinstall` after a rollback.
