# S01 findings
- internal/adapters/processadapters/process_runner.go:38-43 ProcessRunner{Run,LookPath}; ProcessRequest fields :17-24; non-zero exit is data, start failure / timeout / cancel are errors (:90-110).
- internal/adapters/processadapters/node_runner.go:37-55 runner-over-ProcessRunner shape; :14-21 named constants; :95-100 200-char cut that never splits a rune.
- internal/adapters/processadapters/node_runner_test.go:17-33 hand-written fake ProcessRunner in package processadapters_test.
- internal/apperrors/builderrors/compile_errors.go:170-196 a field named ExitCode plus Unwrap to a private type that carries Forge's exit code (a type cannot have both a field and a method ExitCode).
- internal/apperrors/sharederrors/project_errors.go:41-56 typed error shape; exit_codes.go:7-17 ExitCodeDependencyUnavailable = 9.
- internal/apperrors/sharederrors/validation_errors.go:11 NewErrInvalidInput(field, reason).
- internal/testutil/credentials_fakes.go: exported fakes live in testutil/<domain>_fakes.go.
- No production code runs git today (06-context.md:25).
