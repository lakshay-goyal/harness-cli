# S77 research (read 2026-12-09)

1. RFC 6750 §3.1 — https://datatracker.ietf.org/doc/html/rfc6750#section-3.1
   `invalid_token` → HTTP 401; `insufficient_scope` → HTTP 403 ("the request requires higher privileges than provided").
   **adopt**: probe status `auth_failed` for 401 and `scope_missing` for 403 (S26 gives both the code `unauthorized`,
   so the probe reads the numeric status).

2. MCP schema, ToolAnnotations — https://modelcontextprotocol.io/specification/2025-06-18/schema#toolannotations
   `readOnlyHint` (default false) and `destructiveHint` are hints; "clients should never make tool use decisions based on
   ToolAnnotations received from untrusted servers".
   **reject** as a safety gate: hints are untrusted and mostly absent; S27's `ConnectorClient` has no `listTools`, and
   `connector_client.ts` is not in S77's Owns. The probe's barrier stays the spec's `effects` label plus an allowlist of
   the read (connector, operation) pairs and the probe-mode effect gate. Noted in §8.

3. Node.js ESM resolution, PACKAGE_RESOLVE step 10 — https://nodejs.org/api/esm.html#resolution-algorithm-specification
   Bare specifiers are looked up in `node_modules` of every parent folder up to the root.
   **adopt**: a probe of S63's candidate workspace (`<root>/.forge/updates/current/candidate/project`) finds the MCP
   client package in the live project's `node_modules` with the default layout. When it is not found, S27 throws
   `ConnectorConfigurationError` `sdk_missing`; the probe reports `error` and fails closed.
