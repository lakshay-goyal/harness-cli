# Runbook: build feature 012 without a person present

You are the **coordinator**. This file says how to work. The specs in `specs/` say what to build. Read this file again
after every context compaction and at the start of every slice.

Repo root: `harness-cli/`. Integration branch: `feature/012-harness-quality`.

## 1. What the owner wants

When a user asks Forge for a workflow, Forge builds it in the framework they picked, runs the whole thing itself, and
hands it over only when that run passed. Forge does this with few tokens, short thinking and small, relevant context.
Every requirement in S01 to S11 gets built, tested and proven.

## 2. What the owner has authorized

The owner authorizes this by starting the goal. It replaces the human gates in `CLAUDE.md`, `AGENTS.md` and the skills
**for this feature only**.

| Allowed without asking | Never |
|---|---|
| Edit any file inside this repo and its worktrees | Push, open a PR, or change `main` |
| Commit on `feature/012-*` branches, and merge slices into the integration branch | Force, hard reset, or delete work that is not yours |
| Use the suggested answer for every open question in the README and the specs | Change `.claude/settings.json`, hooks, or permissions |
| Write the ADRs the specs ask for | Print, log, commit or copy a key or a credentials file |
| Install pinned packages in project folders and virtual environments, and pull one pinned n8n image | Install or change system-wide packages |
| Start local test servers and containers, and stop the ones you started | Send a real email or message, or write to any real external account |
| Run live Forge calls within the limit in section 8 | Delete, skip or weaken a test, a check or a limit to get a pass |

Record the approval of the suggested answers once in `decisions.md`, with source "owner, goal prompt". If a question has
no suggested answer, take the safest choice that can be undone, record it, and continue. If something is denied or
blocked, do not work around it: mark that item `BLOCKED` and go on with the next one.

## 3. Setup, once

1. `git switch -c feature/012-harness-quality` in the main checkout, or switch to it if it exists. Commit this feature
   folder there. It is untracked now, so worktrees would not contain it otherwise.
2. `npm ci` in `sidecars/typescript`. Its `node_modules` is missing.
3. The default `python3` is 3.15 and has no `pytest`, so the Python suites would not run. Make a virtual environment
   outside the repo with `uv venv --python 3.12`, install what the Python suites need, and put its `bin` first in `PATH`
   for every check.
4. Run `make verify` once and save the result as the baseline. On 17 Dec 2026, `make build` and `make test` passed; the
   rest was not tried. Fix a red baseline first, as its own commit.
5. Create `ledger.md` (section 4) and `progress.md`.

Skip phases A and B of `/build-feature`. The specs replace them. Use the build skills (`feature-worktree`, `feature-tdd`,
`feature-execute`, `feature-review`) with the slice brief in place of their spec file.

## 4. The ledger: the only list of what is left

Read every spec completely, Part A and Part B, using one reader agent per spec. Turn each numbered step, table row with
new behaviour, error, test bullet and "Done when" box into one row of `ledger.md`:

`| id | spec and section | requirement in one line | slice | status | evidence |`

| Status | Meaning |
|---|---|
| `TODO` | Not finished |
| `DONE` | Merged, and the evidence names a test or a command that passed |
| `BLOCKED` | Cannot be finished here. The evidence says what was tried, the exact error, and what the owner must do |
| `NOT_RUN` | The code is finished and tested offline, but the proof needs a key, money or a person |

- A second agent compares the ledger with the specs and reports missing rows. Fix them before slice 1.
- A row never becomes `DONE` because code exists. It needs evidence.
- Only the coordinator changes the ledger. Never delete a row.
- Where a spec disagrees with the code, trust the code, record a decision, and keep the purpose of the spec.

## 5. Slices, in order

