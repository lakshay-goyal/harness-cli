# Architecture Decision Records (ADRs)

Write an ADR only when a decision is **all three**: hard to reverse, surprising without context,
and the result of a real trade-off. Otherwise a line in the feature's `decisions.md` is enough.

Copy [`_template.md`](_template.md) to `NNNN-short-title.md`.

| # | Decision | Status |
|---|---|---|
| 0001 | [Layered packages with a hand-written factory](0001-layered-packages-and-factory.md) | accepted |
| 0002 | [Cobra + standard library only](0002-cobra-and-standard-library-only.md) | accepted |
| 0003 | [YAML with gopkg.in/yaml.v3, in repositories only](0003-yaml-v3-in-repositories-only.md) | accepted |
| 0004 | [Polyglot sidecars over JSON-RPC 2.0 stdio](0004-polyglot-sidecars-json-rpc-stdio.md) | accepted |
| 0005 | [Concurrency only in three places](0005-bounded-concurrency.md) | accepted |
| 0006 | [Parallel waves, wire-wave specs and command constructors](0006-parallel-waves-and-wire-wave-specs.md) | accepted |
| 0007 | [Judges on codex exec, with a Claude fallback](0007-judges-on-codex-with-fallback.md) | accepted |
| 0008 | [OpenRouter as the model provider, with each user's own key](0008-openrouter-with-per-user-keys.md) | accepted |
| 0009 | [`forge` is an agent session: Bubble Tea screen, OpenRouter chat with tools](0009-forge-agent-session.md) | accepted |
| 0010 | [Forge installs packages, but only inside the project folder and after one yes](0010-install-packages-in-the-project.md) | accepted |
| 0011 | [Build directly for each framework, with three runtimes and shared test cases](0011-build-directly-for-each-framework.md) | accepted |
| 0012 | [A pinned temporary n8n container is an optional check tool](0012-n8n-temporary-container.md) | accepted |
