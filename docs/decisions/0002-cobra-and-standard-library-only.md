# 0002 · Cobra + standard library only

- **Status:** accepted
- **Date:** 2026-11-28

## Context
Every dependency is something a newcomer must learn and we must keep updated.

## Decision
Use `github.com/spf13/cobra` for the command line. Everything else comes from the standard library:
`log/slog` for logs, `encoding/json`, `os`, `testing`. A new dependency needs a new ADR.

## Consequences
Validation is done with small hand-written functions (`internal/validators`) instead of tag-based libraries.
They are more explicit and easier to read.
