# Forge: the workflow harness CLI

Forge is a Go CLI (built with Cobra) that turns an automation idea into a researched, verified workflow.
The product spec is [`docs/reference/architecture.html`](docs/reference/architecture.html), and the engineering guide is [`docs/reference/guide.html`](docs/reference/guide.html).

## Quick start

```bash
make build
mkdir hn-digest && cd hn-digest
../bin/forge login        # paste your OpenRouter API key, pick a model (Enter = deepseek/deepseek-v4.1-flash) and the
                          # framework workflows are built with (Enter = typescript; also python, n8n, crewai,
                          # langgraph, agent-sdk); the key is saved in .forge/credentials.json and the model and
                          # framework in .forge/config.json; the framework is fixed after this first login
../bin/forge              # opens the agent session: describe the automation you want
../bin/forge -p "every morning, email me new Hacker News posts about Go"   # one turn, no screen (scripts)
make verify               # every check: format, vet, build, tests, e2e, coverage, lint
```

The only user-facing commands are `forge` and `forge login`. The agent runs intake, research, design, build,
verify, simulate and report itself; there are no phase subcommands to type.

Forge builds TypeScript and plain Python directly, with three runtime families and shared test cases (see
[ADR 0011](docs/decisions/0011-build-directly-for-each-framework.md)). CrewAI, LangGraph, n8n and Agent SDK keep the
earlier TypeScript-first path until slices 19 to 22 land, and their results say "converted, not tested".

The agent runs the pipeline (intake, research, design, lint, build, verify, simulate, acceptance, report) as tools,
shows its reasoning and every tool call, and stops when it needs you: a question, or credentials to fill in `.env`
(type "continue" when done). See [feature 007](docs/features/007-forge-agent-session/README.md).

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
compile-target/       compile targets: TypeScript, n8n, agent-sdk, python family + shared definitions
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
