---
name: feature-workflow
description: Wayfinding — splits a feature into small buildable tasks (S01, S02…), orders them into waves (in-order work first, then parallel), and assigns each a tier (light/standard/deep) and a model per stage, in 08-workflow.md. Use after feature-exploration.
argument-hint: "<feature folder>"
---

# feature-workflow: the build order

**Reads:** `02-requirements.md`, `05-architecture.md`, `06-context.md`, `06-contracts.md`
**Writes (owns):** `08-workflow.md`

## Steps
1. Cut the work into **tasks**. One task is one spec, about one reviewable change of at most ~400 lines.
   Use the layer order: models/errors → repository → service → command → e2e/docs.
2. Give each task an id and slug: `S01-intent-model`, `S02-intent-service` …
3. Work out dependencies and group the tasks into **waves**. Wave 1 holds tasks that depend on nothing.
   Tasks in the same wave can run in parallel. A task must never share files with another task in its wave.
4. Give each task a **tier**:
   | Tier | When | Spec model | Review model |
   |---|---|---|---|
   | light | docs, small wiring, no new behaviour | haiku | sonnet |
   | standard | normal new behaviour | sonnet | opus |
   | deep | data format, state machine, safety gates, anything hard to reverse | opus | opus |
5. Write `08-workflow.md`:
   ```
   ## Tasks
   | id | slug | requirements | depends on | wave | tier | files (from 05-architecture) |
   ## Waves
   wave 1: S01, S02 · wave 2: S03 · …
   ## Longest chain
   S01 → S03 → S05
   ## Coverage
   | requirement | spec(s) |    ← every R-id must appear here
   ```

**Done when:** every must requirement is covered by a spec and the waves have no file overlap.
Append to `progress.md`. **Next:** `spec-orchestrator`
