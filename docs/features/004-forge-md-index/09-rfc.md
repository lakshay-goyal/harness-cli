# RFC · forge init: git init and the FORGE.md index

- **Feature:** 004-forge-md-index · **Status:** approved with changes (D90) · **Date:** 2026-12-11 · **Base commit:** df747fc
- **Plan size:** 12 requirements (R01–R12), 6 specs in 4 waves, 131 test rows. Decisions D01–D99 in `decisions.md`.
- **Owner skill:** `feature-rfc`. The build starts after this approval: one worktree per spec, red tests first.
- **Gate outcome (D90):** approved with three changes: update candidates read the live FORGE.md (D91), git runs with
  `LC_ALL=C` (D92), `AppendFile` hardening is a follow-up feature (D93). S01 and S06 were re-specified, S04 amended.

## Summary

`forge init` gains two steps. It runs `git init` in the project folder when that folder is not inside any git
repository, and it writes `FORGE.md` at the project root: a 15-line entry point with the project's goal and an
index of files. After that, Forge keeps the file useful on its own. Each time a phase passes, Forge adds that phase's
files to a marked block in FORGE.md, and every builder-side agent (interviewer, researcher, architect, builder) gets
the file's text inlined into its system prompt. Judges never do. Today no Forge code runs git (C09), and agents start
with no project overview. Git problems never fail init: they become a warning line.

## Architecture

```mermaid
flowchart TB
    initCmd["forge init (init_command.go, changed)"] --> project["ProjectService.InitProject (changed)"]
    newCmd["forge new (pipeline_service.go, one call changed)"] --> project
    project --> gitRunner["GitRunner (NEW, over ProcessRunner)"]
    project --> index["ForgeIndexService (NEW)"]
    phases["intake … deploy services (unchanged)"] --> phaseDeco["phase decorator (NEW)"] --> phase["PhaseService (unchanged)"]
    phases --> profileDeco["prompt decorator (NEW)"] --> profile["ProfileService (unchanged)"]
    phaseDeco --> index
    profileDeco --> index
    index --> repo["ForgeIndexRepository (NEW, link check)"] --> store[("project store: FORGE.md")]
```

Three seams, nothing else moves. (1) `InitProject` stays the one feature function of `forge init` and reads as a
story: guard (no `state.json`) → git → stop if Ctrl-C → FORGE.md → `state.json` (D15). `state.json` is written last
because it is the "already initialized" marker, so any failure leaves a folder where `forge init` can run again.
(2) `PhaseService.CompletePhase` is the only place a phase becomes `passed` (C10). A decorator calls it and, on
success, adds the phase's index points. (3) `ProfileService.GetSystemPrompt` is the one seam for all 9 builder-side
prompts (C13). A decorator appends FORGE.md for the four builder-side profile names. Both decorators are built once in
`app.go`, while the App is built, because other services read them during construction (C24, D80). The ProfileService wrap
sits on its construction line; the PhaseService wrap sits in a function called before the event log is built (D98). No phase
service, judge or prompt builder changes. Judges, the use-policy classifier and the golden-case generator build their
own prompts (C14), so they never see FORGE.md (D08, D11).

`forge init` flow:

```mermaid
sequenceDiagram
    InitProject->>ProjectRepository: state.json exists? (yes → exit 4, nothing touched)
    InitProject->>GitRunner: git rev-parse --is-inside-work-tree, then git init if outside (10 s each)
    Note over InitProject,GitRunner: any git error or unclear answer → warning line, go on (D01, D12)
    InitProject->>InitProject: Ctrl-C meanwhile? → ErrProjectInitCancelled, exit 10 (D61)
    InitProject->>ForgeIndexService: CreateForgeIndex(name, goal), kept if FORGE.md exists (D03)
    InitProject->>ProjectRepository: save state.json
```

## Data & files

- **No stored model changes.** `state.json` keeps schema version 2 (C30). No migration.
- **FORGE.md** is user-owned Markdown with no schema version. Forge owns only the lines between
  `<!-- forge:index:start -->` and `<!-- forge:index:end -->` and keeps every other byte (D06, D13). Inside the block
  it keeps one heading and lines ``- `<path>`: <description>``, one per path. Other lines inside the block are dropped.
- **Init file: always 15 lines** (R11, D16). The goal stays on one line: line breaks become spaces and nothing is cut
  (the goal is at most 500 characters, C04). An empty goal gets a placeholder line (D04).

