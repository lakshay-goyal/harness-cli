# Simple code (applies everywhere)

The code must read as if a careful first-year student wrote it, and still be safe for production.
When in doubt, choose the version a newcomer would understand faster.

## Do
- Use full-word names: `projectRepository`, `statusDTO`, `requirementIdentifier`. The receiver is a word too: `(service *projectService)`.
- One function does one job. Keep it ≤ 40 lines and ≤ 2 levels of `if` nesting.
- Use early returns: check the error or the guard, return, then carry on with the happy path.
- Put one short doc comment above every exported thing, in plain English, saying *what* it does.
- Name constants instead of using magic numbers or strings (`maxProjectNameLength = 60`).
- Use a plain `for` loop and `if`. Being obvious beats being short.
- Copy the shape of the reference example (AGENTS.md §5).

## Don't (unless a spec or ADR explains why)
- generics, reflection, `init()`, global mutable state
- goroutines, channels or `sync` (except the existing `MemoryFileStore` mutex)
- `panic` outside `main` / `TestMain`
- clever one-liners, nested closures, function-returning-function chains
- new dependencies (needs an ADR, see `docs/decisions/0002`)
- interfaces with one implementation that no test swaps out. Interfaces belong at layer seams: services, repositories, storage.
- comments that repeat the code. Comment *why*, not *what the next line does*.

## Production-ready means
- Every error is handled: returned, wrapped in a typed error, or logged **and** returned.
- Files are written atomically (`LocalFileStore.WriteFile`).
- No secrets in code, logs or test fixtures.
- Output goes to `command.OutOrStdout()`, logs go to stderr.
