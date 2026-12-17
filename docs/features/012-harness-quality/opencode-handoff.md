# Handoff: feature 012, state on 17 Dec 2026, about 13:00

The work moves from Claude Code to opencode. Nothing is running anymore. Read `overnight-runbook.md` first (rules, slice order, loop,
what "finished" means), then this file, then `decisions.md` (D1 to D121) and the brief of the slice you work on in `slices/`.

## Where everything is

- Main checkout: `/Users/lakshay.goyal/Desktop/forge/harness-cli`, integration branch `feature/012-harness-quality`.
- Worktrees: `/Users/lakshay.goyal/Desktop/forge/harness-cli-worktrees/012-*`. Gate logs: `.logs/` in the same folder.
- Python for every check: put `/Users/lakshay.goyal/Desktop/forge/harness-cli-worktrees/.venv-012/bin` first in `PATH`.
- A new worktree needs `npm ci` in `sidecars/typescript`.
- Live Forge project with the key: `/Users/lakshay.goyal/Desktop/forge/forge-live/`. Spent so far: about 0.072 USD of 15.
- Ledger: `./ledger_count.sh` gives DONE 84, TODO 1040, total 1124. `tools/fill_ledger.py <ledger.md> <rows.tsv>` fills rows (id, status, evidence,
  separated by tabs). `tools/run_rows.sh <rows.tsv> <log prefix>` runs every Go test that the rows name.

## State of the slices

| Slice | Branch `feature/012-slice-…` | State |
|---|---|---|
| 1, 1b, 3, 4, 4b, 8 | merged | Done |
| 2a (contains 1c) | `02-live-events` at 48f5b70a | Validated twice, reviewed twice: 0 blockers, 0 majors. `make verify` was stopped during the e2e tests; format, vet, build, unit and race tests had passed. Next: run `make verify` again, merge |
| 2b | `02b-texts-heartbeat` at b58be8b1 | Incomplete red tests; two test packages do not compile yet (names do not exist). Brief: `slices/02-live-events.md`, behaviour 7 and 8, T7 and T8. Also: progress events for build, verify and simulation, a caller for `SplitRunTime`, and D121 |
| 5 | `05-framework-validator` at 91169ac8 | Built at be68e279. The last commit is unfinished work on D120. Left: D120 (old tests, one check and one event per stage and moment), 31 lint findings in test files, the end check of a partial verify; then merge 2a in, validate, review, gate. Merge it after 2a |
| 6 | `06-right-python` at 375e7861 | Validated three times at 17c32e86. The last commit is unfinished, untested work on the review findings; its agent had reached F12. Go through every point of D115 and D119 again. Then second review, gate |
| 14a | `14a-runtimes` at 57fae1da | Red tests at 88bfb006 (59 shared cases, 50 red in each runtime, 12 Go tests). The last commit is a first part of the TypeScript side; Python is not started. Brief: `slices/14-runtime-fixes.md`; D117, D118. Merge slice 6 in before its gate |
| 7, 9, 10, 11 | none | Brief written. 7 needs 6; 9, 10 and 11 need 2a |
| 12, 13, 15 to 31 | none | No brief yet |

The four commits that start with `wip(012)` were made when the agents were stopped. Nobody reviewed or tested them.

## Ledger rows that are ready when their slice is merged

- 2a: S08-010, 014, 015, 016, 018, 019, 020, 024, 025, 026, 030, 071, 089. After 2b: S08-017, 023, 027, 028, 029, 072, 075, 077, 080. S08-021
  comes with slice 5, S08-022 with slice 10. Evidence: `reviews/slice-02a-validation-2.md`.
- 6: S01-023 to 026, 094 to 103, 105, 107, 132, 133, 142, 148 to 153; check S01-145. Evidence: `reviews/slice-06-validation-3.md`. Not yet:
  S01-104 (17, 18), S01-106 and 119 (7).
- Rows that wait for more than one slice: S01-004 and 005 (5), S01-022 (checkpoint A), S01-057 (21), S01-065 blocks part (16), S01-071 and 072
  (17 to 22), S06-085 (other S06 parts), S05-001 template part (29), S05-007 (25), S10-026 (28), S10-061 and 064 (bench numbers of 9),
  S09-083 and 094 (NOT_RUN: the owner must rate the ten requests).

## What cost the most time, and how to go faster

One `make verify` needs more than 25 minutes, about 17 of them for e2e. Slice 6 had three validation rounds, and nearly every minor finding was fixed.
Suggestions that keep every condition of "finished":

1. Run the validator and the reviewer at the same time, once. Send the author one list. A second round only for blockers and majors.
2. Write minors into a list and fix them together before the final review, unless a fix takes a few lines.
3. Put two or three finished slices on one merge branch and run `make verify` once for all of them. If it fails, test them one by one.
4. While working, run only the Go packages and e2e tests that the change touches.
5. Keep the slots full with slices that share no files. After 2a, 5 and 6: 7, 9, 10 and 11. Later 19, 20, 21 and 22 next to each other.
6. Write the next brief while agents work, so that no slice waits for one.
7. Two `golangci-lint` runs at the same time refuse each other, and several e2e suites at once slow each other down.

## Traps

- zsh: put loops and lists into a bash script; an unmatched pattern or a command in a variable fails without much notice.
- Read the exit code of `make verify` itself, not of the last command in the script. "NOT RUN" is not a pass: 7 TypeScript sidecar cases print it.
- Before a merge, check that the code equals the tested commit: `git diff --name-only <commit> HEAD -- . ':!docs'` is empty.
- Conflicts in `decisions.md`, `progress.md` and ADR 0005: keep both sides.
- Package pins: crewai 1.15.52 (Python 3.10 to 3.13), langgraph 1.3.4 (3.11 or newer), mcp 1.30.0, Agent SDK 0.3.332, n8n 2.50.14 (Node 24).

## Must be named in handover.md at the end

- No lock for state.json on Windows. `echo yes | forge -p` counts as a person.
- About 3 seconds during an update have nothing deployed; after a kill there, `forge update --abort` brings the old version back.
- Gates and phases that another process changes during an update are lost.
- A person's own uv or pip configuration stays in force (D115).
- An old Forge binary once sent two key checks with an invented key to the real OpenRouter; they were refused, and no real key was used.
- Scratch folders that a hook did not let the agents delete, in `/private/tmp/claude-501/s/280198371554/scratchpad/`: `validate-06` (4.2 GB), `validate-06c`
  (7.8 GB), `v2b-lab`, `v2b-bin`, `v2b-m` and small `v2b-*` files.
