---
name: feature-rfc
description: Writes the standalone RFC for a feature (architecture, data, contracts, build flow, rollout, risks) after proving every requirement has a spec and verifying every claim about today's code. HUMAN GATE — the team approves before building. Use after spec-orchestrator.
argument-hint: "<feature folder>"
---

# feature-rfc: the design to approve (GATE)

**Reads:** every file in the feature folder, especially `05-architecture.md`, `06-contracts.md`, `08-workflow.md`, `specs/*.md`
**Writes (owns):** `09-rfc.md`

## Steps
1. **Coverage proof.** Make a table `| requirement | spec |`. If any must-requirement has no spec,
   **stop**: propose the missing spec in `08-workflow.md` and report blocked.
2. **Claim check.** List every claim the RFC makes about today's code (C01, C02 …). Launch `claim-verifier`
   with the list. Only `confirmed` or `corrected` claims go into the document.
3. Write `09-rfc.md`. It must **stand alone**: a teammate who never read the PRD can approve from it.
   ```
   # RFC · <title>
   ## Summary              (what and why, 5 lines)
   ## Architecture         (system map + key flow, Mermaid)
   ## Data & files         (models, file formats, schema versions, migrations)
   ## Contracts            (commands, flags, output, exit codes, Go interfaces)
   ## Build flow           (specs in dependency order, longest chain, release gate = make verify green)
   ## Rollout              (flags, compatibility with old .forge files, how to undo)
   ## Risks & blast radius
   ## Requirement coverage (the table from step 1)
   ## Verified claims      (C-ids with path:line)
   ```
4. **Gate.** Ask the human with `AskUserQuestion`: approve / approve with changes / reject.
   Record the answer in `decisions.md`. If it's "changes", re-run the affected `feature-spec` runs and then this skill.

**Done when:** the human approved. Append to `progress.md`. **Next:** per spec, `feature-worktree`
