# 012 · Better workflows from Forge, for every framework, also with cheaper models

> Status: **built and validated through slices 1–31** · Decisions (owner and accepted defaults): [`decisions.md`](decisions.md) · Evidence: [`progress.md`](progress.md), [`ledger.md`](ledger.md), [`handover.md`](handover.md)
> Based on `forge-gap-report.html` (one demo run, 16 Dec 2026), compared with the source code of this repo.

## In short

You asked for an n8n workflow that emails AI news every hour. Forge returned a TypeScript project that does not run. The
model was only part of the reason. Most failures come from fixed rules in Forge, and **they affect Python, CrewAI,
LangGraph and Agent SDK too**.

All specs follow the same four ideas:

1. Build exactly the framework the user picked, and check it at every stage.
2. Give the model small tasks, and let normal code do the rest.
3. Think, search and ask less, but about the right things.
4. Say "done" only when the whole workflow really ran.

## The eleven specs

Each file starts with **Part A: In simple words**: the problem, the fix, how it works and an example. You can stop
reading there. Part B explains how to build it.

| Spec | Problem | Fix |
|---|---|---|
| [S01 Build the picked framework](specs/S01-build-the-picked-product.md) | You pick n8n and get TypeScript | Your login choice is fixed and built directly; a fixed check compares it at every stage |
| [S02 Building blocks](specs/S02-building-blocks-for-every-framework.md) | The AI writes every step again, or leaves it empty | Ready, tested steps for all six frameworks |
| [S03 Short, smart intake](specs/S03-short-smart-intake.md) | 10 questions, and the important one is missed | 3 to 5 questions, the right ones |
| [S04 Template-first research](specs/S04-template-first-research.md) | Six researchers, most facts unused | Start from a working example, research only what is missing |
| [S05 One sound design](specs/S05-one-sound-design.md) | Three designs, and the best one breaks your rule | One design that keeps your rules |
| [S06 Prove it runs](specs/S06-prove-it-runs.md) | 24 of 24 runs failed, but it said "completed" | The whole workflow is run in your framework |
| [S07 Help small models](specs/S07-help-small-models-succeed.md) | One failed test stops everything | Find the cause, repair only that part |
| [S08 See and measure](specs/S08-see-it-and-measure-it.md) | Wrong cost, silence, no test for Forge | True cost, live progress, ten fixed requests |
| [S09 Focused thinking](specs/S09-focused-thinking.md) | Long thinking that leaves your request | A difficulty number from 1 to 5 decides how much the model thinks; code checks the result against your words |
| [S10 Right tools, few steps](specs/S10-right-tools-few-steps.md) | 85 web actions, no limit | Nearest source first, at most 12 web actions, then answer |
| [S11 Ready before you start](specs/S11-ready-before-you-start.md) | A missing package gives a strange error after your request | The computer is checked first, with the exact fix |

**Who owns what, so that nothing is defined twice:** S04 decides *what* to research, S10 *how* to search, S09 *how much*
to think, and S07 what happens after a failure.

## All six frameworks in every spec

| Spec | TypeScript | Python | CrewAI | LangGraph | n8n | Agent SDK |
|---|---|---|---|---|---|---|
| S01 before 012 | full path | converted, not tested | converted, not tested | converted, not tested | converted, mostly empty | one single agent only |
| S01 after (built) | direct | direct | direct | direct | direct | direct |
| S02 special part | model call | model call | named agents | real graph | native nodes | agents inside a fixed flow |
| S03 extra question | none | install packages? | install packages? | install packages? | own server or Cloud? | install packages? |
| S04, S10 sources | own page | own page | own page | own page | own page | own page |
| S05 hint | none | none | roles | branches | native blocks | agents never send |
| S06 runner | Node | Python | Python | Python | n8n | Node |
| S07 model writes | TypeScript | Python | Python, roles | Python | settings | TypeScript, instructions |
| S08 measured | yes | yes | yes | yes | yes | yes |
| S11 needs, after S01 | Node | Node, Python | Node, Python | Node, Python | Node, n8n | Node |