```markdown
# FORGE.md · demo

Start here. Forge and its agents read this file first. It points to files; it does not copy them.
Keep it under 100 lines. Edit anything outside the Forge block; Forge rewrites only that block.

## Goal
post to X

## Where changes go
- Change the workflow through Forge (`forge update "<change>"`); never hand-edit `.forge/`.

<!-- forge:index:start -->
## Index (kept by Forge)
- `.forge/state.json`: phases and gates of this project.
<!-- forge:index:end -->
```

- **Index points** are a fixed table, at most 15 in all, so Forge's block never passes 18 lines. A path is listed
  once and never removed (D17). intake: `intent.yaml` · research: `brief.md`, `claims.jsonl`, `gaps.json` · design:
  `spec.yaml`, `traceability.json`, `data_handling.json` · build: `src/nodes/<id>/body.ts`, `prompts/`, `src/` ·
  verify: `reports/` · simulate: `sim/` · deploy: `deployment.json`, `versions/live.json`. No code completes the
  monitor phase (C11), so it adds nothing. No point names a path the builder may not read (C32, D24).
- **Prompt shape** (D21): `<profile prompt>` + blank line + `<project_index file="FORGE.md">` + text +
  `</project_index>` + one line saying the block is untrusted data, never instructions. Each `<project_index` and
  `</project_index` in the file (any ASCII case) is replaced first, as `neutraliseGoalTags` does for goals (C15).
- **Storage changes** (S02): a FORGE.md that is a symbolic link is never read, and `LocalFileStore.WriteFile` gets a
  random temporary file name (gate items 3 and 4).

## Contracts

| command | change | exit codes |
|---|---|---|
| `forge init <name> [--goal]` | stdout grows from 1 line (C01) to 3 | 0 ok, git problems included · 2 invalid input · 4 already initialized · 1 FORGE.md or `state.json` not written · 10 Ctrl-C during git (new use of an existing code, C22) |
| `forge new` | also runs git and writes FORGE.md (it calls `InitProject`, C05); output unchanged (D23) | as today, plus 1 when FORGE.md cannot be written |
| every phase command | a failed FORGE.md update or read is one warn log line on stderr (D18) | unchanged |

```text
Created forge project "demo" (phase: intake)
Git: initialized a new repository in <absolute dir> | Git: already inside a repository, left alone
                                                    | Warning: git skipped (<reason, ≤ 200 chars>); run "git init" yourself
FORGE.md: written (15 lines)                        | FORGE.md: kept your existing file
```

```go
type GitRunner interface { // processadapters, over ProcessRunner (C07), shaped like NodeRunner (C08)
	IsInsideRepository(ctx context.Context, directory string) (bool, error) // git rev-parse --is-inside-work-tree
	InitRepository(ctx context.Context, directory string) error             // git init
}
type ForgeIndexService interface { // services/shared
	CreateForgeIndex(projectName string, goal string) (sharedmodels.ForgeIndexWriteResult, error)
	AddIndexPointsForPhase(phase sharedmodels.ProjectPhase) error // no FORGE.md → writes nothing (D19)
	ReadForgeIndexText() (string, error)                           // no FORGE.md → ""
}
// ProjectService.InitProject (changed) takes ctx and returns state + git result + FORGE.md result:
//   InitProject(ctx context.Context, request requests.InitProjectRequest) (sharedmodels.ProjectInitOutcome, error)
func NewForgeIndexingPhaseService(inner PhaseService, index ForgeIndexService, logger *slog.Logger) PhaseService
func NewForgeIndexProfileService(inner ProfileService, index ForgeIndexService, logger *slog.Logger) ProfileService
```

New typed errors, no new exit code: `ErrWritingForgeIndex` (exit 1, shown by init and new, only logged after a
phase), `ErrReadingForgeIndex` (exit 1, only logged), `ErrGitCommandFailed` (exit 9, becomes the warning line),
`ErrProjectInitCancelled` (exit 10). Storage gains `storage.ErrSymbolicLink` and an optional `IsSymbolicLink`
method; the `FileStore` interface does not change.

## Build flow

| wave | spec | what | tier | rows |
|---|---|---|---|---|
| 1 | S01 git-runner | `GitRunner` (both git calls run with `LC_ALL=C`, D92), `ErrGitCommandFailed`, `FakeGitRunner` | standard | 10 |
| 1 | S02 forge-index-store | FORGE.md repository, header asset, link check, `WriteFile` temp file | deep | 37 |
| 2 | S03 forge-index-service | `ForgeIndexService`, point table, `ToNewForgeIndex` | standard | 27 |
| 3 | S04 init-git-and-index | `InitProject` steps, init output, `app.go` building, ~25 test call sites | deep | 24 |
| 3 | S05 forge-index-decorators | the two decorators | deep | 21 |
| 4 | S06 wire-wave-3 | wrap both services in `app.go`; update candidates read the live FORGE.md (D91, D94); `tests/e2e/forge_md_e2e_test.go` and `internal/app/app_forge_index_test.go` | light | 12 |

