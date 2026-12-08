# S23 brief · lint-policy-rules
## Task row (08-workflow.md:46)
| S23 | lint-policy-rules | REQ-F05, REQ-SAFE05, REQ-SAFE07 | depends S04, S06, S12, S13 | wave 3 | deep |
Owns: `int/services/lintrules/{external_write,autonomy_gate,secrets,rate_limit_claim,traceability,data_egress}_rule*`, `int/testutil/lint_policy_fakes.go`
## Cards
- REQ-F05 (§10.1) every L0 rule; one test per rule (pass + fail); x-posting passes and fails correctly (M0 exit, PRD §17).
- REQ-SAFE05 (§14, §5.2) secrets are references only; lint L0-05.
- REQ-SAFE07 (§14) autonomy L0–L3; L3 not allowed for irreversible financial actions; lint L0-04.
## SPEC-NOTES S23
L0-03 external-write reliability, L0-04 autonomy human gate, L0-05 literal secrets (S13), L0-06 rate_limit → verified non-stale claim (12 months for platform), L0-07 SC → node (+ test when index exists), L0-09 data egress on llm/agent. One file + test each. M0 exit test: x-posting passes; each seeded defect fails with the right rule id.
## PRD
- §10.1 rows: external_write declares idempotency_key, retry, replay; irreversible/high-blast actions have a human gate if autonomy requires; no literal secrets, connectors by name; rate_limit binds non-stale verified claims; every SC maps to ≥1 node and ≥1 test.
- §9.2 load-bearing claims (sets a rate limit) need 2 independent sources or 1 primary; unsupported → unverified, can't drive design; platform/pricing claims > 12 months flagged; rate_limit research://claims/… binding.
- §14 autonomy: L0 draft-only (review folder), L1 approve every external effect, L2 approve first N runs then auto, L3 auto + monitors; L3 not allowed for irreversible financial actions. Data handling: data stays local unless a target requires; Forge says so at design time; LLM nodes declare which fields leave the machine.
- §7.2 verify block makes per-node verification possible.
## Contracts
- 06 §5 S12 Rule / LintInput (see S22 brief); rule ids L0-03..07, L0-09 titles: external-write-reliability, autonomy-human-gate, no-literal-secrets, rate-limit-bound-to-verified-claim, success-criteria-traceable, data-egress-declared.
- 05-architecture §8: fail closed; secrets are references, redacted; no secret text in output.
