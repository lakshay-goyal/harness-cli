# S01 built: Foundation docs and ADRs

Docs only. No Go, TypeScript or Python code changed.

## What was built
- Five ADRs, `docs/decisions/0003` to `0007` (yaml.v3 in repositories, polyglot sidecars, bounded concurrency,
  parallel waves and wire-wave specs, judges on codex), all `accepted`, indexed in `docs/decisions/README.md`.
- `AGENTS.md`: dependency and goroutine rules, eight new repo-map rows, command-constructor and wire-wave
  paragraph, new commands (`make test-race`, `make test-sidecars`, `make test-runtime`).
- `.claude/rules/go-layers.md` (five new package rows, wire-wave rule) and `.claude/rules/testing.md`
  (seven new rules, wider path scope).
- `docs/glossary.md`: 24 new terms, `Phase` and `Gate` updated in place.
- `docs/architecture/`: exit codes 0-10 (four columns) in `errors-and-validation.md`; new
  `polyglot-sidecars.md`; `overview.md` (adapters, sidecar, two file stores, safety rules, environment
  variables); `naming.md` (new file shapes).
- `docs/testing/testing-strategy.md`: sidecar, runtime and conformance levels, "Toolchains and NOT RUN".

## How to try it
Run the doc checks `dc01` to `dc12` from the manifest (`specs/S01-foundation-docs-adrs.tests.md`), then `make verify`.

## Doc check results
Driver output (all twelve checks, run after the review fixes):

```
dc01 GREEN
dc02 GREEN
dc03 GREEN
dc04 GREEN
dc05 GREEN
dc06 GREEN
dc07 GREEN
dc08 GREEN
dc09 GREEN
dc10 GREEN
dc11 GREEN
dc12 GREEN
```

`make verify` (T13): exit 0. fmt-check, vet, build, test, e2e and cover (72.3%) passed. `lint` is NOT RUN (golangci-lint is not installed).

## Left for closeout
- Q01: `docs/README.md` needs an index row for `polyglot-sidecars.md`.
- Q02: `.claude/README.md` still lists the old `testing.md` paths; update them to the new scope.

## Decisions
- The `.claude/rules/testing.md` frontmatter uses the three new path globs (spec D16).
- Docs name S02 seams (`runCommandForTest`, `make test-sidecars` ...) before S02 merges, by name only (spec D13).
