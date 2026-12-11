# S06 cases (feature-spec stage 3)

Facts from findings: app wiring at `internal/app/app.go:366-373` (addProjectServices, PhaseService at :371) and
`:404-415` (addAgentServices, ProfileService at :410, ToolGateService reads it at :411). No consumer reads either
service before its construction line returns, so wrapping on the construction line reaches every consumer.
The scripted core matches `Prompt` only and records nothing (`scripted_core_adapter.go:107-115`).

## EARS requirements (section 2)
- R01: WHEN `forge init` runs in a folder outside any repository and git is on PATH THE SYSTEM SHALL leave a `.git` folder there and print line 2 `Git: initialized a new repository in <dir>`.
- R02: WHEN `forge init` runs in a folder already inside a repository THE SYSTEM SHALL leave `.git/HEAD` unchanged and print line 2 `Git: already inside a repository, left alone`.
- R04: WHEN `forge init` runs THE SYSTEM SHALL write FORGE.md at the project root with 15 lines and no FORGE.md inside `.forge/`.
- R08: WHEN the wired App's ProfileService returns the system prompt of the builder profile THE SYSTEM SHALL contain the `<project_index file="FORGE.md">` block; the judge and verifier prompts SHALL contain no block.
- R12: WHEN the wired App's PhaseService completes intake THE SYSTEM SHALL list `.forge/intent.yaml` once in FORGE.md; IF FORGE.md is a symbolic link to a secret THEN THE SYSTEM SHALL neither inline nor rewrite it (S02 T31, D28).

## Edge cases
- E01 git missing: every new test calls `requireGit` and skips with `NOT RUN: git is not on PATH` (D65).
- E02 FORGE.md a link to `.forge/credentials.json` holding a sentinel: prompt has no sentinel, link kept, warn lines in the log.
- E03 judge profile: no block, no read of FORGE.md (decorator returns inner prompt).
- E04 project path with a parent repo: `GIT_CEILING_DIRECTORIES` set to the parent of the temp project (E23).
- E05 app built with no FORGE.md: builder prompt equals the inner prompt (no block), no failure.

## Test plan order
1. R01 init real binary (handed S04 T21).
2. R02 init real binary (handed S04 T22).
3. R04 init real binary writes FORGE.md at root, not in `.forge/`, goal line present.
4. R08 builder block through wired App (handed S05 T20; seam proof, see open question).
5. R08 judge and verifier prompts carry no block.
6. R12 intake completion lists intent.yaml once through wired PhaseService (handed S05 T21).
7. R04/R12 symlinked FORGE.md neither inlined nor rewritten, warnings logged (handed S02 T31).

## Open questions (no invented decisions)
- Recorded run prompt: the scripted core cannot expose the system prompt. Default: prove at the ProfileService seam, which is the value build_service.go:192 passes as SystemPrompt. A real recorded-run proof needs a recording hook (ADR or spec change), left to the human.
- R12 "after a scripted run": default CompletePhase(intake) through the wired PhaseService, not a scripted interviewer run.
- `forge new` cancel-path alignment (S04 E06c): not in S06 scope, left open.
- Git on PATH in CI: default skip with NOT RUN, never silent pass (D65).
