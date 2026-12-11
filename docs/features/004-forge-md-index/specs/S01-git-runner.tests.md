# S01 · Git runner: test manifest

Status now for every row: red, the packages do not compile because `NewGitRunner`, `GitRunner`, `sharederrors.ErrGitCommandFailed` and `NewErrGitCommandFailed` do not exist yet. Extra edge cases from the edge-case-finder (E16-E35) live inside the rows named below; none needed a new row. Out of scope: E23, E24 (passed through by design), E30, E31, E33, E35, E36.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R02, R04 | TestGitRunnerIsInsideRepositoryRunsRevParseInTheFolder | internal/adapters/processadapters/git_runner_test.go | red: compile error, missing GitRunner |
| T01 (variants E16, E17) | R02, R03 | TestGitRunnerIsInsideRepositoryRunsRevParseInTheFolderAnswerVariants | internal/adapters/processadapters/git_runner_test.go | red: compile error |
| T02 (E06, E18) | R02 | TestGitRunnerIsInsideRepositoryReturnsFalseWhenGitSaysNotARepository | internal/adapters/processadapters/git_runner_test.go | red: compile error |
| T03 (E04, E05, E12, E19, E20) | R03 | TestGitRunnerIsInsideRepositoryReturnsErrorForAnUnclearAnswer | internal/adapters/processadapters/git_runner_test.go | red: compile error |
| T04 (E02, E03, E32) | R03 | TestGitRunnerReturnsProcessErrorsUnchanged | internal/adapters/processadapters/git_runner_test.go | red: compile error |
| T05 | R01, R04 | TestGitRunnerInitRepositoryRunsGitInitInTheFolder | internal/adapters/processadapters/git_runner_test.go | red: compile error |
| T06 (E10, E11, E21) | R03 | TestGitRunnerInitRepositoryReturnsErrGitCommandFailedOnNonZeroExit | internal/adapters/processadapters/git_runner_test.go | red: compile error |
| T07 (E08, E25) | R03 | TestGitRunnerRefusesABlankFolderWithoutStartingAProcess | internal/adapters/processadapters/git_runner_test.go | red: compile error |
| T08 | R03 | TestErrGitCommandFailedExposesCodesAndMessage | internal/apperrors/sharederrors/git_errors_test.go | red: compile error, missing ErrGitCommandFailed |
| T08 (wrapped) | R03 | TestErrGitCommandFailedKeepsExitCodeWhenWrapped | internal/apperrors/sharederrors/git_errors_test.go | red: compile error |
| T10 (E14, E15, E26-E28) | R04 | TestGitRunnerBuildsTheGitEnvironment | internal/adapters/processadapters/git_runner_test.go | red: compile error |
| T10 (os.Environ untouched) | R04 | TestGitRunnerLeavesForgesOwnEnvironmentUntouched | internal/adapters/processadapters/git_runner_test.go | red: compile error |
| T09 (E01, E13, E29) | R01, R02 | TestGitRunnerWithRealGitInitializesAndDetectsARepository | internal/adapters/processadapters/git_runner_test.go | red: compile error |

Helper (test path): internal/testutil/git_fakes.go (`FakeGitRunner`).