| # | Slice | Spec parts |
|---|---|---|
| 1 | True cost | S08 section 1 |
| 2 | Live, complete events | S08 section 2 |
| 3 | Honest simulation result | S06 part 2 |
| 4 | Framework is a real, fixed field | S01 step 1 |
| 5 | Framework validator and detectors | S01 step 2 |
| 6 | The right Python, local environments | S01 step 5 ("The right Python") |
| 7 | Setup check | S11 steps 2, 3, 5, then 1, 4, 6 |
| 8 | Lint and builder share one check; schema names | S05 rule L0-17, name part of step 5 |
| | **Checkpoint A** | |
| 9 | Ten bench requests, scoring, baseline | S08 section 4 |
| 10 | Tool limits | S10 steps 3, 2, 6 |
| 11 | Task card, difficulty number, thinking level | S09 steps 1 to 4 |
| 12 | One design with the signed approval; real test dates | S05 step 1, S07 step 4 |
| 13 | Fast quote checks, progress | S04 steps 4, 5 |
| 14 | Runtime fixes in both runtimes | S06 part 1 |
| 15 | Generated examples for checks | S06 part 4 |
| | **Checkpoint B** | |
| 16 | Framework pages; blocks of the news email | S01 step 3, S02 steps 1 to 3 |
| 17 | Direct build for Node and Python; one product program | S01 steps 4, 6 |
| 18 | Whole-workflow run first; proof runs for Node and Python | S06 parts 3, 5 |
| | **Checkpoint C** | |
| 19 | n8n | S01 steps 4, 5; S02 step 5; S06 part 5 |
| 20 | CrewAI | S01 step 5; S02 step 4; S06 part 5 |
| 21 | LangGraph | S01 step 5; S02 step 4; S06 part 5 |
| 22 | Agent SDK | S01 step 5; S02 step 4; S06 part 5 |
| 23 | Templates, three check levels, `SETUP.md`, other blocks | S02 steps 6 to 8, rest of steps 2 and 3 |
| | **Checkpoint D** | |
| 24 | Short intake | S03 all |
| 25 | Approval rule, remaining lint rules, patches | S05 steps 2, 3, 5 |
| 26 | Chat repair, reviewer, smaller prompt | S05 steps 6, 4, 7 |
| 27 | Thinking limits, checked plan, smaller tasks | S09 steps 7, 6, 5, 8 |
| 28 | Search plan, one researcher, better reading | S10 steps 1, 5, 4 |
| 29 | Template first, open questions, cache | S04 steps 1, 2, 3, 6 |
| 30 | Help small models | S07 steps 1, 3, 5, 6, 7, 2 |
| 31 | Clean `.forge` folder | S08 section 3 |
| | **Checkpoint E: final** | |

Split a slice that is too big for one review. Change the order only for a real dependency, and record why. Slices may run
in parallel only when they depend on nothing unfinished and change different files, for example 19 next to 20.

## 6. The loop for one slice

Use the fixed agents in `.claude/agents/` where one fits. For the implementer and the validator there is none: use
`general-purpose` agents with the brief.

1. **Brief.** Write `slices/<nn>-<name>.md`, at most 80 lines: the ledger ids, the behaviour, the exact files from an
   explorer agent (`path:line`), the test rows, and what is out of scope. Open only the spec sections of this slice.
2. **Worktree.** One worktree and branch per slice, cut from the integration branch.
3. **Red.** `test-writer` writes the tests from the brief. Each must fail for the expected reason.
4. **Green.** An implementer agent writes production code only, following `AGENTS.md`.
5. **Validate.** A fresh agent that did not write the code gets the brief and the diff. It tries to prove the slice
   wrong: it runs the real `./bin/forge` or the real product, tries the failure cases, and checks all six frameworks
   where the spec names them. It returns pass or fail per ledger id, with the command and the decisive output line.
6. **Review.** `code-reviewer`, then `code-fixer`. At most two rounds. The slice needs 0 blockers and 0 majors.
7. **Gate.** The coordinator runs `make verify`. "NOT RUN" in its output is not a pass.
8. **Merge** into the integration branch, update the ledger, and add one line to `progress.md`.

