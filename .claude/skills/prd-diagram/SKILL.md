---
name: prd-diagram
description: Draws the feature as Mermaid diagrams — context, user flow, command sequence, and data model — in 04-diagrams.md. Use after domain-model.
argument-hint: "<feature folder>"
---

# prd-diagram: see the feature

**Reads:** `01-explain.md`, `02-requirements.md`, `03-answers.json`, `docs/glossary.md`
**Writes (owns):** `04-diagrams.md`

## Diagrams (one idea each, Mermaid code blocks)
1. **Context**: the user, `forge`, `.forge/` files, and any outside system (LLM, MCP, …). `flowchart LR`
2. **User flow**: what the user types and sees, step by step, including the error branches. `flowchart TD`
3. **Sequence**: cli → request → service → repository → storage for the main command. `sequenceDiagram`
4. **Data model**: the models and files, with fields. `erDiagram` or `classDiagram`
5. **State** (only if the feature changes phases): `stateDiagram-v2`

Under each diagram, write 2–3 sentences: what to notice.

## Rules
- Use glossary terms only. Each box should match a real or planned package or file.
- At most about 12 nodes per diagram. If it's bigger, split it.

**Done when:** every must requirement appears in at least one diagram. Append to `progress.md`. **Next:** `prd-architecture`
