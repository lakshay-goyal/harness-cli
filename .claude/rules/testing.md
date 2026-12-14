---
paths:
  - "**/*_test.go"
  - "tests/**"
  - "**/*.test.ts"
  - "sidecars/**"
  - "internal/assets/typescript/**"
---

# Testing rules

- Test behaviour, not calls. Name the test for the scenario: `TestInitProjectTwiceReturnsAlreadyInitialized`.
- Lay each test out as arrange / act / assert, separated by blank lines.
- Use table-driven tests for three or more similar cases, with `t.Run(testCase.name, …)`.
- Cover the happy path **and every error path** the code can return.
- Use real repositories on `storage.NewMemoryFileStore()`. Use `testutil.FixedClock()` and `testutil.DiscardLogger()`.
- Fake failures with `testutil.FailingFileStore` or a tiny fake in the test file. Don't use mocking libraries.
- Go unit, service, repository, mapper, contract and command tests live under `tests/internal/`, mirroring the production folder structure (for example `tests/internal/services/shared/project_service_test.go`), and use external `package <name>_test` packages.
- E2E tests go in `tests/e2e/`, start with `//go:build e2e`, and run the real binary in `t.TempDir()`.
- Never delete, skip or loosen a test to make a check pass. When a test truly needs something missing, call `t.Skip("reason")`.
- Each command has `tests/internal/cli/<phase>commands/<name>_command_test.go`. It builds the real service on `storage.NewMemoryFileStore()` and runs the command with `clitest.RunCommand(t, command, standardInput, arguments...)` from `internal/cli/clitest`.
- Fakes shared by several test files live in `internal/testutil/<domain>_fakes.go`. `testutil.go` is not edited after wave 0.
- TypeScript tests run with `node --test` on Node ≥ 22.18, with type stripping, zero npm packages and erasable syntax only.
- Python tests run with `pytest` on Python ≥ 3.11.
- A suite whose toolchain is missing prints `NOT RUN (<reason>)`. That is never reported as passed.
- Feature specs do not write e2e tests. Their test plan hands rows marked `e2e (handed to wire-wave-N)` to the wiring spec, which adds `tests/e2e/wave_<NN>_e2e_test.go`.
- Go tests never need Node, Python, codex or the network.
