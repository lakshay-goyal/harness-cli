# Progress (append-only)

Format: `- YYYY-MM-DD HH:MM · <skill> · done|blocked|skipped · <summary>`

- 2026-12-11 · feature-init · done · folder created
- 2026-12-11 · prd-explain · done · 01-explain.md written from codebase-explorer findings
- 2026-12-11 · prd-requirements · done · 10 requirement cards R01–R10
- 2026-12-11 · prd-requirements · done · addendum added R11 (10–15 lines at init) and R12 (Forge grows the index)
- 2026-12-11 · prd-grill-me · done · 10 questions answered by the human (Q01–Q09 + Q05b), D01–D10
- 2026-12-11 · domain-model · done · 6 terms added to docs/glossary.md (FORGE.md, Index point, Forge block, Project root, Inside a git repository, Builder-side agent); D11–D13; no ADR (no hard-to-reverse trade-off); code cross-check: the use-policy classifier runs as profile name "interviewer" (use_policy_service.go:25), so "builder-side" is defined by the GetSystemPrompt seam
- 2026-12-11 · prd-diagram · done · 5 diagrams (context, init flow, init sequence, grow/inline sequence, data model); every must requirement covered
- 2026-12-11 · prd-architecture · done · 05-architecture.md: GitRunner adapter + ForgeIndexService + 2 decorators (PhaseService.CompletePhase, ProfileService.GetSystemPrompt); no phase service changes; reuse question answered by the 3 codebase-explorer runs shared with A7; D14–D26
- 2026-12-11 · feature-exploration · done · 06-context.md (Today, reference examples, reuse, 9 traps, 2 open) and 06-contracts.md (init output, FORGE.md file, 3 changed/new interfaces, 3 new errors, no new exit code); every 05 file covered
- 2026-12-11 · prd-insight · done · 07-insight.html: 8 sections from 01–06, Mermaid via CDN; 1 item marked open (git on PATH in CI)
- 2026-12-11 · feature-workflow · done · 6 specs in 4 waves (S01,S02 · S03 · S04,S05 · S06)
- 2026-12-11 · feature-spec · done · S01 git-runner: specs/S01-git-runner.md, check ok, spec-reviewer pass after one fix round; open questions D30-D33 (defaults used)
- 2026-12-11 · feature-spec · done · S02 forge-index-store: specs/S02-forge-index-store.md (290 lines), check ok, spec-reviewer pass (0 block/0 major, 11 minor fixed or recorded); open questions in D40 (defaults used)
- 2026-12-11 · feature-workflow · done · owns cells updated after wave 1 specs (D27)
- 2026-12-11 12:00 · feature-spec · done · S03 forge-index-service: specs/S03-forge-index-service.md (260 lines), check ok, spec-reviewer 2 rounds (round 1: 1 major + 9 minor fixed; round 2: 1 major + 6 minor, all fixed, no third review run); open questions in D50 (defaults used)
- 2026-12-11 · feature-spec · done · S03 review round 3: pass, 8 minors carried to feature-tdd (specs/.work/S03/review-round3.md)
- 2026-12-11 · feature-spec · done · S05 forge-index-decorators: specs/S05-forge-index-decorators.md (247 lines), check ok, spec-reviewer 2 rounds (round 1: 1 major + 9 minor fixed; round 2: 1 major + 6 minor fixed, no third review run); defaults D70, D71, D73; D72 (symlinked FORGE.md) left OPEN for the human, gating S06 wiring
- 2026-12-11 · feature-workflow · done · S02 owns the FORGE.md link check (D28)
- 2026-12-11 18:34 · feature-spec · done · S04 init-git-and-index: specs/S04-init-git-and-index.md (326 lines), check ok, spec-reviewer round 1 fail (2 major + 11 minor, all fixed), round 2 pass (0 block/0 major, 4 minor fixed); open questions D60-D66 (defaults used); D30 left open for the human
- 2026-12-11 · feature-workflow · done · S04 owns cell widened per D66
- 2026-12-11 · feature-spec · done · S02 amended for D28 (no FORGE.md read through a link): specs/S02-forge-index-store.md (411 lines), check ok, spec-reviewer 1 round (1 major + 6 minor; major F01 recorded OPEN as D45, minors fixed); defaults D41–D44
- 2026-12-11 · build-feature · done · D45 resolved by default D29 (temp-file link); S02 and S05 sent back for amendment
- 2026-12-11 · feature-spec · done · S05 amended for D28/D41/D42: specs/S05-forge-index-decorators.md (272 lines), check ok, spec-reviewer round 4 pass (0 block/0 major, 6 minor fixed); round-3 F01–F08 fixed; D74 closes D72 (S06 may wire)
- 2026-12-11 18:59 · feature-spec · done · S02 amended again for D29 (WriteFile never writes through a link at its temp path): specs/S02-forge-index-store.md (518 lines), check ok, spec-reviewer round 1 fix (1 major + 7 minor, all fixed), round 2 pass (4 minor, fixed); D46–D48 defaults, D49 (AppendFile link) OPEN; no existing WriteFile test changes
- 2026-12-11 18:59 · feature-spec · done · S06 wire-wave-3: specs/S06-wire-wave-3.md (     134 lines), check ok, spec-reviewer 2 rounds (round 1 fail: 4 majors fixed; round 2 pass: 0 block/0 major, 11 minor, 4 fixed in spec, rest recorded); defaults D80-D89; OQ1-OQ6 open (OQ5: update candidate builder prompts carry no FORGE.md, for the human)
- 2026-12-11 · feature-workflow · done · S02 owns cell updated for D46–D48
- 2026-12-11 19:05 · feature-rfc · done · steps 1–3 only: 09-rfc.md written (282 lines); coverage R01–R12 re-checked against spec section 2 (none missing); claim-verifier 38 claims: 29 confirmed, 9 corrected, 0 rejected; 18 gate items listed; human gate (step 4) not yet asked
- 2026-12-11 · feature-rfc · done · GATE: approved with changes (D90–D93); S01 and S06 re-specified
- 2026-12-11 · feature-spec · done · S01 amended for D92 (LC_ALL=C on both git calls, D30 replaced, new R04, D34 default): specs/S01-git-runner.md, check ok, spec-reviewer round 1 (1 major fixed: env rule split into R04; minors F03-F05 fixed); S04 still cites D30, needs re-run
- 2026-12-11 19:37 · feature-spec · done · S06 wire-wave-3 amended for D91 (candidate builder prompts read the live FORGE.md; candidate PhaseService unwrapped): specs/S06-wire-wave-3.md (209 lines), check ok, spec-reviewer 1 round (fix: 2 major + 9 minor, all fixed; no second round); D94–D99 added; Owns cell widened (D95: internal/app/app_forge_index_test.go)
- 2026-12-11 · feature-workflow · done · S06 owns cell widened per D95
- 2026-12-11 19:40 · feature-worktree · done · S02: worktree ../harness_cli-worktrees/004-S02, branch feature/004-S02-forge-index-store from feature/004-forge-md-index (86a2e43); base green (go build ./... && go test ./... ok)
- 2026-12-11 19:46 · feature-tdd · done · S02: 36 test functions for T01–T30, T32–T37 (T31 handed to S06), all red (compile); WriteFile rows T32–T36 also red on today's WriteFile in a scratch run; edge-case-finder X01–X34 verified into the plan (new row T37, extra cases in T13/T15/T17/T19/T20/T22/T33); manifest specs/S02-forge-index-store.tests.md
- 2026-12-11 19:53 · feature-execute · done · S02: all 39 owned test functions green (T01–T30, T32–T37; T31 handed to S06), 0 red; make verify: fmt-check, vet, build, test, test-race, test-e2e, test-runtime passed, test-sidecars typescript passed (4 skipped NOT RUN) + python NOT RUN (pytest not installed), cover 93.3% passed, lint FAILED (10 issues, all in the new test files: thelper 8, errorlint 1, gocritic 1; test files are out of this stage's scope, handed to feature-review); production-only guard ok
- 2026-12-11 20:13 · feature-review · done · S02: round 1, code-reviewer 10 findings (3 blocker lint, 1 major, 3 minor, 3 nit); code-fixer fixed F01–F08; F09 (docs note) and F10 (AppendFile, D49) open for the human; lead GOFLAGS=-count=1 make verify exit 0 (python-sidecar NOT RUN: pytest missing; 4 TS sidecar subtests NOT RUN); changed-line coverage 99.1%; verdict ready; reviews/S02-review.md
- 2026-12-11 20:14 · feature-insight · done · S02: insight/S02.html (8 sections, 2 Mermaid diagrams; numbers from git diff 746dcf3 and the lead's GOFLAGS=-count=1 make verify); open: F09 docs note, F10/D49 AppendFile, T31 (S06), Windows not run, python-sidecar NOT RUN, merge for the human
