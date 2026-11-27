---
name: prd-requirements
description: Splits a feature PRD into numbered requirement cards (R01…), merging duplicates — what it means, what we build, how we keep it working. Use after prd-explain.
argument-hint: "<feature folder>"
---

# prd-requirements: one card per requirement

**Reads:** `00-prd.md`, `01-explain.md`
**Writes (owns):** `02-requirements.md`

## Steps
1. List every requirement in the PRD, including the hidden ones (error cases, re-runs, limits).
2. Merge duplicates. Split any requirement that says "and".
3. Write one card per requirement:
   ```
   ### R01 · <short name>
   - **Priority:** must | should | could
   - **Source:** 00-prd.md "<quote>"   (or: implied by R0x, explained why)
   - **What it means:** plain words
   - **What we build:** the visible behaviour (command, output, file), no code
   - **How we keep it working:** the kind of test that proves it (unit / command / e2e)
   - **Open:** anything unclear → becomes a question in prd-grill-me
   ```
4. End with a table `| id | name | priority | test kind |`.

## Rules
- Every card has a source. If you can't quote one, the card is "implied" and must say what it is implied by.
- Write requirements, not solutions.

**Done when:** every PRD statement maps to at least one R-id. Append to `progress.md`. **Next:** `prd-grill-me`
