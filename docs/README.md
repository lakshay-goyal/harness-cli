# Docs index

Start here. Every folder has one job.

| Folder / file | What it is | Read it when |
|---|---|---|
| [onboarding.md](onboarding.md) | Your first day: the reading order | you are new |
| [glossary.md](glossary.md) | The words we use and what they mean exactly | a term is unclear |
| [architecture/overview.md](architecture/overview.md) | Layers, request flow, the factory | before writing code |
| [architecture/naming.md](architecture/naming.md) | File, type and function naming | naming anything |
| [architecture/design-patterns.md](architecture/design-patterns.md) | SOLID and the patterns we use, with file links | adding a new kind of thing |
| [architecture/errors-and-validation.md](architecture/errors-and-validation.md) | Typed errors, exit codes, validation split | handling input or failures |
| [architecture/polyglot-sidecars.md](architecture/polyglot-sidecars.md) | The TypeScript and Python sidecar hosts and the JSON-RPC protocol | adding a sidecar capability |
| [architecture/how-other-harnesses-do-it.md](architecture/how-other-harnesses-do-it.md) | What we borrowed from opencode, crush, pi, codex | curious why it looks like this |
| [testing/testing-strategy.md](testing/testing-strategy.md) | Unit, command, e2e, verification, coverage | writing or running tests |
| [features/](features/) | **One folder per feature**: PRD → specs → reviews | building or reading a feature |
| [decisions/](decisions/) | ADRs: hard-to-reverse decisions and why | before changing a foundation |
| [rfcs/](rfcs/) | Cross-feature design documents | proposing a big change |
| [reference/](reference/) | Background material (PRD, engineering guide) | deep context |

The two source documents, [`reference/architecture.html`](reference/architecture.html) (Forge PRD) and
[`reference/guide.html`](reference/guide.html) (engineering guide), live in `reference/`.
