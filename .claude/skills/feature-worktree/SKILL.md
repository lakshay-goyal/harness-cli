---
name: feature-worktree
description: Creates a fresh git worktree and branch for one spec (named with the spec number), cut from the feature's integration branch, so the main checkout is never written into. Use before feature-tdd for each spec.
argument-hint: "<feature folder> <spec id>"
---

# feature-worktree: isolate one spec

**Reads:** `08-workflow.md`, `specs/Sxx-<slug>.md`
**Writes:** a git worktree and branch, and a line in `progress.md`

## Names
| Thing | Name |
|---|---|
| base branch | `main` (or whatever `git symbolic-ref refs/remotes/origin/HEAD` says) |
| integration branch | `feature/<NNN>-<slug>` |
| spec branch | `feature/<NNN>-<Sxx>-<spec-slug>` |
| worktree folder | `../<repo-name>-worktrees/<NNN>-<Sxx>` |

## Steps
1. If the repo has no commits yet, **stop** and ask the human to make an initial commit. Worktrees need one.
2. If the integration branch doesn't exist, create it from the base: `git branch feature/<NNN>-<slug> main`.
3. If the worktree already exists (`git worktree list`), reuse it (resume). Otherwise:
   ```bash
   git worktree add ../<repo>-worktrees/<NNN>-<Sxx> -b feature/<NNN>-<Sxx>-<spec-slug> feature/<NNN>-<slug>
   ```
4. In the worktree, run `go build ./... && go test ./...` to prove the starting point is green.
   If it isn't, report **blocked** with the output. Don't build on a red base.
5. Append to `progress.md`: the worktree path, the branch, and "base green".

## Rules
- All later stages for this spec (`feature-tdd`, `feature-execute`, `feature-review`) work **only inside this worktree**.
- Never write into the main checkout. Never delete a worktree that has uncommitted work.

**Next:** `feature-tdd`
