# Forge: the workflow harness CLI

Forge is a Go CLI (built with Cobra) that turns an automation idea into a researched, verified workflow.
The product spec is [`docs/reference/architecture.html`](docs/reference/architecture.html), and the engineering guide is [`docs/reference/guide.html`](docs/reference/guide.html).

> **Status: skeleton.** Only `init`, `status` and `version` work. They are the reference example that
> every new feature copies.

## Quick start

```bash
make build
./bin/forge init my-x-scheduler --goal "post my content calendar to X 3x a day"
./bin/forge status
make verify          # every check: format, vet, build, tests, e2e, coverage, lint
```

## Where things are

| You want to… | Go to |
|---|---|
| understand the rules | [`AGENTS.md`](AGENTS.md) |
| get started as a new contributor | [`docs/onboarding.md`](docs/onboarding.md) |
| understand the code layout | [`docs/architecture/overview.md`](docs/architecture/overview.md) |
| see how features are documented | [`docs/features/`](docs/features/) |
| learn how tests are organised | [`docs/testing/testing-strategy.md`](docs/testing/testing-strategy.md) |
| build a feature with Claude Code | [`.claude/README.md`](.claude/README.md), then run `/build-feature "<PRD or idea>"` |

## Layout

```
cmd/forge/            main.go: the entry point
internal/
  cli/                Cobra commands (thin)
  requests/           input structs + Validate()
  validators/         reusable one-rule checks
  services/           business logic + guards
  repositories/       load/save models
  storage/            FileStore: local disk | in-memory
  models/ dtos/ mappers/
  apperrors/          typed errors that know their exit code
  app/                the factory that wires everything
  config/ logger/ version/ testutil/
tests/e2e/            end-to-end tests against the real binary
docs/                 architecture, testing, features (one folder each), ADRs, RFCs
.claude/              rules, skills, agents and hooks for AI-assisted development
```
