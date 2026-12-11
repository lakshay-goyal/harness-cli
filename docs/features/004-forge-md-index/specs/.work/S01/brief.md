# S01 brief
Task row (08-workflow.md): S01 git-runner · R01, R02, R03 · no deps · wave 1 · standard · files:
processadapters/git_runner{,_test}.go, sharederrors/git_errors.go, testutil/git_fakes.go.
Answers: Q01 warn+skip (D01), Q02 parent repo counts (D02), Q09 no commit (D10).
Decisions: D12 (rev-parse rules), D14 (GitRunner over ProcessRunner, 10 s), D25 (reason text).
Architecture: GitRunner interface and ErrGitCommandFailed{Command, ExitCode, Stderr}, exit 9, code git_command_failed.