## Where the code agrees with the report, and where it does not

| Report says | What the code shows | Spec |
|---|---|---|
| Forge has no n8n output | It has one. It runs last, after a full TypeScript build, and writes mostly empty steps. The other frameworks also run last | S01, S02 |
| The run cost $9.47 | Not the real price. Design runs match the **Claude Opus** price exactly, but the model was Qwen | S08 |
| The 12-minute gap is perhaps a timeout | Very likely 107 fact checks, one after another, each starting a Codex process | S04 |
| 9 rejected facts could be saved by splitting quotes | Forge already splits them. Ignoring their order saves 7 | S04 |
| The design weakened the approval rule | Yes, and Forge causes it: one design style always says "approve only the first runs" | S05 |
| The reviewer was ignored | Yes, by a written decision. The reviewer was also wrong once, so a simple block is not enough | S05 |
| One test example was missing | Wider: Forge creates empty examples for every new check step, and the builder may not fill them | S06 |
| A failed simulation says "completed" | Yes. No check requires a run to succeed | S06 |
| The model hid an error to pass a test | Yes, but the test was wrong: Forge's generator ignores the `date` format | S07 |
| The builder's actions were denied | Yes: 13 times, all for searching the main folder | S07, S10 |

**New findings, not in the report:**

| Finding | Spec |
|---|---|
| The research, design, test and simulation code never reads the chosen framework | S01 |
| A second `forge login` with Enter at the framework question silently changes the project to TypeScript | S01 |
| The framework is stored in up to four places, so a manual change in `.forge` can have no effect | S01 |
| The current CrewAI/LangGraph pins are tested with Python 3.11 to 3.13, while the default `python3` on this computer was 3.15. Fix in S01: Forge finds a fitting Python and uses it only inside the project | S01 |
| Users are told to run `forge update`, but that command is hidden from them, and the chat cannot change a design | S05 |
| The package of the AI helper is not installed in this copy of the repo, so the error of the setup audit appears here too | S11 |
| Phase work has no thinking setting, and thinking is not recorded | S09 |
| Each of the six researchers is told to use "about 5 to 15" tools, and no code limits web calls | S10 |
| A researcher that reaches its turn limit loses its answer. So only lowering that limit would make things worse | S10 |

## The setup audit (17 Dec 2026), point by point

A second report describes a try to build a Hacker News email. Each point was checked in the code.

| Audit point | Correct? | Covered before | Now |
|---|---|---|---|
| 1. `does not support agent.run`, shown after the request | Yes | No | S11 |
| 2. The chat cannot repair a design | Yes | Only during design | S05 step 6: a small repair after your yes, no free file access |
| 3. Lint passed, then the build refused `digest` | Yes. The two sides use different name rules. Two more rules have the same gap | Partly: only blocks and routes | S05: one shared check, names corrected by code |
| 4. "Edit the file" against "never edit the file" | Yes. `FORGE.md` also names a command users do not have | No | S05 step 6: one instruction everywhere |
| 5. Python output still needs Node | Yes | Partly: S01 removes the TypeScript build | S11: clear list of what to install |
| 6. Two kinds of keys | Mostly. The OpenRouter key is also used by the AI steps of the finished workflow | No | S11: one table, and a reason per key |

The audit says that the new installation fixed "the source repo". That was another copy: here, the package is missing.

## Build order (historical plan; completed across slices 1–31; actual progress in `progress.md`)

