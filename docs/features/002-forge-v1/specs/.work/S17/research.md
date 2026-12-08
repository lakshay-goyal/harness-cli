# S17 research (read 2026-11-28)
1. https://pkg.go.dev/context — `WithoutCancel(parent)` (Go 1.21) returns a context not cancelled with its parent; every
   WithTimeout cancel must be called. → adopt: the agent.abort clean-up call uses WithTimeout(WithoutCancel(ctx), 5s), deferred cancel. go.mod is 1.24.
2. https://code.claude.com/docs/en/agent-sdk/sessions — session id is on every result message (success or error), and early on
   the init system message; "connection or process failures yield no result message"; fork gives a new session id, original unchanged.
   → adopt: a run that ends without a result has no real session id, so the adapter records it under a placeholder id
   (same rule as S07 §4.4 scripted failures) to keep its cost; Fork result must be a new, non-blank id different from the source.
3. https://microsoft.github.io/language-server-protocol/specifications/lsp/3.17/specification/ — a cancelled request "still needs
   to return ... a response"; the cancel notification may be ignored. → adopt: after cancelling, Forge still sends agent.abort and
   does not trust the host to stop; the late response is dropped by S09 (R11). reject: a $/cancelRequest notification (S09 has agent.abort).
