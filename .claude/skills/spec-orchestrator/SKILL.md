---
name: spec-orchestrator
description: Runs feature-spec for every task in 08-workflow.md — wave by wave, up to 4 specs in parallel, each on the model its tier names — resumes from disk and reports a summary table. Use after feature-workflow.
argument-hint: "<feature folder>"
---

# spec-orchestrator: every spec in one command

**Reads:** `08-workflow.md`, `.claude/scripts/stage_status.sh` output
**Writes:** nothing itself. Each `feature-spec` run writes its own spec.

## Steps
1. Run `.claude/scripts/stage_status.sh <folder>`. Any spec already marked `done` is **skipped**.
2. For each wave, in order (earlier waves first):
   - Launch one agent per pending spec, **at most 4 at once**. Use `general-purpose` with the model from the task's tier.
     Prompt each one: "Follow `.claude/skills/feature-spec/SKILL.md` for `<folder>` spec `<Sxx>`. Write only inside `<folder>/specs/`."
   - Wait for the whole wave before starting the next one. Later specs may read earlier ones.
3. When all waves are done, check coverage: every R-id from `08-workflow.md` Coverage appears in some spec's section 2.
   Any gap is reported as **blocked** with the missing R-id. Don't paper over it.

## Safety
- Agents write only inside `docs/features/<folder>/`. No git writes, no code changes.

## Report (show it to the human first, then append it to `progress.md`)
```
| spec | tier | result (done/blocked) | lines | review verdict |
Open questions with the defaults used:
- S02 Q1: … → default …
```
**Next:** `feature-rfc`
