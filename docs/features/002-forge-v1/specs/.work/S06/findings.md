# S06 findings (checked 2026-11-28 at d8d6c6d)

- internal/repositories/project_repository.go:1-4 package doc: repositories turn models into bytes, no logging/validation/decisions.
- internal/repositories/project_repository.go:15 file-name constant; :18-25 interface; :31 constructor `NewProjectRepository(fileStore storage.FileStore)`.
- internal/repositories/project_repository.go:36-42 save = json.MarshalIndent(…,"","  ") + fileStore.WriteFile; raw error returned.
- internal/repositories/project_repository.go:44-57 find: ReadFile then json.Unmarshal; missing file → error matching fs.ErrNotExist (doc :44-45).
- internal/repositories/project_repository_test.go:11 test shape: real repo on storage.NewMemoryFileStore(), arrange/act/assert.
- internal/models/project_state.go:8-10 `CurrentProjectStateSchemaVersion = 1` const with "bump + migration" comment; :27-34 struct with json tags.
- internal/apperrors/project_errors.go:5-20 error shape: struct, NewErrXxx returning error, Error(), one-line ExitCode()/ErrorCode(); wrapping errors add Unwrap (:53, :71).
- internal/apperrors/exit_codes.go:6-12 codes 0–4 today (S02 adds 5–10); S06 needs only 1 and 3.
- internal/storage/file_store.go:15-21 FileStore{ReadFile, WriteFile, FileExists, RootDirectory}; S02 adds AppendFile/ListFiles/DeleteFile (06-contracts §5 S02: AppendFile "creates folders; appends; no partial line on error").
- internal/storage/local_file_store.go:39 WriteFile is atomic (temp + rename).
- internal/storage/memory_file_store.go:11,16 in-memory store with mutex; used by every repo test.
- internal/testutil/testutil.go:14 FixedTime 2026-11-28 09:00 UTC; :27 ErrDiskFull; :31-43 FailingFileStore (S02 extends for new methods).
- S03 spec §4 (specs/S03-phase-state-machine.md:295,299) precedent: the repository may return byte-classification errors
  (`ErrAuditCorrupt{LineNumber, Err}`, unsupported version); every other repo error is raw; services wrap + log.
- S03 spec §5 row 16 (:386) precedent: failing fakes in the test file embed *storage.MemoryFileStore (`appendFailingFileStore`, `writeFailingFileStore`).
- 06-contracts.md:194-207 S06 Go block (binding names); :59-63 research files and owners; :425 ids C1…, G1….
- 06-contracts.md:264 S23 `LintInput{Claims []models.Claim}`; :349-354 S30/S31/S33/S37 service signatures use models.Claim / *models.GapList.
- 00-prd.md:572-580 §9.2 claim line example + load-bearing, quote check, recency (12 months), binding research://claims/….
- 00-prd.md:581-586 §9.3 reference workflow (ordered steps linked to claims), gaps must/should/could, adopt/reject/defer, override audited.
- 05-architecture.md:110-119 §7: JSONL appended with AppendFile; other writes atomic; every stored format has schema_version.
