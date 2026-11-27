---
name: domain-model
description: Domain-driven design discipline - sharpens fuzzy terms, stress-tests boundaries with edge scenarios, cross-checks claims against the code, and updates docs/glossary.md and ADRs. Use after prd-grill-me or whenever a term is unclear.
argument-hint: "<feature folder>"
---

# domain-model: precise words, checked against code

**Reads:** `01-explain.md` ("Words that need a precise meaning"), `02-requirements.md`, `03-answers.json`, `docs/glossary.md`
**Writes:** `docs/glossary.md` (adds or updates rows), `docs/decisions/NNNN-*.md` (only when an ADR is needed), `decisions.md`

## Steps
1. For each term the feature uses, check `docs/glossary.md`.
   - **New term** → add a row: term, one meaning with no implementation detail, and "not to be confused with".
   - **Conflict** → say it plainly, e.g. "the glossary says *phase* means X, but this PRD uses it for Y".
     Pick one meaning: rename the new usage, or update the glossary and record the change in `decisions.md`.
2. Invent 2–3 **edge scenarios** per key term to test its boundary.
   Example: "Is a project that failed verification still in phase *verify*?" Unresolved ones become open questions in `decisions.md`.
3. **Cross-check with code.** When the PRD or a human says how something works today, check it in the code.
   Surface any contradiction with `path:line`.
4. Write an ADR (copy `docs/decisions/_template.md`) **only** when a decision is hard to reverse,
   surprising without context, **and** a real trade-off. Otherwise one line in `decisions.md` is enough.

**Done when:** every term in the feature is in the glossary with one meaning.
Append `- … · domain-model · done · <n> terms` to `progress.md`. **Next:** `prd-diagram`