| Step | What | Why now |
|---|---|---|
| 1 | S01 steps 1–2 (fixed login choice and check) and "The right Python"; S11; S05 rule L0-17 with the name correction; S08 sections 1–2; S06 part 2 | Setup works, and a wrong framework, cost or result becomes visible at once |
| 2 | S08 section 4: baseline with the ten requests | Numbers from before the changes |
| 3 | Small fixes: S10 steps 2, 3, 6 (tool limits); S09 steps 1–4 (task card, difficulty number); S05 step 1 (approval); S04 step 4 (slow checks); S06 parts 1, 4; S07 step 4 (dates) | Small changes that help all frameworks |
| 4 | S02 blocks of the news email, with direct builds in Node and Python | Two runtimes carry five of the six frameworks |
| 5 | n8n, CrewAI, LangGraph and Agent SDK parts of S01 and S02; S06 part 5 | Each framework is finished only with its proof sheet |
| 6 | S03, rest of S05, S09 and S10 | Right input, sound design, short thinking |
| 7 | Rest of S04, S06 and S07; S08 section 3; measure again | Compare with step 2 |

In steps 4 and 5, n8n can be built in parallel. If you want quick wins, take steps 1 and 3.

## Targets

| Measure | Demo run | Target |
|---|---|---|
| Framework | Asked n8n, got TypeScript | Always the picked one, or an early, clear "not possible" |
| Product | Does not run | Runs from start to end with sample data |
| Questions | 10 | 3–5 |
| Web actions | 85 | at most 12 |
| Facts used | 34 of 86 | at least 80% |
| Requirements kept in the design | approval rule broken | all |
| Thinking tokens | not recorded | half of the baseline, with no loss in quality |
| Forge working time | about 30 min | about 6 min |
| Longest silence | 12 min | 15 s |
| Denied actions | 13 | 0 |
| Setup errors after the first request | seen in the audit | 0 |
| Designs that pass lint but are refused by the builder | seen in the audit | 0 |
| Successful simulated runs | 0 of 24 | all; for n8n two real test runs plus a check of the schedule |
| Cost | unknown | set after S08 |

These are goals, not measurements.

## Every gap has a home

| Gap in the report | Spec |
|---|---|
| Wrong product, product not checked, empty n8n file | S01, S02 |
| No news source, vague answers, year against hourly, too many questions, invented rule, 12 gaps approved at once | S03 |
| Six researchers, unused facts, lost template, silent wait, quote checks | S04, S10 |
| Three similar designs, weaker approval, ignored reviewer, whole design resent, unknown inputs | S05 |
| First step output, empty approval, restart after approval, unlogged failure, repeated stories, missing example, false "completed" | S06 |
| Denied actions, hidden error, ignored note, build stops at first failure, one model for all | S07 |
| Cost, missing events, cut texts, 126 files, double answers, no regression set | S08 |
| Long thinking, going off the request (your message) | S09 |
| Too many searches and tools (your message) | S10 |
| Setup, design repair, opposite instructions, keys (setup audit) | S11, S05 |

Three smaller points:

- **Lower-cased links** came from code the model wrote. With ready blocks that code disappears. The proof run of S06 uses
  a sample link with capital letters.
- **Nothing runs hourly** until the user switches it on: activate in n8n, or start the schedule for the others. Forge says
  this in `SETUP.md`.
- **336 approvals per week** in the report should be 168: one per hour. Forge should show this number (S03).

## Decisions from spec writing (recorded in `decisions.md`; suggested defaults applied per runbook)

1. **Build every framework directly?** This reverses your earlier choice in feature 005 (D1671): TypeScript is always
   built and tested, the others are exports. Suggested: yes. Three shared engines keep the work small (S01).
2. May Forge install packages in the project folder, after asking once? Suggested: yes (S01).
3. Which framework first after the shared part? Suggested: n8n, then CrewAI (S02).
4. n8n on your own server or in the Cloud first? Suggested: your own server (S02).
5. May a reviewer stop a design? Suggested: yes, after one repair, and you can override (S05).
6. Is 12 web actions the right normal limit? Suggested: yes, then adjust (S10).
7. If no news is new, send nothing? Suggested: yes (S06).
8. May the chat change the design after showing you the change? Suggested: yes, but no other file (S05).

Each spec ends with its own question and a suggested answer.

## What was not verified (final state)

