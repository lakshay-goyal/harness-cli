# Handover — feature 012 Harness quality

Status: **finished through slices 1–31** (final code commit `9113b0e3`, after the last slice merge `d2a84e8a`; final plain `make verify` result below and in `checkpoints/checkpoint-E.md`).

## What works

Forge now builds the workflow directly in the framework the user picked — TypeScript, Python, CrewAI, LangGraph, n8n and Agent SDK — with no TypeScript intermediate. It checks the framework at every phase, uses tested blocks and block-only templates, asks only decision questions (Go answers from blocks/framework pages/cache first; one focused researcher handles the rest with bounded web calls), repairs failures by diagnosed cause with hard limits, runs the whole product itself (proof sheet), refuses to call a broken product ready, and reports honest `not checked` results when a package or container is missing.

The pipeline covers: fixed framework and signed target, setup check, short intake, template-first research with shared public cache and 120s focused researcher, checked design plan and reviewer rule, direct framework builds with blocks/templates, whole-workflow proof runs and `SETUP.md`, clean `.forge` layout and retention, true run cost and live events, thinking levels/limits, prompt-size/task rules, failure diagnosis/repair, and bench scoring on recorded runs.

## How to try it in three commands

```bash
make build && make setup            # build Forge and its pinned AI helper
mkdir my-workflow && cd my-workflow && ../bin/forge login   # paste your key, pick model and framework
../bin/forge -p "every morning, email me new Hacker News posts about Go"
```

Use `../bin/forge` (or the full path to `bin/forge`) because another tool named `forge` may be installed. In the chat, `/setup`, `/login`, `/models` and `/help` work while something is missing or a model job needs changing.

## Before and after numbers

Before (17 Dec 2026 demo run and gap report): 85 web actions for one news email (32 searches, 53 page reads), 34 of 86 facts used, builder refused 13 file calls, 24 of 24 simulated runs failed while the run said "completed", and the reported `$9.47` cost was wrong for a non-Claude model. The old fixed 10-request baseline could not be completed: the only old-`main` probe failed design schema validation (`summary` 610 > 600 characters) after spending `0.208236925 USD`; see [`baseline.md`](baseline.md).

After (built and proven offline in feature 012; live benchmark rows remain `NOT_RUN` with owner actions in `ledger.md`): all six frameworks build directly from the same design and blocks; every proof sheet passes all rows except real email; framework checks stop a wrong framework at every phase; a failed proof/simulation blocks with exit 6; missing packages are shown before the first model call; normal research is bounded to 12 web actions (4 with a matching template) in tests; prompt sizes, thinking limits and repair limits stop in Go; n8n real pinned-container import/run/test-copy passes; CrewAI/LangGraph/Agent SDK real packages pass against local stand-ins.

## Live money spent

**0.286836925 USD of 15 USD** (0.0786 USD before the baseline probe + 0.208236925 USD for the old-`main` baseline probe). Remaining budget: about 14.71 USD. No live call was made by slices 23/27/28/29/30, n8n real-container verification, or the final offline proofs.

## What was not proven

- Slice 9 old-`main` baseline (S08-067, S08-078, S08-084): **BLOCKED**. The old binary with `z-ai/glm-5.3-flash` failed design validation on the first probe (exact error and cost in `baseline.md`). One of 15 combinations ran; no 10-request before numbers exist. Owner action: choose a model that follows the old design schema (or accept the failed probe as the old baseline), then run the 10 requests / 15 combinations once with `main` `c70692c` and update `baseline.md`.
- Live bench/demo proofs: S08-067/S08-078/S08-084 above; S09-080 thinking-token halving/live pass-rate comparison and S09-097 tuning of the starting limit values; S10-062/063/064/065 live demo facts/web/time and 10-request pass-rate comparison; S07-076 prompt-size tuning with the bench and S07-095 live 80% failed-step repair; S04-013/S04-068/S04-070 live demo facts/web/time; S02-104 qwen `qwen/qwen4-35b-a3b` 8/10 per framework; S03-065 live bench question average; S02-053 live Agent SDK tool-support bench. Owner actions are recorded in `ledger.md`; no live spend was made for these.
- Owner rating: S09-083 and S09-094 need the owner to rate the ten bench requests from 1 to 5 (the suggested "yes" is already in intent). S02-063 needs a legally responsible person to confirm the n8n Sustainable Use License handling.
- Real email sending is never done offline; the proof row stays `not_done` with "send one test" (not headless). Any row marked `NOT_RUN` or `BLOCKED` in `ledger.md` has its exact reason and one owner action; it is never reported as passed.

## Owner's next decisions

1. Rate the ten bench requests from 1 to 5 (S09-083/S09-094), and decide whether to run the old-`main` baseline with a schema-following model (choose budget/model and run the remaining combinations).
2. Run the live bench proofs that need money: qwen 8/10 per framework (S02-104), thinking-token halving/pass-rate comparison (S09-080/S09-097), ten-request pass-rate comparison (S10-065), 80% failed-step repair (S07-095), live demo measurements (S10-062/063/064, S04-013/068/070/S07-076), and live averages (S03-065/S02-053). Owner commands/actions are in the ledger; remaining budget is about 14.71 USD.
3. Confirm the n8n Sustainable Use License handling (S02-063) before release.
4. Decide whether to keep `n8nio/n8n:2.50.14` pulled locally for real container checks; the runner never pulls images automatically.
5. Confirm framework-pin updates by editing `internal/assets/frameworks/versions.json` only after all shared block cases pass, then rerun pin/runtime tests.

## Known traps and notes

