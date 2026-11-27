---
name: docs-writing
description: Writes or updates the docs a change touches — the feature README (final summary, commands, files by layer, rules, data, tests), docs/architecture, the glossary, the exit-code table, and the features index. Use at the end of every feature and whenever a change alters documented behaviour.
argument-hint: "<feature folder or what changed>"
---

# docs-writing: keep the docs true

**Copy:** `docs/features/001-project-init/README.md` (shape and depth)

## Steps
1. List what changed (`git diff main...HEAD --stat`) and find every doc that mentions those things:
   `grep -rn "<command|type|file>" docs/ AGENTS.md`.
2. **Feature README**: replace the placeholder summary. Use the sections of `001-project-init`:
   *What it does* · *Files, by layer* · *Rules it enforces* · *Data* · *Tests*. Set the status to `done`.
3. **Shared docs**, only where the change matters:
   - new exit code → the table in `docs/architecture/errors-and-validation.md`
   - new pattern → `docs/architecture/design-patterns.md`
   - new term → `docs/glossary.md` (via `domain-model`)
   - new package → the repo map in `AGENTS.md` §3 and `docs/architecture/overview.md`
4. Update the row in `docs/features/README.md` to `done`.
5. Every file path and test name you write must exist. Check with `ls` and `grep`.

## Rules
- Plain words and short sentences. Prefer tables to paragraphs.
- Docs describe what **is**, not what was planned. Plans stay in the spec and RFC.

Append to `progress.md`.