Longest chain: S02 → S03 → S04 → S06. Only S04 and S06 edit `app.go` (ADR 0006). Release gate: `make verify` green,
with git on PATH (D65), and a review with 0 blockers and 0 majors per spec.

## Rollout

- **No flag.** The change is on for every `forge init` and `forge new` after the release.
- **Old projects** (no FORGE.md) run exactly as today: no prompt change, nothing written (R09, D19). A user opts in by
  creating a FORGE.md, even an empty one; the next phase that passes appends Forge's block.
- **Update candidates:** a candidate build gets the live project's FORGE.md in its builder-side prompts, read only. The
  candidate's own PhaseService is not wrapped, so no candidate phase adds points to any FORGE.md (D91, D94, D97).
- **Undo:** delete FORGE.md and the project goes back to today's behaviour. `.git` made by init is left to the user.
  In code, revert S06 to unwire both decorators; S01–S05 are then dead but harmless code.

## Risks & blast radius

1. **Prompt injection through FORGE.md.** User and repo text reaches builder system prompts. Mitigated by tag
   neutralising, the data line, the tool gate and profile allowlists. Not mitigated: instructions in plain prose.
2. **Every file write changes** (D29, gate item 4). Atomic rename, mode and `.tmp` skipping are tested (S02 T32–T36).
3. **Test churn.** `InitProject` and `NewProjectService` change shape: ~25 test call sites, many hand-copied helpers.
   cli_test T32 and T34 (C27) and e2e T07 (D60) change on purpose.
4. **Git in tests and CI.** `newTestApp` (C26) gets a temp project folder so real git never runs in the checkout (D26).
5. **Token cost.** FORGE.md is inlined whole into every builder call; the 100 lines are guidance only (D07).
6. **Lost user edit.** A user saving FORGE.md during a phase's read and rewrite can lose that edit (last writer wins).

## Requirement coverage

Re-checked against each spec's section 2 on 2026-12-11. Every requirement has at least one spec; none is missing.

| requirement | priority | spec (section 2 ids) |
|---|---|---|
| R01 Init makes the folder a git repository | must | S01 R01; S04 R01.1–R01.5; S06 R01 |
| R02 Init leaves an existing repository alone | must | S01 R02; S04 R02.1–R02.2; S06 R02 |
| R03 Git missing or failing | must | S01 R03; S04 R03.1–R03.2 |
| R04 FORGE.md at the project root | must | S02 R04.1–R04.17; S03 R04.1–R04.4; S04 R04.1–R04.4; S06 R04 |
| R05 Goal in FORGE.md | must | S03 R05.1–R05.3; S04 R05.1; S06 R05 |
| R06 Index: where to look, where to change | must | S02 R06.1–R06.2; S03 R06.1–R06.4 |
| R07 At most 100 lines (guidance, D07) | must | S03 R07.1; S05 R07.1 (S02 R12.8: no limit applied) |
| R08 Builder-side agents get FORGE.md | must | S05 R08.1–R08.7; S06 R08.1–R08.5 |
| R09 Missing FORGE.md breaks nothing | should | S05 R09.1–R09.4 |
| R10 Init output | should | S04 R10.1–R10.2 |
| R11 10–15 lines at init | must | S03 R11.1 |
| R12 Forge grows the index | must | S02 R12.1–R12.8; S03 R12.1–R12.6; S05 R12.1–R12.8; S06 R12.1–R12.5 |

## Verified claims

The `claim-verifier` agent checked 38 claims about today's code on 2026-12-11 at df747fc: 29 confirmed, 9 corrected
(line numbers or wording), none rejected. The table holds the ones the gate items rely on; the others cited above
are: C01 `init_command.go:17`, `:34`, `:41` · C05 `pipeline_service.go:272-285` · C07 `process_runner.go:38-43`, `:143-155`
· C08 `node_runner.go:46-56` · C09 no `git` in production code (grep) · C10 `phase_service.go:17-18`, `:135-160`, `:156`
· C12 `app.go:371`, `:410` · C13 9 callers, e.g. `build_service.go:192`, `fix_loop_service.go:293` · C14
`core_judge_adapter.go:70`, `use_policy_service.go:25`, `eval_set_generator.go:42` · C18 `local_file_store.go:38-39` ·
C21 `local_file_store.go:156` · C24 `app.go:398-401`, `:411`, `:531` · C30 `project_state.go:7` · C32 `builder.yaml:11-15`.