- `state.json` has an OS `flock` on Unix (`.forge`); on Windows there is **no lock** for `state.json`. A process refused with exit 5 may leave its phase open in the log until a later process continues or ends it.
- `echo yes | forge -p` counts as a person for confirmations (D114).
- About 3 seconds during `forge update` have nothing deployed; after a kill there, `forge update --abort` restores the old version. Gates and phases changed by another process during an update are lost (only costs/calls are preserved).
- A person's own `uv`/`pip` configuration stays in force (D115); switching it off would drop a company package index. When packages land elsewhere, the readiness check says "not run" and names what is missing.
- An old Forge binary once sent two key checks with an invented key to the real OpenRouter; they were refused and no real key was used. Never print or copy credentials; the live project key stays in `../forge-live/.forge/credentials.json`.
- Leftover scratch folders a hook did not let agents delete remain for the owner in `/private/tmp/claude-501/s/280198371554/scratchpad/`: `validate-06` (4.2 GB), `validate-06c` (7.8 GB), `v2b-lab`, `v2b-bin`, `v2b-m` and small `v2b-*` files. Real-package scratch folders for offline proofs live under the session temp folder (`/private/var/folders/1p/7c9_nmbj7pj9kf6cdkz2ttpm0000gn/T/opencode/`: CrewAI/LangGraph venvs, Agent SDK node_modules) and the pulled pinned n8n image is `n8nio/n8n:2.50.14`.
- `n8n execute` in 2.50.14 exits 0 even when it prints an execution error; Forge treats missing/unreadable output or non-success status as failed, never passed (D136).
- The pinned SDKs expose no output-token cap; Forge caps only the thinking budget. Answer length is handled by the thinking time limit, `finish_reason=length` as thought-too-long, and one smaller retry at the time limit; a complete answer is never asked for again because it is long (feature 013, PQ-3) (there is no invented answer-room token field).
- `make test-e2e` now passes `-timeout 90m` (Makefile, D141, `docs/testing/testing-strategy.md`) because the real-binary e2e suite grew to nearly 250 tests in feature 012; every test still runs unchanged. Update candidates copy `runs/index.jsonl` with the live files so run-work fallback keeps creation order (D140).

## Final proof evidence

- **Final six-framework proof (fresh validator at final code commit `9113b0e3`, after the last slice merge `d2a84e8a`):** all six proof sheets pass every row except `real_email` (`not_done`, "send one test"/not headless), with `-count=1`:
  - TypeScript: all 7 rows passed, `framework_steps=0`.
  - Python: all 7 rows passed, `framework_steps=0`.
  - CrewAI (real `crewai 1.15.52`): all 7 rows passed, `framework_steps=1`.
  - LangGraph (real `langgraph 1.3.4`): all 7 rows passed, `framework_steps=122`.
  - Agent SDK (real `@anthropic-ai/claude-agent-sdk 0.3.332`): all 7 rows plus `agent_sdk_tools` passed, `framework_steps=1`.
  - n8n (real pinned `n8nio/n8n:2.50.14` container): all 7 rows passed, `framework_steps=8`; levels 1/2/3 passed including import and test-copy run twice.
  - Same design/blocks across all six: `TestDemoIntentIsValidInAllSixFrameworksWithTheSameBlocks`, `TestT5NewsEmailTemplateCompilesForAllSixFrameworksFromOneDesign` and `TestT5FrameworkOptionsCompletenessLoop` PASS; product checks and real-package subtests (CrewAI, LangGraph, Agent SDK) PASS where present; `TestCrewAIProductCheckLevel1DoesNotFlagGeneratedOrchestratorSecret` PASS.
- **Broken-step refusal proof (fresh validator at `9113b0e3`):** fresh TypeScript fixture product with `forge` built at HEAD; `forge simulate --window 1h --seed 42` before break → exit 0, 5/5 ledger assertions pass, 7 proof rows passed, `real_email` not done; breaking `src/nodes/send_email/node.ts` with `throw new Error("deliberately broken send step")` → exit 6, `proof_sheet 3 passed, 4 failed, 1 not done`, `send_email: uncaught_error`, refused as not ready; restoring the file byte-identically → exit 0, 5/5 assertions pass, 7 proof rows passed again.
- **Whole-branch review against `main`:** prior whole-branch review at `d2a84e8a` had 0 blockers/0 majors after fixes; final delta/whole-branch reviews of `d2a84e8a..75163c94` and `75163c94..9113b0e3` both reported **0 blockers, 0 majors** (minors recorded, no behavior blocker). Latest code: update candidate run-index copy + regression (`807b0fb9`), event sequence cache + cache-hit test, mutex removal (`75163c94`), lint cleanup clearing 391 accumulated findings with behavior-preserving refactors and 24 narrow nolints (`9113b0e3`), E2E timeout budget documentation (D141), Python action cases/runtime/facet resets (`c2f6e8f2`, `a75b9b9f`), research continuation guard, repeated-sequence test snapshot (`1963f60a`).
- **Ledger completeness audit:** second agent confirmed all 1127 original rows plus the five added rows (1132 total) cover S01–S11 with **0 missing requirements**, no rows deleted; final statuses after S01-140: DONE 1111 · BLOCKED 3 · NOT_RUN 18 · TODO 0.
- **Final `make verify`:** **exit 0** (plain `make verify` at final code commit `9113b0e3` with `PATH=.venv-012/bin` first; fmt-check/vet/build/test/test-race/test-e2e 2698.05s/test-sidecars/test-runtime/cover 91.1% (minimum 60%)/lint 0 issues; honest NOT RUNs: typescript-sidecar passed with 9 skipped because no agent SDK, python-runtime passed with 2 skipped because no LangGraph; full output saved in `checkpoints/checkpoint-E.md` and `/private/var/folders/1p/7c9_nmbj7pj9kf6cdkz2ttpm0000gn/T/opencode/final-verify9.log`).