- Checkpoints A–D verified real CrewAI 1.15.52, LangGraph 1.3.4, Agent SDK 0.3.332 and the pinned n8n 2.50.14 container on the same news-email design: every proof row passes except real email (`not_done`); `framework_steps` is above zero where S01 asks. S02-107 is DONE. See `checkpoints/` and `handover.md`.
- Real email sending is intentionally never run offline (the proof row says it needs one test email with explicit yes).
- Live benchmark proofs remain `NOT_RUN`/owner actions in `ledger.md`: old-`main` baseline (probe failed in old design schema; see `baseline.md`), qwen 8/10 per framework, live thinking-token halving/pass-rate comparison, ten-request pass-rate comparison, live 80% failed-step repair, and live demo fact/web/time measurements. The owner rating of ten bench requests (S09-083/S09-094) is also pending.
- Whether the Agent SDK and OpenRouter pass a thinking level on to Qwen in a live call remains unmeasured offline; both pinned SDKs expose the declared thinking budget fields tested here.
- The real OpenRouter cost and the exact cause of the old 12-minute gap are recorded from saved files; the old baseline could not be re-run for 10 requests.
- The points for the number from 1 to 5 (S09) are starting values to tune with the bench.
- The original spec-writing session did not run Forge code or tests; later slices did (see `progress.md` and `ledger.md`).
- These spec files were written directly, not with the repo's `feature-spec` skill; implementation followed the repo rules and slice notes.


## Data migrations

Slice 13 changed `research/claims.jsonl` claims from schema version 1 (`claim`) to version 2 (`fact` and `meaning`). Older claims and staged `research/facet_outputs/*.json` files (version 1) are upgraded when loaded by `internal/migrations` (`UpgradeClaims`, `UpgradeFacetOutput`); staged facet outputs are now schema version 2. Fixtures live in `tests/fixtures/claims_v1.json` and `tests/fixtures/facet_output_v1.json`.

## Slice 30 notes

Slice 30 (help small models succeed) added the per-job models block, failure diagnosis/repair loop, builder problem hints and hiding-error checks, prompt size limits and the `Reviews: Codex` start line; see `slices/30-help-small-models.md`. Live 80% bench repair proof is `NOT_RUN` (owner runs the ten bench requests and checks `failed_steps_repaired_without_person`).

## Slice 30 fix round 1 note

Slice 30's fix round wired prompt limits/drop logging at every prompt site, answer splitting/wrong-shape field+reason,
repair events/caps for every applied cause, the production closed-list cause chooser, stronger-model ask/recorded-yes
policy from the bench pass table, spec reload after repair, real problem verification on TS and Python paths, a
brace/indent-aware hiding-error scanner, schema-aware examples, repair `ReadAllowlist`, `/models` chat command, and the
bench repair measure. The live 80% bench repair proof stays `NOT_RUN` with the owner command in `slices/30-help-small-models.md`.

## Slice 30 fix round 2 note

Round 2 fixed the production cause chooser sink/run-id/model_call/cost path, real runtime missing_input/stub/fixture
evidence, Python traceback environment classification, answer-size enforcement (plain split, structured retry until feature
013 removed it, never cut JSON), Python builder prompt logging and stronger escalation/caps, build-cap escalation guard, string-safe hiding scan,
agent-sdk fix-loop scope, intake task rules outside forge-data, and event-populated bench repair counts. The live 80% bench
repair proof stays `NOT_RUN` with the owner command in `slices/30-help-small-models.md`.

## Slice 30 final fix note

The final fix round made the Agent SDK fix loop use its export-scoped node-body writer, summed both calls of a structured
answer retry into usage/cost while propagating retry errors (feature 013, PQ-3 removed this retry: a long structured
answer is now kept as it is), diagnosed missing fixtures and camelCase missing inputs from
real runtime text, masked Python string/triple-quoted literals in the hiding scan, counted only repairs in passing phases
for the bench repair measure, removed the unused failed-repair field, and documented the `AnswerParts` plain-text contract.
The live 80% bench repair proof stays `NOT_RUN` with the owner command in `slices/30-help-small-models.md`.