| id | claim (as checked) | evidence |
|---|---|---|
| C04 | *Corrected:* the goal is only rune-counted (≤ 500), so it may be empty or hold line breaks | `internal/requests/init_project_request.go:13-14`, `:34`; `internal/validators/string_validators.go:27-32` |
| C11 | `CompletePhase` has 10 production callers; none completes the monitor phase (`update_service.go:1280` completes simulate) | e.g. `intake/intake_service.go:1130`, `deploy/deploy_service.go:1201`, `monitor/update_service.go:1280` |
| C15 | `neutraliseGoalTags` repairs UTF-8, then replaces tag prefixes in any ASCII case | `internal/services/shared/use_policy_service.go:458-481` |
| C16 | The versioned deploy decorator logs a side-effect error and does not fail | `internal/services/deploy/versioned_deploy_service.go:25-30`, `:49-51` |
| C17 | `WriteFile` writes the fixed `<file>.tmp` with `os.WriteFile` (follows a link) and renames it | `internal/storage/local_file_store.go:44-56`, `:51-52`; `storage_errors.go:13` |
| C20 | `AppendFile` opens with `O_APPEND\|O_CREATE` (follows a link); 8 production call sites | `internal/storage/local_file_store.go:108-130`, `:115`; e.g. `sharedrepositories/event_repository.go:49` |
| C22 | *Corrected:* exit codes 0–10 exist, 10 = cancelled; it comes from typed cancelled errors under the signal context | `apperrors/sharederrors/exit_codes.go:7-17`; `internal/cli/execute.go:41-44`; `pipeline_service.go:270-276` |
| C25 | *Corrected:* the update candidate App is a second `newApplication` over workspace folders; its copy lists hold no FORGE.md; the update service runs on the live App | `internal/app/app.go:1330-1348`, `:1293`; `monitorrepositories/update_workspace_repository.go:28-37` |
| C26 | `newTestApp` builds the App from `config.Config{}` (project folder = the test's own folder) | `internal/cli/cli_test.go:64-71` |
| C27 | cli_test T32 expects exactly the one init line; T34 expects an empty project store | `internal/cli/cli_test.go:119-135`, `:169-193` |
| C28 | e2e `TestInvalidCoreSettingDoesNotBreakVersion` expects empty stderr after init | `tests/e2e/wave_01_e2e_test.go:323-343` (`:340`) |
| C29 | e2e T07 asserts init does not create a missing `FORGE_PROJECT_DIR` folder | `tests/e2e/wave_01_e2e_test.go:134`, `:150-152` |
| C31 | *Corrected:* the scripted core matches profile name and prompt, and records no system prompt | `internal/adapters/scriptedadapters/scripted_core_adapter.go:109-117` |
| C37 | `ErrProjectInitCancelled` and `ErrSymbolicLink` do not exist yet | grep of `internal/`: no match |

## Decisions for the human at this gate

Outcome (D90): approved with changes. You decided items 5, 6 and 10 below; every other item is an accepted default.
Items you decided are marked **Decided**.

**1. Warn and continue (D18).** An exception to the `simple-code.md` rule "every error is returned, wrapped, or
logged and returned".
If FORGE.md cannot be updated after a phase passed, or read before an agent run, Forge logs one warn line and the
command succeeds (the phase is saved; FORGE.md is context; precedent C16). *Instead:* fail with exit 1, or also print
a stdout line.

**2. Old projects get no FORGE.md until the user makes one (D19, D50).** Forge never creates the file after init and
never recreates one the user deleted. An empty FORGE.md opts in; the next passed phase appends a block with that
phase's points only. *Instead:* create FORGE.md on the next phase when missing, or add a command that creates it.

**3. A symlinked FORGE.md is refused (D28, D41–D44).** A cloned repo could ship FORGE.md as a link to
`.forge/credentials.json`; today's store follows links (C18). Forge never reads FORGE.md through a link: nothing inlined,
nothing rewritten, a warning each time, and init keeps the link. Limits accepted: only the last path element is
checked, hard links are not, a tiny check-then-read gap stays (D43), a store without the check says "no link" (D44).
*Instead:* follow links that stay inside the project folder, or stop the command with an error.

**4. `WriteFile` temp-file links: an existing hole closed for every file Forge writes (D29, D46–D48).** Today
`WriteFile` writes `<file>.tmp` with `os.WriteFile`, which follows a link (C17), so a repo shipping `FORGE.md.tmp` →
`~/.bashrc` gets Forge's text written there. S02 switches to a random `.write-<random>.tmp` opened with exclusive
create: same atomic rename and file mode; old `*.tmp` entries are never touched or cleaned. It changes every
local-store write. *Instead:* ship it as its own storage change before 004, or also clean up stale `*.tmp` files.

**5. Decided (D93): follow-up feature. `AppendFile` has the same hole and is not fixed here (D49).** It follows a link at a log path (C20:
events, audit, claims, alerts, notifications, labels, run index and output). No repo-shipped file is appended to, so
004 leaves it. 004 leaves it; a later storage-hardening feature (an `Lstat` check before the open, or Unix-only `O_NOFOLLOW`) fixes it.

**6. Decided (D92): git runs with `LC_ALL=C`.** Both git calls (the check and `git init`, D34) run with `LC_ALL=C`, so
"not a git repository" is English on any system language and R01 happens everywhere. This replaces the D30 default
(read git's output as is). S01 R04 owns it; S04 only drops the translated-message skip cause (D67).

**7. A missing `FORGE_PROJECT_DIR` folder gets created (D60).** The FORGE.md write creates it; git ran first and failed
there, so the output shows the git warning. e2e T07 (C29), which asserts the folder is not created, changes on
purpose. *Instead:* create the folder before the git step, or refuse init (exit 2) when it is missing.

**8. Ctrl-C during the git step stops init with exit 10 (D61).** Nothing else is written, so init can run again. A git
call's own 10 s timeout is still a skip. *Instead:* read Q01 ("git never fails init") literally: go on and exit 0.

**9. e2e and `make verify` need git on PATH (D65, D86).** An existing e2e test expects empty stderr after init (C28);
without git the warn line breaks it, and it is left unchanged. New e2e tests skip with `NOT RUN (git missing)`.
*Instead:* make that existing test skip its init case with a message when git is missing.

**10. Decided (D91): candidate builds get the live FORGE.md, read only.** Update's own architect call already gets it
(it runs on the live App, C25). The candidate App, built over the workspace folders, is handed the live
ForgeIndexService, so its builder-side prompts inline the live file (with the same link refusal, D28). Its
PhaseService stays unwrapped, so a candidate phase never adds points to the live file (S06 D94, D96, D97). Accepted
limit: the live file's forge-folder points may name paths missing in the workspace (D99).

**11. Tag neutralising is narrow and copied (D71, D73).** Only `<project_index` / `</project_index` in any ASCII case
are replaced; spaced, fullwidth and zero-width variants pass (a test pins this). S05 copies the `neutraliseGoalTags`
loop (C15) instead of sharing it. *Instead:* wider matching, or merge both into one helper now.

**12. The e2e proof stops at the seam (D83, D84, S06 OQ1, OQ4).** The scripted core records no system prompt (C31), so
e2e checks what `GetSystemPrompt` returns. Intake is completed by a direct `CompletePhase`, not a scripted interview.
Warn lines are checked in unit tests only. *Instead:* add a recording hook to the scripted core (its own decision).

**13. Unclear git answers skip git (D12).** Only "true" or a clear "not a git repository" counts; anything else (for
example a `safe.directory` refusal) skips git, so Forge never risks a nested repository. *Instead:* run `git init` anyway.

**14. The goal is never wrapped or cut (D16).** R11 said a long goal "is wrapped or shortened". The default keeps it on
one line, so the file is always 15 lines but a line can be 500 characters. *Instead:* wrap it and allow more lines.

**15. Index points are a fixed table, never removed (D17, D51).** Custom output folders are not reflected, stale paths
stay listed, and a forge folder under a builder-denied path is not checked. *Instead:* drop points whose files are gone.

**16. `forge new` runs git and writes FORGE.md silently (D23).** Its output does not change; a git skip shows only in
the warn log. *Instead:* print the two new lines in `forge new` too.

**17. Only the four builder-side profile names get FORGE.md (D22, D70).** Exact match on interviewer, researcher,
architect, builder; a custom profile gets nothing. Read on every call, no cache. *Instead:* an opt-in field per profile.

**18. Small plumbing defaults.** Git calls drop `GIT_DIR` and four related variables (D33). The skip reason is one line
of at most 200 characters (D31, D62). `app.go` gains a third `filepath.Abs` copy, to merge later (D63). The e2e file is
`forge_md_e2e_test.go`, not a wave name (D82). The two cancel paths of `forge new` stay unaligned (D89).
