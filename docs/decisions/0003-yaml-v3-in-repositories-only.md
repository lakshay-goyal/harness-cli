# 0003 · YAML with gopkg.in/yaml.v3, in repositories only

- **Status:** accepted
- **Date:** 2026-11-28
- **Sources:** `03-answers.json Q01 · decisions.md D01`

## Context
Forge stores the Intent Contract and the Workflow Spec as YAML files (PRD section 7). The standard library
has no YAML reader. ADR 0002 says a new dependency needs a new ADR, so this is that ADR.

## Decision
Allow one module: `gopkg.in/yaml.v3` v3.0.1. Only `internal/repositories` imports it. Models carry both
`yaml` and `json` tags. Repositories decode YAML with known fields only (S02's codec), so a misspelled
key is an error and not silently dropped. Services, commands and mappers never see the YAML format.

## Options considered
| Option | Good | Bad |
|---|---|---|
| stdlib JSON for everything | no new module | the PRD section 7 files are YAML |
| `gopkg.in/yaml.v3` everywhere | simple imports | leaks the file format into services |
| a hand-written parser | no dependency | high risk of bugs, more code to read |
| `go.yaml.in/yaml/v3` | maintained fork | not the answered choice (Q01) |

## Consequences
- S02 adds one module to `go.mod`.
- The upstream repository was archived on 2025-04-01. Watch for security fixes. Switching to the maintained
  fork `go.yaml.in/yaml/v3` is only an import-path change, so the risk is small.
- A reviewer rejects any import of the YAML module outside `internal/repositories`.
