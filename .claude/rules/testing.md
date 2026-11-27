---
paths:
  - "**/*_test.go"
  - "tests/**"
---

# Testing rules

- Test behaviour, not calls. Name the test for the scenario: `TestInitProjectTwiceReturnsAlreadyInitialized`.
- Lay each test out as arrange / act / assert, separated by blank lines.
- Use table-driven tests for three or more similar cases, with `t.Run(testCase.name, …)`.
- Cover the happy path **and every error path** the code can return.
- Use real repositories on `storage.NewMemoryFileStore()`. Use `testutil.FixedClock()` and `testutil.DiscardLogger()`.
- Fake failures with `testutil.FailingFileStore` or a tiny fake in the test file. Don't use mocking libraries.
- E2E tests go in `tests/e2e/`, start with `//go:build e2e`, and run the real binary in `t.TempDir()`.
- Never delete, skip or loosen a test to make a check pass. When a test truly needs something missing, call `t.Skip("reason")`.
