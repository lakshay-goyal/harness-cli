# 0001 · Layered packages with a hand-written factory

- **Status:** accepted
- **Date:** 2026-11-28

## Context
The repo has to be easy for a newcomer, and for an AI agent, to navigate. The engineering guide asks for
one home per concern and a class per concern.

## Decision
Group code by **layer** (`cli`, `requests`, `services`, `repositories`, `models`, `dtos`, `mappers`,
`apperrors`, `storage`) inside one `internal/` tree. Build every object in `internal/app/app.go` with
`NewXxx` constructors. There is no DI framework.

## Options considered
| Option | Good | Bad |
|---|---|---|
| Layer packages (chosen) | Learn the layers once, then always know where to look | Package files grow as domains are added |
| Feature packages (`internal/project/…`) | Everything for a domain sits together | Each domain re-invents its layout |
| DI framework (wire, fx) | Less wiring code | Hidden behaviour, hard for beginners |

## Consequences
New domains add files to each layer folder. Revisit at about 15 domains.
