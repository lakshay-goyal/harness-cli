# S64 research (read 2026-11-28)
1. n8n workflow JSON — https://skills.sh/openaec-foundation/n8n-claude-skill-package/n8n-syntax-workflow-json and https://github.com/n8n-io/n8n/issues/9236
   Takeaway: connections are keyed by source node *name*, then type ("main"), then output index; node fields include disabled, retryOnFail, maxTries, waitBetweenTries (ms), onError (stopWorkflow | continueRegularOutput | continueErrorOutput — the last adds an error output).
   adopt: resolve edges by name; decode leniently (real exports carry many fields); disabled nodes skipped and reported; onError continueErrorOutput + output 1 → on_fail route(<target>); retryOnFail/maxTries → retry (assumed).
   reject: trusting n8n's retry caps (not in official docs).
2. Same source + 05-architecture.md §8.1 — imported effects are unknowable from n8n parameters alone.
   adopt: fail closed — any node whose effect is not clearly a read is external_write and marked assumed, so L0's idempotency and approval rules apply to it.
