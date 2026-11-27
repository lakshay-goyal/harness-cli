---
name: feature-review-branch
description: Reviews the whole merged feature branch against main — fans out parallel checks (correctness, layers, tests/coverage, docs, spec coverage), fixes findings, and writes reviews/branch-review.md. Use when every spec of a feature is merged into its integration branch.
argument-hint: "<feature folder>"
---

# feature-review-branch: review the whole feature

**Reads:** every spec, every `reviews/Sxx-review.md`, `git diff main...feature/<NNN>-<slug>`
**Writes (owns):** `reviews/branch-review.md`

## Steps
1. Check out the integration branch in its own worktree: `../<repo>-worktrees/<NNN>-branch`.
2. Launch these checks **in parallel**. Each one is a `code-reviewer` agent with a narrow focus:
   - **correctness and errors** across spec boundaries (do the pieces fit together?)
   - **layers and simplicity** across the whole diff
   - **tests**: coverage of changed lines ≥ 80%, total ≥ 60%, e2e covers the main user flow
   - **docs**: feature README, `docs/architecture/*`, glossary and exit-code table are updated
   - **spec coverage**: every R-id is built and tested, and nothing was built outside the specs
3. Merge the findings and remove duplicates. Launch one `code-fixer` for the findings with `owner: fixer`.
4. Run `make verify` yourself on the integration branch.
5. Write `reviews/branch-review.md` (same shape as `feature-review`), with the verdict `ready to merge | not ready`.
6. **Ask the human** whether to open a PR or merge into `main`. Never push or merge without a yes.

**Next:** `docs-writing`
