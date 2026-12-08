# S42 findings (code today)
- internal/storage/file_store.go:15-21 FileStore {ReadFile, WriteFile, FileExists, RootDirectory}; S02 adds AppendFile/ListFiles/DeleteFile.
- internal/storage/memory_file_store.go:47-53 FileExists on memory store (mutex; safe from RunBounded tasks).
- internal/testutil/testutil.go:17 FixedClock, :22 DiscardLogger, :31-43 FailingFileStore (FileExists → false, nil!).
- internal/services/project_service.go:24-49 interface + unexported struct + New<Thing> with logger param (shape to copy).
- internal/apperrors/validation_errors.go:6-21 ErrInvalidInput{Field, Reason}, NewErrInvalidInput, exit 2.
- No models/report types yet: S21 adds internal/models/verify_report.go (LayerResult, NodeResult, CheckFailure, CheckStatus*),
  internal/services/verdict_aggregation.go (CombineCheckStatuses).
- No adapters package yet: S34 adds internal/adapters/node_runner*.go (06-contracts §5).
- No spec service yet: S05 adds services.SpecService + models.WorkflowSpec/SpecNode.
