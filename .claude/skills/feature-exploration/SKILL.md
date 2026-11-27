---
name: feature-exploration
description: Cartography — maps the feature onto the current code with path:line facts (06-context.md) and lists every contract it touches — commands, flags, files, interfaces, exit codes (06-contracts.md). Use after prd-architecture, before feature-workflow.
argument-hint: "<feature folder>"
---

# feature-exploration: map the code

**Reads:** `05-architecture.md`, `02-requirements.md`, the code
**Writes (owns):** `06-context.md`, `06-contracts.md`

## Steps
1. Launch up to 3 `codebase-explorer` agents **in parallel**, one per area: (a) cli and commands,
   (b) services, repositories and models, (c) tests and test helpers. Give each the file list from `05-architecture.md`.
2. Write `06-context.md`, **at most 150 lines**:
   ```
   ## Today                  facts about the code this feature touches, each with path:line
   ## Reference examples     which existing file each new file should copy
   ## Reusable code          path:line + how
   ## Traps                  things that look reusable but aren't, generated files, deliberate repetition
   ```
3. Write `06-contracts.md`. List both sides of every seam:
   ```
   ## Commands & flags    | command | args | flags | output | exit codes |
   ## Files               | path | format | schema version | writer | readers |
   ## Go interfaces       signatures, existing vs new
   ## Errors              | type | exit code | error code |
   ```

## Rules
- Facts only, each one cited. Anything you couldn't confirm goes under `## Open` and is not guessed.
- Later stages read these files **instead of re-exploring**.

**Done when:** every file in `05-architecture.md` appears in context or contracts. Append to `progress.md`.
**Next:** `prd-insight` (optional), then `feature-workflow`
