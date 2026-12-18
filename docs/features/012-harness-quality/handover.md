# Handover — feature 012 Harness quality

Status: **in progress — final checkpoint E update pending**. This file is updated once the last slice and the final `make verify` pass.

## What works

Forge now builds the workflow in the framework the user picked (TypeScript, Python, CrewAI, LangGraph, n8n, Agent SDK) directly, without translating from TypeScript. It checks the framework at every phase, starts from tested blocks/templates where possible, runs the whole product itself (proof sheet), refuses to call a broken product ready, and reports honest `not checked` results when a tool or package is missing.

The pipeline covers: fixed framework and signed target, setup check, short intake, template-first research with one focused researcher and bounded web actions, checked design plan and reviewer rule, direct framework builds with blocks and templates, whole-workflow proof runs, `SETUP.md`, clean `.forge` layout and retention, true run cost/events, thinking levels/limits, and bench scoring on recorded runs.

## How to try it in three commands

```bash
make build && make setup            # build Forge and its pinned AI helper
mkdir my-workflow && cd my-workflow && ../bin/forge login   # paste your key, pick model and framework
../bin/forge -p "every morning, email me new Hacker News posts about Go"
```

Use `../bin/forge` (or the full path to `bin/forge`) because another tool named `forge` may be installed. In the chat, `/setup`, `/login` and `/help` work while something is missing.

## Before and after numbers

Before (17 Dec 2026 demo run and gap report): 85 web actions for one news email (32 searches, 53 page reads), 34 of 86 facts used, builder refused 13 file calls, 24 of 24 simulated runs failed while the run said "completed", and the reported `$9.47` cost was wrong for a non-Claude model. The old fixed 10-request baseline could not be completed: the only old-`main` probe failed in design schema validation (`summary` 610 > 600 characters) after spending `0.208236925 USD`; see [`baseline.md`](baseline.md).

After (built and offline-proven in feature 012; final measured proof numbers are recorded in the checkpoints and proof sheets at the end of this file): direct builds for all six frameworks, framework checks at every phase, at most 12 web actions per normal research (4 with a matching template) in code/tests, bounded thinking limits with a last answer room, proof sheets that fail when a planned step fails, and honest `not checked` when a package or container is unavailable. The old-main baseline comparison and the ten-request 80% repair / pass-rate numbers remain unmeasured (see **What was not proven**).

## Live money spent

**0.286836925 USD of 15 USD** (0.0786 USD before the baseline probe + 0.208236925 USD for the old-`main` baseline probe). Remaining budget: about 14.71 USD. No live call was made by slices 23, 27, n8n real-container verification, or the final offline proof work.

## What was not proven

- Slice 9 old-`main` baseline (S08-067, S08-078, S08-084): **BLOCKED**. The old binary with `z-ai/glm-5.3-flash` failed design validation on the first probe (exact error and cost in `baseline.md`). One of 15 combinations ran; no 10-request before numbers exist. Owner action: choose a model that follows the old design schema (or accept the failed probe as the old baseline), then run the 10 requests / 15 combinations once with `main` `c70692c` and update `baseline.md`.
- Live bench proofs: S08-067/S08-078/S08-084 above; S09-080 thinking-token halving/live pass-rate comparison and S09-097 tuning of the starting limit values; S10-065 pass rate not lower than old research over 10 requests; S07-095/S07-076 80% bench repair/prompt-size tuning; S02-104 qwen `qwen/qwen4-35b-a3b` 8/10 per framework; S03-065 live bench question average; S02-053 live Agent SDK tool-support bench. Owner action for each is recorded in the ledger. No live bench spend was used beyond the baseline probe.
- Owner rating: S09-083 and S09-094 need the owner to rate the ten bench requests from 1 to 5 (the suggested "yes" is already in intent). S02-063 needs a legally responsible person to confirm the n8n Sustainable Use License handling.
- Any row marked `NOT_RUN` or `BLOCKED` in `ledger.md` has its exact reason and one owner action there; it is never reported as passed.

## Owner's next decisions

1. Rate the ten bench requests from 1 to 5 (S09-083/S09-094), and decide whether to run the old-`main` baseline with a schema-following model (choose budget, model, and run the remaining combinations).
2. Run the live bench proofs that need money: qwen 8/10 per framework (S02-104), thinking-token halving/pass-rate comparison (S09-080/S09-097), 10-request pass-rate comparison (S10-065), 80% failed-step repair (S07-095), and the live averages (S03-065/S02-053). The current offline results and owner actions are in the ledger; budget remaining is about 14.71 USD.
3. Confirm the n8n Sustainable Use License handling (S02-063) before release.
4. Decide whether to keep `n8nio/n8n:2.50.14` pulled locally for real container checks; the runner never pulls images automatically.
5. Confirm any framework-pin updates by editing `internal/assets/frameworks/versions.json` only after all shared block cases pass, then rerun the pin/runtime tests.

## Known traps and notes

- `state.json` has an OS file lock on Unix (`flock` on `.forge`); on Windows there is **no lock** for `state.json`. A process refused with exit 5 may leave its phase open in the log until a later process continues or ends it.
- `echo yes | forge -p` counts as a person for confirmations.
- About 3 seconds during `forge update` have nothing deployed; after a kill there, `forge update --abort` restores the old version. Gates and phases changed by another process during an update are lost.
- A person's own `uv`/`pip` configuration stays in force (D115); switching it off would drop a company package index. When packages land elsewhere, the readiness check says "not run" and names what is missing.
- An old Forge binary once sent two key checks with an invented key to the real OpenRouter; they were refused and no real key was used. Never print or copy credentials; the live project key stays in `../forge-live/.forge/credentials.json`.
- Leftover scratch folders a hook did not let agents delete remain for the owner in `/private/tmp/claude-501/s/280198371554/scratchpad/`: `validate-06` (4.2 GB), `validate-06c` (7.8 GB), `v2b-lab`, `v2b-bin`, `v2b-m` and small `v2b-*` files. The real package scratch folders used for offline proofs are under `/private/var/folders/1p/7c9_nmbj7pj9kf6cdkz2ttpm0000gn/T/opencode/` (crewai/langgraph venvs and real Agent SDK node_modules), and the pulled pinned n8n image is `n8nio/n8n:2.50.14`.
- `n8n execute` in 2.50.14 exits 0 even when it prints an execution error; Forge treats missing/unreadable output or non-success status as failed, never passed (D136).

## Final proof evidence

To be completed after the last merge and checkpoint E: final `make verify` result, news-email proof sheets for all six frameworks (or BLOCKED evidence), broken-step refusal/restore proof, whole-branch review result, and the second ledger completeness audit.
