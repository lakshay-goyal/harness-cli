# S02 cases (draft; final ids in the spec)

## EARS groups
- exit codes 5–10 constants with exact values; ExitCodeFor unchanged.
- FileStore.AppendFile / ListFiles / DeleteFile in Local, Memory, Failing; contract test over local+memory.
- memory store cleans paths (path.Clean) so it matches LocalFileStore's filepath.Join.
- ListFiles: root-relative, sorted, files only, non-recursive, skips `*.tmp`, missing dir → empty, "" / "." = root, a file path → ErrNotDirectory.
- DeleteFile: missing → nil; directory → ErrIsDirectory.
- AppendFile: creates folders, appends bytes as given, on write error truncates back (no partial line), Close error returned.
- RunBounded: errors[i] for tasks[i]; at most workerLimit at once; limit < 1 → 1; cancelled ctx → unstarted tasks get ctx.Err(); nil task → ErrNilTask; empty → empty slice; returns after all started tasks end.
- yaml codec: strict known fields; duplicate key error; empty / comment-only → ErrEmptyYAMLDocument; second document → ErrMultipleYAMLDocuments; alias bomb rejected; encode indent 2, round-trip.
- config: FORGE_PROJECT_DIR default "."; shared env readers (int, duration, choice) so wave-1 domain configs never duplicate helpers.
- app: NewAppWithDependencies(config, forgeFileStore, projectFileStore, logger); App.ProjectFileStore.
- cli: newInitCommand(projectService), newStatusCommand(projectService); root passes application.ProjectService; runCommandForTest.
- Makefile test-sidecars, test-runtime via run_or_not_run.sh; in verify; .gitignore.

## Edge cases (edge-case-finder checklist: empty, boundary, missing, duplicate, malformed, failure, concurrency, cancellation, ordering, security)
- empty: ListFiles on empty store; RunBounded with no tasks; empty YAML; AppendFile with empty data (no-op, creates file? → creates file, 0 bytes appended).
- boundary: workerLimit 0, -1, > len(tasks).
- missing: ListFiles missing dir; DeleteFile missing; node/python/pytest missing; suite folder missing.
- duplicate: YAML duplicate key.
- malformed: YAML syntax error; unknown field; second doc.
- failure: Append write error (FailingFileStore); config bad int/duration/choice → exit 2 naming the variable.
- concurrency: RunBounded never runs more than limit (peak counter with mutex in test); -race.
- cancellation: ctx cancelled before / during.
- ordering: ListFiles sorted; errors index-aligned regardless of finish order.
- security: alias bomb; path traversal `../` (open question; not changed).

## Open questions
- local AppendFile concurrent from goroutines: no lock (ADR 0005 lists no storage sync) → callers serialize same-file appends.
- `../` traversal guard in FileStore → unchanged (tool gate S08 handles agent paths).
- FORGE_DIR relative to FORGE_PROJECT_DIR? → both relative to the working folder.
