# Testing strategy

Tests check **behaviour**, never "a mock was called". Every behaviour, including each error path,
has a test that fails when the change is removed.

## The layers of testing

| Level | What it proves | Where | Run with | Example |
|---|---|---|---|---|
| **Unit** | One function or type works alone | `tests/internal/<mirrored path>/*_test.go` | `make test` | `tests/internal/validators/string_validators_test.go` |
| **Service** | Business rules with a real repository on `MemoryFileStore` | `tests/internal/services/<phase>/*_test.go` | `make test` | `tests/internal/services/shared/project_service_test.go` |
| **Contract** | Every implementation of an interface behaves the same | `tests/internal/storage/*_test.go` | `make test` | `tests/internal/storage/file_store_test.go` |
| **Command** | A command parses input, prints output, exits with the right code | `tests/internal/cli/<phase>commands/<name>_command_test.go` | `make test` | `tests/internal/cli/sharedcommands/status_command_test.go` |
| **Sidecar (TS / Python)** | A sidecar host speaks the protocol and passes the conformance transcripts | `sidecars/*/` | `make test-sidecars` | `sidecars/typescript` tests |
| **Runtime (TS)** | The embedded TypeScript runtime of generated workflows works | `internal/assets/typescript/**` | `make test-runtime` | effect gate tests |
| **Conformance** | Both hosts give the same answers to the same JSON-RPC transcripts | `sidecars/protocol/conformance/` | `make test-sidecars` | `sidecar.hello` transcript |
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
- **E2E time budget.** `make test-e2e` passes `-timeout $(E2E_TIMEOUT)` (90 minutes, set in the
  `Makefile`). The package runs nearly 250 tests against the real binary; feature 012 added the
  six-framework product runs, real package/container checks and remote-repository scenarios, so the
  suite takes far longer than Go's default 10-minute limit and longer than the old 30-minute budget.
  Raise the budget only with a reason; never shorten or skip tests to fit it.
- **Unit time budget.** `make test`, `make test-race` and `make cover` pass `-timeout $(UNIT_TIMEOUT)`
  (30 minutes, set in the `Makefile`). When the pinned n8n image is on the machine, the two real-container
  tests in `tests/internal/services/simulate` run instead of skipping and take about 6.5 minutes together,
  so that package no longer fits Go's default 10-minute limit. Same rule: raise it only with a reason.
- A test that needs something missing (a container, an API key) must `t.Skip` with a reason. It must not pass silently.
- Tests that need real git skip with `NOT RUN (git missing)`; report those as not run.

## Toolchains and NOT RUN

Go tests never need Node, Python, codex or the network. The sidecar and runtime suites need a toolchain:

- TypeScript: Node ≥ 22.18, run with `node --test`, type stripping, zero npm packages in tests, erasable
  syntax only (no `enum`, no runtime `namespace`, `import type` for types, file extensions in imports).
- Python: Python ≥ 3.11, run with `pytest`.
- `make test-sidecars` and `make test-runtime` run these suites. When the tool is missing they print
  `NOT RUN (<reason>)` and exit 0. That line is reported as not run, never as passed.
- `make test`, `make test-e2e`, `make test-race` and `make cover` run `go test` through `scripts/run_go_tests.sh`, because
  `go test` alone prints `ok` for a package whose tests were skipped. The script prints
  `<label>: NOT RUN <package> <test> (<reason>)` for every skipped test and ends with the same kind of line as below.
  The exit code, the flags and Go's test cache stay as they are. A cached result repeats the old skips: after you
  install a missing tool, run once with `-count=1`.
- A TypeScript sidecar test that needs an npm package skips with `run make setup` in its reason when
  `sidecars/typescript/node_modules` is missing.
- When a suite passes but skipped some tests (for example the TypeScript conformance transcripts that
  need the agent SDK), the line reads `<label>: passed (<N> skipped: NOT RUN)`. Report those N tests as
  not run.

## Golden files

A golden test compares generated output with a file checked into the repo. Golden files are **never
hand-edited**. When a template change is on purpose, regenerate them and review the diff. There are two
switches:

| Golden files of | Tests | Regenerate with |
|---|---|---|
| the generated TypeScript project and the node tests | `typescript_target_golden_test.go`, `test_generation_service_golden_test.go` | `go test ./tests/internal/services/build/ -run Golden -update` |
| the HTML report page and the Mermaid diagram | `report_render_service_test.go`, `report_render_service_diagram_test.go`, `mermaid_renderer_test.go` | `FORGE_UPDATE_GOLDEN=1 go test ./tests/internal/services/... -run Golden` |

Running only one of the two commands leaves the other goldens unchanged.

## Race detector

`make test-race` runs the Go tests with `-race`. It guards the few places ADR 0005 allows goroutines and
`sync`. It is part of `make verify`.

## Coverage gates

- Total coverage of `internal/` must be **≥ 60%** (`make cover`).
- For lines a change touches, aim for **≥ 80%**. The `feature-review` skill checks this.

## Test-driven feature work

1. `feature-tdd` writes the spec's test plan as **red** tests, and changes only test files.
2. `feature-execute` writes production code until those tests are **green**, and changes only production files.
3. A test that still passes when the change is reverted is a red flag. The reviewer checks for this.

## Honest reporting

Every report lists each check as **passed**, **failed** or **not run (reason)**. A check that did not
run is never reported as passed. For example, `make lint` prints `lint: NOT RUN` when the pinned golangci-lint cannot be installed (offline);
in CI the same situation fails the build.

## Linting

`make lint` runs golangci-lint (version pinned as `GOLANGCI_LINT_VERSION` in the Makefile, installed into
`./bin`) with the strict config in [`.golangci.yml`](../../.golangci.yml). Every linter there enforces a rule
that AGENTS.md or `.claude/rules/simple-code.md` already states, so review does not have to:

| Rule | Enforced by |
|---|---|
| Never ignore an error; `errors.Is`/`errors.As` on wrapped errors | `errcheck`, `errorlint`, `nilerr`, `errchkjson`, `forcetypeassert` |
| Functions stay short and shallow | `funlen` (60 lines / 40 statements), `gocyclo` (10), `gocognit` (15), `nestif` (4), `maintidx` |
| Standard library, Cobra and yaml.v3 only; yaml.v3 in repositories only (ADR 0002/0003) | `depguard` |
| One kind of code, one home: no logging in repositories, plain models/DTOs, pure cron/mappers/requests/validators, commands never touch repositories or storage, Cobra only in `cli` | `depguard` layer rules |
| Service phases import only earlier phases (`shared → intake → … → execution`); models import only models, DTOs only DTOs | `depguard` (`services-<phase>-imports-only-earlier-phases`, `models-are-plain-data`, `dtos-are-plain-data`) |
| No `panic`, no `os.Exit` outside `main`, no `fmt.Errorf` outside `apperrors`, no `init()` | `forbidigo`, `gochecknoinits` |
| Doc comment on every exported thing | `revive` (`exported`) |
| One `slog` style: key/value pairs, snake_case keys | `sloglint` |
| Switches on enums name every value (or have a `default`) | `exhaustive` |
| Test helpers call `t.Helper()` | `thelper` |

Tests are exempt from the size limits (table tests are long on purpose) and from `forbidigo`.
A `//nolint` must name its linter and say why (`nolintlint`), for example
`//nolint:nilerr // a missing report means the check is skipped`. Don't use `golangci-lint run --fix` across
the repo without reading the diff: some auto-fixes ignore the module's Go version or change which method an
embedded type calls.
