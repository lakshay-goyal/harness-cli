# Testing strategy

Tests check **behaviour**, never "a mock was called". Every behaviour, including each error path,
has a test that fails when the change is removed.

## The layers of testing

| Level | What it proves | Where | Run with | Example |
|---|---|---|---|---|
| **Unit** | One function or type works alone | `*_test.go` beside the code | `make test` | `validators/string_validators_test.go` |
| **Service** | Business rules with a real repository on `MemoryFileStore` | `internal/services/*_test.go` | `make test` | `project_service_test.go` |
| **Contract** | Every implementation of an interface behaves the same | the interface's package | `make test` | `storage/file_store_test.go` |
| **Command** | A command parses input, prints output, exits with the right code | `internal/cli/cli_test.go` | `make test` | `TestStatusWithoutProjectExitsWithNotFound` |
| **End-to-end** | The real binary works the way a user runs it | `tests/e2e/` with `//go:build e2e` | `make test-e2e` | `TestUserCanInitAndSeeStatus` |
| **Verification** | Everything together, honestly reported | — | `make verify` | — |

## Rules

- **Table-driven tests** when there are three or more similar cases.
- **Name tests for the behaviour**: `TestInitProjectTwiceReturnsAlreadyInitialized`.
- **Arrange / act / assert**, separated by blank lines.
- **No real clock, no real network.** Use `testutil.FixedClock()` and in-memory stores.
- **Error paths**: use `testutil.FailingFileStore`, or add a small fake in the test file.
- **E2E tests** build the binary once in `TestMain`, run it in `t.TempDir()`, and check output, exit
  code and files on disk.
- A test that needs something missing (a container, an API key) must `t.Skip` with a reason. It must not pass silently.

## Coverage gates

- Total coverage of `internal/` must be **≥ 60%** (`make cover`).
- For lines a change touches, aim for **≥ 80%**. The `feature-review` skill checks this.

## Test-driven feature work

1. `feature-tdd` writes the spec's test plan as **red** tests, and changes only test files.
2. `feature-execute` writes production code until those tests are **green**, and changes only production files.
3. A test that still passes when the change is reverted is a red flag. The reviewer checks for this.

## Honest reporting

Every report lists each check as **passed**, **failed** or **not run (reason)**. A check that did not
run is never reported as passed. For example, `make lint` prints `lint: NOT RUN` when golangci-lint is missing.
