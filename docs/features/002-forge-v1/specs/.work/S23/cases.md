# S23 cases (summary; full text in the spec §2/§6/§7)
Rules: L0-03 external_write_rule.go, L0-04 autonomy_gate_rule.go, L0-05 secrets_rule.go (LiteralSecretFinder interface; S13 scanner satisfies), L0-06 rate_limit_claim_rule.go, L0-07 traceability_rule.go, L0-09 data_egress_rule.go.
testutil/lint_policy_fakes.go: NewXPostingIntent(), NewXPostingClaims() (models only; testutil must not import lintrules or repositories — cycles).
Shared test helper loadPolicyTestSpec in internal/services/lintrules/external_write_rule_helpers_test.go (lintrules tests may import repositories).
M0 exit test: internal/services/lintrules/traceability_rule_m0_test.go, package lintrules_test (imports services.NewSecretScanner; external package avoids the services→lintrules cycle).

Expected M0 errors (all S12 + S23 rules; warnings ignored):
valid: none · l0_03: L0-03 nodes[4].idempotency_key / .replay / .retry · l0_04: L0-04 nodes[3] · l0_05: L0-05 secrets[2] · l0_06: L0-06 nodes[4].rate_limit · l0_07: L0-07 intent.success_criteria[2] · l0_09: L0-09 nodes[4].data_egress

Edge cases: nil intent (L0-04, L0-07 error; others ignore intent), unknown autonomy, L0 with external write, L1/L2 gate bypass via a second path, cycle with no start node (fail closed), human node with external_write, L3 + financial, nil finder, secret in prompt / in.binding / human.channel / schema description, env-name check vs scanner dedupe, message never contains secret, bad rate_limit form, missing claim, empty claims, status blank/single_source/rejected, Stale flag, platform claim 13 months old, YYYY-MM date, no readable date, zero Now, applies_to mismatch warning, uncovered SC, covers unknown SC, covering nodes without verify, TestIndex present and missing SC, llm/agent/action-with-uses/external_write without egress, egress entry not a host, unicode/control chars in ids (DisplayName), volatile idempotency key warning, replay "maybe".

Open questions → spec §9 Q01–Q09.
