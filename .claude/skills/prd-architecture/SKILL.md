---
name: prd-architecture
description: Maps the feature onto this repo's layers — which packages and files are added or changed, which interfaces, which patterns, and the boundaries between them — in 05-architecture.md. This is the binding design for specs. Use after prd-diagram.
argument-hint: "<feature folder>"
---

# prd-architecture: system map and boundaries

**Reads:** `02-requirements.md`, `03-answers.json`, `04-diagrams.md`, `AGENTS.md`, `docs/architecture/*.md`
**Writes (owns):** `05-architecture.md`

## Steps
1. Launch `codebase-explorer`: "What existing services, repositories, models, validators, errors and
   commands can <feature> reuse?"
2. Write `05-architecture.md`:
   ```
   # Architecture · <title>
   ## System map          (Mermaid: packages touched, new ones highlighted)
   ## Layer by layer      (table: layer | new files | changed files | why)
   ## Interfaces          (the Go interface signatures of new services/repositories)
   ## Patterns used       (only from docs/architecture/design-patterns.md; new pattern → justify)
   ## Data & files        (models, file formats, schema version, migration needed?)
   ## Errors & exit codes (new Err types and their exit codes)
   ## Reuse               (what we use as-is, path:line)
   ## Boundaries          (what this feature must NOT touch)
   ## Risks
   ```
3. Check the layout against `.claude/rules/go-layers.md` and `.claude/rules/simple-code.md`.
   If you need a new dependency or pattern, propose an ADR in `decisions.md`.

## Rules
- Follow the repo. If there's already one way to do something, use it.
- Specs treat this file as **binding**. Changing it later means re-running `feature-spec` for the specs it affects.

**Done when:** every must requirement maps to a layer row. Append to `progress.md`. **Next:** `feature-exploration`
