---
name: prd-explain
description: Rewrites a feature's PRD in plain business language — what changes for the user, what already exists in the repo, and what is left to build. Use right after feature-init.
argument-hint: "<feature folder, e.g. docs/features/002-intent-intake>"
---

# prd-explain: the PRD in plain words

**Reads:** `00-prd.md`, `AGENTS.md`, `docs/glossary.md`, and `docs/reference/architecture.html` for Forge context
**Writes (owns):** `01-explain.md`

## Steps
1. Read `00-prd.md` fully.
2. Find out quickly what already exists: launch the `codebase-explorer` agent with the question
   "Which parts of <feature> already exist in this repo?". Use its findings. Don't explore twice.
3. Write `01-explain.md` with exactly these sections:
   ```
   # Explain · <title>
   ## In one sentence
   ## Who it is for and why they care
   ## What changes for the user        (before → after, a short table)
   ## What already exists               (bullets with path:line)
   ## What is left to build             (bullets, no solutions yet)
   ## Words that need a precise meaning (feeds domain-model)
   ```
4. Use short sentences and no jargon. If a sentence needs a code word, explain it in brackets.

## Rules
- Describe, don't design. No package names or solutions here.
- Anything unclear goes in "Words that need a precise meaning", or gets noted for `prd-grill-me`.

**Done when:** no placeholder is left and every "already exists" bullet has a `path:line`.
Append to `progress.md`. **Next:** `prd-requirements`
