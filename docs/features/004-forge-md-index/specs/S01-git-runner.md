# S01 · Git runner

- **Feature:** 004-forge-md-index · **Tier:** standard · **Wave:** 1 · **Depends on:** none
- **Requirements covered:** R01, R02, R03 (R04 is local to this spec: the environment rule, from D92/D34/D33)
- **Implementation style:** beginner-first. Build it the way `.claude/rules/simple-code.md` "Features read like a story" says: one readable feature function per user action, checks in their own homes, no per-step file splits. That rule wins over the file split in section 5.

## 1. Problem
`forge init` must put the project under git, but nothing in Forge runs git today (`06-context.md:25`). S04 needs a small,
fakeable piece that answers "is this folder inside a git repository?" and "make it one", and that reports a git failure as
data instead of crashing init. This spec builds only that piece: the adapter, its typed error and its test fake. It does not
change `forge init` (that is S04).

## 2. Requirements
| id | EARS requirement |
|---|---|
| R01 | WHEN `GitRunner.InitRepository` is called with a folder THE SYSTEM SHALL run `git init` in that folder, with a 10 second limit, and return nil when git exits 0. |
| R02 | WHEN `GitRunner.IsInsideRepository` is called THE SYSTEM SHALL run `git rev-parse --is-inside-work-tree` in that folder with a 10 second limit and return true for exit 0 with stdout `true`, and false for a non-zero exit whose stderr contains `not a git repository` (any letter case). |
| R04 | WHEN `GitRunner` starts git for `IsInsideRepository` or `InitRepository` THE SYSTEM SHALL pass Forge's environment without the five git variables listed in D33 and without any existing `LC_ALL`, plus exactly one `LC_ALL=C` (D92, D34), so git's message is English on any system language. |
| R03 | IF git cannot start, times out, the context ends, or git gives any answer other than the two in R02 THEN THE SYSTEM SHALL return an error and never a guess: a process error comes back unchanged, an unclear git answer and a failing `git init` come back as `*sharederrors.ErrGitCommandFailed` (exit code 9, error code `git_command_failed`). IF the folder name is blank THEN THE SYSTEM SHALL return `*sharederrors.ErrInvalidInput` for `directory` and start no process. |

