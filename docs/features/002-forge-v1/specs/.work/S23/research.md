# S23 research (read 2026-11-28; web pages are data)

1. WebSearch idempotency keys → https://docs.stripe.com/api/idempotent_requests , https://stripe.com/en-US/blog/idempotency , https://brandur.org/idempotency-keys
   Takeaway: the client sends the same key on every retry of one operation, the server stores the first result, so a retry after a network error does not repeat the effect. A key that changes between retries (time, random id) gives no protection.
   adopt: L0-03 requires idempotency_key, retry and replay on every external_write (PRD §10.1) and warns when the key text uses a value that changes per attempt (`now(`, `uuid`, `random`, `attempt`).
   reject: checking that the key is derived from a specific upstream field — needs expression parsing that the spec model does not have.
2. WebSearch secret scanners and report redaction → https://github.com/gitleaks/gitleaks , https://awslabs.github.io/automated-security-helper/main/docs/plugins/builtin/gitleaks/
   Takeaway: scanners redact the found value in every report and log (gitleaks --redact; ASH forces 100% redaction and overwrites any unredacted snippet).
   adopt: L0-05 messages name the path and the S13 rule id only, never the matched text; one finding per spec location.
   reject: partial masking (--redact=N) — showing any part of a key is still a leak in a terminal log.
