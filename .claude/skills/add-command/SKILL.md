---
name: add-command
description: Adds one Cobra command (forge <name>) the repo's way — thin command, request + Validate, one service call, DTO output, registered in root_command.go, with command and e2e tests. Use for every new CLI command or sub-command (the CLI equivalent of adding an endpoint).
argument-hint: "<command, e.g. 'research' or 'verify --node'>"
---

# add-command: a new CLI command

**Copy:** `internal/cli/sharedcommands/init_command.go`

## Steps
1. **Read the other side of the contract first.** Which service method will the command call? Does it exist?
   If it doesn't, write it first, using `new-service` or the plan.
2. Create `internal/cli/<phase>commands/<name>_command.go` with `func New<Name>Command(<domain>Service <phase>.<Domain>Service) *cobra.Command`; the phase folder is the latest service phase the command calls:
   - `Use`, `Short`, and `Args` (`cobra.NoArgs` / `ExactArgs(n)`)
   - flags bound to local variables
   - `RunE`: **1** build the request · **2** `Validate()` · **3** one service call · **4** map to a DTO and print to `command.OutOrStdout()`
   - return errors as they are. `cli.Execute` prints them and picks the exit code.
3. Register it in `newRootCommand` in `internal/cli/root_command.go`.
4. Command tests in `tests/internal/cli/<phase>commands/<name>_command_test.go`: the happy path output, plus each error exit code (use `clitest.RunCommand`, see `.claude/rules/testing.md`).
5. E2E test for the main user flow (the `e2e-test` skill).
6. Document the command in the feature README (a table: command | args | flags | output | exit codes).

## Rules
- No business logic in the command. If you're writing an `if` about domain state, it belongs in a service guard.
- Name flags in kebab-case (`--output-schema`). Every flag has a help text.
- Names should follow the PRD's command surface (`docs/reference/architecture.html` §13).

## Checks
```bash
go build ./... && ./bin/forge <name> --help
go test ./tests/internal/cli/...
make verify
```
