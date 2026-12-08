# S82 review (fresh-context reviewer, 2026-12-09)

Read: S82 §1–§9, GAP-BRIEF S82, REQ-C22, D27–D36 (D33), 08-workflow S82 row, CROSS-SPEC wave-12 lines for S82; S14 §4.3 (content rules), §4.4 (layout and key order), §4.5 (format and depth), R08/R10 (id pattern, matcher), E14–E17, T05/T08/T10/T14/T25/T26; S25 §4.3 base slot ids; S36 D12 goal.

Mechanical check of all seven recipes (script over the §4.4 blocks, not just a spot check): front-matter keys in S14 order; `schema_version: 1`, `version: v1.0.0`; id equals directory; description ≤ 1024 with no `<`/`>`; every keyword already normalized and no keyword shared across the ten; 5–7 slots each, no base slot id, leverage ≤ 89, `intent_field: ""`, every non-empty default is one of its options and holds no digit; every list item containing `: ` is quoted; the five body headings exactly, level-1 equal to the title; **no digit** in description, checklist, known_limits or body after removing `RFC 8058`, `L0`–`L3`, `SC1`–`SC9`; every recipe id named in text exists. Word numbers grepped: only "one-click", "one sentence", "exactly one", "twice" (no platform number). Platform limits are all "re-verify/re-check at run time".
Matcher (S14 R10) recomputed over the final keyword lists: all ten sample requests win for their own recipe; E02–E12 and S14 E14–E17 and S36 D12 give exactly the results the spec states; "send a cold email to leads" stays `email/lead-follow-up`.
Full read (format and safety): `finance/invoice-reminders`, `support/ticket-triage`, `sales/lead-enrichment` — paid/status checked at send time, person-only topics and unsure labels go to a person, untrusted text as data, idempotency keys, L1 approval before sends, no legal advice.

| id | severity | section | problem | fix applied / why not |
|---|---|---|---|---|
| F01 | minor | §5 row 9, T12 | Said S14 T10 and T14 change "to ten recipes", but neither depends on the count (T10 = three PRD requests, T14 = pin with an existing lock). Changing them would touch earlier tests without a need (D28). | Row 9 now changes only S14 T05 and T08 expected sets; T10/T14 unchanged; T12 text aligned. |
| F02 | minor | §5 row 10, Q02 | Owns extension for `recipes_command_test.go` was still an open request; D33 approved it. | Row 10 and Q02 cite D33 (resolved). |
| F03 | minor | D03 | D03 says connector recipes use "the connector name only" as keywords, but `connectors/google-sheets` also has `spreadsheet(s)`, so "my spreadsheet" (possibly Excel) loads the Google Sheets recipe. | Not changed: harmless (a recipe only adds questions and checklist, never a safety rule, Q03) and pinned by tests; noted for the RFC. |
| F04 | minor | Q03/E11 | One-word domain keywords lose to two-word connector keywords (E11). | Not changed: accepted in Q03 and pinned by T10. |

No block or major. No Go signature changes; §5 stays inside the Owns cell (assets + three test files, D33). Scope closes REQ-C22 (ten recipes, content rules, each matches its sample request).

Cross-spec: none. S85 only adds e2e T15 (already in CROSS-SPEC).

check_spec.sh: ok

VERDICT: pass
