# 0004 · Polyglot sidecars over JSON-RPC 2.0 stdio

- **Status:** accepted
- **Date:** 2026-11-28
- **Sources:** `03-answers.json Q02 · decisions.md D02, D07, D08, D12`

## Context
Forge needs an agent loop, and the official agent SDKs exist in TypeScript and Python, not in Go. Some
capabilities (for example HTML text extraction) are only available in one language. Go must still own the
rules, the files and the gates.

## Decision
Two in-repo sidecar hosts, `sidecars/typescript` and `sidecars/python`, speak one JSON-RPC 2.0 protocol over
stdio. Go starts them as child processes. `FORGE_CORE` picks the host. A capability that only one host has
is announced in `sidecar.hello` and routed to that host.

Framing follows the MCP stdio transport: one message per line, no embedded newline, stdout only for
messages, stderr for logs. Shutdown order is `sidecar.shutdown`, then close stdin, then kill.
`agent.event` is a notification (no `id`, never answered). Forge's error codes -32001 to -32004 sit in the
implementation-defined server range. A parse error answer has `id: null`.

Go never imports an SDK type (PRD section 5.1). SDK names come from the official docs only.

## Options considered
| Option | Good | Bad |
|---|---|---|
| Go only, HTTP to the API | one language | rebuilds the whole agent loop |
| one TypeScript host only | one host to keep | no Python-only capabilities |
| gRPC or HTTP between processes | typed | extra dependencies and ports |
| MCP as the transport | prior art | wrong roles for client and server |

## Consequences
- Go tests never need Node or Python. A toolchain suite prints `NOT RUN (<reason>)` when its tool is missing.
- A new capability needs a schema, conformance transcripts and host code.
- Default models, all overridable by environment variables: builder, architect, researcher and interviewer
  `claude-opus-5-5`; helper `claude-haiku-5-5`.
