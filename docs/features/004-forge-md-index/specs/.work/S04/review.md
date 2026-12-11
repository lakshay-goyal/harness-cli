# S04 spec review (spec-reviewer, round 1): 0 block, 2 major, 11 minor → fail

- F01 major §9 D61: cancelled ctx treated as a timeout conflicts with internal/cli/execute.go:38-39 (Ctrl-C → cancelled error, exit 10) and pipeline_service.go:270-271 (a cancelled run leaves no project behind). Fix: cancelled → typed cancelled error exit 10 before FORGE.md/state.json; timeout stays a skip.
- F02 major §7: no e2e rows handed to S06 for R01 (.git created) and R02 (existing .git left alone).
- F03 minor T10: FailingFileStore.FileExists returns (false, nil) (testutil.go:42); name a store whose FileExists fails.
- F04 minor T17: TMPDIR inside a work tree → set GIT_CEILING_DIRECTORIES.
- F05 minor D65: name the alternative (skip the init case without git); make verify now needs git.
- F06 minor D66: list is wrong both ways; real widening is app.go beyond "ProjectService constructor only".
- F07 minor §4: build forgeIndexRepository in repositorySet.
- F08 minor: third copy of filepath.Abs(ProjectDirectory) (app.go:418, :580); say why.
- F09 minor: R01.4 error path has no test row; state why untestable.
- F10 minor T04: assert directory and error attributes of the warn log.
- F11 minor R03.2: other control characters reach stdout; replace with "?".
- F12 minor: how T11–T15 and the pipeline fixture build a ProjectService with chosen fakes.
- F13 minor: docs/forge-explained.html:332,338,507,1144 not listed.

## Fixes applied (lead)
All 13 fixed in the spec: D61 now cancelled → `ErrProjectInitCancelled` exit 10 (new guard, new error in project_errors.go), conflicts named; T21/T22 handed to S06; T10 names `existsFailingFileStore`; T17 sets GIT_CEILING_DIRECTORIES; D65 names the alternative; D66 rewritten; repositorySet gets forgeIndexRepository; F08/F09 reasons in §8 and §7 note; T04 asserts attributes; R03.2 cleans control characters + T05 case; builders named (row 8, row 12); forge-explained.html in row 15.

# Round 2 (same reviewer, re-read whole spec): 0 block, 0 major, 4 minor → pass
- N1 minor: §4 intro should say it refines 06-contracts (new ErrProjectInitCancelled, exit 10 for init/new).
- N2 minor: message names "forge init" but forge new prints it too; forge new cancel path emits no cancelled step event.
- N3 minor: trim before replacing control characters (`abc\t` → `abc`).
- N4 minor: R03.1 wording vs R01.5; T04 `context.Canceled` case needs "test ctx stays live".
Fixes applied: N1 refinement line in §4; N2 neutral message + E06c (alignment left to S06 or later); N3 order + T05 case; N4 wording in R03.1 and T04. check re-run: ok. No third review (pass already given; fixes are minor wording).
