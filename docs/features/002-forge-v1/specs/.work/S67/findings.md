# S67 findings (code + dependency facts)
## Code today
- internal/storage/file_store.go:15-21 FileStore{ReadFile, WriteFile, FileExists, RootDirectory}; S02 adds AppendFile/ListFiles/DeleteFile.
- internal/storage/local_file_store.go:39-52 atomic write (temp ".tmp" + rename), creates folders (:42).
- internal/storage/memory_file_store.go:21 RootDirectory() = "memory://" (so absolute paths must come from settings, not the store).
- internal/apperrors/project_errors.go:6-73 error shape (struct, NewErrXxx, Error, ExitCode, ErrorCode, Unwrap on wrappers).
- internal/apperrors/validation_errors.go:12 NewErrInvalidInput(field, reason) → exit 2.
- internal/apperrors/exit_codes.go:16 ExitCodeFor uses errors.As(ExitCoder).
- internal/testutil/testutil.go:17 FixedClock, :22 DiscardLogger, :31 FailingFileStore (ReadFile/WriteFile fail with ErrDiskFull).
- internal/cli/init_command.go:16 command shape (S02 changes it to take services).
- internal/services/project_service.go:24/:39/:52 service shape (interface, ctor with clock, guard→save→log).
## Dependencies (§4 of written specs)
- S18 §4 (S18-codex-judge-adapter.md:76-101): adapters.ProcessRequest{Command []string, WorkingDirectory, Env []string (nil = inherit),
  Stdin, Timeout, MaxOutputBytes (0 = 16 MiB)}; ProcessResult{ExitCode (-1 signal), Stdout, Stderr, StdoutTruncated, StderrTruncated};
  ProcessRunner{Run, LookPath}; NewProcessRunner(). R04: ctx end → ctx.Err(); Timeout → error matching context.DeadlineExceeded.
  R03: missing program → errors.Is exec.ErrNotFound / fs.ErrNotExist. Non-zero exit = data, not error (R02).
- S02 R09-R11: services.RunBounded(ctx, tasks, workerLimit) []error; limit <1 → 1; not-started tasks get ctx.Err(). S02 R14 encodeYAML round-trips with decodeYAMLStrict.
- S51 §4 (S51-deploy-local-cron.md:376-377): services.NewLiveRunID(now, randomSource io.Reader) (string, error); LiveRunIDPattern.
- S59 §4 (S59-forgebench-tasks-personas.md:60-165): models.BenchTask{ID, Request, Category, Difficulty, Feasibility, PersonaFile,
  ReferenceSpecFile, MustCatchGaps, StateOracle, Persona *Persona, ReferenceSpec *WorkflowSpec}; enums BenchCategory* (7),
  BenchDifficulty* (3), BenchFeasibility* (3); models.Persona{SchemaVersion, ID, Name, ...}; repositories.BenchTaskRepository
  {ListTaskIDs, FindTask, FindPersona}; NewBenchTaskRepository(fs.FS, root); *BenchTaskFileError; assets.BenchTaskFiles,
  assets.BenchTaskDirectory="bench/tasks"; adapters.CheckPersona → ErrPersonaInvalid (exit 2). S59 §8: S67 builds the repo
  over os.DirFS(--tasks) and checks enums in guards; S67 must keep task.yaml/reference_spec/persona outside project + FORGE_DIR.
- 06 §1: forge exec --json [--answers] [--persona file] [--output-schema] [--stop-after phase] "<goal>" (S72, wave 10; JSONL events
  on stdout, logs on stderr, same exit codes). Only this is known about S72.
- 06 §3 codes; §4 env names FORGE_* (FORGE_DEPLOYER fake exists, S51).
