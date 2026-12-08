# S02 brief · foundation-code-seams

## Task row (08-workflow.md:25)
| S02 | foundation-code-seams | REQ-X02 | — | 0 | deep | `int/apperrors/exit_codes{,_test}.go`, `int/storage/*.go`, `int/testutil/testutil.go`, `int/cli/{init,status,root}_command.go`, `int/cli/cli_test.go`, `int/cli/command_test_helpers_test.go`, `int/config/config{,_test}.go`, `int/app/app.go`, `int/services/parallel_runner{,_test}.go`, `int/repositories/yaml_codec{,_test}.go`, `int/assets/assets.go`, `go.mod`, `go.sum`, `Makefile`, `scripts/run_or_not_run.sh`, `.gitignore` |
Plus built/S02-foundation-code-seams.md. Parallel with S01 (docs only). No shared file.
NOT owned: internal/cli/execute.go, status_command_test.go (S03), init_command_test.go, docs.

## Requirement card (02-requirements.md:77)
REQ-X02 · Code seams: exit codes, command constructors, FileStore additions, project-root store, assets package, bounded runner.

## SPEC-NOTES S02
Exit codes 5–10; FileStore AppendFile/ListFiles/DeleteFile in all stores incl. FailingFileStore + contract tests; init/status/root constructor refactor (services, not App); runCommandForTest helper; FORGE_PROJECT_DIR + App.ProjectFileStore; services.RunBounded; repositories yaml codec (strict known fields) so yaml.v3 stays in go.mod; internal/assets doc file; Makefile test-runtime + test-sidecars via scripts/run_or_not_run.sh printing NOT RUN when node/python missing, part of verify; .gitignore node_modules/.venv/__pycache__.

## Answers / decisions
- Q01 / D01 yaml.v3, only repositories (ADR 0003 by S01). D05 constructors take service interfaces. D06 goroutines only sidecar/adapters/RunBounded. D07 TS zero npm deps, node --test, Node ≥ 22.18. D10 exit codes 5–10 in wave 0 by S02.
- 05 §3.4 constructor shape + runCommandForTest; §3.5 config.go never edited after S02; §3.6 testutil.go never edited after S02; §4 NOT RUN toolchains; §6 RunBounded fixed worker limit, cancellable; §7 second FileStore rooted FORGE_PROJECT_DIR default `.`, JSONL via AppendFile.

## Contracts (06-contracts.md)
- §3 exit codes 5 GateNotPassed, 6 CheckFailed, 7 Blocked, 8 PolicyRefused, 9 DependencyUnavailable, 10 Cancelled.
- §4 FORGE_PROJECT_DIR default `.`, owner S02 (config.go, the last change to it).
- §5 S02: AppendFile (creates folders; appends; no partial line on error), ListFiles (sorted relative paths, files only, non-recursive; missing dir → empty), DeleteFile (missing → nil), RunBounded(ctx, tasks, workerLimit) []error, runCommandForTest(t, command, standardInput, arguments...) commandTestResult{Stdout, Stderr, ExitCode}, App.ProjectFileStore.
- Consumers: S03 keeps `newStatusCommand(projectService services.ProjectService)` (S03 D17) and adds status_command_test.go via runCommandForTest.
