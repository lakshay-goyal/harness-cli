# S05 findings (code at d8d6c6d, read 2026-11-28; same facts as .work/S04/findings.md where shared)

- internal/repositories/project_repository.go:15 file-name const; :18-24 interface; :31 constructor; :36-42 save; :46-57 find (raw errors); :64-67 StorageLocation = fileStore.RootDirectory().
- internal/apperrors/project_errors.go:5-37 plain errors; :39-73 wrapping errors with Unwrap (exit 1).
- internal/apperrors/validation_errors.go:6-21 ErrInvalidInput{Field, Reason} exit 2 (`invalid <field>: <reason>`).
- internal/apperrors/exit_codes.go:16-29 ExitCodeFor: errors without ExitCode() → 1 (so Cobra arg errors would exit 1; commands return ErrInvalidInput themselves).
- internal/services/project_service.go:24-80 interface/constructor/guard → find → log + typed error.
- internal/services/project_service_guards.go:19-28 guardProjectExists shape.
- internal/cli/init_command.go:16-47 command shape; :45 flag; internal/cli/status_command.go:13-33 read-only printing.
- internal/cli/root_command.go:16-17 SilenceErrors/SilenceUsage; execute.go:48 prints `Error: <err>` once.
- internal/storage/local_file_store.go:39 atomic write; :67-69 joins relative paths without a containment check → `--file` must be guarded by the caller.
- internal/storage/memory_file_store.go:16,21 memory store, RootDirectory fake name.
- internal/testutil/testutil.go:14 FixedTime, :17 FixedClock, :22 DiscardLogger, :31-43 FailingFileStore (FileExists false).
- internal/validators/string_validators.go:16 `^[a-z0-9][a-z0-9-]*$` simple-name pattern (spec id); :27 RequireMaxLength.
- internal/models/project_state.go:8-10 version const; :27-34 tags.
- Other wave-1 specs in shared packages: S04 uses `ValidationProblemDTO`, `intentPrintableText`, `UnreadableIntentFileStore`, `IntentDecodeError`; S03 uses `statusPrintableText`. S05 must pick different names.
- Appendix (this folder): workflow-spec.schema.json (2020-12, `$id urn:forge:schema:workflow-spec:1`, per-kind `allOf` if/then) and 25 testdata files; semantic diff vs x_posting_valid.yaml recorded in the spec §4.6.