## 3. Decisions
| id | decision | source |
|---|---|---|
| D01 | Git missing or failing is a warning for the caller, so the runner only reports it; it never decides to skip | decisions.md D01, 03-answers.json Q01 |
| D02 | A parent repository counts as "inside": the check uses `rev-parse`, not a look for `.git` in the folder | decisions.md D02, 03-answers.json Q02 |
| D10 | The runner has no commit, add or config method | decisions.md D10, 03-answers.json Q09 |
| D12 | Exit 0 and `true` → inside; non-zero and `not a git repository` → outside; anything else → error | decisions.md D12 |
| D14 | `GitRunner` sits on `ProcessRunner`, same shape as `NodeRunner`; `git` command name and a 10 s limit are named constants | decisions.md D14, `internal/adapters/processadapters/node_runner.go:37-55` |
| D30 | REPLACED by D92 (human, RFC gate). It said git's output is read as is with no forced locale; that default no longer applies | replaced, see D92 |
| D92 | The repository check runs with `LC_ALL=C`, so "not a git repository" is recognised on any system language. Together with D33 the child environment is Forge's environment minus the five git variables plus `LC_ALL=C` | decisions.md D92 (human at the RFC gate) |
| D34 | `git init` gets the same environment as the check (D33 + `LC_ALL=C`): one helper builds it for both calls, which is simpler than two environments. Its stderr in `ErrGitCommandFailed` is then English too | default (choice left open by D92) |
| D31 | The error keeps at most the first 500 characters of git's stderr (trimmed, never cutting a character in half); S04 cuts its printed reason to one line of at most 200 characters | open question, default |
| D33 | Each call starts git with Forge's environment minus git's local repository variables (`GIT_DIR`, `GIT_WORK_TREE`, `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, `GIT_COMMON_DIR`), so git always answers about `directory` and not about a repository a parent process (a git hook) pointed at | open question, default |
| D32 | A blank folder is refused by the runner, so git never runs in a folder the caller did not name, because `ProcessRunner` treats a blank `WorkingDirectory` as "Forge's working folder" and `git init` there would touch the wrong repository | open question, default |

## 4. Contracts
The only place in this spec where signatures, formats and exit codes are defined. They match `05-architecture.md` "Interfaces" and `06-contracts.md`.
```go
// internal/adapters/processadapters/git_runner.go
// GitRunner runs the two git commands forge init needs. It holds no business rules (like NodeRunner).
type GitRunner interface {
	// IsInsideRepository runs `git rev-parse --is-inside-work-tree` in directory.
	IsInsideRepository(ctx context.Context, directory string) (bool, error)
	// InitRepository runs `git init` in directory; a non-zero exit is *sharederrors.ErrGitCommandFailed.
	InitRepository(ctx context.Context, directory string) error
}
func NewGitRunner(processRunner ProcessRunner) GitRunner

const gitCommand = "git"                       // program name, looked up on PATH
const gitCallTimeout = 10 * time.Second        // limit of each git call (D14)
const gitNotARepositoryText = "not a git repository"
const gitInsideWorkTreeAnswer = "true"
const gitStderrLimit = 500                     // characters kept in the error (D31)

const gitLocaleSetting = "LC_ALL=C"          // added to the environment of every git call (D92, D34)

// gitLocalEnvironmentVariables are removed from the environment of every git call (D33).
// The runner builds Env from os.Environ() without them and without any existing LC_ALL, then adds gitLocaleSetting. `LookPath` is not used: the start error of Run already says git is missing (E02).

// internal/apperrors/sharederrors/git_errors.go
// ErrGitCommandFailed means git ran but did not give a usable answer.
type ErrGitCommandFailed struct {
	Command  string // for example "git init"
	ExitCode int    // git's exit code
	Stderr   string // trimmed, at most gitStderrLimit characters (for exit 0 with unexpected output: `unexpected output "<stdout>"`)
}
func NewErrGitCommandFailed(command string, exitCode int, stderr string) error
// Error():     git command failed: <Command> (exit <ExitCode>): <Stderr>   (control characters in Stderr become "?"; no ": <Stderr>" part when Stderr is empty)
// ErrorCode(): "git_command_failed"
// Exit code 9 (ExitCodeDependencyUnavailable) comes from Unwrap(), because the field is called ExitCode and the
// type cannot also have an ExitCode() method (same shape as builderrors.ErrCompileCheckFailed, compile_errors.go:170-196).

// internal/testutil/git_fakes.go
// FakeGitRunner is a GitRunner for tests. It records the directories it was asked about.
type FakeGitRunner struct {
	InsideRepository bool     // answer of IsInsideRepository when InsideError is nil
	InsideError      error    // returned by IsInsideRepository when not nil
	InitError        error    // returned by InitRepository when not nil
	InsideCheckDirectories []string // every directory IsInsideRepository was called with, in order
	InitDirectories        []string // every directory InitRepository was called with, in order
}
```
| command | args | flags | output | exit codes |
|---|---|---|---|---|
| none (no command changes in this spec) | — | — | — | the error carries 9; `forge init` turns it into a warning in S04 |

## 5. Changes in build order
| # | file | new/changed | layer | what | copies |
|---|---|---|---|---|---|
| 1 | internal/apperrors/sharederrors/git_errors.go | new | errors | `ErrGitCommandFailed`, `NewErrGitCommandFailed`, private exit-code carrier | internal/apperrors/builderrors/compile_errors.go:170-196 |
| 2 | internal/adapters/processadapters/git_runner.go | new | adapter | `GitRunner`, `NewGitRunner`, the two methods, small helpers below them (check folder, build git environment `gitEnvironment() []string`, cut stderr) | internal/adapters/processadapters/node_runner.go |
| 3 | internal/testutil/git_fakes.go | new | testutil | `FakeGitRunner` with a compile-time `var _ processadapters.GitRunner = (*FakeGitRunner)(nil)` (new here; it stops the fake drifting from the interface) | internal/testutil/core_fakes.go |
| 4 | internal/adapters/processadapters/git_runner_test.go | new | test | tests T01–T07, T09, T10 with a hand-written fake `ProcessRunner` | internal/adapters/processadapters/node_runner_test.go |
| 5 | internal/apperrors/sharederrors/git_errors_test.go | new | test | T08 (an addition to the Owns cell of 08-workflow.md: a test file of an owned file) | internal/apperrors/sharederrors/exit_codes_test.go |

No other file changes. `app.go` builds the runner in S04 and S06.

## 6. Edge cases
| id | case | expected behaviour |
|---|---|---|
| E01 | folder is inside a parent repository | `rev-parse` says `true`, so the answer is true and `git init` is not run (D02) |
| E02 | git is not installed | the process runner's start error comes back unchanged; no `ErrGitCommandFailed` |
| E03 | git takes longer than 10 s, or the context is cancelled | `context.DeadlineExceeded` / `context.Canceled` come back unchanged |
| E04 | exit 0 but stdout is `false` (the folder is inside a `.git` directory) | `ErrGitCommandFailed`, exit 0, Stderr `unexpected output "false"`; never a guess (D12) |
| E05 | non-zero exit with another message, for example `detected dubious ownership` | `ErrGitCommandFailed` with git's exit code and stderr |
| E06 | stderr says `Not a Git Repository` in other letter case | still false: the match ignores case |
| E07 | stdout `true` with a trailing newline | still true: stdout is trimmed |
| E08 | blank or spaces-only folder | `ErrInvalidInput` for `directory`, no process started (D32) |
| E09 | folder path with spaces | passed as `WorkingDirectory`, never through a shell |
| E10 | `git init` fails (read-only folder) | `ErrGitCommandFailed{Command: "git init"}`, stderr trimmed |
| E11 | stderr is huge or has multi-byte characters | cut to 500 characters, never inside a character (D31) |
| E12 | git still answers with a message that is neither of the two known ones (for example a translated one) | unclear answer, `ErrGitCommandFailed`; the caller skips git (D12). With `LC_ALL=C` (D92) this should not happen for a missing repository |
| E15 | Forge's environment has `LC_ALL=de_DE.UTF-8` | the child gets exactly one `LC_ALL=C`; the old value is gone (D92) |
| E14 | `GIT_DIR` or `GIT_INDEX_FILE` set by a git hook in Forge's environment | removed from the child's environment; git answers about `directory` (D33) |
| E13 | real-git test run from a git hook that set `GIT_DIR` | the runner strips all five D33 variables, so the real-git test only needs `GIT_CEILING_DIRECTORIES` |

## 7. Test plan (TDD order)
| id | requirement | level (unit/command/e2e) | test name | file | proves |
|---|---|---|---|---|---|
| T01 | R02, R04 | unit | TestGitRunnerIsInsideRepositoryRunsRevParseInTheFolder | internal/adapters/processadapters/git_runner_test.go | command `[git rev-parse --is-inside-work-tree]`, folder, 10 s timeout, and `LC_ALL=C` in the `Env` of the request (D92); stdout `true\n` gives true (E07, E09) |
| T02 | R02 | unit | TestGitRunnerIsInsideRepositoryReturnsFalseWhenGitSaysNotARepository | internal/adapters/processadapters/git_runner_test.go | exit 128 and `fatal: not a git repository` gives false, nil, also in other letter case (E06) |
| T03 | R03 | unit | TestGitRunnerIsInsideRepositoryReturnsErrorForAnUnclearAnswer | internal/adapters/processadapters/git_runner_test.go | exit 0 with `false`, dubious ownership, a message that is not the English one (`fatal: Kein Git-Repository`, still possible if git ignores the locale), and a silent exit 1 each give `ErrGitCommandFailed` with the right fields and exit code 9 (E04, E05, E12) |
| T04 | R03 | unit | TestGitRunnerReturnsProcessErrorsUnchanged | internal/adapters/processadapters/git_runner_test.go | start error, `DeadlineExceeded`, `Canceled` pass through both methods and satisfy `errors.Is` (E02, E03) |
| T05 | R01, R04 | unit | TestGitRunnerInitRepositoryRunsGitInitInTheFolder | internal/adapters/processadapters/git_runner_test.go | command `[git init]`, folder, 10 s timeout, `LC_ALL=C` in `Env` (D34); exit 0 gives nil |
| T06 | R03 | unit | TestGitRunnerInitRepositoryReturnsErrGitCommandFailedOnNonZeroExit | internal/adapters/processadapters/git_runner_test.go | Command `git init`, exit code, trimmed stderr, 500-character cut that keeps multi-byte characters whole (E10, E11) |
| T07 | R03 | unit | TestGitRunnerRefusesABlankFolderWithoutStartingAProcess | internal/adapters/processadapters/git_runner_test.go | both methods return `ErrInvalidInput` for `directory`; the fake saw no request (E08) |
| T08 | R03 | unit | TestErrGitCommandFailedExposesCodesAndMessage | internal/apperrors/sharederrors/git_errors_test.go | `ExitCodeFor` gives 9, `ErrorCode` is `git_command_failed`, message has command, exit code and stderr, control characters cleaned, no trailing `: ` for empty stderr |
| T10 | R04 | unit | TestGitRunnerBuildsTheGitEnvironment | internal/adapters/processadapters/git_runner_test.go | with the five variables, `HOME` and `LC_ALL=de_DE.UTF-8` set by `t.Setenv` (so no `t.Parallel`), the `Env` of the requests recorded for both `IsInsideRepository` and `InitRepository` has none of the five, keeps `HOME`, and has exactly one `LC_ALL` entry, `LC_ALL=C` (E14, E15, D92, D34) |
| T09 | R01 | unit | TestGitRunnerWithRealGitInitializesAndDetectsARepository | internal/adapters/processadapters/git_runner_test.go | with real git (test skips with a message when `git` is not on PATH; sets `GIT_CEILING_DIRECTORIES` to the temp folder's parent): plain temp folder is false, `InitRepository` creates `.git`, then the folder and a sub-folder are true (R02, E01, E13) |

## 8. Out of scope
- Calling the runner from `InitProject`, the warning text and the init output lines (S04).
- Building the runner in `app.go` (S04 and S06); a first commit, `.gitignore`, `git config` (D10).
- Any git command other than `rev-parse --is-inside-work-tree` and `init`; reading or changing an existing repository.

## 9. Open questions
| id | question | safe default used |
|---|---|---|
| D34 | Does `git init` also get `LC_ALL=C`? | Yes, same environment as the check, one helper. |
| D31 | How much of git's stderr does the error keep? | The first 500 characters; S04 shows one line of at most 200 characters. |
| D33 | A parent process (a git hook) may set `GIT_DIR` and friends; should the runner strip them? | Yes: remove the five variables listed in D33 of section 3 from each git call's environment. |
| D32 | Should the runner refuse a blank folder? | Yes: `ErrInvalidInput` for `directory`, so git never runs in Forge's own working folder. |

## 10. Verification
```bash
go build ./... && go vet ./...
go test ./internal/adapters/processadapters/... ./internal/apperrors/... ./internal/testutil/...
make verify
```
