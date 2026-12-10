# Simple code (applies everywhere)

The code must read as if a careful first-year student wrote it, and still be safe for production.
When in doubt, choose the version a newcomer would understand faster.

## Do
- Use full-word names: `projectRepository`, `statusDTO`, `requirementIdentifier`. The receiver is a word too: `(service *projectService)`.
- One function does one job. Keep it ≤ 40 lines and ≤ 2 levels of `if` nesting (a feature function may reach about 60 lines; see "Features read like a story").
- Use early returns: check the error or the guard, return, then carry on with the happy path.
- Put one short doc comment above every exported thing, in plain English, saying *what* it does.
- Name constants instead of using magic numbers or strings (`maxProjectNameLength = 60`).
- Use a plain `for` loop and `if`. Being obvious beats being short.
- Copy the shape of the reference example (AGENTS.md §5).

## Features read like a story (beginner-first)
This repo is also a way to learn how a CLI harness is built. A reader who just finished their first project
should open a feature and understand it by reading **one function, top to bottom**. When readability and
cleverness pull apart, readability wins, as long as the code stays safe (see "Production-ready" below).

- **One feature, one function.** Each user action (`forge design pick`, `forge deploy` …) has one feature
  function: the service method the command calls. It lists the feature's steps in order, each step one
  call with a plain-English comment above it. Reading only this function tells you what the feature does.
- **Checks live elsewhere; the feature function only calls them.** Each check is one line in the feature
  function, and its body lives in its own home:
  input shape → `requests/` (`request.Validate()`) using `validators/`; business rules and if/else guards →
  `<domain>_service_guards.go`; typed errors → `apperrors/<phase>errors/<domain>_errors.go`; file reads and writes →
  `repositories/`; printing → `mappers/` + `dtos/`. Edge cases are still handled, inside those helpers,
  so the feature function stays short.
- **Don't scatter a feature across files.** A feature's service code is one file, `<domain>_service.go`,
  plus `<domain>_service_guards.go` and the tests. Small plumbing helpers go **below** the feature function
  in the same file, in the order the feature calls them. No `_inputs.go`, `_prompts.go`, `_pick.go` splits.
  Exceptions: long fixed text (prompts, rubrics, templates) goes in an embedded asset file, and a
  helper shared by several features goes in its own file named for what it does.
- **This rule overrides a spec's section 5 file split.** Where a spec lists several service files for one
  feature, merge them into the files above. Keep every name, signature and behaviour the spec's section 4
  defines; stay inside the spec's Owns cell (`08-workflow.md`); fewer files is always allowed.
- **Length.** The feature function may run to about 60 lines when splitting it would hide the story.
  Every other function keeps the 40-line limit below.

The shape (names are illustrative; the spec's section 4 gives the real ones):

```go
// PickVariant makes the picked design variant the project's spec.
func (service *designService) PickVariant(ctx context.Context, request requests.PickVariantRequest) (designmodels.DesignOutcome, error) {
	// 1. Check the input and that the design phase may run.
	if err := request.Validate(); err != nil {
		return designmodels.DesignOutcome{}, err
	}
	if err := service.guardDesignCanBePicked(); err != nil {
		return designmodels.DesignOutcome{}, err
	}
	// 2. Load the variant the user picked.
	variant, err := service.variantRepository.FindVariant(request.VariantID)
	if err != nil {
		return designmodels.DesignOutcome{}, designerrors.NewErrLoadingVariant(request.VariantID, err)
	}
	// 3. Save it as spec.yaml and record the gate.
	// … one call per step, until the outcome is returned.
}
```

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
