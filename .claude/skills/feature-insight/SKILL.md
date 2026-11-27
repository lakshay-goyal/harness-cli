---
name: feature-insight
description: Builds one self-contained HTML page of what a single spec ACTUALLY changed versus its spec — code path, files, data touched, what tests prove, what it can break, what is left. Use after feature-review.
argument-hint: "<feature folder> <spec id>"
---

# feature-insight: what this spec really did

**Reads:** the spec, the manifest, `reviews/Sxx-review.md`, `git diff feature/<NNN>-<slug>...<spec branch>`, `make verify` output
**Writes (owns):** `insight/Sxx.html`

## Sections (one idea per diagram, up to 8 diagrams)
1. What it does (3 sentences), with a link back to the feature `README.md` and `07-insight.html`
2. Where it sits (the packages touched)
3. The code path end to end (sequence)
4. Every file changed vs spec section 5 (a table: planned / done / not planned but changed)
5. Data and files touched
6. What the tests prove (manifest rows → status)
7. What it can break (blast radius)
8. What is left (open findings, open questions)

## Rules
- Draw **only this spec's diff**.
- Every number comes from the diff or the verify output, never from memory. Anything unconfirmed is marked **open**, never green.
- Self-contained HTML with inline CSS. Mermaid comes from a CDN, as in `prd-insight`.

Append to `progress.md`. **Next:** the next spec, or `feature-review-branch` when all specs are merged