**When it fails.** Find the cause before changing code. Never repeat the same attempt. After three different attempts,
split the slice and merge the working part, mark the rest `BLOCKED` with evidence, and continue with the next slice that
does not depend on it. Try blocked rows once more before the final checkpoint.

## 7. Checkpoints: does Forge really work better?

Use a fresh validator agent on the integration branch. A failed checkpoint is repaired before the next slice.

| Checkpoint | Must be shown |
|---|---|
| A | A forced wrong framework stops at every stage built so far. A failed simulation reports a failure. A missing package is shown before the first request |
| B | The bench scores recorded runs without a network. Tool and thinking limits stop in Go. Both runtimes pass the same cases |
| C | The news email is built directly in TypeScript and Python. Every proof row passes except the real email |
| D | The same design gives a proven product in all six frameworks. The real framework package ran, and `framework_steps` is above 0 where S01 asks for it |
| E | Everything in section 9 |

From checkpoint C on, also prove the hand-over rule: break one step of a finished product on purpose, and show that Forge
refuses to call it ready. Then restore the step.

## 8. Tokens, cost and context

**In Forge, the product.** These are requirements from the specs, not extras:

- Code does what code can do. A model gets one small task with a task card, the facts for that task, and nothing else.
- The number from 1 to 5 sets the thinking level (S09). Form tasks never think.
- Keep the fixed part of a prompt first and the changing part last, so that provider caching can work.
- Pass results between phases as small saved files, not as conversations.
- Record the prompt size and tokens per role. Add a test that fails when a prompt is over its limit (S07).
- A saving that lowers the pass rate is rejected. Compare with the baseline of slice 9.

**In your own work:**

- The coordinator plans, decides and merges. Agents read, write and test. Keep at most 4 running at once.
- Give an agent the brief and paths, not copied files. Ask for at most 30 lines back: result, evidence, open problems.
- Save long output to a file, and read only the failing lines.
- Use a smaller model for searching and mechanical edits. Keep the models set in `.claude/agents/`.
- The state is on disk: ledger, progress, decisions, briefs. Never depend on remembering it.

**Live calls.** Most proof works offline, with recorded answers and local test servers. Use live calls only for the
slice 9 baseline, the S08 cost check, the S09 thinking test and the final comparison. Forge reads its OpenRouter key only
from `.forge/credentials.json` of a project, made by `forge login`. Look for it in `../forge-live/`.

- No such file: do not look for a key elsewhere. Mark those rows `NOT_RUN` and continue.
- With a key: spend at most **15 USD** in total, and keep a running total in `progress.md`. Stop live calls at the limit.
  Until slice 1 is proven, Forge's own cost number is wrong, so use OpenRouter's usage record.
- Start with one request and one repetition. Use the full 3 repetitions only if the money allows it, and report the real
  number of runs.

## 9. Finished means all of this

1. No ledger row is `TODO`, and every `DONE` row has evidence.
2. Every `BLOCKED` and `NOT_RUN` row has its reason and one clear action for the owner.
3. `make verify` exits 0 on the integration branch, after the last merge.
4. The news email has a proof sheet for each of the six frameworks, from a fresh run by a validator agent.
5. A whole-branch review against `main` has 0 blockers and 0 majors.
6. The README, ADRs, glossary and affected docs say what is true now.
7. `handover.md` exists: what works, how to try it in three commands, the before and after numbers, live money spent,
   what was not proven, and the owner's next decisions. Rating the ten requests from 1 to 5 (S09) is one of them.

## 10. Status block

The goal checker sees only the conversation, not the files. End every turn with this block, with counts taken from the
ledger by a command in the same turn:

```
STATUS 012
slice: <n>/31 <name> · stage: <brief|red|green|validate|review|gate|merged>
ledger: DONE <a> · BLOCKED <b> · NOT_RUN <c> · TODO <d> · total <t>
last make verify: exit <code> at <commit> · live spend: <x> USD
next: <one action>
```
