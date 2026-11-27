---
name: feature-init
description: Stage 0 of feature work. Creates docs/features/<NNN>-<slug>/ with every lifecycle file as a placeholder and saves the PRD or description as 00-prd.md. Use when starting any new feature, or let build-feature call it.
argument-hint: "<path to PRD file or a one-line feature description>"
---

# feature-init: create the feature folder

**Reads:** the PRD file or description in `$ARGUMENTS`
**Writes (owns):** the new folder, `00-prd.md`, the row in `docs/features/README.md`

## Steps
1. Work out a short **slug** (`intent-intake`, 2–4 words, kebab-case) and a **title** from the input.
2. Run:
   ```bash
   .claude/skills/feature-init/scripts/init_feature.sh <slug> "<Title>"
   ```
   The last printed line is the folder. If the feature already exists, the script says so. Then **resume**:
   run `.claude/scripts/stage_status.sh <folder>` and stop here.
3. Write `00-prd.md`:
   - If the input is a file path, copy its text exactly. For HTML, keep the text and drop the markup.
   - If it is a description, write it word for word under `## Description (as given)`.
   - Add `## Source` with the path, or "typed by the human on <date>".
4. Add a row to the table in `docs/features/README.md`: `| NNN | Title | in progress | [NNN-slug](NNN-slug/) |`.
5. `progress.md` already has the init line. Don't add a second one.

## Done when
- `stage_status.sh` shows every stage as `pending` and `00-prd.md` has no placeholder.

**Next:** `prd-explain`
