# S70 findings
## Code today (checked 2026-11-28)
- internal/cli/init_command.go:16-47 command shape (request -> Validate -> service -> mapper -> print); S02 changes ctor to take services (D05).
- internal/services/project_service.go:24-29 interface, :31-35 struct (repository, logger, clock), :39-49 ctor, :52-66 guard -> save -> log.
- internal/apperrors/project_errors.go:6-20 error shape (struct, NewErr, Error, ExitCode, ErrorCode), :40-55 wrapper with Unwrap.
- internal/storage/memory_file_store.go:21 RootDirectory() = "memory://" -> absolute paths come from settings (S67 findings).
- internal/testutil/testutil.go:17 FixedClock, :22 DiscardLogger, :31 FailingFileStore.
- go.mod:1 module harness_cli.
## Dependency contracts
- 06-contracts §1: `forge bench ab --baseline <binary> --candidate <binary>` (S70; ship rule; exit 6 if must not ship);
  `forge bench run [--tasks dir] [--filter] [--out dir]` (S67). §3 exit 6 lists "A/B ship rule"; 9 dependency; 10 cancelled.
- S02 R09-R11 (S02 spec:30-32, :141): RunBounded(ctx, []func(context.Context) error, workerLimit) []error; limit<1 -> 1;
  unstarted -> ctx.Err(); D09 each task writes only its own slot.
- S12 D09 (S12 spec:54): service returns full report AND ErrLintFailed (exit 6); command prints report then returns error.
  S54 R21 same pattern. S70 copies it.
- S18 §4 (S18 spec:75-101): ProcessRequest{Command, WorkingDirectory, Env, Stdin, Timeout, MaxOutputBytes},
  ProcessResult{ExitCode, Stdout, Stderr, *Truncated}, ProcessRunner{Run, LookPath}, NewProcessRunner(). Non-zero exit is data.
- S51 §4 (S51 spec:376-377): services.NewLiveRunID(now, randomSource io.Reader) (string, error); LiveRunIDPattern.
- S59 §4 (S59 spec:59-176, :401-410): models.BenchTask{ID, Request, ...}; BenchTaskRepository{ListTaskIDs, FindTask, FindPersona};
  NewBenchTaskRepository(fs.FS, root); *BenchTaskFileError; assets.BenchTaskFiles, assets.BenchTaskDirectory.
- S66, S67 not written when S70 was specified: their names used here are assumptions (spec §4.0, §9 Q01-Q02).
- decisions.md D18: precedent for growing an Owns cell with request/repository/DTO/mapper files (S55).
