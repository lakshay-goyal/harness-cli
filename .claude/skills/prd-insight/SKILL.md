---
name: prd-insight
description: Builds one self-contained HTML page giving the technical overview of a feature — packages, before/after, flows, data model, contracts, per-file changes, rollout. Use after feature-exploration to share the plan visually.
argument-hint: "<feature folder>"
---

# prd-insight: the one-page overview

**Reads:** `01-explain.md`, `02-requirements.md`, `04-diagrams.md`, `05-architecture.md`, `06-context.md`, `06-contracts.md`
**Writes (owns):** `07-insight.html`

## Page sections (in this order)
1. What it does (3 sentences) and who it is for
2. Before → after (a table)
3. Packages touched (system map)
4. Main flow (sequence)
5. Data model and files
6. Contracts (commands, flags, exit codes)
7. Per-file changes (a table: file | new/changed | layer | requirement ids)
8. Rollout and risks

## Rules
- One HTML file with inline CSS. Diagrams use Mermaid: `<pre class="mermaid">` plus the Mermaid script tag
  from a CDN. If the page must work offline, paste the Mermaid source as text instead.
- Every number and every file on the page comes from the files above, never from memory.
  If something can't be confirmed, mark it **open**.
- Keep claims about today's code to the cited facts in `06-context.md`. For any new claim, ask `claim-verifier`.

**Done when:** the page opens in a browser and every section is filled in. Append to `progress.md`. **Next:** `feature-workflow`
