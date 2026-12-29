# Forge: the workflow harness CLI

Forge is a Go CLI (built with Cobra) that turns an automation idea into a researched, verified workflow.
The product spec is [`docs/reference/architecture.html`](docs/reference/architecture.html), and the engineering guide is [`docs/reference/guide.html`](docs/reference/guide.html).

## Requirements

- **Go** 1.24 or newer, to build Forge.
- **Node 22.18 or newer** for Forge's AI helper, which is a small TypeScript program on Node, and for TypeScript
  and Agent SDK workflows. **n8n 2.50.14 needs Node 24 or newer.**
- **Python 3.11 or newer** for plain Python workflows; **Python 3.11 to below 3.14 (3.11–3.13)** for `crewai` and
  `langgraph`. Python is the language of the **finished workflow**; it does not make Forge a Python-only tool.
  Forge still needs Node for its helper.
- **n8n 2.50.14** (with Node 24 or newer) only to run an n8n workflow.

A **Go-only installation is not possible today**: research, design and code writing run in Forge's AI helper. The
helper runs on Node; the settings below can switch it to the Python version. The check at the start of Forge
(called `Checking your setup`) lists every missing item with the exact command that fixes it.

## Quick start

```bash
make build
make setup                # npm ci in sidecars/typescript: installs Forge's AI helper and its pinned SDK
mkdir hn-digest && cd hn-digest
../bin/forge login        # paste your OpenRouter API key, pick a model (Enter = deepseek/deepseek-v4.1-flash) and the
                          # framework workflows are built with (Enter = typescript; also python, n8n, crewai,
                          # langgraph, agent-sdk); the key is saved in .forge/credentials.json and the model and
                          # framework in .forge/config.json; the framework is fixed after this first login.
                          # Login uses this key for Forge's own work and for the AI steps of your workflow.
../bin/forge              # opens the agent session: describe the automation you want
../bin/forge --continue   # goes on with your newest chat; /resume in the chat lists the older ones
../bin/forge -p "every morning, email me new Hacker News posts about Go"   # one turn, no screen (scripts)
make verify               # every check: format, vet, build, tests, e2e, coverage, lint
```

The examples use `../bin/forge` because the quick start made a project folder next to the repository; always run the
full path of the running program (for example `/path/to/harness-cli/bin/forge login`), because another tool named
`forge` may be installed.

### Forge in a script

```bash
forge -p "build the workflow"                          # one prompt; questions read one answer per line from stdin
cat goal.txt | forge -p - --answers answers.json       # the prompt from stdin, the answers from a file
forge --continue -p "make it hourly"                   # goes on with the newest chat instead of starting a new one
forge -p "verify it" --json > result.json              # one JSON object on stdout, everything else on stderr
```

- **Exit code:** 0 only when the turn ended, every question got an answer and the last call of each stage worked. 7 means
  that a person is needed: a question had no answer, the answer file has no yes for a step that needs one (such as
  signing), or a stage is blocked. A failed stage gives its own code, 10 is a cancelled run. All codes:
  [`docs/architecture/errors-and-validation.md`](docs/architecture/errors-and-validation.md).
- **`--json`** has `status` (`done`, `needs_person` or `failed`), `exit_code`, `answer`, `question` (the first one
  nobody answered), `phases`, `cost` (`chat` for this run, `project` for everything saved for the project so far; chat calls
  made before the project exists are only in `chat`) and `report_path`. It is
  printed for failed runs too, but not for wrong flags (exit 2). `exit_code` is the exit code of the process, with one
  exception: when the work is done and only closing the AI helper process fails, the process exits 1 after the JSON.
- **`--answers <file>`** is JSON: `{"schema_version": 1, "answers": {"schedule": "every morning", "agent.sign_intent": "yes"}}`.
  The keys are the ids of the questions; the error of a missing answer names the id. A question without an entry takes
  its default when it has one, but a step that needs a yes, such as signing, then stops the run with exit 7. All questions
  the agent asks in its own words share the id `agent.ask_user`. An entry that no question asks for has no effect, and
  Forge names it on stderr. The requirements that intake fills in without a question can be set too: `budget`,
  `owner_timezone`, `irreversible_actions`, `constraints`, `hosting`, `install_packages`, `failure_notify`, `processing`
  and `nothing_new`. `framework` has no effect when `.forge/config.json` already names one. `--answers -` reads one
  answer per line from stdin, like `-p` without the flag; it cannot be used together with `-p -`.

The only user-facing commands are `forge` and `forge login`. The agent runs intake, research, design, build,
verify, simulate and report itself; there are no phase subcommands to type. In the chat, `/setup` runs the setup
check again after a repair, and `/login` and `/help` work while something is missing.

### The Python helper (`FORGE_CORE=sidecar-py`)

The default helper is `FORGE_CORE=sidecar-ts` (TypeScript on Node). To use the Python helper instead, set
`FORGE_CORE=sidecar-py` and set up its own environment once:

```bash
cd sidecars/python
python3 -m venv .venv
.venv/bin/pip install -e '.[test]'      # installs claude-agent-sdk==0.2.189 and pytest (needs network)
```

The setup check then checks Python 3.11 or newer, that `sidecars/python/.venv` exists, and the helper's hello
answer. For tests only, `FORGE_CORE=scripted` skips the helper items.

Forge builds all six frameworks directly — TypeScript, Python, n8n, CrewAI, LangGraph and Agent SDK — with three
runtime families and shared block test cases (see
[ADR 0011](docs/decisions/0011-build-directly-for-each-framework.md)). Workflows are made from tested blocks
(`internal/assets/blocks/`) and Forge's own block-only templates (`internal/assets/templates/`) serve every framework.
Research matches the signed request to a template or recipe in Go before any web call, lists at most five decision
questions (answered from blocks, the framework page and the shared research cache first, with one focused researcher
for the rest), and a strong template becomes the base design for the next design phase.
Every finished product folder also has a `SETUP.md` written by Forge from its blocks, naming the accounts to connect
and how to switch it on. A check that cannot run says "not checked" with its reason and is never counted as passed.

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
